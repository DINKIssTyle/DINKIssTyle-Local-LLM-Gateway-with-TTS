package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"dinkisstyle-chat/internal/chatharness"
	"dinkisstyle-chat/internal/promptkit"
	"dinkisstyle-chat/internal/scheduler"
	"dinkisstyle-chat/internal/toolruntime"
)

func timerGraphEnabled(m desktopTaskModel, exec toolruntime.ExecutionContext) bool {
	if _, ok := exec.Timer.(toolruntime.DurableTimerAccess); !ok {
		return false
	}
	if m.timerGraph != nil {
		return *m.timerGraph
	}
	return strings.EqualFold(os.Getenv("DKST_HARNESSMM_TIMERS"), "true") || os.Getenv("DKST_HARNESSMM_TIMERS") == "1"
}

func workflowRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("cannot create workflow request identity: " + err.Error())
	}
	return "wf-" + hex.EncodeToString(b[:])
}

type workflowReuse struct {
	requestID          string
	userID             string
	queue              []chatharness.DecisionNode
	verified           map[string]bool
	versions           map[string]string
	operations         map[string]*toolruntime.TimerOperationContext
	blockedSteps       map[int]string
	completedSteps     map[int]string
	epoch              int
	lastNode           string
	lastStep           int
	lastReceipt        int
	uncertain          bool
	uncertainOperation string
	reconciled         bool
	reusableTools      map[string]bool
	evidence           []string
	question           string
	guardFeedback      string
}

func newWorkflowReuse(exec toolruntime.ExecutionContext) *workflowReuse {
	id := exec.RequestID
	if id == "" {
		id = workflowRequestID()
	}
	return &workflowReuse{requestID: id, userID: exec.UserID, verified: map[string]bool{}, versions: map[string]string{}, operations: map[string]*toolruntime.TimerOperationContext{}, blockedSteps: map[int]string{}, completedSteps: map[int]string{}}
}

func (w *workflowReuse) prepareGraph(first chatharness.DesktopDecision, tail []chatharness.ResolvedAction, task chatharness.DesktopTask, legal map[string]bool, catalog []promptkit.ToolDefinition) error {
	w.queue = nil
	if len(tail) == 0 {
		w.lastNode = ""
		return nil
	}
	w.epoch++
	actions := append([]chatharness.ResolvedAction{{Step: first.NextStep, Tool: first.NextTool, Arguments: first.Arguments}}, tail...)
	g := chatharness.DecisionGraph{RequestID: w.requestID, UserID: w.userID}
	for i, a := range actions {
		n := chatharness.DecisionNode{ID: fmt.Sprintf("%d:%d", w.epoch, i), Action: a}
		if i > 0 {
			n.DependsOn = g.Nodes[i-1].ID
		}
		g.Nodes = append(g.Nodes, n)
	}
	eligible := map[string]bool{}
	for tool, allowed := range w.reusableTools {
		if allowed && legal[tool] {
			eligible[tool] = true
		}
	}
	if err := g.Validate(task, eligible); err != nil {
		return err
	}
	for _, n := range g.Nodes {
		if w.blockedSteps[n.Action.Step] != "" {
			return fmt.Errorf("timer step cannot be replayed: %s", w.blockedSteps[n.Action.Step])
		}
		// Check all argument objects before the first action; the registry will
		// still check live policy and arguments before each actual execution.
		if err := validateResolvedAction(n.Action, catalog); err != nil {
			return err
		}
		if n.Action.Tool == "update_timer" || n.Action.Tool == "delete_timer" {
			var args struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(n.Action.Arguments, &args)
			if w.versions[args.ID] == "" {
				return fmt.Errorf("timer target must be observed before authoring a graph")
			}
		}
		if workflowReadTools[n.Action.Tool] {
			if err := w.validateReadTargets(n.Action); err != nil {
				return err
			}
		}
	}
	w.lastNode = g.Nodes[0].ID
	w.queue = g.Nodes[1:]
	return nil
}

func (w *workflowReuse) next(task chatharness.DesktopTask, legal map[string]bool) (chatharness.DesktopDecision, bool) {
	if len(w.queue) == 0 || w.uncertain {
		return chatharness.DesktopDecision{}, false
	}
	n := w.queue[0]
	if !w.verified[n.DependsOn] || !legal[n.Action.Tool] || w.blockedSteps[n.Action.Step] != "" {
		w.queue = nil
		return chatharness.DesktopDecision{}, false
	}
	d := chatharness.DesktopDecision{Outcome: "continue", NextTool: n.Action.Tool, Arguments: n.Action.Arguments, NextStep: n.Action.Step}
	// Build the same receipt-checked state transition used by the model path.
	d.Steps = make(map[string]struct {
		Status      string `json:"status"`
		EvidenceIDs []int  `json:"evidence_ids"`
	})
	for _, step := range task.Steps {
		key := strconv.Itoa(step.ID)
		update := d.Steps[key]
		update.Status, update.EvidenceIDs = step.Status, append([]int(nil), step.EvidenceIDs...)
		d.Steps[key] = update
	}
	key := strconv.Itoa(w.lastStep)
	update := d.Steps[key]
	update.Status, update.EvidenceIDs = "completed", []int{w.lastReceipt}
	d.Steps[key] = update
	w.queue = w.queue[1:]
	w.lastNode = n.ID
	return d, true
}

func (w *workflowReuse) observeList(result toolruntime.Result) {
	var payload struct {
		Timers []scheduler.Timer `json:"timers"`
	}
	if json.Unmarshal([]byte(result.Content), &payload) != nil {
		return
	}
	w.versions = map[string]string{}
	for _, t := range payload.Timers {
		if t.UserID == w.userID {
			w.versions[t.ID] = scheduler.TimerVersion(t)
		}
	}
}

func (w *workflowReuse) execute(ctx context.Context, exec toolruntime.ExecutionContext, d chatharness.DesktopDecision) (toolruntime.Result, error) {
	if !chatharness.IsTimerMutation(d.NextTool) {
		r, err := toolruntime.Default.Call(ctx, exec, d.NextTool, d.Arguments)
		if d.NextTool == "list_timers" && err == nil && !r.IsError {
			w.observeList(r)
		}
		if err == nil && !r.IsError {
			w.evidence = append(w.evidence, r.Content)
			if w.reusableTools[d.NextTool] {
				if guardErr := reusableReadResult(d.NextTool, r); guardErr != nil {
					w.queue = nil
					w.guardFeedback = guardErr.Error()
				} else if w.lastNode != "" {
					w.verified[w.lastNode] = true
					w.guardFeedback = ""
				}
			}
		} else {
			w.queue = nil
		}
		if d.NextTool == "get_timer_operation" && err == nil && !r.IsError && w.uncertainOperation != "" {
			var args struct {
				ID string `json:"operation_id"`
			}
			if json.Unmarshal(d.Arguments, &args) == nil && args.ID == w.uncertainOperation {
				if access, ok := exec.Timer.(toolruntime.DurableTimerAccess); ok && verifyTimerOperation(access, exec.UserID, args.ID) == nil {
					w.reconciled = true
				}
			}
		}
		return r, err
	}
	access, ok := exec.Timer.(toolruntime.DurableTimerAccess)
	if !ok {
		return toolruntime.Default.Call(ctx, exec, d.NextTool, d.Arguments)
	}
	if w.uncertain {
		return toolruntime.Result{IsError: true}, fmt.Errorf("a timer mutation has an uncertain outcome; only query/reconciliation is allowed, no further mutations in this request")
	}
	if reason := w.blockedSteps[d.NextStep]; reason != "" {
		return toolruntime.Result{IsError: true}, fmt.Errorf("timer step replay prohibited: %s", reason)
	}
	if id := w.completedSteps[d.NextStep]; id != "" {
		return toolruntime.Result{IsError: true}, fmt.Errorf("timer step already committed as operation %s; use its receipt, do not perform another mutation for this step", id)
	}
	sig := fmt.Sprintf("%d:%s", d.NextStep, workflowToolSignature(d.NextTool, d.Arguments))
	op := w.operations[sig]
	if op == nil {
		h := sha256.Sum256([]byte(w.requestID + ":" + sig))
		op = &toolruntime.TimerOperationContext{ID: "wf-" + hex.EncodeToString(h[:])}
		if d.NextTool != "create_timer" {
			var args struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(d.Arguments, &args)
			op.ExpectedVersion = w.versions[args.ID]
			if op.ExpectedVersion == "" {
				return toolruntime.Result{IsError: true}, fmt.Errorf("read list_timers and resolve the target before changing it")
			}
		}
		w.operations[sig] = op
	}
	exec.TimerOperation = op
	r, err := toolruntime.Default.Call(ctx, exec, d.NextTool, d.Arguments)
	applied := err == nil && !r.IsError
	if err == nil && !r.IsError {
		err = verifyTimerOperation(access, exec.UserID, op.ID)
		if err == nil {
			w.verified[w.lastNode] = true
			w.completedSteps[d.NextStep] = op.ID
		}
	}
	if err != nil || r.IsError {
		w.queue = nil
		// A commit error, verification failure, or transport wrapper error must
		// not become a second mutation after the model changes the arguments.
		var argumentError *toolruntime.ArgumentError
		if applied || (!errors.As(err, &argumentError) && !errors.Is(err, scheduler.ErrInvalid) && !errors.Is(err, scheduler.ErrOperationConflict) && !errors.Is(err, scheduler.ErrNotFound)) {
			w.blockedSteps[d.NextStep] = "outcome uncertain or already applied; reconcile the existing operation, do not mutate again"
			w.uncertain = true
			w.uncertainOperation = op.ID
		} else {
			// A fresh selection after a confirmed pre-commit rejection may
			// legitimately use the same literal arguments with a new version.
			delete(w.operations, sig)
		}
		if err != nil {
			r.IsError = true
			r.Content = fmt.Sprintf("%s\noperation_id=%s; %s", r.Content, op.ID, err)
		}
	}
	return r, err
}

// A historical success is checked against current state before it may discharge
// an uncertain mutation in the final completion check. It never resumes a graph.
func verifyTimerOperation(access toolruntime.DurableTimerAccess, userID, operationID string) error {
	receipt, err := access.GetOperation(userID, operationID)
	if err != nil {
		return err
	}
	if receipt.OperationID != operationID || receipt.ID == "" {
		return fmt.Errorf("invalid durable timer receipt")
	}
	switch receipt.Status {
	case "created", "updated":
		if receipt.Timer == nil || receipt.Timer.ID != receipt.ID || receipt.Timer.UserID != userID {
			return fmt.Errorf("invalid timer snapshot in receipt")
		}
		current, err := access.Get(userID, receipt.ID)
		if err != nil {
			return err
		}
		if scheduler.TimerVersion(current) != scheduler.TimerVersion(*receipt.Timer) {
			return fmt.Errorf("timer changed after execution; review current state")
		}
	case "deleted":
		_, lookup := access.Get(userID, receipt.ID)
		if !errors.Is(lookup, scheduler.ErrNotFound) {
			return fmt.Errorf("timer deletion not verified: %v", lookup)
		}
	default:
		return fmt.Errorf("unrecognized timer operation receipt")
	}
	return nil
}

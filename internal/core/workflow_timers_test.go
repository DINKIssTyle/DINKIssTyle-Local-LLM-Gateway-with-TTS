package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dinkisstyle-chat/internal/chatharness"
	"dinkisstyle-chat/internal/scheduler"
	"dinkisstyle-chat/internal/toolruntime"
)

func timerTestDecision(completed, next int) map[string]any {
	states := map[string]any{}
	for i := 1; i <= 3; i++ {
		status := "pending"
		ids := []int{}
		if i <= completed {
			status = "completed"
			ids = []int{i}
		}
		states[strconv.Itoa(i)] = map[string]any{"status": status, "evidence_ids": ids}
	}
	d := map[string]any{"action_type": "continue", "steps": states, "next_tool": "create_timer", "next_step": next, "arguments": timerTestArgs(next), "answer": "", "findings": []string{}, "evidence_ids": []int{}}
	if next == 0 {
		d["action_type"] = "completed"
		d["next_tool"] = ""
		d["next_step"] = 1
		d["arguments"] = map[string]any{}
		d["answer"] = "세 알림을 등록했습니다."
		d["findings"] = []string{"등록된 알림: timer-1, timer-2, timer-3"}
		d["evidence_ids"] = []int{1, 2, 3}
	}
	return d
}

func timerTestArgs(step int) map[string]any {
	return map[string]any{"title": fmt.Sprintf("timer-%d", step), "prompt": fmt.Sprintf("알림 %d", step), "run_at": fmt.Sprintf("2030-01-02T%02d:00:00+09:00", 8+step)}
}

func TestTimerGraphProductionWorkflowComparison(t *testing.T) {
	const prompt = "내일 9시, 10시, 11시에 각각 타이머 알림을 등록해줘"
	var reports []TimerWorkflowEvaluationReport
	for _, enabled := range []bool{false, true} {
		t.Run(strconv.FormatBool(enabled), func(t *testing.T) {
			resetModelAdaptiveHints()
			reviews := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var content any
				switch r.Header.Get("X-DKST-Task-Phase") {
				case "workflow_route":
					content = map[string]any{"mode": "workflow", "request_evidence": prompt, "expected_domains": []string{"timer"}, "reason": "three timer changes"}
				case "workflow_plan":
					steps := []any{}
					for i := 1; i <= 3; i++ {
						steps = append(steps, map[string]any{"title": fmt.Sprintf("알림 %d 등록", i), "done_when": "타이머 저장 확인"})
					}
					content = map[string]any{"workflow_required": true, "goal": "세 알림 등록", "steps": steps}
				case "workflow_review":
					reviews++
					if enabled && reviews == 1 {
						content = map[string]any{"decision": timerTestDecision(0, 1), "resolved_actions": []any{map[string]any{"step": 2, "tool": "create_timer", "arguments": timerTestArgs(2)}, map[string]any{"step": 3, "tool": "create_timer", "arguments": timerTestArgs(3)}}}
					} else if enabled || reviews == 4 {
						content = map[string]any{"decision": timerTestDecision(3, 0), "resolved_actions": []any{}}
					} else {
						content = map[string]any{"decision": timerTestDecision(reviews-1, reviews)}
					}
				case "workflow_verify":
					content = map[string]any{"verified": true, "reason": "all stored"}
				default:
					t.Errorf("unexpected phase %s", r.Header.Get("X-DKST-Task-Phase"))
					w.WriteHeader(500)
					return
				}
				b, _ := json.Marshal(content)
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(b)}}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 50, "total_tokens": 150}})
			}))
			defer server.Close()
			r, err := EvaluateTimerWorkflow(context.Background(), TimerWorkflowEvaluationOptions{Endpoint: server.URL, Model: "timer-fixture", Prompt: prompt, Now: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), EnableTimerGraph: enabled})
			if err != nil {
				t.Fatal(err)
			}
			if !r.Handled || len(r.Timers) != 3 || !r.TokensComplete {
				t.Fatalf("incomplete evaluation: %+v", r)
			}
			if enabled && (r.ReusedDecisions != 2 || reviews != 2) {
				t.Fatalf("not reused: %d decisions, %d reviews", r.ReusedDecisions, reviews)
			}
			if !enabled && (r.ReusedDecisions != 0 || reviews != 4) {
				t.Fatalf("baseline changed: %+v", r)
			}
			reports = append(reports, r)
		})
	}
	if len(reports) != 2 {
		t.FailNow()
	}
	if len(reports[0].Calls) != 7 || len(reports[1].Calls) != 5 {
		t.Fatalf("calls baseline=%d graph=%d", len(reports[0].Calls), len(reports[1].Calls))
	}
	if reports[0].TotalTokens != 1050 || reports[1].TotalTokens != 750 {
		t.Fatal("provider usage not collected across all phases")
	}
}

func TestWorkflowTimerUpdateDeleteAndStaleSelection(t *testing.T) {
	m, err := scheduler.NewManagerWithClock(filepath.Join(t.TempDir(), "timers.db"), func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	delay := 30
	timer, err := m.Create("u", scheduler.CreateRequest{Title: "water", Prompt: "drink", DelayMinutes: &delay})
	if err != nil {
		t.Fatal(err)
	}
	exec := toolruntime.ExecutionContext{Timer: m, UserID: "u", RequestID: "request"}
	state := newWorkflowReuse(exec)
	list := chatharness.DesktopDecision{NextTool: "list_timers", Arguments: json.RawMessage(`{}`)}
	if _, err := state.execute(context.Background(), exec, list); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{"id": timer.ID, "run_at": "2030-01-02T15:00:00+09:00"})
	update := chatharness.DesktopDecision{NextTool: "update_timer", NextStep: 1, Arguments: args}
	if _, err := state.execute(context.Background(), exec, update); err != nil {
		t.Fatal(err)
	}
	// A stale delete cannot erase a timer changed since the selection receipt.
	args, _ = json.Marshal(map[string]any{"id": timer.ID})
	del := chatharness.DesktopDecision{NextTool: "delete_timer", NextStep: 2, Arguments: args}
	if _, err := state.execute(context.Background(), exec, del); !errors.Is(err, scheduler.ErrOperationConflict) {
		t.Fatalf("stale delete: %v", err)
	}
	if _, err := state.execute(context.Background(), exec, list); err != nil {
		t.Fatal(err)
	}
	if _, err := state.execute(context.Background(), exec, del); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get("u", timer.ID); !errors.Is(err, scheduler.ErrNotFound) {
		t.Fatal("not deleted", err)
	}
}

type lostTimerResponse struct{ *scheduler.Manager }

func (m lostTimerResponse) ApplyOperation(ctx context.Context, u string, op scheduler.TimerOperation) (scheduler.OperationResult, error) {
	_, err := m.Manager.ApplyOperation(ctx, u, op)
	if err != nil {
		return scheduler.OperationResult{}, err
	}
	return scheduler.OperationResult{}, io.ErrUnexpectedEOF
}

type consumedTimerResponse struct{ *scheduler.Manager }

func (m consumedTimerResponse) ApplyOperation(ctx context.Context, u string, op scheduler.TimerOperation) (scheduler.OperationResult, error) {
	result, err := m.Manager.ApplyOperation(ctx, u, op)
	if err == nil && result.Status == "created" {
		err = m.Manager.Delete(u, result.ID)
	}
	return result, err
}

func TestConsumedTimerReceiptDoesNotAuthorizeRecreation(t *testing.T) {
	m, err := scheduler.NewManager(filepath.Join(t.TempDir(), "timers.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	exec := toolruntime.ExecutionContext{Timer: consumedTimerResponse{m}, UserID: "u", RequestID: "consumed"}
	state := newWorkflowReuse(exec)
	d := chatharness.DesktopDecision{NextTool: "create_timer", NextStep: 1, Arguments: json.RawMessage(`{"title":"water","prompt":"drink","delay_minutes":30}`)}
	if _, err := state.execute(context.Background(), exec, d); err == nil {
		t.Fatal("disappeared timer was reported as a current schedule")
	}
	query, _ := json.Marshal(map[string]string{"operation_id": state.uncertainOperation})
	if _, err := state.execute(context.Background(), exec, chatharness.DesktopDecision{NextTool: "get_timer_operation", Arguments: query}); err != nil {
		t.Fatal(err)
	}
	if state.reconciled {
		t.Fatal("historical receipt was mistaken for a current timer")
	}
	d.NextStep = 2
	d.Arguments = json.RawMessage(`{"title":"water again","prompt":"drink","delay_minutes":31}`)
	if _, err := state.execute(context.Background(), exec, d); err == nil {
		t.Fatal("a consumed successful creation was repeated")
	}
	rows, _ := m.List("u", true)
	if len(rows) != 0 {
		t.Fatal("recreated consumed timer")
	}
}

func TestUnknownTimerMutationCannotBeRetriedViaModelOrDifferentStep(t *testing.T) {
	m, err := scheduler.NewManager(filepath.Join(t.TempDir(), "timers.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	exec := toolruntime.ExecutionContext{Timer: lostTimerResponse{m}, UserID: "u", RequestID: "request"}
	state := newWorkflowReuse(exec)
	d := chatharness.DesktopDecision{NextTool: "create_timer", NextStep: 1, Arguments: json.RawMessage(`{"title":"water","prompt":"drink","delay_minutes":30}`)}
	if _, err := state.execute(context.Background(), exec, d); err == nil {
		t.Fatal("lost response was accepted")
	}
	query, _ := json.Marshal(map[string]string{"operation_id": state.uncertainOperation})
	if _, err := state.execute(context.Background(), exec, chatharness.DesktopDecision{NextTool: "get_timer_operation", Arguments: query}); err != nil {
		t.Fatal(err)
	}
	if !state.reconciled {
		t.Fatal("durable receipt and current state did not reconcile lost response")
	}
	d.NextStep = 2
	d.Arguments = json.RawMessage(`{"title":"water again","prompt":"drink","delay_minutes":31}`)
	if _, err := state.execute(context.Background(), exec, d); err == nil || !strings.Contains(err.Error(), "uncertain") {
		t.Fatal("model fallback bypassed unknown mutation lock", err)
	}
	rows, _ := m.List("u", true)
	if len(rows) != 1 {
		t.Fatalf("duplicate mutation: %d", len(rows))
	}
}

func TestWorkflowTimerPolicyRecheckedAndMissingUsage(t *testing.T) {
	m, err := scheduler.NewManager(filepath.Join(t.TempDir(), "timers.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	exec := toolruntime.ExecutionContext{Timer: m, UserID: "u", RequestID: "request", DisabledTools: []string{"create_timer"}}
	state := newWorkflowReuse(exec)
	d := chatharness.DesktopDecision{NextTool: "create_timer", NextStep: 1, Arguments: json.RawMessage(`{"title":"water","prompt":"drink","delay_minutes":30}`)}
	if _, err := state.execute(context.Background(), exec, d); err == nil {
		t.Fatal("disabled tool executed")
	}
	rows, _ := m.List("u", true)
	if len(rows) != 0 {
		t.Fatal("policy bypass")
	}
	var calls []WorkflowModelCall
	model := desktopTaskModel{observe: func(c WorkflowModelCall) { calls = append(calls, c) }}
	model.observeResponse("workflow_review", []byte(`{"choices":[]}`), time.Second, 200, nil)
	if len(calls) != 1 || calls[0].TokensReported || calls[0].TotalTokens != 0 {
		t.Fatal("missing usage was estimated")
	}
}

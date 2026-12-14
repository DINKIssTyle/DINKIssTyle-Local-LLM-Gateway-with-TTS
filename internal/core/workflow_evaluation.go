package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"dinkisstyle-chat/internal/promptkit"
	"dinkisstyle-chat/internal/scheduler"
	"dinkisstyle-chat/internal/toolruntime"
)

// WorkflowModelCall records every HTTP attempt, including recovery calls.
// Missing provider usage is explicit, never estimated from callback counts.
type WorkflowModelCall struct {
	Phase            string `json:"phase"`
	DurationMS       int64  `json:"duration_ms"`
	HTTPStatus       int    `json:"http_status"`
	TokensReported   bool   `json:"tokens_reported"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
	Error            string `json:"error,omitempty"`
}

func (m desktopTaskModel) observeResponse(phase string, raw []byte, elapsed time.Duration, status int, err error) {
	if m.observe == nil {
		return
	}
	metric := WorkflowModelCall{Phase: phase, DurationMS: elapsed.Milliseconds(), HTTPStatus: status}
	if err != nil {
		metric.Error = err.Error()
	}
	var response struct {
		Usage map[string]json.RawMessage `json:"usage"`
	}
	if json.Unmarshal(raw, &response) == nil && len(response.Usage) > 0 {
		read := func(key string) (int, bool) {
			var n int
			b, ok := response.Usage[key]
			if !ok || json.Unmarshal(b, &n) != nil {
				return 0, false
			}
			return n, true
		}
		p, hasP := read("prompt_tokens")
		c, hasC := read("completion_tokens")
		total, hasTotal := read("total_tokens")
		if !hasP {
			p, hasP = read("input_tokens")
		}
		if !hasC {
			c, hasC = read("output_tokens")
		}
		if !hasTotal && hasP && hasC {
			total = p + c
			hasTotal = true
		}
		metric.PromptTokens, metric.CompletionTokens, metric.TotalTokens, metric.TokensReported = p, c, total, hasTotal
	}
	m.observe(metric)
}

type TimerWorkflowEvaluationOptions struct {
	Endpoint         string
	Token            string
	Model            string
	Mode             string
	Prompt           string
	History          string
	Now              time.Time
	EnableTimerGraph bool
	InitialTimers    []scheduler.CreateRequest
}

type TimerWorkflowEvaluationReport struct {
	Model           string              `json:"model"`
	GraphEnabled    bool                `json:"graph_enabled"`
	Handled         bool                `json:"handled"`
	TaskStatus      string              `json:"task_status"`
	Answer          string              `json:"answer"`
	DurationMS      int64               `json:"duration_ms"`
	Calls           []WorkflowModelCall `json:"calls"`
	ReusedDecisions int                 `json:"reused_decisions"`
	TokensComplete  bool                `json:"tokens_complete"`
	TotalTokens     int                 `json:"total_tokens"`
	Timers          []scheduler.Timer   `json:"timers"`
	Events          []map[string]any    `json:"events"`
}

// EvaluateTimerWorkflow invokes the production core workflow, not evalharness's
// separate chat loop. The private scheduler is never started: no alert can fire.
func EvaluateTimerWorkflow(ctx context.Context, opts TimerWorkflowEvaluationOptions) (TimerWorkflowEvaluationReport, error) {
	r := TimerWorkflowEvaluationReport{Model: opts.Model, GraphEnabled: opts.EnableTimerGraph, TokensComplete: true}
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.Endpoint == "" || opts.Prompt == "" {
		return r, fmt.Errorf("endpoint and prompt are required")
	}
	dir, err := os.MkdirTemp("", "dkst-timer-eval-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(dir)
	mgr, err := scheduler.NewManagerWithClock(filepath.Join(dir, "timers.db"), func() time.Time { return opts.Now })
	if err != nil {
		return r, err
	}
	defer mgr.Close()
	const user = "timer-evaluation"
	for _, req := range opts.InitialTimers {
		if _, err := mgr.Create(user, req); err != nil {
			return r, err
		}
	}
	exec := toolruntime.ExecutionContext{Timer: mgr, UserID: user, RequestID: workflowRequestID()}
	tools := []promptkit.ToolDefinition{}
	for _, d := range toolruntime.Default.List(exec) {
		if d.Name == "list_timers" || d.Name == "get_timer_operation" || d.Name == "create_timer" || d.Name == "update_timer" || d.Name == "delete_timer" {
			tools = append(tools, promptkit.ToolDefinition{Name: d.Name, Description: d.Description, InputSchema: d.InputSchema})
		}
	}
	model := desktopTaskModel{endpoint: opts.Endpoint, token: opts.Token, model: opts.Model, mode: opts.Mode, timerGraph: &opts.EnableTimerGraph, observe: func(call WorkflowModelCall) {
		r.Calls = append(r.Calls, call)
		r.TotalTokens += call.TotalTokens
		r.TokensComplete = r.TokensComplete && call.TokensReported
	}}
	start := time.Now()
	r.Handled, r.Answer = runWorkflowTask(ctx, model, opts.Prompt, opts.History, tools, exec, func(event string, payload map[string]any) {
		if event == "workflow.decision_reused" {
			r.ReusedDecisions++
		}
		// Snapshot mutable task progress rather than retaining shared slices.
		b, _ := json.Marshal(payload)
		var snapshot map[string]any
		_ = json.Unmarshal(b, &snapshot)
		if task, ok := snapshot["task"].(map[string]any); ok {
			if status, ok := task["status"].(string); ok {
				r.TaskStatus = status
			}
		}
		r.Events = append(r.Events, map[string]any{"event": event, "data": snapshot})
	})
	r.DurationMS = time.Since(start).Milliseconds()
	r.Timers, err = mgr.List(user, true)
	if len(r.Calls) == 0 {
		r.TokensComplete = false
	}
	return r, err
}

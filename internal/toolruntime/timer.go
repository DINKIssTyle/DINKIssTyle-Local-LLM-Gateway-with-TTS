/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

package toolruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"dinkisstyle-chat/internal/scheduler"
)

// TimerAccess provides request-scoped access to the gateway timer/scheduler.
type TimerAccess interface {
	Create(userID string, req scheduler.CreateRequest) (scheduler.Timer, error)
	List(userID string, includeDisabled bool) ([]scheduler.Timer, error)
	Update(userID, id string, req scheduler.UpdateRequest) (scheduler.Timer, error)
	Delete(userID, id string) error
}

type TimerOperationContext struct {
	ID              string
	ExpectedVersion string
}

// DurableTimerAccess is optional for legacy tool clients; guarded workflows
// require it so both fast and slow paths share the same mutation receipts.
type DurableTimerAccess interface {
	TimerAccess
	ApplyOperation(context.Context, string, scheduler.TimerOperation) (scheduler.OperationResult, error)
	GetOperation(string, string) (scheduler.OperationResult, error)
	Get(string, string) (scheduler.Timer, error)
}

func applyTimerOperation(ctx context.Context, exec ExecutionContext, tool string, args json.RawMessage) (Result, error) {
	access, ok := exec.Timer.(DurableTimerAccess)
	if !ok {
		return Result{IsError: true}, fmt.Errorf("durable timer operations unavailable; no change executed")
	}
	op, err := access.ApplyOperation(ctx, exec.UserID, scheduler.TimerOperation{ID: exec.TimerOperation.ID, Tool: tool, Arguments: args, ExpectedVersion: exec.TimerOperation.ExpectedVersion})
	if err != nil {
		return Result{IsError: true}, err
	}
	b, err := json.Marshal(op)
	return Result{Content: string(b), Meta: map[string]any{"timer_operation": op}}, err
}

// TimerToolNames lists all gateway timer tool names for permission grouping.
var TimerToolNames = []string{
	"create_timer",
	"list_timers",
	"get_timer_operation",
	"update_timer",
	"delete_timer",
}

func isTimerTool(name string) bool {
	for _, n := range TimerToolNames {
		if n == name {
			return true
		}
	}
	return false
}

func timerToolAllowed(exec ExecutionContext, name string) bool {
	if !isTimerTool(name) {
		return true
	}
	return exec.Timer != nil && strings.TrimSpace(exec.UserID) != ""
}

func registerTimerTools(r *Registry) {
	str := func(description string) any { return map[string]any{"type": "string", "description": description} }
	integer := func(description string, minVal int) any {
		m := map[string]any{"type": "integer", "description": description}
		if minVal >= 0 {
			m["minimum"] = minVal
		}
		return m
	}
	boolProp := func(description string) any { return map[string]any{"type": "boolean", "description": description} }

	type spec struct {
		name        string
		description string
		required    []string
		properties  map[string]any
		meta        Metadata
		handler     Handler
	}

	specs := []spec{
		{
			name:        "get_timer_operation",
			description: "Read the durable result of a timer operation using the operation_id from a workflow receipt/error. This reports whether that exact mutation committed, even if a one-shot timer has since fired. It does not repeat the mutation or prove the timer still exists.",
			required:    []string{"operation_id"},
			properties:  map[string]any{"operation_id": str("Operation ID from an actual timer execution receipt or error.")},
			meta:        Metadata{Category: "timer", ReadOnly: true, ParallelSafe: true},
			handler: func(ctx context.Context, exec ExecutionContext, args json.RawMessage) (Result, error) {
				access, ok := exec.Timer.(DurableTimerAccess)
				if !ok {
					return Result{IsError: true}, fmt.Errorf("durable timer operations unavailable")
				}
				var input struct {
					ID string `json:"operation_id"`
				}
				if err := json.Unmarshal(args, &input); err != nil {
					return Result{IsError: true}, err
				}
				receipt, err := access.GetOperation(exec.UserID, input.ID)
				if err != nil {
					return Result{IsError: true}, err
				}
				b, err := json.Marshal(receipt)
				return Result{Content: string(b)}, err
			},
		},
		{
			name:        "create_timer",
			description: "Schedule a gateway timer so the assistant wakes up at a future time (or on a recurring schedule) to execute a prompt or send a proactive reminder via PWA/Web Push. Use delay_minutes/delay_seconds for relative requests like 'in 30 minutes', or run_at ('YYYY-MM-DD HH:MM' in local time or RFC3339) for specific dates/times. One-shot timers are automatically removed after firing.",
			required:    []string{"title", "prompt"},
			properties: map[string]any{
				"title":           str("Short human-readable title for the timer/reminder (e.g. '물 마시기 알림', '아침 브리핑')."),
				"prompt":          str("Instruction for the LLM to execute when the timer fires (e.g. '오늘 날씨와 구글 캘린더 일정을 요약해서 알려줘'), or exact message when mode is direct_message."),
				"delay_minutes":   integer("Relative delay in minutes from now (e.g. 30 for '30 minutes later'). Provide either delay_minutes/delay_seconds or run_at.", 1),
				"delay_seconds":   integer("Relative delay in seconds from now for short timers.", 1),
				"run_at":          str("Target local date and time in 'YYYY-MM-DD HH:MM' (24-hour) or RFC3339 format. Provide either run_at or delay_minutes/delay_seconds."),
				"mode":            map[string]any{"type": "string", "enum": []string{scheduler.ModeLLMPrompt, scheduler.ModeDirectMessage}, "description": "Execution mode: 'llm_prompt' (default, runs LLM with prompt and delivers reply) or 'direct_message' (delivers prompt text directly without LLM call)."},
				"repeat_type":     map[string]any{"type": "string", "enum": []string{scheduler.RepeatNone, scheduler.RepeatDaily, scheduler.RepeatWeekly, scheduler.RepeatMonthly, scheduler.RepeatInterval}, "description": "Recurrence rule: 'none' (default, one-shot auto-deleted after running), 'daily', 'weekly', 'monthly', or 'interval' (every repeat_interval minutes)."},
				"repeat_interval": integer("Interval multiplier (default 1; for repeat_type='interval', interval in minutes).", 1),
				"repeat_weekdays": map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 0, "maximum": 6}, "description": "For repeat_type='weekly', days of week where 0=Sunday, 1=Monday, ..., 6=Saturday."},
				"start_date":      str("Optional inclusive start date in 'YYYY-MM-DD' format for recurring schedules."),
				"end_date":        str("Optional inclusive end date in 'YYYY-MM-DD' format. Recurring timers are automatically removed after this date."),
			},
			meta:    Metadata{Category: "timer", SideEffecting: true},
			handler: handleCreateTimer,
		},
		{
			name:        "list_timers",
			description: "List the current user's scheduled gateway timers (including IDs, titles, next run times, recurrence rules, date ranges, and prompts). Call this before updating or deleting a timer when the user refers to one by name or time.",
			properties: map[string]any{
				"include_disabled": boolProp("If true, also include disabled timers (default true)."),
			},
			meta:    Metadata{Category: "timer", ReadOnly: true, ParallelSafe: true},
			handler: handleListTimers,
		},
		{
			name:        "update_timer",
			description: "Update an existing scheduled timer by its id (change time, title, prompt, recurrence, date range, mode, or enabled status).",
			required:    []string{"id"},
			properties: map[string]any{
				"id":              str("Timer ID returned by create_timer or list_timers."),
				"title":           str("Updated title."),
				"prompt":          str("Updated LLM prompt or message."),
				"delay_minutes":   integer("Reschedule relative to now in minutes.", 1),
				"delay_seconds":   integer("Reschedule relative to now in seconds.", 1),
				"run_at":          str("Updated local date and time ('YYYY-MM-DD HH:MM' or RFC3339)."),
				"mode":            map[string]any{"type": "string", "enum": []string{scheduler.ModeLLMPrompt, scheduler.ModeDirectMessage}, "description": "Updated execution mode."},
				"repeat_type":     map[string]any{"type": "string", "enum": []string{scheduler.RepeatNone, scheduler.RepeatDaily, scheduler.RepeatWeekly, scheduler.RepeatMonthly, scheduler.RepeatInterval}, "description": "Updated recurrence rule."},
				"repeat_interval": integer("Updated interval.", 1),
				"repeat_weekdays": map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 0, "maximum": 6}, "description": "Updated weekdays (0=Sun..6=Sat)."},
				"start_date":      str("Updated start date ('YYYY-MM-DD' or empty string to clear)."),
				"end_date":        str("Updated end date ('YYYY-MM-DD' or empty string to clear)."),
				"enabled":         boolProp("Enable or disable the timer."),
			},
			meta:    Metadata{Category: "timer", SideEffecting: true},
			handler: handleUpdateTimer,
		},
		{
			name:        "delete_timer",
			description: "Delete/cancel an existing scheduled timer by its id.",
			required:    []string{"id"},
			properties: map[string]any{
				"id": str("Timer ID returned by create_timer or list_timers."),
			},
			meta:    Metadata{Category: "timer", SideEffecting: true},
			handler: handleDeleteTimer,
		},
	}

	for _, s := range specs {
		schemaObj := map[string]any{
			"type":       "object",
			"properties": s.properties,
		}
		if len(s.required) > 0 {
			schemaObj["required"] = s.required
		}
		rawSchema, err := json.Marshal(schemaObj)
		if err != nil {
			continue
		}
		_ = r.Register(Definition{
			Name:        s.name,
			Description: s.description,
			InputSchema: rawSchema,
			Metadata:    s.meta,
		}, s.handler)
	}
}

func formatLocalTime(rfc3339 string) string {
	t, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		return rfc3339
	}
	return t.In(time.Local).Format("2006-01-02 15:04:05 MST")
}

func handleCreateTimer(ctx context.Context, execCtx ExecutionContext, arguments json.RawMessage) (Result, error) {
	if execCtx.TimerOperation != nil {
		return applyTimerOperation(ctx, execCtx, "create_timer", arguments)
	}
	if execCtx.Timer == nil {
		return Result{IsError: true, Content: "Timer service is not available."}, fmt.Errorf("timer service unavailable")
	}
	var req scheduler.CreateRequest
	if err := json.Unmarshal(arguments, &req); err != nil {
		return Result{IsError: true, Content: "Invalid JSON arguments for create_timer."}, err
	}
	req.CreatedBy = "llm"
	created, err := execCtx.Timer.Create(execCtx.UserID, req)
	if err != nil {
		return Result{IsError: true, Content: err.Error()}, err
	}
	payload := map[string]any{
		"status":           "created",
		"server_now_local": time.Now().In(time.Local).Format("2006-01-02 15:04:05 MST"),
		"next_run_local":   formatLocalTime(created.NextRunAt),
		"timer":            created,
	}
	b, _ := json.MarshalIndent(payload, "", "  ")
	return Result{Content: string(b)}, nil
}

func handleListTimers(_ context.Context, execCtx ExecutionContext, arguments json.RawMessage) (Result, error) {
	if execCtx.Timer == nil {
		return Result{IsError: true, Content: "Timer service is not available."}, fmt.Errorf("timer service unavailable")
	}
	args := struct {
		IncludeDisabled *bool `json:"include_disabled"`
	}{}
	_ = json.Unmarshal(arguments, &args)
	includeDisabled := true
	if args.IncludeDisabled != nil {
		includeDisabled = *args.IncludeDisabled
	}
	timers, err := execCtx.Timer.List(execCtx.UserID, includeDisabled)
	if err != nil {
		return Result{IsError: true, Content: err.Error()}, err
	}
	type itemView struct {
		scheduler.Timer
		NextRunLocal string `json:"next_run_local"`
	}
	views := make([]itemView, 0, len(timers))
	for _, t := range timers {
		views = append(views, itemView{
			Timer:        t,
			NextRunLocal: formatLocalTime(t.NextRunAt),
		})
	}
	payload := map[string]any{
		"server_now_local": time.Now().In(time.Local).Format("2006-01-02 15:04:05 MST"),
		"count":            len(views),
		"timers":           views,
	}
	b, _ := json.MarshalIndent(payload, "", "  ")
	return Result{Content: string(b)}, nil
}

func handleUpdateTimer(ctx context.Context, execCtx ExecutionContext, arguments json.RawMessage) (Result, error) {
	if execCtx.TimerOperation != nil {
		return applyTimerOperation(ctx, execCtx, "update_timer", arguments)
	}
	if execCtx.Timer == nil {
		return Result{IsError: true, Content: "Timer service is not available."}, fmt.Errorf("timer service unavailable")
	}
	var payload struct {
		ID string `json:"id"`
		scheduler.UpdateRequest
	}
	if err := json.Unmarshal(arguments, &payload); err != nil {
		return Result{IsError: true, Content: "Invalid JSON arguments for update_timer."}, err
	}
	updated, err := execCtx.Timer.Update(execCtx.UserID, payload.ID, payload.UpdateRequest)
	if err != nil {
		return Result{IsError: true, Content: err.Error()}, err
	}
	out := map[string]any{
		"status":         "updated",
		"next_run_local": formatLocalTime(updated.NextRunAt),
		"timer":          updated,
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	return Result{Content: string(b)}, nil
}

func handleDeleteTimer(ctx context.Context, execCtx ExecutionContext, arguments json.RawMessage) (Result, error) {
	if execCtx.TimerOperation != nil {
		return applyTimerOperation(ctx, execCtx, "delete_timer", arguments)
	}
	if execCtx.Timer == nil {
		return Result{IsError: true, Content: "Timer service is not available."}, fmt.Errorf("timer service unavailable")
	}
	var args struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return Result{IsError: true, Content: "Invalid JSON arguments for delete_timer."}, err
	}
	if err := execCtx.Timer.Delete(execCtx.UserID, args.ID); err != nil {
		return Result{IsError: true, Content: err.Error()}, err
	}
	out := map[string]any{
		"status": "deleted",
		"id":     args.ID,
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	return Result{Content: string(b)}, nil
}

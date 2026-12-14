package chatharness

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ResolvedAction contains only literal, already resolved arguments. It deliberately
// has no expression language, output interpolation, or cross-request cache.
type ResolvedAction struct {
	Step      int             `json:"step"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
}

type DecisionNode struct {
	ID        string
	DependsOn string
	Action    ResolvedAction
}

type DecisionGraph struct {
	RequestID string
	UserID    string
	Nodes     []DecisionNode
}

func IsTimerMutation(tool string) bool {
	return tool == "create_timer" || tool == "update_timer" || tool == "delete_timer"
}

// Validate checks the entire graph before any node can run. Only a bounded
// chain of distinct unfinished steps is admitted in the first implementation.
func (g DecisionGraph) Validate(task DesktopTask, available map[string]bool) error {
	if strings.TrimSpace(g.RequestID) == "" || strings.TrimSpace(g.UserID) == "" || len(g.Nodes) == 0 || len(g.Nodes) > 12 {
		return fmt.Errorf("invalid decision graph scope or size")
	}
	ids, steps := map[string]bool{}, map[int]bool{}
	for i, n := range g.Nodes {
		if n.ID == "" || ids[n.ID] || !available[n.Action.Tool] {
			return fmt.Errorf("invalid or unavailable decision graph node")
		}
		if (i == 0 && n.DependsOn != "") || (i > 0 && n.DependsOn != g.Nodes[i-1].ID) {
			return fmt.Errorf("decision graph must depend on the preceding verified node")
		}
		step := n.Action.Step
		if step < 1 || step > len(task.Steps) || steps[step] || task.Steps[step-1].Status == "completed" {
			return fmt.Errorf("decision graph targets an invalid or repeated step")
		}
		var args map[string]any
		if json.Unmarshal(n.Action.Arguments, &args) != nil || args == nil {
			return fmt.Errorf("decision graph arguments must be a literal object")
		}
		ids[n.ID], steps[step] = true, true
	}
	return nil
}

// Compatibility names for the original timer-only graph.
type TimerAction = ResolvedAction
type TimerNode = DecisionNode
type TimerGraph DecisionGraph

func (g TimerGraph) Validate(task DesktopTask, available map[string]bool) error {
	timers := map[string]bool{}
	for tool, allowed := range available {
		if allowed && IsTimerMutation(tool) {
			timers[tool] = true
		}
	}
	return DecisionGraph(g).Validate(task, timers)
}

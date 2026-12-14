package chatharness

import (
	"encoding/json"
	"testing"
)

func TestTimerGraphRejectsInvalidDependenciesAndScope(t *testing.T) {
	task := DesktopTask{Steps: []DesktopTaskStep{{ID: 1, Status: "pending"}, {ID: 2, Status: "pending"}}}
	base := TimerGraph{RequestID: "request", UserID: "user", Nodes: []TimerNode{{ID: "one", Action: TimerAction{Step: 1, Tool: "create_timer", Arguments: json.RawMessage(`{"title":"a"}`)}}, {ID: "two", DependsOn: "one", Action: TimerAction{Step: 2, Tool: "delete_timer", Arguments: json.RawMessage(`{"id":"real-id"}`)}}}}
	allowed := map[string]bool{"create_timer": true, "delete_timer": true}
	if err := base.Validate(task, allowed); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cycle", "missing-user", "duplicate-step", "non-timer", "non-object", "disabled", "duplicate-node"} {
		t.Run(name, func(t *testing.T) {
			g := base
			g.Nodes = append([]TimerNode(nil), base.Nodes...)
			policy := map[string]bool{"create_timer": true, "delete_timer": true}
			switch name {
			case "cycle":
				g.Nodes[0].DependsOn = "two"
			case "missing-user":
				g.UserID = ""
			case "duplicate-step":
				g.Nodes[1].Action.Step = 1
			case "non-timer":
				g.Nodes[1].Action.Tool = "execute_command"
				policy["execute_command"] = true
			case "non-object":
				g.Nodes[1].Action.Arguments = json.RawMessage(`[]`)
			case "disabled":
				delete(policy, "delete_timer")
			case "duplicate-node":
				g.Nodes[1].ID = "one"
			}
			if err := g.Validate(task, policy); err == nil {
				t.Fatal("invalid graph accepted")
			}
		})
	}
}

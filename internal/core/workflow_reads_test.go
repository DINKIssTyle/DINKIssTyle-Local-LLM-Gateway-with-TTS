package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"dinkisstyle-chat/internal/chatharness"
	"dinkisstyle-chat/internal/promptkit"
	"dinkisstyle-chat/internal/toolruntime"
)

func TestReadGraphProductionWorkflow(t *testing.T) {
	for _, mode := range []string{"baseline", "reuse", "blocked"} {
		t.Run(mode, func(t *testing.T) {
			resetModelAdaptiveHints()
			old := toolruntime.Default
			registry := toolruntime.NewRegistry()
			toolruntime.Default = registry
			t.Cleanup(func() { toolruntime.Default = old })
			urls := []string{"https://example.org/a", "https://example.org/b", "https://example.org/c"}
			prompt := "다음 세 웹페이지를 각각 읽어서 비교해줘: " + strings.Join(urls, ", ")
			calls := []string{}
			definition := toolruntime.Definition{Name: "read_web_page", Metadata: toolruntime.Metadata{ReadOnly: true}, InputSchema: json.RawMessage(`{"type":"object","required":["url"],"properties":{"url":{"type":"string"}}}`)}
			if err := registry.Register(definition, func(ctx context.Context, exec toolruntime.ExecutionContext, args json.RawMessage) (toolruntime.Result, error) {
				var input struct {
					URL string `json:"url"`
				}
				_ = json.Unmarshal(args, &input)
				calls = append(calls, input.URL)
				if mode == "blocked" {
					return toolruntime.Result{Content: `read_web_page could not be completed for target "https://example.org/a". Error: HTTP 403. Use the existing buffered source instead.`}, nil
				}
				return toolruntime.Result{Content: "URL: " + input.URL + "\nThe document contains detailed verified measurements and descriptions for this source."}, nil
			}); err != nil {
				t.Fatal(err)
			}
			tools := []promptkit.ToolDefinition{{Name: definition.Name, InputSchema: definition.InputSchema}}
			enabled := mode != "baseline"
			reviews, reused, metrics := 0, 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var response any
				switch r.Header.Get("X-DKST-Task-Phase") {
				case "workflow_route":
					response = map[string]any{"mode": "workflow", "request_evidence": prompt, "expected_domains": []string{"web"}, "reason": "read three explicit URLs"}
				case "workflow_plan":
					response = map[string]any{"workflow_required": true, "goal": "세 문서 비교", "steps": []any{map[string]any{"title": "첫 문서 읽기", "done_when": "첫 본문 확보"}, map[string]any{"title": "둘째 문서 읽기", "done_when": "둘째 본문 확보"}, map[string]any{"title": "셋째 문서 읽기", "done_when": "셋째 본문 확보"}}}
				case "workflow_review":
					reviews++
					if mode == "blocked" && reviews > 1 {
						d := timerTestDecision(0, 1)
						d["action_type"] = "blocked"
						d["next_tool"] = ""
						d["arguments"] = map[string]any{}
						d["evidence_ids"] = []int{1}
						d["answer"] = "첫 페이지가 차단되어 비교할 본문을 확보하지 못했습니다."
						response = map[string]any{"decision": d, "resolved_actions": []any{}}
					} else if (enabled && reviews > 1) || (!enabled && reviews == 4) {
						d := timerTestDecision(3, 0)
						d["answer"] = "세 문서를 읽어 비교했습니다."
						d["findings"] = []string{"읽은 출처: " + strings.Join(urls, ", ")}
						response = map[string]any{"decision": d, "resolved_actions": []any{}}
					} else {
						index := reviews - 1
						if enabled {
							index = 0
						}
						d := timerTestDecision(index, index+1)
						d["next_tool"] = "read_web_page"
						d["arguments"] = map[string]any{"url": urls[index]}
						tail := []any{}
						if enabled {
							for i := 1; i < 3; i++ {
								tail = append(tail, map[string]any{"step": i + 1, "tool": "read_web_page", "arguments": map[string]any{"url": urls[i]}})
							}
						}
						response = map[string]any{"decision": d, "resolved_actions": tail}
					}
				case "workflow_verify":
					response = map[string]any{"verified": true, "reason": "all three source receipts exist"}
				default:
					t.Errorf("unexpected phase %s", r.Header.Get("X-DKST-Task-Phase"))
					w.WriteHeader(500)
					return
				}
				b, _ := json.Marshal(response)
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(b)}}}})
			}))
			defer server.Close()
			model := desktopTaskModel{endpoint: server.URL, readGraph: &enabled, observe: func(WorkflowModelCall) { metrics++ }}
			handled, answer := runWorkflowTask(context.Background(), model, prompt, "", tools, toolruntime.ExecutionContext{UserID: "reader", RequestID: "web-request"}, func(event string, payload map[string]any) {
				if event == "workflow.decision_reused" {
					reused++
				}
			})
			if !handled || answer == "" {
				t.Fatalf("not handled: %t %s", handled, answer)
			}
			if mode == "baseline" && (reviews != 4 || metrics != 7 || reused != 0 || len(calls) != 3) {
				t.Fatalf("baseline reviews=%d calls=%d reused=%d tools=%v", reviews, metrics, reused, calls)
			}
			if mode == "reuse" && (reviews != 2 || metrics != 5 || reused != 2 || len(calls) != 3) {
				t.Fatalf("reuse reviews=%d calls=%d reused=%d tools=%v", reviews, metrics, reused, calls)
			}
			if mode == "blocked" && (reviews != 2 || reused != 0 || len(calls) != 1) {
				t.Fatalf("blocked page advanced graph: reviews=%d reuse=%d tools=%v", reviews, reused, calls)
			}
		})
	}
}

// The eligibility test needs a connected account but must never execute a read.
type readEligibilityAccount struct{}

func (readEligibilityAccount) Allowed(_, service string) bool { return service == "gmail" }
func (readEligibilityAccount) Execute(context.Context, string, string, json.RawMessage) (string, error) {
	panic("eligibility check attempted to execute a Google tool")
}

func TestReadReuseEligibilityAndTargets(t *testing.T) {
	old := toolruntime.Default
	r := toolruntime.NewRegistry()
	toolruntime.Default = r
	t.Cleanup(func() { toolruntime.Default = old })
	tools := []promptkit.ToolDefinition{}
	for _, spec := range []struct {
		name string
		meta toolruntime.Metadata
	}{{"search_web", toolruntime.Metadata{ReadOnly: true}}, {"gmail_read", toolruntime.Metadata{ReadOnly: true}}, {"read_web_page", toolruntime.Metadata{ReadOnly: true, SideEffecting: true}}, {"execute_command", toolruntime.Metadata{ReadOnly: true}}, {"even_web_mark_read", toolruntime.Metadata{ReadOnly: true}}} {
		d := toolruntime.Definition{Name: spec.name, Metadata: spec.meta, InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}
		if err := r.Register(d, func(context.Context, toolruntime.ExecutionContext, json.RawMessage) (toolruntime.Result, error) {
			return toolruntime.Result{Content: "ok"}, nil
		}); err != nil {
			t.Fatal(err)
		}
		tools = append(tools, promptkit.ToolDefinition{Name: d.Name, InputSchema: d.InputSchema})
	}
	enabled := true
	allowed := reusableWorkflowTools(desktopTaskModel{readGraph: &enabled}, toolruntime.ExecutionContext{Google: readEligibilityAccount{}}, tools, false)
	if !allowed["search_web"] || !allowed["gmail_read"] || allowed["read_web_page"] || allowed["execute_command"] || allowed["even_web_mark_read"] {
		t.Fatal(allowed)
	}
	allowed = reusableWorkflowTools(desktopTaskModel{readGraph: &enabled}, toolruntime.ExecutionContext{DisabledTools: []string{"search_web"}}, tools, false)
	if allowed["search_web"] || allowed["gmail_read"] {
		t.Fatal("disabled/disconnected tool offered for reuse")
	}
	w := newWorkflowReuse(toolruntime.ExecutionContext{UserID: "u", RequestID: "r"})
	w.question = "https://example.org/a 문서를 읽어줘"
	w.evidence = []string{`{"messages":[{"id":"mail-1"}],"nextPageToken":"cursor-1"}`}
	for _, test := range []struct {
		args  string
		valid bool
	}{{`{"url":"https://example.org/a"}`, true}, {`{"id":"mail-1"}`, true}, {`{"id":"guessed-mail"}`, false}, {`{"url":"https://unseen.example/x"}`, false}, {`{"page_token":"cursor-1"}`, true}, {`{"page_token":"invented"}`, false}} {
		err := w.validateReadTargets(chatharness.ResolvedAction{Arguments: json.RawMessage(test.args)})
		if (err == nil) != test.valid {
			t.Fatalf("targets %s: %v", test.args, err)
		}
	}
}

func TestReadResultGuardsAndArrayArguments(t *testing.T) {
	for i, text := range []string{"", `"  "`, `{}`, `[ ]`, `{"results":[]}`, `{"error":{"message":"denied"}}`, `{"partial":true,"items":[1]}`, `{"complete":false,"items":[1]}`, "No results found or parsing failed.", "Buffered Web Source Saved\nSource ID: x\nSummary: \nFull content is buffered", "read_web_page could not be completed for target x. Error: 403"} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			if reusableReadResult("read_web_page", toolruntime.Result{Content: text}) == nil {
				t.Fatalf("bad result accepted: %s", text)
			}
		})
	}
	catalog := []promptkit.ToolDefinition{{Name: "search_web_multi", InputSchema: json.RawMessage(`{"type":"object","required":["queries"],"properties":{"queries":{"type":"array","items":{"type":"string"},"minItems":2,"maxItems":2}}}`)}}
	for _, test := range []struct {
		raw   string
		valid bool
	}{{`{"queries":["A specs","B specs"]}`, true}, {`{"queries":[1,2]}`, false}, {`{"queries":["A"]}`, false}, {`{"queries":["A","B"],"execute":"x"}`, false}} {
		err := validateResolvedAction(chatharness.ResolvedAction{Tool: "search_web_multi", Arguments: json.RawMessage(test.raw)}, catalog)
		if (err == nil) != test.valid {
			t.Fatal(fmt.Sprintf("array arguments %s: %v", test.raw, err))
		}
	}
}

package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"dinkisstyle-chat/internal/chatharness"
	"dinkisstyle-chat/internal/mcp"
	"dinkisstyle-chat/internal/promptkit"
	"dinkisstyle-chat/internal/toolruntime"
)

// Exercise the real HTTP handler with a local fake provider and in-memory tool handlers.
func TestChatTurnLifecycle(t *testing.T) {
	old := toolruntime.Default
	defer func() { toolruntime.Default = old }()
	oldChoose := jevDecisionChooseFn
	defer func() { jevDecisionChooseFn = oldChoose }()
	jevDecisionChooseFn = func(string, map[string]string, string) (jevReply, bool) { return jevReply{}, false }
	for _, s := range []string{"greeting", "web_allowed", "blocked_search", "native_end", "repeat", "no_web", "attachment", "control", "none", "retrieval", "reset", "expired", "history", "hidden", "duplicate", "budget", "reasoning", "long", "pair", "nostore"} {
		t.Run(s, func(t *testing.T) {
			if err := mcp.InitDB(filepath.Join(t.TempDir(), "chat.db")); err != nil {
				t.Fatal(err)
			}
			defer mcp.CloseDB()
			prior := chatharness.EncodeUISnapshot(chatharness.SessionUISnapshot{Turns: []chatharness.SessionTurnSnapshot{{TurnID: "prior", Status: "completed", UserContent: "녹취 목록 보여줘", AssistantContent: "1. 제주 2. MARKER77"}}})
			turns := 1
			if s == "reset" {
				turns = 9
			}
			_, err := mcp.UpsertChatSession(mcp.ChatSessionEntry{UserID: "review", SessionKey: "default", Status: "idle", UIStateJSON: prior, LastResponseID: "resp_old", TurnCount: turns})
			if err != nil {
				t.Fatal(err)
			}
			reg := toolruntime.NewRegistry()
			toolruntime.Default = reg
			executed := 0
			searchArgs := ""

			for _, n := range []string{"get_current_time", "read_transcripts", "probe", "save_user_fact", "search_web"} {
				if err := reg.Register(toolruntime.Definition{Name: n, Metadata: toolruntime.Metadata{SideEffecting: n == "save_user_fact", RequiresMemory: n == "save_user_fact"}, Description: "fake", InputSchema: json.RawMessage(`{"type":"object","properties":{"key":{"type":"string"},"query":{"type":"string"}}}`)}, func(_ context.Context, _ toolruntime.ExecutionContext, a json.RawMessage) (toolruntime.Result, error) {
					executed++
					if n == "search_web" {
						searchArgs = string(a)
					}
					return toolruntime.Result{Content: fmt.Sprintf("evidence_%d", executed)}, nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			var bodies []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				bodies = append(bodies, string(raw))
				i := len(bodies)
				if s == "expired" && i == 1 {
					http.Error(w, "Could not find stored response for previous_response_id", 400)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if s == "native_end" {
					fmt.Fprint(w, `data: {"type":"chat.end","result":{"response_id":"resp_new","output":[{"type":"message","content":"VISIBLE_FINAL"}]}}`+"\n\ndata: [DONE]\n\n")
					return
				}
				var d any = map[string]any{"content": "VISIBLE_FINAL"}
				if (s == "no_web" || s == "web_allowed") && i == 1 {
					d = map[string]any{"content": "주어진 자료로는 확인할 수 없습니다."}
				}
				if s == "reasoning" && i == 1 {
					d = map[string]any{"reasoning_content": "draft"}
				}
				if s == "repeat" && i < 3 || s == "budget" || s == "duplicate" && i < 3 || (s == "hidden" || s == "blocked_search") && i == 1 {
					name := "probe"
					if s == "blocked_search" {
						name = "search_web"
					}
					if s == "hidden" {
						name = "save_user_fact"
					}
					key := fmt.Sprint(i)
					if s == "repeat" {
						key = "same"
					}
					if s == "duplicate" {
						key = strings.Repeat("a", 250) + key
					}
					d = map[string]any{"tool_calls": []any{map[string]any{"id": fmt.Sprint("call", i), "index": 0, "type": "function", "function": map[string]any{"name": name, "arguments": fmt.Sprintf(`{"key":"%s"}`, key)}}}}
				}
				event, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": d}}})
				fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", event)
			}))
			defer srv.Close()
			memory := s == "hidden"
			am := &AuthManager{users: map[string]*User{"review": {ID: "review", Settings: UserSettings{EnableMemory: &memory}}}}
			mode := "standard"
			strategy := "history"
			body := `{"model":"fake","stream":true,"messages":[{"role":"user","content":"항목을 조회해 줘"}]}`
			switch s {
			case "native_end":
				mode, strategy = "stateful", "stateful"
				body = `{"model":"fake","stream":true,"input":"이번에는 뭘 할까?"}`
			case "blocked_search":
				body = `{"model":"fake","stream":true,"messages":[{"role":"user","content":"서울 날씨, 웹 검색은 하지 말고 아는 범위만 말해줘"}]}`
			case "none", "retrieval", "reset", "expired":
				mode = "stateful"
				strategy = s
				body = `{"model":"fake","stream":true,"input":"둘째는?","store":false}`
				if s == "reset" || s == "expired" {
					strategy = "stateful"
					body = `{"model":"fake","stream":true,"input":"둘째는?","previous_response_id":"resp_old"}`
				}
			case "web_allowed":
				body = `{"model":"fake","stream":true,"messages":[{"role":"user","content":"서울 날씨 검색해줘"}]}`
			case "greeting", "hidden":
				body = `{"model":"fake","stream":true,"messages":[{"role":"user","content":"안녕하세요"}]}`
			case "no_web":
				body = `{"model":"fake","stream":true,"messages":[{"role":"user","content":"웹 검색하지 마. 내부 메모 SAMPLE77만 보고 담당자가 누군지 알려줘."}]}`
			case "attachment":
				body = `{"model":"fake","stream":true,"messages":[{"role":"user","content":"안녕"},{"role":"assistant","content":"안녕하세요"},{"role":"user","content":[{"type":"text","text":"녹취 전문 읽어줘"},{"type":"image_url","image_url":{"url":"https://example.invalid/attachment"}}]}]}`
			case "control":
				strategy = "retrieval"
				body = `{"model":"fake","stream":true,"messages":[{"role":"user","content":"두 번째 녹취 전문 읽어줘"}]}`
			case "history":
				strategy = "retrieval"
				body = `{"model":"fake","stream":true,"messages":[{"role":"user","content":"녹취 목록 보여줘"},{"role":"assistant","content":"1. 제주 2. MARKER77"},{"role":"user","content":"두 번째 거 전문 읽어줘"}]}`
			case "long":
				body = `{"model":"fake","stream":true,"messages":[{"role":"user","content":"` + strings.Repeat("가", 10001) + `TAIL_MARKER"}]}`
			case "pair":
				body = `{"model":"fake","stream":true,"messages":[{"role":"user","content":"first"},{"role":"assistant","content":null,"tool_calls":[{"id":"first_call","type":"function","function":{"name":"probe","arguments":"{}"}}]},{"role":"tool","tool_call_id":"first_call","content":"evidence"},{"role":"user","content":"and?"}]}`
			case "nostore":
				m, _, err := chatharness.PrepareToolFollowupRequest(chatharness.ToolFollowupInput{LLMMode: "stateful", ReqMap: map[string]any{"system_prompt": "SYSTEM77", "store": false, "input": "Previous tool evidence OLD77"}, ToolResult: "NEW77", ToolName: "probe", OriginalUserText: "question"})
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(m)
				if !strings.Contains(string(raw), "OLD77") || !strings.Contains(string(raw), "SYSTEM77") || !strings.Contains(string(raw), "NEW77") {
					t.Error("ID 없는 후속 요청에서 이전 근거나 지침이 빠짐")
				}
				return
			}
			req := httptest.NewRequest("POST", "/api/chat", strings.NewReader(body))
			req.Header.Set("X-User-ID", "review")
			req.Header.Set("X-Client-Turn-Id", "cur")
			req.Header.Set("X-Context-Strategy", strategy)
			rec := httptest.NewRecorder()
			handleChat(rec, req, &App{llmEndpoint: srv.URL, llmMode: mode, enableTools: true}, am)
			if len(bodies) == 0 || rec.Code != 200 {
				t.Fatalf("status %d", rec.Code)
			}
			var last map[string]any
			if err := json.Unmarshal([]byte(bodies[len(bodies)-1]), &last); err != nil {
				t.Fatal(err)
			}
			tools, _ := json.Marshal(last["tools"])
			resp := rec.Body.String()
			entry, err := mcp.GetCurrentChatSession("review")
			if err != nil {
				t.Fatal(err)
			}
			lastBody := bodies[len(bodies)-1]
			if strings.Count(resp, "[DONE]") != 1 || strings.Count(resp, "request.complete") != 1 || strings.Index(resp, "[DONE]") < strings.Index(resp, "request.complete") {
				t.Fatalf("invalid terminal event order: %s", resp)
			}
			switch s {
			case "native_end":
				if entry.LastResponseID != "resp_new" || !strings.Contains(resp, `"final_assistant_content":"VISIBLE_FINAL"`) {
					t.Fatalf("lost native terminal payload %s", resp)
				}
			case "blocked_search":
				if executed != 0 || !strings.Contains(resp, "tool_call.failure") || !strings.Contains(resp, "VISIBLE_FINAL") {
					t.Fatalf("expected denied tool and answer: %s", resp)
				}
			case "repeat":
				if executed != 1 || strings.Count(resp, "tool_call.success") != 1 || !strings.Contains(resp, `"skipped":true`) {
					t.Fatalf("incorrect duplicate event counts %s", resp)
				}
			case "greeting":
				if last["tools"] != nil || strings.Contains(lastBody, "SKILL PROCEDURES") || strings.Contains(lastBody, "TOOL CALL GUIDELINES") {
					t.Fatal("greeting should bypass tools and skills")
				}
			case "web_allowed":
				if searchArgs == "" {
					t.Fatal("explicit public lookup lost")
				}
			case "no_web":
				if searchArgs != "" {
					t.Errorf("검색 금지 요청에서 가짜 검색 도구가 받은 인자 %s", searchArgs)
				}
			case "attachment", "control", "history":
				if !strings.Contains(string(tools), "read_transcripts") || (s == "attachment" && !strings.Contains(entry.UIStateJSON, `"user_content":"녹취 전문 읽어줘"`)) {
					t.Errorf("녹취 읽기 도구 누락. 최근 대화 포함=%v, 현재 전문 읽기 요청 포함=%v, 이전 인사로 저장=%v", strings.Contains(lastBody, "MARKER77"), strings.Contains(lastBody, "전문 읽어줘"), strings.Contains(entry.UIStateJSON, `"user_content":"안녕"`))
				}
			case "none", "retrieval":
				if id := last["previous_response_id"]; id != nil {
					t.Errorf("연결하지 않아야 하는 모드에 %v 전달", id)
				}
			case "reset", "expired":
				if !strings.Contains(lastBody, "MARKER77") || !strings.Contains(lastBody, promptkit.ToolGuidelineMarker()) {
					t.Errorf("재구성 누락. 요청 수=%d 요약저장=%v 이전내용전송=%v 도구지침=%v", len(bodies), strings.Contains(entry.SummaryText, "MARKER77"), strings.Contains(lastBody, "MARKER77"), strings.Contains(lastBody, promptkit.ToolGuidelineMarker()))
				}
			case "hidden":
				if executed != 0 {
					t.Errorf("가짜 저장 도구 노출=%v 실행=%d", strings.Contains(bodies[0], `"name":"save_user_fact"`), executed)
				}
			case "duplicate":
				if executed != 2 || strings.Count(resp, "tool_call.success") != executed {
					t.Errorf("서로 다른 두 인자. 실행=%d 성공이벤트=%d", executed, strings.Count(resp, "tool_call.success"))
				}
				before := len(bodies)
				retry := httptest.NewRequest("POST", "/api/chat", strings.NewReader(body))
				retry.Header = req.Header.Clone()
				replay := httptest.NewRecorder()
				handleChat(replay, retry, &App{llmEndpoint: srv.URL, llmMode: mode, enableTools: true}, am)
				if replay.Code != 200 || len(bodies) != before || executed != 2 || !strings.Contains(replay.Body.String(), `"replayed":true`) || !strings.Contains(replay.Body.String(), "VISIBLE_FINAL") {
					t.Fatalf("retry executed tools or lost the stored answer: status=%d requests=%d executions=%d", replay.Code, len(bodies), executed)
				}
			case "budget":
				if !strings.Contains(resp, `"partial":true`) || !strings.Contains(entry.UIStateJSON, `"status":"partial"`) {
					t.Error("missing partial outcome")
				}
				if executed != 9 || last["tools"] != nil || strings.Contains(resp, `"final_assistant_content":""`) || !strings.Contains(resp, "request.complete") {
					t.Errorf("실행=%d 빈 답변으로 완료", executed)
				}
			case "reasoning":
				if strings.Count(resp, "[DONE]") != 1 || strings.Index(resp, "VISIBLE_FINAL") < 0 || strings.Index(resp, "[DONE]") < strings.Index(resp, "VISIBLE_FINAL") {
					t.Errorf("DONE 횟수=%d 최초종료위치=%d 최종본문위치=%d", strings.Count(resp, "[DONE]"), strings.Index(resp, "[DONE]"), strings.Index(resp, "VISIBLE_FINAL"))
				}
			case "long":
				if !strings.Contains(bodies[0], "TAIL_MARKER") {
					t.Error("최신 요청 말미 누락")
				}
			case "pair":
				if !strings.Contains(bodies[0], `"tool_call_id"`) || !strings.Contains(bodies[0], `"tool_calls"`) {
					t.Error("호출 없이 도구 결과만 남음")
				}
			}
		})
	}
}

func TestTurnPolicy(t *testing.T) {
	for _, q := range []string{"웹 검색은 하지 말고 서울 날씨를 알려줘", "검색 없이 최신 가격 알려줘", "제공한 자료만 보고 정리해", "Don't browse the web", "Use only the attached material"} {
		turn := resolveChatTurn(q, nil, chatharness.SessionUISnapshot{}, "history")
		allowed := turn.restrictTools(toolruntime.ExecutionContext{}).AllowedTools
		if !turn.NoWeb || turn.canRecoverWeb() || allowed == nil || allowed["execute_command"] || allowed["search_web"] {
			t.Errorf("web restriction lost for %q", q)
		}
	}
	for _, q := range []string{"오늘은 몇 시야?", "내 일정 검색해 줘", "회사 내부 공지 최신 내용", "검색해줘\n" + strings.Repeat("비밀", 240)} {
		if (chatTurn{Text: q}).canRecoverWeb() {
			t.Errorf("unsolicited web recovery for %q", q)
		}
	}
	gate := jevTurnGateDecision{DisableThinking: true, SkipMemorySearch: true, SimpleDirectProb: .98}
	if !(chatTurn{Text: "비유란 뭐야?"}).simpleQuestion(gate) {
		t.Fatal("simple question missed fast path")
	}
	for _, turn := range []chatTurn{{Text: "서울 날씨 알려줘"}, {Text: "다시", Followup: true}, {Text: "이게 뭐야?", HasImage: true}, {Text: "받은 메일 확인해줘"}} {
		if turn.simpleQuestion(gate) {
			t.Errorf("suppressed context for %q", turn.Text)
		}
	}
}

func TestReplayRejectsChangedImageOrInterruptedTool(t *testing.T) {
	digest := func(url string) string {
		return chatInputDigest(map[string]any{"input": []any{map[string]any{"type": "image", "data_url": url}}})
	}
	snapshot := chatharness.SessionUISnapshot{Turns: []chatharness.SessionTurnSnapshot{
		{TurnID: "a", Status: "completed", AssistantContent: "old", InputDigest: digest("one")},
		{TurnID: "b", Status: "interrupted", Tool: &chatharness.SessionToolCardSnapshot{ToolName: "probe"}},
	}}
	for _, id := range []string{"a", "b"} {
		w := httptest.NewRecorder()
		if !replayChatTurn(w, snapshot, id, "", digest("two")) || w.Code != http.StatusConflict {
			t.Errorf("expected conflict for %s", id)
		}
	}
}

func TestContinuityRespectsManualResetAndModelChange(t *testing.T) {
	session := mcp.ChatSessionEntry{LastResponseID: "resp_old", ModelID: "provider1/model"}
	in := chatContinuityInput{Mode: "stateful", Strategy: "stateful", Model: session.ModelID, Summary: "summary", TurnLimit: 8, CharLimit: 32000, TokenLimit: 30000}
	snapshot := chatharness.SessionUISnapshot{Turns: []chatharness.SessionTurnSnapshot{{Status: "completed", UserContent: "question", AssistantContent: "evidence"}}}
	req := map[string]any{"previous_response_id": "resp_foreign"}
	if got := prepareChatContinuity(req, session, true, snapshot, in); got.ID != "resp_old" || req["previous_response_id"] != "resp_old" {
		t.Fatal("server must own the conversation ID")
	}
	in.Model = "provider2/model"
	if got := prepareChatContinuity(req, session, true, snapshot, in); got.ID != "" || req["previous_response_id"] != nil || !strings.Contains(got.Summary, "evidence") {
		t.Fatal("missing fresh context on provider change")
	}
	in.Reset = "manual_context_reset"
	req = map[string]any{"previous_response_id": "resp_old"}
	if got := prepareChatContinuity(req, session, true, snapshot, in); got.ID != "" || got.Summary != "" || req["system_prompt"] != nil {
		t.Fatal("manual reset restored old history")
	}
}

func TestPromptRoutingWithDefaultCatalog(t *testing.T) {
	oldChoose := jevDecisionChooseFn
	t.Cleanup(func() { jevDecisionChooseFn = oldChoose })
	jevDecisionChooseFn = func(string, map[string]string, string) (jevReply, bool) { return jevReply{}, false }
	for _, q := range []string{"안녕", "비유란 뭐야?", "번역기가 왜 틀리는지 분석해줘", "서울 날씨 알려줘"} {
		turn := resolveChatTurn(q, nil, chatharness.SessionUISnapshot{}, "retrieval")
		ctx := turn.restrictTools(toolruntime.ExecutionContext{UserID: "review", EnableMemory: true})
		var tools []promptkit.ToolDefinition
		for _, v := range toolruntime.Default.List(ctx) {
			tools = append(tools, promptkit.ToolDefinition{Name: v.Name, Description: v.Description, InputSchema: v.InputSchema})
		}
		skills, tools := turn.compile(q, "", false, false, tools)
		raw, _ := json.Marshal(map[string]any{"model": "fake", "messages": []any{map[string]any{"role": "user", "content": q}}})
		req, err := chatharness.PrepareRequest(chatharness.RequestInput{Body: raw, LLMMode: "standard", ContextStrategy: "retrieval", EnableTools: len(tools) > 0, Tools: tools, SkillInstructions: skills.Prompt})
		if err != nil {
			t.Fatal(err)
		}
		first := req.ReqMap["messages"].([]any)[0].(map[string]any)
		system := ""
		if first["role"] == "system" {
			system, _ = first["content"].(string)
		}
		t.Logf("%s tools=%d system=%d skills=%d requestBytes=%d", q, len(tools), len([]rune(system)), len([]rune(skills.Prompt)), len(req.Body))
		if q == "안녕" && (len(tools) > 0 || skills.Prompt != "") || q == "비유란 뭐야?" && isRegisteredPromptTool("get_current_location", tools) || strings.Contains(system, "COMPACT TASK OUTPUT") || isRegisteredPromptTool("computer_observe", tools) {
			t.Errorf("unexpected routing for %s", q)
		}
		if q == "서울 날씨 알려줘" && !isRegisteredPromptTool("search_web", tools) {
			t.Error("public lookup unavailable")
		}
	}
}

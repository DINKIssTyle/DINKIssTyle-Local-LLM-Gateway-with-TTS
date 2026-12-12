package chatharness

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"dinkisstyle-chat/internal/evenrealities"
	"dinkisstyle-chat/internal/promptkit"
	"dinkisstyle-chat/internal/toolruntime"
)

func testToolDefinitions() []promptkit.ToolDefinition {
	return []promptkit.ToolDefinition{{
		Name:        "get_current_time",
		Description: "Get current time",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	}}
}

func allAppToolDefinitions() []promptkit.ToolDefinition {
	definitions := toolruntime.Default.List(toolruntime.ExecutionContext{EnableMemory: true})
	tools := make([]promptkit.ToolDefinition, 0, len(definitions))
	for _, definition := range definitions {
		tools = append(tools, promptkit.ToolDefinition{
			Name:        definition.Name,
			Description: definition.Description,
			InputSchema: definition.InputSchema,
		})
	}
	return tools
}

func TestPrepareRequestGuidesShortCurrentLookups(t *testing.T) {
	for _, tc := range []struct {
		mode string
		body string
	}{
		{"standard", `{"model":"test","messages":[{"role":"user","content":"네이버 주가"}]}`},
		{"stateful", `{"model":"test","input":"네이버 주가"}`},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			tools := []promptkit.ToolDefinition{{Name: "search_web", InputSchema: json.RawMessage(`{"type":"object"}`)}}
			input := RequestInput{Body: []byte(tc.body), LLMMode: tc.mode, EnableTools: true, Tools: tools}
			prepared, err := PrepareRequest(input)
			if err != nil {
				t.Fatal(err)
			}
			body := string(prepared.Body)
			for _, want := range []string{"WEB LOOKUP:", "one search_web lookup before asking a follow-up", "quote or session time"} {
				if !strings.Contains(body, want) {
					t.Fatalf("missing guidance %q", want)
				}
			}
			input.Tools = testToolDefinitions()
			prepared, err = PrepareRequest(input)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(prepared.Body), "WEB LOOKUP:") {
				t.Fatal("web lookup guidance included without the search tool")
			}
		})
	}
}

func TestPrepareRequestAddsNativeToolsForOpenAICompatibleMode(t *testing.T) {
	prepared, err := PrepareRequest(RequestInput{
		Body:        []byte(`{"model":"test","messages":[{"role":"user","content":"time?"}],"tools":[{"type":"function","function":{"name":"unsafe"}}],"stream":true}`),
		LLMMode:     "standard",
		EnableTools: true,
		Tools:       testToolDefinitions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	tools, ok := prepared.ReqMap["tools"].([]interface{})
	if !ok || len(tools) != 1 {
		t.Fatalf("native tools not added: %#v", prepared.ReqMap["tools"])
	}
	function := tools[0].(map[string]interface{})["function"].(map[string]interface{})
	if function["name"] != "get_current_time" {
		t.Fatalf("caller-supplied tool was not replaced by app catalog: %#v", function)
	}
	if _, exists := prepared.ReqMap["integrations"]; exists {
		t.Fatal("legacy MCP integration was added")
	}
	if prepared.ReqMap["tool_choice"] != "auto" {
		t.Fatalf("unexpected tool_choice: %#v", prepared.ReqMap["tool_choice"])
	}
	if prepared.ReqMap["parallel_tool_calls"] != false {
		t.Fatalf("parallel tool calls were not disabled: %#v", prepared.ReqMap["parallel_tool_calls"])
	}
}

func TestPrepareRequestUsesPromptToolsForLMStudioStatefulMode(t *testing.T) {
	prepared, err := PrepareRequest(RequestInput{
		Body:        []byte(`{"model":"test","input":"time?","system_prompt":"You are helpful.","integrations":["mcp/dinkisstyle-gateway"],"stream":true}`),
		LLMMode:     "stateful",
		EnableTools: true,
		Tools:       testToolDefinitions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := prepared.ReqMap["integrations"]; exists {
		t.Fatal("legacy MCP integration survived request preparation")
	}
	if _, exists := prepared.ReqMap["tools"]; exists {
		t.Fatal("LM Studio native /api/v1/chat received unsupported custom tools")
	}
	systemPrompt, _ := prepared.ReqMap["system_prompt"].(string)
	if !strings.Contains(systemPrompt, "AVAILABLE APP TOOLS") || !strings.Contains(systemPrompt, "get_current_time") {
		t.Fatalf("app tool catalog missing from LM Studio prompt: %q", systemPrompt)
	}
}

func TestGemmaNativeToolsAreVisibleInSystemPrompt(t *testing.T) {
	for _, model := range []string{"gemma-4-e2b-it-mlx", "lmstudio-community/gemma-4-E2B-it-MLX-4bit", "qwen-test"} {
		t.Run(model, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{
				"model":    model,
				"messages": []any{map[string]any{"role": "user", "content": "어떤 도구를 사용할 수 있어?"}},
			})
			prepared, err := PrepareRequest(RequestInput{
				Body: body, LLMMode: "standard", EnableTools: true,
				Gemma4Chat: promptkit.IsGemma4ChatModel(model), Tools: testToolDefinitions(),
			})
			if err != nil {
				t.Fatal(err)
			}
			messages := prepared.ReqMap["messages"].([]any)
			system := messages[0].(map[string]any)["content"].(string)
			visible := strings.Contains(system, "AVAILABLE APP TOOLS (native functions):")
			if visible != promptkit.IsGemma4ChatModel(model) {
				t.Fatalf("unexpected capability inventory for %s: %s", model, system)
			}
			if visible && !strings.Contains(system, "- get_current_time: Get current time") {
				t.Fatalf("tool capability missing from system prompt: %s", system)
			}
			if strings.Contains(system, "CAPABILITY AUTHORITY:") != visible {
				t.Fatal("historical capability correction must be scoped to Gemma native tools")
			}
			if tools, _ := prepared.ReqMap["tools"].([]any); len(tools) != 1 {
				t.Fatalf("native tool schema missing: %#v", prepared.ReqMap["tools"])
			}
			if visible {
				promptkit.StripToolGuidelines(prepared.ReqMap)
				system = messages[0].(map[string]any)["content"].(string)
				if strings.Contains(system, "AVAILABLE APP TOOLS") {
					t.Fatal("tool inventory survived tool-free final synthesis")
				}
			}
		})
	}
}

func TestEveryAppToolIsAdvertisedInBothProviderModes(t *testing.T) {
	definitions := allAppToolDefinitions()
	if len(definitions) == 0 {
		t.Fatal("app tool catalog is empty")
	}

	standard, err := PrepareRequest(RequestInput{
		Body:        []byte(`{"model":"test","messages":[{"role":"user","content":"test"}],"stream":true}`),
		LLMMode:     "standard",
		EnableTools: true,
		Tools:       definitions,
	})
	if err != nil {
		t.Fatal(err)
	}
	nativeTools, _ := standard.ReqMap["tools"].([]interface{})
	if len(nativeTools) != len(definitions) {
		t.Fatalf("standard mode advertised %d tools, want %d", len(nativeTools), len(definitions))
	}
	if standard.ReqMap["max_tokens"] != defaultToolTurnMaxTokens {
		t.Fatalf("native tool turn output budget missing: %#v", standard.ReqMap["max_tokens"])
	}
	nativeNames := make(map[string]bool, len(nativeTools))
	for _, rawTool := range nativeTools {
		tool, _ := rawTool.(map[string]interface{})
		function, _ := tool["function"].(map[string]interface{})
		name, _ := function["name"].(string)
		if name == "" || function["parameters"] == nil {
			t.Fatalf("invalid native tool definition: %#v", rawTool)
		}
		nativeNames[name] = true
	}

	stateful, err := PrepareRequest(RequestInput{
		Body:        []byte(`{"model":"test","input":"test","system_prompt":"You are helpful.","stream":true}`),
		LLMMode:     "stateful",
		EnableTools: true,
		Tools:       definitions,
	})
	if err != nil {
		t.Fatal(err)
	}
	systemPrompt, _ := stateful.ReqMap["system_prompt"].(string)
	for _, definition := range definitions {
		if !nativeNames[definition.Name] {
			t.Errorf("standard mode omitted %s", definition.Name)
		}
		if !strings.Contains(systemPrompt, "- "+definition.Name+":") {
			t.Errorf("stateful mode omitted %s", definition.Name)
		}
	}
}

func TestPrepareRequestRemovesLegacyIntegrationWhenToolsDisabled(t *testing.T) {
	prepared, err := PrepareRequest(RequestInput{
		Body:    []byte(`{"model":"test","messages":[{"role":"user","content":"hello"}],"integrations":["mcp/dinkisstyle-gateway"],"tools":[{"type":"function","function":{"name":"unsafe"}}],"tool_choice":"auto","stream":true}`),
		LLMMode: "standard",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := prepared.ReqMap["integrations"]; exists {
		t.Fatal("legacy integration survived while app tools were disabled")
	}
	if strings.Contains(string(prepared.Body), "dinkisstyle-gateway") {
		t.Fatalf("legacy integration remained in prepared body: %s", prepared.Body)
	}
	for _, key := range []string{"tools", "tool_choice", "parallel_tool_calls", "functions", "function_call"} {
		if _, exists := prepared.ReqMap[key]; exists {
			t.Fatalf("caller-supplied provider control %q survived while app tools were disabled", key)
		}
	}
}

func TestPrepareRequestInjectsSkillsWhenToolsAndMemoryAreDisabled(t *testing.T) {
	const skillPrompt = "\n\n### ACTIVE SKILLS ###\n#### builtin:weather\nRead current weather.\n### END ACTIVE SKILLS ###\n"
	prepared, err := PrepareRequest(RequestInput{
		Body:              []byte(`{"model":"test","messages":[{"role":"user","content":"weather"}],"stream":true}`),
		LLMMode:           "standard",
		SkillInstructions: skillPrompt,
	})
	if err != nil {
		t.Fatal(err)
	}
	messages, _ := prepared.ReqMap["messages"].([]interface{})
	if len(messages) < 2 {
		t.Fatalf("system message was not injected: %#v", messages)
	}
	system, _ := messages[0].(map[string]interface{})["content"].(string)
	if !strings.Contains(system, "builtin:weather") || !prepared.InjectedPrompt {
		t.Fatalf("skill prompt was not injected: %q", system)
	}
	if _, exists := prepared.ReqMap["tools"]; exists {
		t.Fatal("skill injection granted tools while tools were disabled")
	}
}

func TestPrepareRequestInjectsCompactPolicyForSimpleRewriteWithoutTools(t *testing.T) {
	prepared, err := PrepareRequest(RequestInput{
		Body:    []byte(`{"model":"test","messages":[{"role":"user","content":"이 문장을 정중하고 간결하게 다듬어 주세요."}],"stream":true}`),
		LLMMode: "standard",
	})
	if err != nil {
		t.Fatal(err)
	}
	messages, _ := prepared.ReqMap["messages"].([]interface{})
	if len(messages) < 2 {
		t.Fatalf("compact system policy was not injected: %#v", messages)
	}
	system, _ := messages[0].(map[string]interface{})["content"].(string)
	if !strings.Contains(system, "COMPACT TASK OUTPUT") || !strings.Contains(system, "Return only the requested result") {
		t.Fatalf("compact output policy is missing: %q", system)
	}
	if _, exists := prepared.ReqMap["tools"]; exists {
		t.Fatal("compact output policy granted tools")
	}
}

func TestPrepareRequestDoesNotInjectCompactPolicyForOrdinaryConversation(t *testing.T) {
	prepared, err := PrepareRequest(RequestInput{
		Body:    []byte(`{"model":"test","messages":[{"role":"user","content":"비 오는 날 고양이 이야기를 두 문장으로 써 주세요."}],"stream":true}`),
		LLMMode: "standard",
	})
	if err != nil {
		t.Fatal(err)
	}
	if prepared.InjectedPrompt || strings.Contains(string(prepared.Body), "COMPACT TASK OUTPUT") {
		t.Fatalf("ordinary conversation received compact transformation policy: %s", prepared.Body)
	}
}

func TestPrepareRequestInjectsRecentConversationWithoutLongTermMemory(t *testing.T) {
	recent := "Turn -1\nUser: 네팔 홍수\nAssistant: 네팔 라수와 지역의 홍수 현황입니다."
	prepared, err := PrepareRequest(RequestInput{
		Body:            []byte(`{"model":"test","messages":[{"role":"user","content":"각국의 반응은?"}],"stream":true}`),
		LLMMode:         "standard",
		ContextStrategy: "retrieval",
		EnableMemory:    false,
		RecentContext:   recent,
	})
	if err != nil {
		t.Fatal(err)
	}
	messages, _ := prepared.ReqMap["messages"].([]interface{})
	systemContent := ""
	if len(messages) > 0 {
		message, _ := messages[0].(map[string]interface{})
		systemContent, _ = message["content"].(string)
	}
	if !prepared.InjectedPrompt || !strings.Contains(systemContent, recent) {
		t.Fatalf("recent conversation was not injected independently of long-term memory: %s", prepared.Body)
	}
}

func TestPrepareRequestInjectsNewSkillOnStatefulFollowup(t *testing.T) {
	prepared, err := PrepareRequest(RequestInput{
		Body:              []byte(`{"model":"test","input":"현재 날씨","system_prompt":"Base","previous_response_id":"resp_123","stream":true}`),
		LLMMode:           "stateful",
		ContextStrategy:   "stateful",
		EnableTools:       true,
		SkillInstructions: "\n\n### ACTIVE SKILLS ###\nWeather workflow.\n### END ACTIVE SKILLS ###\n",
		Tools:             testToolDefinitions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !prepared.IsStatefulFollowup {
		t.Fatal("request was not recognized as a stateful follow-up")
	}
	system, _ := prepared.ReqMap["system_prompt"].(string)
	if !strings.Contains(system, "Weather workflow") {
		t.Fatalf("skill was not injected on stateful follow-up: %q", system)
	}
	if strings.Contains(system, "AVAILABLE APP TOOLS") {
		t.Fatalf("transient tool catalog was redundantly injected on a stateful follow-up: %q", system)
	}
}

func TestPrepareToolFollowupPreservesChatCompletionToolCallID(t *testing.T) {
	req, _, err := PrepareToolFollowupRequest(ToolFollowupInput{
		LLMMode:          "standard",
		ModelID:          "test",
		ToolName:         "get_current_time",
		ToolArguments:    `{}`,
		ToolCallID:       "call_123",
		ToolResult:       "now",
		OriginalUserText: "현재 시간은?",
		ReqMap: map[string]interface{}{
			"model":    "test",
			"messages": []interface{}{map[string]interface{}{"role": "user", "content": "time?"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	messages := req["messages"].([]interface{})
	toolMessage := messages[len(messages)-1].(map[string]interface{})
	if toolMessage["role"] != "tool" || toolMessage["tool_call_id"] != "call_123" {
		t.Fatalf("tool result linkage was not preserved: %#v", toolMessage)
	}
}

func TestCompactToolResultPreservesOriginalKoreanLanguage(t *testing.T) {
	result := CompactToolResult("execute_command", "boot time: today", "현재 시스템 부트업 시간")
	if !strings.Contains(result, "한국어로 답하세요") || !strings.Contains(result, "영어로 전환하지 마세요") {
		t.Fatalf("Korean response-language guard is missing: %q", result)
	}
	if !strings.Contains(result, "NOT A USER MESSAGE") {
		t.Fatalf("tool-result boundary marker is missing: %q", result)
	}
}

func TestShouldFinalizeAfterWebSearch(t *testing.T) {
	for _, tool := range []string{"search_web", "read_web_page", "read_buffered_source"} {
		for _, result := range []string{"Snippet: facts", "No results", "Evidence Quality Warning: no_authoritative_or_reputable_source"} {
			if ShouldFinalizeAfterWebSearch(tool, result, false, false) {
				t.Fatalf("premature finalization for %s", tool)
			}
		}
	}
}

func TestFailedWebSearchWithoutEvidenceIsFailClosed(t *testing.T) {
	providerErr := errors.New("all web search providers failed")
	if !ShouldFailClosedWebSearch("search_web", providerErr, 0) {
		t.Fatal("failed search without evidence was allowed to continue into an LLM answer")
	}
	if ShouldFailClosedWebSearch("search_web_multi", providerErr, 1) {
		t.Fatal("partial web evidence was incorrectly discarded")
	}
	if ShouldFailClosedWebSearch("get_current_time", providerErr, 0) {
		t.Fatal("non-web tool error was classified as a failed web search")
	}

	answer := BuildWebSearchFailureAnswer("현재 미국 뉴스", providerErr.Error())
	for _, expected := range []string{"실시간 웹 검색에 실패", "내부 지식으로 최신 정보를 대신 작성하지 않았습니다", providerErr.Error()} {
		if !strings.Contains(answer, expected) {
			t.Fatalf("fail-closed answer omitted %q:\n%s", expected, answer)
		}
	}
	for _, forbidden := range []string{"검증된 사실", "Verified Facts", "2024년 대선"} {
		if strings.Contains(answer, forbidden) {
			t.Fatalf("fail-closed answer contained unsupported claim %q:\n%s", forbidden, answer)
		}
	}

	retryGuidance := BuildWebSearchRetryGuidance("리센스 맴버들이 누구누구지?", "search_web", providerErr.Error(), 1, 2)
	for _, expected := range []string{"Web Search Retry Guidance (1/2)", "DIFFERENT, cleaner search query", "한국어로 답하세요"} {
		if !strings.Contains(retryGuidance, expected) {
			t.Fatalf("retry guidance omitted %q:\n%s", expected, retryGuidance)
		}
	}
}

func TestStripTrailingSourcesSectionForGlassesAndTTS(t *testing.T) {
	withKoreanSources := "리센느는 5인조 걸그룹입니다.\n\n검색 출처:\n- [리센느 프로필](https://example.com/rescene)\n- [위키](https://example.com/wiki)"
	if got := StripTrailingSourcesSection(withKoreanSources); got != "리센느는 5인조 걸그룹입니다." {
		t.Fatalf("expected Korean sources block to be stripped, got %q", got)
	}

	withEnglishSources := "RESCENE is a 5-member girl group.\n\n### Sources\n1. [Profile](https://example.com/profile)\n2. https://example.com/news"
	if got := StripTrailingSourcesSection(withEnglishSources); got != "RESCENE is a 5-member girl group." {
		t.Fatalf("expected English sources block to be stripped, got %q", got)
	}

	normalProse := "출처에 따르면 리센느는 2024년에 데뷔했습니다.\n관련 내용을 계속 설명합니다."
	if got := StripTrailingSourcesSection(normalProse); got != normalProse {
		t.Fatalf("normal prose mentioning 출처 should not be stripped, got %q", got)
	}
}

func TestMissingSearchQueryRecoveryUsesOnlyCurrentRequest(t *testing.T) {
	repaired, ok := RepairMissingSearchToolArguments("search_web", `{}`, "자녀들 정보")
	if !ok {
		t.Fatal("missing search query was not repaired")
	}
	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(repaired), &payload); err != nil {
		t.Fatal(err)
	}
	query, _ := payload["query"].(string)
	if query != "자녀들 정보" || strings.Contains(query, "탐크루즈") {
		t.Fatalf("repaired query should use only the current request: %q", query)
	}
	unchanged, repairedExisting := RepairMissingSearchToolArguments("search_web", `{"query":"Tom Cruise children"}`, "자녀들 정보")
	if repairedExisting || unchanged != `{"query":"Tom Cruise children"}` {
		t.Fatalf("valid model arguments were overwritten: %q", unchanged)
	}
	standalone, repairedStandalone := RepairMissingSearchToolArguments("search_web", `{}`, "훈민정음의 창제 원리 검색")
	if !repairedStandalone || strings.Contains(standalone, "탐크루즈") {
		t.Fatalf("standalone request was contaminated by the prior subject: %q", standalone)
	}

	memRepaired, memOk := RepairMissingSearchToolArguments("search_memory", `{}`, "당신의 이름 확인")
	if !memOk || !strings.Contains(memRepaired, `"query":"당신의 이름 확인"`) {
		t.Fatalf("search_memory missing query was not repaired: %q", memRepaired)
	}

	factRepaired, factOk := RepairMissingSearchToolArguments("save_user_fact", `{}`, "나를 주인님이라고 부르기로 한거")
	if !factOk || !strings.Contains(factRepaired, `"fact_value":"나를 주인님이라고 부르기로 한거"`) || !strings.Contains(factRepaired, `"fact_key":"user_fact"`) {
		t.Fatalf("save_user_fact missing arguments were not repaired: %q", factRepaired)
	}
}

func TestMissingReadWebPageURLRecoveryUsesOnlyCurrentRequest(t *testing.T) {
	request := "이 페이지를 읽어주세요: https://example.com/weather/current"
	repaired, ok := RepairMissingReadWebPageArguments("read_web_page", `{}`, request)
	if !ok {
		t.Fatal("missing read_web_page URL was not recovered")
	}
	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(repaired), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["url"] != "https://example.com/weather/current" {
		t.Fatalf("unexpected recovered URL: %#v", payload["url"])
	}

	unchanged, changed := RepairMissingReadWebPageArguments("read_web_page", `{"url":"https://example.com/original"}`, request)
	if changed || unchanged != `{"url":"https://example.com/original"}` {
		t.Fatalf("valid model URL was overwritten: %q", unchanged)
	}
	if _, changed := RepairMissingReadWebPageArguments("read_web_page", `{}`, "앞에서 말한 페이지를 읽어주세요"); changed {
		t.Fatal("a URL was invented for a request without an explicit current-turn URL")
	}
	if _, changed := RepairMissingReadWebPageArguments("search_web", `{}`, request); changed {
		t.Fatal("read-page recovery changed a different tool")
	}
}

func TestNamuwikiExactTitleUsesCurrentTurnInsteadOfPriorRequest(t *testing.T) {
	tests := []struct {
		request string
		want    string
	}{
		{"나무위키에서 훈민정음 검색", "훈민정음"},
		{"나무위키에서 '훈민정음'을 찾아 주세요", "훈민정음"},
		{"훈민정음을 나무위키에서 검색해줘", "훈민정음"},
		{"Please look up Hunminjeongeum on Namuwiki", "Hunminjeongeum"},
	}
	for _, test := range tests {
		refined, changed := RefineExactLookupToolArguments(
			"namu_wiki",
			`{"keyword":"오늘 날짜 나무위키에서 훈민정음 검색"}`,
			test.request,
		)
		if !changed {
			t.Fatalf("contaminated keyword was not refined for %q", test.request)
		}
		var payload map[string]interface{}
		if err := json.Unmarshal([]byte(refined), &payload); err != nil {
			t.Fatal(err)
		}
		if payload["keyword"] != test.want {
			t.Fatalf("exact title for %q = %#v, want %q", test.request, payload["keyword"], test.want)
		}
	}

	unchanged, changed := RefineExactLookupToolArguments("namu_wiki", `{"keyword":"훈민정음"}`, "이어서 더 알려줘")
	if changed || unchanged != `{"keyword":"훈민정음"}` {
		t.Fatalf("elliptical request unexpectedly overwrote the model-resolved title: %q", unchanged)
	}

	repaired, ok := RepairMissingSearchToolArguments("namu_wiki", `{}`, "나무위키에서 훈민정음 검색")
	if !ok {
		t.Fatal("missing Namuwiki keyword was not repaired")
	}
	refined, ok := RefineExactLookupToolArguments("namu_wiki", repaired, "나무위키에서 훈민정음 검색")
	if !ok || !strings.Contains(refined, `"keyword":"훈민정음"`) || strings.Contains(refined, "오늘 날짜") {
		t.Fatalf("screenshot regression retained the completed date request: %q", refined)
	}
}

func TestFreshnessSensitiveWebRequestAndCrossCheckPrompt(t *testing.T) {
	if !IsFreshnessSensitiveWebRequest("스페인 난민 사태 최신 뉴스") {
		t.Fatal("Korean latest-news request was not recognized as freshness-sensitive")
	}
	if IsFreshnessSensitiveWebRequest("Go에서 인터페이스를 설명해 주세요") {
		t.Fatal("stable technical question was classified as freshness-sensitive")
	}

	req, _, err := PrepareToolFollowupRequest(ToolFollowupInput{
		LLMMode:                    "standard",
		ToolName:                   "search_web",
		ToolResult:                 "Title: Example\nLink: https://example.com/news",
		ToolCallID:                 "call_freshness",
		ToolArguments:              `{"query":"스페인 난민 뉴스"}`,
		OriginalUserText:           "스페인 난민 사태 최신 뉴스",
		RequireFreshnessCrossCheck: true,
		ReqMap: map[string]interface{}{
			"model":    "test",
			"messages": []interface{}{map[string]interface{}{"role": "user", "content": "news"}},
			"tools":    []interface{}{map[string]interface{}{"type": "function"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := req["tools"]; !exists {
		t.Fatal("freshness cross-check removed tools before the second search")
	}
	messages := req["messages"].([]interface{})
	content, _ := messages[len(messages)-1].(map[string]interface{})["content"].(string)
	for _, expected := range []string{"Evaluate each claim", "source links"} {
		if !strings.Contains(content, expected) {
			t.Fatalf("freshness cross-check prompt omitted %q:\n%s", expected, content)
		}
	}
}

func TestWebEvidenceLetsModelAssessUnfamiliarSources(t *testing.T) {
	result := CompactToolResult("search_web", "Title: Official release\nLink: https://apple.com/newsroom/update\nSnippet: Product released today.", "오늘 소식")
	for _, unwanted := range []string{"Do not read or summarize", "exactly one refined", "rejected as evidence", "ask whether to continue"} {
		if strings.Contains(result, unwanted) {
			t.Fatalf("forced distrust: %s", result)
		}
	}
	if !strings.Contains(result, "unfamiliar domain is not a reason to reject") {
		t.Fatal(result)
	}
}

func TestCompactWebEvidenceMarksDayOnlyDatesWithoutChangingFullDates(t *testing.T) {
	result := CompactToolResult(
		"search_web",
		"Snippet: 사태 발생 이틀째인 31일 귀환했다. 기사 게시일은 8월 1일이다.",
		"최신 뉴스를 알려 주세요",
	)
	if !strings.Contains(result, "31일 [month unverified in source]") {
		t.Fatalf("day-only date was not annotated:\n%s", result)
	}
	if !strings.Contains(result, "8월 1일") || strings.Contains(result, "8월 1일 [month unverified") {
		t.Fatalf("full month/day date was changed:\n%s", result)
	}
}

func TestWebEvidenceSourcesAreExtractedAndAppended(t *testing.T) {
	result := "Title: First report\nLink: https://news.example/first\nSource Quality: reputable_news\n---\nTitle: Second report\nLink: https://news.example/second\nSource Quality: reputable_news"
	sources := ExtractWebEvidenceSources(result, 5)
	if len(sources) != 2 || sources[0].Title != "First report" || sources[1].URL != "https://news.example/second" {
		t.Fatalf("unexpected evidence sources: %#v", sources)
	}
	answer := AppendMissingWebEvidenceSources("확인된 내용입니다.", "최신 뉴스를 알려주세요", sources)
	for _, expected := range []string{"검색 출처:", "[First report](https://news.example/first)", "[Second report](https://news.example/second)"} {
		if !strings.Contains(answer, expected) {
			t.Fatalf("source appendix omitted %q:\n%s", expected, answer)
		}
	}
	if duplicated := AppendMissingWebEvidenceSources(answer, "최신 뉴스", sources); duplicated != answer {
		t.Fatalf("existing source links were appended twice:\n%s", duplicated)
	}
}

func TestFreshnessSourceAppendPrefersHighConfidenceEvidence(t *testing.T) {
	sources := []WebEvidenceSource{
		{Title: "SEO roundup", URL: "https://example.tistory.com/ai"},
		{Title: "Official release", URL: "https://openai.com/index/release"},
	}
	answer := AppendMissingWebEvidenceSources("확인된 최신 소식입니다.", "오늘 최신 AI 뉴스를 알려 주세요", sources)
	if !strings.Contains(answer, "https://openai.com/index/release") {
		t.Fatalf("official evidence was omitted:\n%s", answer)
	}
	if !strings.Contains(answer, "example.tistory.com") {
		t.Fatalf("retrieved source was removed by domain:\n%s", answer)
	}
}

func TestWebEvidenceExtractionAcceptsBufferedPageURL(t *testing.T) {
	sources := ExtractWebEvidenceSources("Title: Go 1.25 Release Notes\nURL: https://go.dev/doc/go1.25\nSummary: official", 2)
	if len(sources) != 1 || sources[0].URL != "https://go.dev/doc/go1.25" {
		t.Fatalf("buffered page URL was not extracted: %#v", sources)
	}
}

func TestToolSnapshotShowsParallelQueriesAndEvidence(t *testing.T) {
	snapshot := SessionUISnapshot{ToolCards: map[string]SessionToolCardSnapshot{}}
	updateToolSnapshot(&snapshot, "turn-1", "tool_call.start", map[string]interface{}{"tool": "search_web_multi"})
	updateToolSnapshot(&snapshot, "turn-1", "tool_call.arguments", map[string]interface{}{
		"tool": "search_web_multi",
		"arguments": map[string]interface{}{
			"queries": []interface{}{"first angle", "second angle"},
		},
	})
	updateToolSnapshot(&snapshot, "turn-1", "tool_call.success", map[string]interface{}{
		"tool": "search_web_multi",
		"evidence": []interface{}{
			map[string]interface{}{"title": "Report", "url": "https://news.example/report"},
		},
	})
	history := snapshot.ToolCards["turn-1"].History
	if len(history) != 3 {
		t.Fatalf("expected two query stages and one evidence entry, got %#v", history)
	}
	if history[0].Detail != "first angle" || history[1].Detail != "second angle" || !strings.Contains(history[2].Detail, "https://news.example/report") {
		t.Fatalf("unexpected tool history: %#v", history)
	}
}

func TestRecoveredToolArgumentsReplaceOriginalHistoryEntry(t *testing.T) {
	snapshot := SessionUISnapshot{ToolCards: map[string]SessionToolCardSnapshot{}}
	updateToolSnapshot(&snapshot, "turn-repair", "tool_call.start", map[string]interface{}{"tool": "search_web"})
	updateToolSnapshot(&snapshot, "turn-repair", "tool_call.arguments", map[string]interface{}{
		"tool": "search_web", "arguments": map[string]interface{}{"query": "이영애 배우 자녀"},
	})
	updateToolSnapshot(&snapshot, "turn-repair", "tool_call.arguments", map[string]interface{}{
		"tool": "search_web", "arguments": map[string]interface{}{"query": "이영애 배우 자녀 adopted biological children relationship"}, "recovered": true,
	})
	history := snapshot.ToolCards["turn-repair"].History
	if len(history) != 1 || !strings.Contains(history[0].Detail, "adopted biological") {
		t.Fatalf("recovered arguments were appended instead of replacing the original: %#v", history)
	}
}

func TestFinalAnswerOnlyFollowupRemovesNativeTools(t *testing.T) {
	req, _, err := PrepareToolFollowupRequest(ToolFollowupInput{
		LLMMode:          "standard",
		ToolName:         "search_web",
		ToolResult:       "Title: Example\nLink: https://example.com",
		ToolCallID:       "call_search",
		ToolArguments:    `{"query":"example"}`,
		OriginalUserText: "최신 뉴스를 검색해 주세요",
		FinalAnswerOnly:  true,
		ReqMap: map[string]interface{}{
			"model":               "test",
			"messages":            []interface{}{map[string]interface{}{"role": "user", "content": "news"}},
			"tools":               []interface{}{map[string]interface{}{"type": "function"}},
			"tool_choice":         "auto",
			"parallel_tool_calls": false,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"tools", "tool_choice", "parallel_tool_calls"} {
		if _, exists := req[key]; exists {
			t.Fatalf("final-answer follow-up retained provider control %q", key)
		}
	}
	messages := req["messages"].([]interface{})
	toolMessage := messages[len(messages)-1].(map[string]interface{})
	content, _ := toolMessage["content"].(string)
	for _, expected := range []string{"CURRENT APPLICATION DATE:", "later date is future", "evidence-gathering phase is complete", "Do not call, print, or describe any tool", "using only the supplied evidence", "specific remaining gaps", "한국어로 답하세요"} {
		if !strings.Contains(content, expected) {
			t.Fatalf("final-answer guard omitted %q:\n%s", expected, content)
		}
	}
}

func TestGlassesToolFollowupUsesCurrentQuestionWithoutPreviousResponse(t *testing.T) {
	for _, tc := range []struct {
		tool, question, pastTopic, evidence string
	}{
		{"search_web", "피클 AI 데스크톱 웹 지원 확인", "미니어처 말", "피클 웹 지원 안내"},
		{"google_calendar_search", "아까 정한 조건으로 내일 일정 확인", "정부 인사", "모의 일정 결과"},
		{"gmail_search", "이메일 체크", "정부 인사", "모의 메일 결과"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			const condition = "질문: 앞서 정한 일정 조건\n답변: 오후 2시 이후"
			const oldMarker = "오래된 대화 시작"
			context := oldMarker + strings.Repeat("\n질문: "+tc.pastTopic+"\n답변: 이전 내용", 100) + "\n" + condition
			raw, err := json.Marshal(map[string]any{"glasses_request": map[string]any{
				"version": 1, "task": "chat", "chatSession": true, "text": tc.question, "context": context,
			}})
			if err != nil {
				t.Fatal(err)
			}
			body, handled, turn, err := evenrealities.AssembleRequestWithChatTurn(raw)
			if err != nil || !handled || turn.Question != tc.question || turn.Context != context {
				t.Fatalf("assembly lost the original turn: handled=%v err=%v", handled, err)
			}
			prepared, err := PrepareRequest(RequestInput{Body: body, LLMMode: "stateful", HUDOutput: true, CurrentUserText: turn.Question})
			if err != nil {
				t.Fatal(err)
			}
			followup, _, err := PrepareToolFollowupRequest(ToolFollowupInput{
				LLMMode: "stateful", ToolName: tc.tool, ToolResult: tc.evidence,
				OriginalUserText: prepared.InitialUserInputText, ReferenceContext: turn.Context, ReqMap: prepared.ReqMap,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, exists := followup["previous_response_id"]; exists {
				t.Fatal("test requires an unlinked tool followup")
			}
			payload := followup["input"].(string)
			if !strings.Contains(payload, "Original user request:\n"+tc.question+"\n\nPrior conversation") ||
				!strings.Contains(payload, condition) || !strings.Contains(payload, "Result:\n"+tc.evidence) || strings.Contains(payload, oldMarker) {
				t.Fatalf("followup mixed up the question, reference, or evidence: %s", payload)
			}
		})
	}
}

func TestReasoningOnlyFinalRecoveryDisablesReasoningAndTools(t *testing.T) {
	question := strings.Repeat("질문의 조건 ", 120) + "마지막 조건"
	stateful, _, err := PrepareReasoningOnlyFinalRequest("stateful", "qwen", question, "답변 초안", nil, FinalAnswerReference{
		Conversation: "앞서 합의한 선호 시간", ToolName: "google_calendar_search", ToolResult: "모의 일정 결과",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := stateful["reasoning"]; exists {
		t.Fatalf("stateful recovery used an unsupported reasoning control: %#v", stateful)
	}
	messages := stateful["messages"].([]interface{})
	content := messages[len(messages)-1].(map[string]interface{})["content"].(string)
	if !strings.Contains(content, question) || !strings.Contains(content, "앞서 합의한 선호 시간") || !strings.Contains(content, "모의 일정 결과") {
		t.Fatalf("stateful recovery lost the original request: %#v", stateful)
	}

	standard, _, err := PrepareReasoningOnlyFinalRequest("standard", "qwen", "이영애 자녀", "검색 근거", map[string]interface{}{
		"model": "qwen", "messages": []interface{}{}, "tools": []interface{}{map[string]interface{}{"type": "function"}},
	}, FinalAnswerReference{})
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := standard["reasoning_effort"]; exists {
		t.Fatalf("standard recovery used an unsupported reasoning control: %#v", standard)
	}
	if _, exists := standard["tools"]; exists {
		t.Fatalf("standard recovery retained tools: %#v", standard)
	}
}

func TestSingleSearchRefinementForcesThenResetsNativeToolChoice(t *testing.T) {
	providerTools := []interface{}{
		map[string]interface{}{"type": "function", "function": map[string]interface{}{"name": "search_web"}},
		map[string]interface{}{"type": "function", "function": map[string]interface{}{"name": "read_web_page"}},
	}
	reqMap := map[string]interface{}{
		"model":       "test",
		"messages":    []interface{}{map[string]interface{}{"role": "user", "content": "news"}},
		"tools":       providerTools,
		"tool_choice": "auto",
	}
	forced, _, err := PrepareToolFollowupRequest(ToolFollowupInput{
		LLMMode: "standard", ToolName: "search_web_multi", ToolResult: "weak",
		ToolCallID: "call_1", ToolArguments: `{"queries":["a","b"]}`,
		OriginalUserText: "latest news", ReqMap: reqMap, SingleSearchRefinement: true, ProviderTools: providerTools,
	})
	if err != nil {
		t.Fatal(err)
	}
	forcedTools, _ := forced["tools"].([]interface{})
	if len(forcedTools) != 1 || forced["tool_choice"] != "auto" {
		t.Fatalf("single refinement did not expose only search_web: tools=%#v choice=%#v", forcedTools, forced["tool_choice"])
	}
	forcedFunction := forcedTools[0].(map[string]interface{})["function"].(map[string]interface{})
	if forcedFunction["name"] != "search_web" {
		t.Fatalf("wrong refinement tool exposed: %#v", forcedFunction)
	}
	reset, _, err := PrepareToolFollowupRequest(ToolFollowupInput{
		LLMMode: "standard", ToolName: "search_web", ToolResult: "strong",
		ToolCallID: "call_2", ToolArguments: `{"query":"official"}`,
		OriginalUserText: "latest news", ReqMap: forced, ProviderTools: providerTools,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reset["tool_choice"] != "auto" {
		t.Fatalf("forced tool choice was not reset: %#v", reset["tool_choice"])
	}
	resetTools, _ := reset["tools"].([]interface{})
	if len(resetTools) != 2 {
		t.Fatalf("full provider tool catalog was not restored: %#v", resetTools)
	}
}

func TestBulkToolTestRequestKeepsFollowupRunning(t *testing.T) {
	request := "사용 가능한 Tool들을 하나씩 모두 테스트해보세요"
	if !IsBulkToolTestRequest(request) {
		t.Fatal("explicit Korean bulk tool test was not detected")
	}
	if IsBulkToolTestRequest("현재 시간을 도구로 확인해 주세요") {
		t.Fatal("ordinary single-tool request was classified as a bulk test")
	}

	req, _, err := PrepareToolFollowupRequest(ToolFollowupInput{
		LLMMode:          "standard",
		ToolName:         "get_current_time",
		ToolResult:       "now",
		ToolCallID:       "call_bulk",
		ToolArguments:    `{}`,
		OriginalUserText: request,
		CompletedTools:   []string{"get_current_time"},
		AvailableTools:   []string{"get_current_time", "get_current_location", "read_help"},
		ReqMap: map[string]interface{}{
			"model":    "test",
			"messages": []interface{}{map[string]interface{}{"role": "user", "content": request}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	messages := req["messages"].([]interface{})
	toolMessage := messages[len(messages)-1].(map[string]interface{})
	content, _ := toolMessage["content"].(string)
	for _, expected := range []string{"explicit bulk tool diagnostic", "get_current_time, get_current_location, read_help", "Continue immediately", "native function-call mechanism", "Never print a JSON object"} {
		if !strings.Contains(content, expected) {
			t.Fatalf("bulk progress instruction omitted %q:\n%s", expected, content)
		}
	}
}

func TestWebSourceTitleIsSingleLine(t *testing.T) {
	got := AppendMissingWebEvidenceSources("답변", "설명", []WebEvidenceSource{{Title: "기사\n- 다른 항목\r\n | 매체", URL: "https://example.com/a"}})
	if !strings.Contains(got, "- [기사 - 다른 항목 | 매체](https://example.com/a)") {
		t.Fatal(got)
	}
}

func TestReasoningContextPreservesUnicodeWithoutClassifyingContent(t *testing.T) {
	text := strings.Repeat("한글🙂", 2500)
	got := ReasoningContextForFinalAnswer(text)
	if !strings.HasPrefix(got, "한글🙂") || !strings.HasSuffix(got, "한글🙂") || strings.ContainsRune(got, '\uFFFD') {
		t.Fatal("reasoning context corrupted")
	}
	short := "Draft Response: this remains context, not a final answer"
	if ReasoningContextForFinalAnswer(short) != short {
		t.Fatal("context was rewritten")
	}
}

func TestPrepareRequestPersonalAssistantUsesCurrentProfile(t *testing.T) {
	for _, mode := range []string{"standard", "stateful"} {
		t.Run(mode, func(t *testing.T) {
			body := `{"model":"test","messages":[{"role":"user","content":"나는 언제 회의하는 게 좋다고 했지?"}]}`
			if mode == "stateful" {
				body = `{"model":"test","input":"나는 언제 회의하는 게 좋다고 했지?","previous_response_id":"resp_123"}`
			}
			prepared, err := PrepareRequest(RequestInput{
				Body:             []byte(body),
				LLMMode:          mode,
				ContextStrategy:  mode,
				EnableMemory:     true,
				UserProfileFacts: "[preference]\n- meeting_time: 오전",
			})
			if err != nil {
				t.Fatal(err)
			}
			request := string(prepared.Body)
			for _, want := range []string{"directly and briefly", "meeting_time: 오전", "Prefer them over older memories"} {
				if !strings.Contains(request, want) {
					t.Errorf("missing %q in prepared request: %s", want, request)
				}
			}
		})
	}
}

func TestNeedsGemmaFreshnessWebLookup(t *testing.T) {
	shouldTrigger := []string{
		"스페인 난민 사태 최신 뉴스 알려줘",
		"엔비디아 주가 얼마야?",
		"아이폰 최신 버전 출시일 알려줘",
		"What is the latest release date for GPT?",
	}
	for _, q := range shouldTrigger {
		if !NeedsGemmaFreshnessWebLookup(q, "내부 지식으로 답변합니다.") {
			t.Errorf("expected freshness web lookup for %q", q)
		}
	}

	shouldSkip := []string{
		"Go에서 인터페이스를 설명해 주세요",
		"오늘 내 일정 알려줘",
		"최근 이메일 확인해줘",
		"지금 시간 몇 시야?",
		"현재 화면 내용이 뭐야",
	}
	for _, q := range shouldSkip {
		if NeedsGemmaFreshnessWebLookup(q, "답변") {
			t.Errorf("unexpected freshness web lookup for %q", q)
		}
	}
}

func TestPrepareRequestKVCacheStaticBeforeDynamicOrder(t *testing.T) {
	body := `{"model":"qwen/qwen4-35b-a3b","messages":[{"role":"system","content":"Base prompt."},{"role":"user","content":"다음을 번역해줘: Hello"}]}`
	prepared, err := PrepareRequest(RequestInput{
		Body:              []byte(body),
		LLMMode:           "omlx",
		ContextStrategy:   "retrieval",
		EnableTools:       true,
		SkillInstructions: "\n\n### AVAILABLE SKILL PROCEDURES ###\n- builtin:sample\n### END AVAILABLE SKILL PROCEDURES ###\n",
		Tools:             []promptkit.ToolDefinition{{Name: "search_web", Description: "Search", InputSchema: json.RawMessage(`{"type":"object"}`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	msgs := prepared.ReqMap["messages"].([]interface{})
	sys := msgs[0].(map[string]interface{})["content"].(string)

	idxPersonal := strings.Index(sys, "PERSONAL ASSISTANT:")
	idxTools := strings.Index(sys, "### TOOL CALL GUIDELINES ###")
	idxSkills := strings.Index(sys, "### AVAILABLE SKILL PROCEDURES ###")
	idxCompact := strings.Index(sys, "### COMPACT TASK OUTPUT ###")
	if idxPersonal < 0 || idxTools < 0 || idxSkills < 0 || idxCompact < 0 {
		t.Fatalf("missing expected prompt sections in: %s", sys)
	}
	if !(idxPersonal < idxTools && idxTools < idxSkills && idxSkills < idxCompact) {
		t.Fatalf("expected static-before-dynamic order (personal=%d < tools=%d < skills=%d < compact=%d)", idxPersonal, idxTools, idxSkills, idxCompact)
	}
}

func TestApplyToolTurnOutputBudgetScalesWithReasoning(t *testing.T) {
	cases := []struct {
		name   string
		reqMap map[string]interface{}
		want   int
	}{
		{"high reasoning_effort", map[string]interface{}{"model": "qwen4-35b-a3b", "reasoning_effort": "high"}, highReasoningToolMaxTokens},
		{"medium reasoning_effort", map[string]interface{}{"model": "qwen4-35b-a3b", "reasoning_effort": "medium"}, mediumReasoningToolMaxTokens},
		{"none reasoning_effort", map[string]interface{}{"model": "qwen4-35b-a3b", "reasoning_effort": "none"}, defaultToolTurnMaxTokens},
		{"qwen default auto", map[string]interface{}{"model": "qwen/qwen4-35b-a3b"}, mediumReasoningToolMaxTokens},
		{"generic default", map[string]interface{}{"model": "llama-3.1-8b"}, defaultToolTurnMaxTokens},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			applyToolTurnOutputBudget(tc.reqMap)
			if got := tc.reqMap["max_tokens"]; got != tc.want {
				t.Fatalf("got max_tokens=%v, want %d", got, tc.want)
			}
		})
	}
}

func TestPrepareToolFollowupPreservesStatefulReasoningAndCompactsNativeTool(t *testing.T) {
	statefulOut, _, err := PrepareToolFollowupRequest(ToolFollowupInput{
		LLMMode:        "stateful",
		ModelID:        "qwen/qwen4-35b-a3b",
		LastResponseID: "resp_abc",
		ToolName:       "search_web",
		ToolResult:     "Title: Test\nSnippet: Value",
		ReqMap: map[string]interface{}{
			"model":       "qwen/qwen4-35b-a3b",
			"reasoning":   "low",
			"temperature": 0.4,
			"store":       false,
		},
		OriginalUserText: "테스트 검색",
	})
	if err != nil {
		t.Fatal(err)
	}
	if statefulOut["reasoning"] != "low" || statefulOut["temperature"] != 0.4 || statefulOut["store"] != false {
		t.Fatalf("stateful followup lost original controls: %#v", statefulOut)
	}

	omlxOut, _, err := PrepareToolFollowupRequest(ToolFollowupInput{
		LLMMode:          "omlx",
		ModelID:          "qwen/qwen4-35b-a3b",
		ToolName:         "search_web",
		ToolCallID:       "call_1",
		ToolArguments:    `{"query":"test"}`,
		ToolResult:       "Title: Clean Result\nSnippet: Concise evidence",
		OriginalUserText: "테스트 검색",
		ReqMap: map[string]interface{}{
			"model":    "qwen/qwen4-35b-a3b",
			"messages": []interface{}{map[string]interface{}{"role": "user", "content": "테스트 검색"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	msgs := omlxOut["messages"].([]interface{})
	toolMsg := msgs[len(msgs)-1].(map[string]interface{})
	toolContent := toolMsg["content"].(string)
	if strings.Contains(toolContent, "[APP TOOL RESULT") || strings.Contains(toolContent, "Response requirements:") {
		t.Fatalf("native tool result should be compact without boilerplate wrapper, got: %s", toolContent)
	}
	if !strings.Contains(toolContent, "Clean Result") {
		t.Fatalf("native tool result missing evidence: %s", toolContent)
	}

	recovery, _, err := PrepareReasoningOnlyFinalRequest("omlx", "qwen/qwen4-35b-a3b", "질문", "긴 추론", map[string]interface{}{
		"model":            "qwen/qwen4-35b-a3b",
		"reasoning_effort": "high",
		"messages":         []interface{}{},
	}, FinalAnswerReference{})
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := recovery["reasoning_effort"]; exists {
		t.Fatalf("omlx recovery should strip reasoning_effort: %#v", recovery)
	}
	kwargs, _ := recovery["chat_template_kwargs"].(map[string]any)
	if kwargs == nil || kwargs["enable_thinking"] != false {
		t.Fatalf("omlx recovery should disable thinking via chat_template_kwargs: %#v", recovery)
	}
}

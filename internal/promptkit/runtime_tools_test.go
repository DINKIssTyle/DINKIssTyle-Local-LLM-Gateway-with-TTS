package promptkit

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSearchPreambleRequiresNativeSearchTools(t *testing.T) {
	for _, tc := range []struct {
		native bool
		tool   string
		want   bool
	}{
		{true, "search_web", true},
		{false, "search_web", false},
		{true, "read_web_page", false},
		{true, "get_current_time", false},
	} {
		prompt := BuildRuntimeInstructions(RuntimeInstructionsInput{
			UseNativeTools: tc.native,
			Tools:          []ToolDefinition{{Name: tc.tool, InputSchema: json.RawMessage(`{"type":"object"}`)}},
		})
		if got := strings.Contains(prompt, "SEARCH PREAMBLE"); got != tc.want {
			t.Errorf("native=%t tool=%s: search preamble present=%t, want %t", tc.native, tc.tool, got, tc.want)
		}
	}
}

func TestStatefulFallbackUsesToolSpecificXML(t *testing.T) {
	prompt := BuildRuntimeInstructions(RuntimeInstructionsInput{
		Tools: []ToolDefinition{
			{
				Name:        "get_current_time",
				Description: "Get current time",
				InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
			},
			{
				Name:        "search_web",
				Description: "Search web",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`),
			},
		},
	})

	if !strings.Contains(prompt, `<get_current_time>{}</get_current_time>`) {
		t.Fatalf("tool-specific example missing: %s", prompt)
	}
	if strings.Contains(prompt, `<tool_call>`) {
		t.Fatalf("reserved wrapper leaked into stateful fallback prompt: %s", prompt)
	}
	if !strings.Contains(prompt, "same language as the user's current request") {
		t.Fatalf("response-language preservation rule missing: %s", prompt)
	}
	if !strings.Contains(prompt, "BULK TOOL TEST RULE") || !strings.Contains(prompt, "continue automatically") {
		t.Fatalf("bulk tool diagnostic rule missing: %s", prompt)
	}
	if !strings.Contains(prompt, "FRESHNESS SOURCE QUALITY RULE") || !strings.Contains(prompt, "evaluate retrieved content") {
		t.Fatalf("freshness source-quality rule missing: %s", prompt)
	}
	if !strings.Contains(prompt, "TOOL DECISION DEADLINE") || !strings.Contains(prompt, "invoke it immediately") {
		t.Fatalf("reasoning-loop prevention rule missing: %s", prompt)
	}
	if !strings.Contains(prompt, "CURRENT REQUEST BOUNDARY RULE") || !strings.Contains(prompt, "exact page title/keyword") {
		t.Fatalf("current-turn context boundary rule missing: %s", prompt)
	}

	// Verify token savings when web tools are absent
	timeOnlyPrompt := BuildRuntimeInstructions(RuntimeInstructionsInput{
		Tools: []ToolDefinition{
			{
				Name:        "get_current_time",
				Description: "Get current time",
				InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
			},
		},
	})
	if strings.Contains(timeOnlyPrompt, "FRESHNESS SOURCE QUALITY RULE") {
		t.Fatalf("unnecessary web freshness rule was included in time-only prompt: %s", timeOnlyPrompt)
	}
	if len(timeOnlyPrompt) >= len(prompt) {
		t.Fatalf("conditional rule pack did not reduce prompt size: timeOnly=%d full=%d", len(timeOnlyPrompt), len(prompt))
	}
}

func TestPlatformCommandGuidanceIsRuntimeSpecific(t *testing.T) {
	tests := []struct {
		environment string
		want        string
		notWant     string
	}{
		{"- Operating System: darwin", "ps axo", "Get-Process"},
		{"- Operating System: linux", "ps -eo", "sysctl -n kern.boottime"},
		{"- Operating System: windows", "Get-Process", "ps axo"},
	}
	for _, test := range tests {
		guidance := platformCommandGuidance(test.environment)
		if !strings.Contains(guidance, test.want) || strings.Contains(guidance, test.notWant) {
			t.Fatalf("unexpected platform guidance for %q: %q", test.environment, guidance)
		}
	}
}

func TestBuildCompactTaskInstructionsRoutesOnlySimpleTransformations(t *testing.T) {
	for _, input := range []string{
		"다음 문장을 자연스러운 영어로만 번역해 주세요.",
		"이 문장을 정중한 업무 문장으로 다듬어 주세요.",
		"Rewrite this sentence more concisely.",
	} {
		if prompt := BuildCompactTaskInstructions(input); !strings.Contains(prompt, compactTaskMarker) {
			t.Fatalf("compact transformation was not detected: %q", input)
		}
	}
	for _, input := range []string{
		"물의 화학식이 무엇인가요?",
		"비 오는 날 고양이 이야기를 써 주세요.",
		"그 장점을 두 문장으로 설명해 주세요.",
	} {
		if prompt := BuildCompactTaskInstructions(input); prompt != "" {
			t.Fatalf("ordinary request was classified as a compact transformation: %q => %q", input, prompt)
		}
	}
}

func TestNativeToolPromptUsesOnlyRelevantPolicyPacks(t *testing.T) {
	prompt := BuildRuntimeInstructions(RuntimeInstructionsInput{
		UseNativeTools:  true,
		EnvironmentInfo: "- Operating System: darwin\n- Current Working Directory: /tmp/example\n",
		Tools:           []ToolDefinition{{Name: "search_web"}, {Name: "search_web_multi"}},
	})
	for _, expected := range []string{"provider-native", "WEB:", "exactly two complementary queries", toolGuidelineEndMarker} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("native prompt omitted %q:\n%s", expected, prompt)
		}
	}
	for _, forbidden := range []string{"COMMAND:", "MEMORY:", "HELP:", "AVAILABLE APP TOOLS:", "ENVIRONMENT INFO:", "Current Working Directory", "ps axo"} {
		if strings.Contains(prompt, forbidden) {
			t.Fatalf("irrelevant policy pack %q was included:\n%s", forbidden, prompt)
		}
	}
	if len(prompt) > 3200 {
		t.Fatalf("native web prompt regressed above compact budget: chars=%d", len(prompt))
	}
}

func TestStripToolGuidelinesPreservesBasePromptAndMemory(t *testing.T) {
	content := "Base system prompt.\n\n" + toolGuidelineMarker + "\ntransient tool rules\n" + toolGuidelineEndMarker + "\n\n### MEMORY CONTEXT ###\nAurora"
	reqMap := map[string]interface{}{
		"messages": []interface{}{map[string]interface{}{"role": "system", "content": content}},
	}
	if !StripToolGuidelines(reqMap) {
		t.Fatal("tool guidelines were not removed")
	}
	messages := reqMap["messages"].([]interface{})
	stripped := messages[0].(map[string]interface{})["content"].(string)
	for _, expected := range []string{"Base system prompt.", "### MEMORY CONTEXT ###", "Aurora"} {
		if !strings.Contains(stripped, expected) {
			t.Fatalf("stripping lost %q: %s", expected, stripped)
		}
	}
	if strings.Contains(stripped, toolGuidelineMarker) || strings.Contains(stripped, "transient tool rules") {
		t.Fatalf("tool block survived stripping: %s", stripped)
	}
}

func TestMemoryTemplateTokenOptimization(t *testing.T) {
	// Test empty sections are not rendered as empty headers
	prompt := BuildRuntimeInstructions(RuntimeInstructionsInput{
		RecentContext:    "User: Hello\nAssistant: Hi",
		UserProfileFacts: "- Name: Alice\n- Birthday: May 1",
	})

	if !strings.Contains(prompt, "### MEMORY CONTEXT ###") {
		t.Fatalf("memory header missing: %s", prompt)
	}
	if !strings.Contains(prompt, "#### RECENT CONTEXT") || !strings.Contains(prompt, "#### USER PROFILE") {
		t.Fatalf("active sections missing: %s", prompt)
	}
	if strings.Contains(prompt, "#### STATIC MEMORY") {
		t.Fatalf("empty static memory header should be omitted: %s", prompt)
	}
	if strings.Contains(prompt, "#### ACTIVE CONTEXT") {
		t.Fatalf("empty active context header should be omitted: %s", prompt)
	}
	if !strings.Contains(prompt, "Known Facts are ground truth") {
		t.Fatalf("core memory rule missing: %s", prompt)
	}
	// Verify memory prompt is compact (under 1200 characters)
	if len(prompt) > 1200 {
		t.Fatalf("memory prompt exceeds compact budget: chars=%d", len(prompt))
	}
}

func TestWebGuidanceOnlyRecommendsAvailableMultiSearch(t *testing.T) {
	for _, native := range []bool{false, true} {
		for _, multi := range []bool{false, true} {
			tools := []ToolDefinition{{Name: "search_web"}}
			if multi {
				tools = append(tools, ToolDefinition{Name: "search_web_multi"})
			}
			prompt := BuildRuntimeInstructions(RuntimeInstructionsInput{UseNativeTools: native, Tools: tools})
			if got := strings.Contains(prompt, "search_web_multi"); got != multi {
				t.Fatalf("native=%v multi=%v: unavailable search recommendation: %s", native, multi, prompt)
			}
		}
	}
}

func TestTruncateMessagesPreservesUTF8Runes(t *testing.T) {
	longKorean := strings.Repeat("가나다라", 3000) // 12,000 runes (36,000 bytes)
	messages := []interface{}{
		map[string]interface{}{"role": "system", "content": "You are helpful."},
		map[string]interface{}{"role": "user", "content": longKorean},
	}
	req := map[string]any{"messages": messages}
	FitHistory(req, 30000)
	out := req["messages"].([]any)
	if len(out) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(out))
	}
	userContent := out[1].(map[string]interface{})["content"].(string)
	if !utf8.ValidString(userContent) {
		t.Fatalf("truncated Korean message produced invalid UTF-8")
	}
	if userContent != longKorean {
		t.Fatal("the current request must be preserved in full")
	}
}

func TestRuntimeInstructionsNoDuplicateImageOrSecondTimestamp(t *testing.T) {
	prompt := BuildRuntimeInstructions(RuntimeInstructionsInput{
		UseNativeTools: true,
		Tools: []ToolDefinition{
			{Name: "search_web"},
			{Name: "attach_image"},
		},
	})
	if count := strings.Count(prompt, "IMAGE ATTACHMENT:"); count != 1 {
		t.Fatalf("expected IMAGE ATTACHMENT rule once, got %d:\n%s", count, prompt)
	}
	if strings.Contains(prompt, "CURRENT_TIME:") {
		t.Fatalf("second-level CURRENT_TIME should not be present (breaks KV cache):\n%s", prompt)
	}
	if !strings.Contains(prompt, "CURRENT_DATE:") {
		t.Fatalf("expected date-only CURRENT_DATE in prompt:\n%s", prompt)
	}
}

package promptkit

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBudgetKeepsTaskAndToolPairs(t *testing.T) {
	user := map[string]any{"role": "user", "content": "이 자료를 요약해"}
	call := map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{"id": "call1"}}}
	result := map[string]any{"role": "tool", "tool_call_id": "call1", "content": "HEAD" + strings.Repeat("자료", 1000) + "TAIL"}
	req := map[string]any{"max_tokens": float64(100), "messages": []any{
		map[string]any{"role": "system", "content": "keep"},
		map[string]any{"role": "user", "content": "old"}, call, map[string]any{"role": "tool", "tool_call_id": "call1", "content": "old data"},
		map[string]any{"role": "developer", "content": "keep"},
		user, call, result, map[string]any{"role": "user", "content": "[APP CORRECTION] repair"},
	}}
	FitHistory(req, 700)
	got := req["messages"].([]any)
	if len(got) != 6 || got[1].(map[string]any)["role"] != "developer" || got[2].(map[string]any)["content"] != user["content"] || got[3].(map[string]any)["tool_calls"] == nil || got[4].(map[string]any)["tool_call_id"] != "call1" {
		t.Fatalf("broken task: %v", got)
	}
	text := result["content"].(string)
	if !utf8.ValidString(text) || !strings.HasPrefix(text, "HEAD") || !strings.HasSuffix(text, "TAIL") || !strings.Contains(text, "shortened") || textTokens(text) > 600 {
		t.Fatal("bad tool excerpt")
	}
}

func TestBudgetAccountsForImagesAndSchemas(t *testing.T) {
	if textTokens("가나다라") <= textTokens("abcd") {
		t.Fatal("CJK budget underestimated")
	}
	for _, additional := range []string{"image", "tools", "reasoning"} {
		old := map[string]any{"role": "user", "content": "previous"}
		current := map[string]any{"role": "user", "content": "new"}
		req := map[string]any{"messages": []any{old, current}, "max_completion_tokens": 100}
		switch additional {
		case "image":
			current["content"] = []any{map[string]any{"type": "image_url"}}
		case "tools":
			req["tools"] = []any{strings.Repeat("a", 4000)}
		case "reasoning":
			old["reasoning_content"] = strings.Repeat("a", 4000)
		}
		FitHistory(req, 900)
		if len(req["messages"].([]any)) != 1 {
			t.Error(additional)
		}
	}
}

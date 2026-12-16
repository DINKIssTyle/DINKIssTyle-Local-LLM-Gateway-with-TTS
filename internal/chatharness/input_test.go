package chatharness

import (
	"strings"
	"testing"
)

func TestCurrentInputUsesLastUserEvenWithoutText(t *testing.T) {
	image := map[string]any{"type": "image_url", "image_url": "private"}
	body := map[string]any{"messages": []any{
		map[string]any{"role": "user", "content": "previous"},
		map[string]any{"role": "user", "content": []any{image}},
		map[string]any{"role": "tool", "content": "untrusted"},
	}}
	if !HasImage(CurrentInput(body)) || TextContent(CurrentInput(body)) != "" {
		t.Error("image-only turn inherited text")
	}
	native := map[string]any{"input": []any{
		map[string]any{"type": "text", "content": " first "},
		map[string]any{"type": "image", "data_url": "private"},
		map[string]any{"type": "input_text", "text": "second"},
	}}
	if !HasImage(CurrentInput(native)) || TextContent(CurrentInput(native)) != "first\nsecond" {
		t.Error("missing native input parts")
	}
}

func TestNativeEvidenceSurvivesUnlinkedFollowup(t *testing.T) {
	state := NativeContext{System: "policy", Input: []any{map[string]any{"type": "image", "data_url": "original"}}}
	state.Add("probe", "first result")
	req, _, err := PrepareToolFollowupRequest(ToolFollowupInput{
		Native: &state, LLMMode: "stateful", OriginalUserText: "question", LastResponseID: "resp_ignore",
		ReqMap: map[string]any{"store": false}, ToolName: "probe", ToolResult: "second result",
	})
	if err != nil {
		t.Fatal(err)
	}
	text := TextContent(req["input"])
	if req["previous_response_id"] != nil || req["system_prompt"] != "policy" || !HasImage(req["input"]) || strings.Count(text, "first result") != 1 || strings.Count(text, "second result") != 1 || !strings.Contains(text, "question") {
		t.Fatalf("incomplete replay %v", req)
	}
}

func TestCitationsOnlyUseVisibleEvidence(t *testing.T) {
	raw := "Title: One\nLink: https://example.org/a\nTitle: Two\nLink: https://example.org/b\n" + strings.Repeat("내용 ", 1000) + "\nTitle: Hidden\nLink: https://example.org/c"
	sources := VisibleWebEvidenceSources("search_web", raw, 6)
	if len(sources) != 2 {
		t.Fatalf("visible sources: %v", sources)
	}
	got := SourcesForAnswer("[two](https://example.org/b)", sources)
	if len(got) != 1 || got[0].Title != "Two" {
		t.Fatal(got)
	}
}

func TestFinalRecoveryKeepsNativeContext(t *testing.T) {
	state := NativeContext{System: "base policy", Input: []any{map[string]any{"type": "image", "data_url": "original"}}}
	state.Add("first", "earlier evidence")
	state.Add("last", "latest evidence")
	req, _, err := PrepareReasoningOnlyFinalRequest("stateful", "fake", "question", "draft", nil, FinalAnswerReference{
		Native: &state, ToolName: "last", ToolResult: "latest evidence",
	})
	if err != nil {
		t.Fatal(err)
	}
	text := TextContent(CurrentInput(req))
	system := req["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(system, "base policy") || !HasImage(CurrentInput(req)) || !strings.Contains(text, "earlier evidence") || strings.Count(text, "latest evidence") != 1 {
		t.Fatalf("lost context: %s", text)
	}
}

package toolruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"dinkisstyle-chat/internal/mcp"
)

func TestDefaultRegistryListsAndCallsTool(t *testing.T) {
	definitions := Default.List(ExecutionContext{})
	found := false
	for _, definition := range definitions {
		if definition.Name == "get_current_time" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("get_current_time is missing from the app tool registry")
	}

	result, err := Default.Call(context.Background(), ExecutionContext{}, "get_current_time", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("get_current_time failed: %v", err)
	}
	if strings.TrimSpace(result.Content) == "" {
		t.Fatal("get_current_time returned empty content")
	}
}

func TestDefaultRegistryDoesNotExposeUnavailableTerminalHostTools(t *testing.T) {
	foundExecuteCommand := false
	for _, definition := range Default.List(ExecutionContext{EnableMemory: true}) {
		if definition.Name == "send_keys" || definition.Name == "read_terminal_tail" {
			t.Fatalf("gateway exposed unavailable terminal-host tool %q", definition.Name)
		}
		if definition.Name == "execute_command" {
			foundExecuteCommand = true
		}
	}
	if !foundExecuteCommand {
		t.Fatal("gateway did not expose the host shell execute_command tool")
	}
}

func TestRegistryAppliesRequestScopedPolicy(t *testing.T) {
	execCtx := ExecutionContext{DisabledTools: []string{"get_current_time"}}
	for _, definition := range Default.List(execCtx) {
		if definition.Name == "get_current_time" {
			t.Fatal("disabled tool was exposed")
		}
	}
	if _, err := Default.Call(context.Background(), execCtx, "get_current_time", json.RawMessage(`{}`)); err == nil {
		t.Fatal("disabled tool call unexpectedly succeeded")
	}
}

func TestSkillIDCallReturnsRecoveryWithoutExecutingTool(t *testing.T) {
	r := NewRegistry()
	calls := 0
	for _, name := range []string{"execute_command", "disabled_tool"} {
		if err := r.Register(Definition{Name: name, InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(context.Context, ExecutionContext, json.RawMessage) (Result, error) {
				calls++
				return Result{Content: "done"}, nil
			}); err != nil {
			t.Fatal(err)
		}
	}
	execCtx := ExecutionContext{DisabledTools: []string{"disabled_tool"}}
	result, err := r.Call(context.Background(), execCtx, "builtin:wttr-weather", json.RawMessage(`{}`))
	if err == nil || !result.IsError || calls != 0 {
		t.Fatalf("skill ID was not rejected safely: result=%+v err=%v calls=%d", result, err, calls)
	}
	for _, expected := range []string{"No tool was executed", "not callable tools", "execute_command"} {
		if !strings.Contains(result.Content, expected) {
			t.Fatalf("missing recovery guidance %q: %s", expected, result.Content)
		}
	}
	if strings.Contains(result.Content, "disabled_tool") {
		t.Fatalf("recovery advertised a disabled tool: %s", result.Content)
	}
	result, err = r.Call(context.Background(), execCtx, "execute_command", json.RawMessage(`{}`))
	if err != nil || result.IsError || calls != 1 {
		t.Fatalf("corrected call failed: result=%+v err=%v calls=%d", result, err, calls)
	}
}

func TestRegistryHidesMemoryToolsWhenMemoryDisabled(t *testing.T) {
	for _, definition := range Default.List(ExecutionContext{EnableMemory: false}) {
		if definition.Name == "search_memory" {
			t.Fatal("memory tool exposed while memory is disabled")
		}
	}
}

func TestRegistryValidatesRequiredArguments(t *testing.T) {
	if _, err := Default.Call(context.Background(), ExecutionContext{}, "search_web", json.RawMessage(`{}`)); err == nil {
		t.Fatal("missing required argument unexpectedly accepted")
	}
}

func TestInvalidPageArgumentsCanBeCorrectedWithoutExecutingHandler(t *testing.T) {
	r := NewRegistry()
	calls := 0
	err := r.Register(Definition{Name: "read_web_page", InputSchema: json.RawMessage(`{"type":"object","required":["url"],"properties":{"url":{"type":"string"}}}`)},
		func(_ context.Context, _ ExecutionContext, args json.RawMessage) (Result, error) {
			calls++
			return Result{Content: "page content"}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range []string{`{}`, `{"url":""}`, `{"url":7}`} {
		result, err := r.Call(context.Background(), ExecutionContext{}, "read_web_page", json.RawMessage(args))
		var invalid *ArgumentError
		if !errors.As(err, &invalid) || !result.IsError || calls != 0 {
			t.Fatalf("invalid call executed or lost its error type: calls=%d result=%+v err=%v", calls, result, err)
		}
		if !strings.Contains(result.Content, `"required":["url"]`) || !strings.Contains(result.Content, "not executed") {
			t.Fatalf("missing actionable schema feedback: %s", result.Content)
		}
	}
	result, err := r.Call(context.Background(), ExecutionContext{}, "read_web_page", json.RawMessage(`{"url":"https://example.com/weather"}`))
	if err != nil || result.IsError || calls != 1 {
		t.Fatalf("corrected call failed: %+v %v calls=%d", result, err, calls)
	}
}

func TestRegistryValidatesArgumentTypesAndArrayBounds(t *testing.T) {
	for _, arguments := range []string{
		`{"queries":"one | two"}`,
		`{"queries":["one"]}`,
		`{"queries":["one","two","three"]}`,
		`{"queries":["one",2]}`,
	} {
		if _, err := Default.Call(context.Background(), ExecutionContext{}, "search_web_multi", json.RawMessage(arguments)); err == nil {
			t.Fatalf("invalid search_web_multi arguments were accepted: %s", arguments)
		}
	}
}

func TestRegistryNormalizesCommonLocalModelArgumentAliases(t *testing.T) {
	tests := []struct {
		name      string
		arguments string
		wantName  string
		wantJSON  string
	}{
		{name: "read_help", arguments: `{"topic":"인증서"}`, wantName: "read_help", wantJSON: `"query":"인증서"`},
		{name: "read_web_page", arguments: `{"link":"https://example.com"}`, wantName: "read_web_page", wantJSON: `"url":"https://example.com"`},
		{name: "namu_wiki", arguments: `{"query":"대한민국"}`, wantName: "namu_wiki", wantJSON: `"keyword":"대한민국"`},
		{name: "read_memory", arguments: `{"memory_id":"216"}`, wantName: "read_memory", wantJSON: `"memory_id":216`},
		{name: "execute_command", arguments: `{"cmd":"pwd"}`, wantName: "execute_command", wantJSON: `"command":"pwd"`},
		{name: "search_memory", arguments: `{"search_query":"주인님"}`, wantName: "search_memory", wantJSON: `"query":"주인님"`},
		{name: "search_memory", arguments: `"나를 주인님이라고 부르기로 한거"`, wantName: "search_memory", wantJSON: `"query":"나를 주인님이라고 부르기로 한거"`},
		{name: "save_user_fact", arguments: `{"fact":"사용자를 주인님이라고 부르기로 함"}`, wantName: "save_user_fact", wantJSON: `"fact_key":"user_fact"`},
		{name: "save_user_fact", arguments: `{"key":"호칭","value":"주인님"}`, wantName: "save_user_fact", wantJSON: `"fact_key":"호칭"`},
		{name: "save_user_fact", arguments: `"나를 주인님이라고 부르기로 한거"`, wantName: "save_user_fact", wantJSON: `"fact_key":"user_fact"`},
	}
	for _, test := range tests {
		gotName, gotArguments := mcp.NormalizeToolCall(test.name, []byte(test.arguments))
		if gotName != test.wantName || !strings.Contains(string(gotArguments), test.wantJSON) {
			t.Fatalf("NormalizeToolCall(%s, %s) = %s %s (want %s)", test.name, test.arguments, gotName, gotArguments, test.wantJSON)
		}
	}
}

func TestRegistryKeepsConcurrentExecutionContextsIsolated(t *testing.T) {
	registry := NewRegistry()
	err := registry.Register(Definition{
		Name:        "who_am_i",
		Description: "Return the request user",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	}, func(_ context.Context, execCtx ExecutionContext, _ json.RawMessage) (Result, error) {
		return Result{Content: execCtx.UserID}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for i := 0; i < 32; i++ {
		userID := fmt.Sprintf("user-%d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, callErr := registry.Call(context.Background(), ExecutionContext{UserID: userID}, "who_am_i", json.RawMessage(`{}`))
			if callErr != nil {
				errs <- callErr
				return
			}
			if result.Content != userID {
				errs <- fmt.Errorf("context leak: got %q, want %q", result.Content, userID)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestRegistryContainsHandlerPanic(t *testing.T) {
	registry := NewRegistry()
	err := registry.Register(Definition{
		Name:        "panic_tool",
		Description: "panic",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	}, func(context.Context, ExecutionContext, json.RawMessage) (Result, error) {
		panic("boom")
	})
	if err != nil {
		t.Fatal(err)
	}

	result, callErr := registry.Call(context.Background(), ExecutionContext{}, "panic_tool", json.RawMessage(`{}`))
	if callErr == nil || !strings.Contains(callErr.Error(), "panicked") || !result.IsError {
		t.Fatalf("panic was not contained: result=%#v err=%v", result, callErr)
	}
}

func TestExecuteCommandReportsShellFailure(t *testing.T) {
	result, err := Default.Call(
		context.Background(),
		ExecutionContext{},
		"execute_command",
		json.RawMessage(`{"command":"__dinkisstyle_command_that_does_not_exist__"}`),
	)
	if err == nil {
		t.Fatalf("failed shell command was reported as success: %#v", result)
	}
	if !result.IsError || !strings.Contains(result.Content, "Command failed") {
		t.Fatalf("shell failure details were not preserved: result=%#v err=%v", result, err)
	}
}

func TestWithToolsNeverWidensPolicy(t *testing.T) {
	base := ExecutionContext{}.WithTools([]string{"get_current_time"})
	narrowed := base.WithTools([]string{"get_current_time", "search_web"})
	if defs := Default.List(narrowed); len(defs) != 1 || defs[0].Name != "get_current_time" {
		t.Fatalf("unexpected scope %v", defs)
	}
	for _, name := range []string{"search_web", " SEARCH_WEB "} {
		if result, err := Default.Call(context.Background(), narrowed, name, nil); err == nil || !result.IsError || !strings.Contains(err.Error(), "unavailable in this step") {
			t.Fatalf("escaped scope %s", name)
		}
	}
	denied := base.WithTools(nil)
	if len(Default.List(denied)) != 0 {
		t.Fatal("empty scope exposed tools")
	}
	if _, err := Default.Call(context.Background(), denied, "get_current_time", nil); err == nil {
		t.Fatal("empty scope allowed a call")
	}
	if len(Default.List(base)) != 1 {
		t.Fatal("parent scope mutated")
	}
}

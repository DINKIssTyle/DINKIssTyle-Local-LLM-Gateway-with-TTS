/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

package core

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"dinkisstyle-chat/internal/chatharness"
	"dinkisstyle-chat/internal/evenrealities"
	"dinkisstyle-chat/internal/googleintegration"
	"dinkisstyle-chat/internal/mcp"
	"dinkisstyle-chat/internal/promptkit"
	"dinkisstyle-chat/internal/skillkit"
	"dinkisstyle-chat/internal/toolruntime"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"math"
	"math/big"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

var (
	globalTTS *TextToSpeech
	ttsConfig = ServerTTSConfig{
		Engine:     "supertonic",
		VoiceStyle: "M1.json",
		Speed:      0.9,
		Threads:    4,
		OSRate:     1.0,
		OSPitch:    1.0,
	}
	// Style Cache
	styleCache = make(map[string]*Style)
	styleMutex sync.Mutex
	// Global TTS Mutex
	globalTTSMutex sync.RWMutex
	// A shared ONNX runtime performs best without competing CPU-bound calls.
	// New playback sessions supersede stale work for the same user/client.
	ttsScheduler = newTTSRequestScheduler()

	// Global App Instance (for handlers to access app methods)
	globalApp *App

	currentChatCancels  sync.Map
	savedTurnTitleTasks sync.Map
	llmActivityCount    int64
)

// 컨텍스트 예산 설정
const staleRunningSessionThreshold = 20 * time.Second

const (
	recentContextDefaultTurns       = 4
	recentContextLatestTurnBudget   = 1400
	recentContextLatestUserBudget   = 760
	recentContextLatestAssistBudget = 640
	recentContextOlderUserBudget    = 220
	recentContextOlderAssistBudget  = 300
	recentContextStatefulBudget     = 900
	webEvidenceToolBudget           = 4
	webSearchProviderBudget         = 3
	bufferedSourceReadBudget        = 2
	deepWebEvidenceToolBudget       = 8
	deepWebSearchProviderBudget     = 6
	deepBufferedSourceReadBudget    = 4
)

type savedTurnTitleTask struct {
	cancel context.CancelFunc
}

func currentLLMActivityBusy() bool {
	return atomic.LoadInt64(&llmActivityCount) > 0
}

func emitLLMActivityChanged() {
	if globalApp == nil || globalApp.ctx == nil {
		return
	}
	wruntime.EventsEmit(globalApp.ctx, "llm-activity", map[string]interface{}{
		"busy":         currentLLMActivityBusy(),
		"active_count": atomic.LoadInt64(&llmActivityCount),
	})
}

func beginLLMActivity() func() {
	atomic.AddInt64(&llmActivityCount, 1)
	emitLLMActivityChanged()

	var ended atomic.Bool
	return func() {
		if !ended.CompareAndSwap(false, true) {
			return
		}
		next := atomic.AddInt64(&llmActivityCount, -1)
		if next < 0 {
			atomic.StoreInt64(&llmActivityCount, 0)
		}
		emitLLMActivityChanged()
	}
}

func normalizeStaleRunningSession(entry mcp.ChatSessionEntry) mcp.ChatSessionEntry {
	if strings.TrimSpace(strings.ToLower(entry.Status)) != "running" {
		return entry
	}
	if isChatSessionActive(entry.UserID, entry.SessionKey) {
		return entry
	}
	if entry.UpdatedAt.IsZero() || time.Since(entry.UpdatedAt) <= staleRunningSessionThreshold {
		return entry
	}

	snap := chatharness.ParseUISnapshot(entry.UIStateJSON)
	if chatharness.MarkInterruptedTurns(&snap) {
		entry.UIStateJSON = chatharness.EncodeUISnapshot(snap)
	}
	entry.Status = "idle"
	saved, err := mcp.UpsertChatSession(entry)
	if err != nil {
		log.Printf("[chat-session] failed to normalize stale running session for %s: %v", entry.UserID, err)
		return entry
	}
	globalSessionBroker.Publish(saved.UserID, saved.ID, "session")
	log.Printf("[chat-session] normalized stale running session for %s session=%d (last update %s)", saved.UserID, saved.ID, saved.UpdatedAt.Format(time.RFC3339Nano))
	return saved
}

// Structured Tool Call Support
type StructuredToolCall struct {
	Thought       string      `json:"thought"`
	ToolName      string      `json:"tool_name"`
	ToolArguments interface{} `json:"tool_arguments"`
}

func compactText(input string, limit int) string {
	input = strings.TrimSpace(input)
	if limit <= 0 || len([]rune(input)) <= limit {
		return input
	}
	runes := []rune(input)
	return strings.TrimSpace(string(runes[:limit])) + "... (truncated)"
}

func firstRunes(input string, limit int) string {
	runes := []rune(strings.TrimSpace(input))
	if limit <= 0 || len(runes) <= limit {
		return strings.TrimSpace(input)
	}
	return strings.TrimSpace(string(runes[:limit]))
}

func lastRunes(input string, limit int) string {
	runes := []rune(strings.TrimSpace(input))
	if limit <= 0 || len(runes) <= limit {
		return strings.TrimSpace(input)
	}
	return strings.TrimSpace(string(runes[len(runes)-limit:]))
}

func normalizeRelaxedToolArgsJSON(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}

	trimmed = strings.NewReplacer(
		`<|"|>`, `"`,
		`<|'|>`, `'`,
	).Replace(trimmed)

	keyPattern := regexp.MustCompile(`([{\[,]\s*)([A-Za-z_][A-Za-z0-9_]*)\s*:`)
	trimmed = keyPattern.ReplaceAllString(trimmed, `$1"$2":`)

	var parsed interface{}
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return "", false
	}
	bytes, err := json.Marshal(parsed)
	if err != nil {
		return "", false
	}
	return string(bytes), true
}

func normalizeBufferedToolMatch(toolName string, toolArgsStr string) (string, string, interface{}, bool) {
	toolName = strings.TrimSpace(toolName)
	toolArgsStr = strings.TrimSpace(toolArgsStr)

	if toolArgsStr != "" && !json.Valid([]byte(toolArgsStr)) {
		if normalized, ok := normalizeRelaxedToolArgsJSON(toolArgsStr); ok {
			toolArgsStr = normalized
		}
	}

	var wrapper struct {
		Name          string      `json:"name"`
		Tool          string      `json:"tool"`
		ToolName      string      `json:"tool_name"`
		Arguments     interface{} `json:"arguments"`
		ToolArguments interface{} `json:"tool_arguments"`
		Parameters    interface{} `json:"parameters"`
		Params        interface{} `json:"params"`
	}
	if err := json.Unmarshal([]byte(toolArgsStr), &wrapper); err == nil {
		wrapperName := strings.TrimSpace(wrapper.Name)
		if wrapperName == "" {
			wrapperName = strings.TrimSpace(wrapper.Tool)
		}
		if wrapperName == "" {
			wrapperName = strings.TrimSpace(wrapper.ToolName)
		}
		wrapperArguments := wrapper.Arguments
		if wrapperArguments == nil {
			wrapperArguments = wrapper.ToolArguments
		}
		if wrapperArguments == nil {
			wrapperArguments = wrapper.Parameters
		}
		if wrapperArguments == nil {
			wrapperArguments = wrapper.Params
		}
		if wrapperName != "" {
			if wrapperArguments == nil {
				wrapperArguments = map[string]interface{}{}
			}
			argumentBytes, marshalErr := json.Marshal(wrapperArguments)
			if marshalErr == nil {
				return wrapperName, string(argumentBytes), wrapperArguments, true
			}
		}
	}

	var args interface{}
	if err := json.Unmarshal([]byte(toolArgsStr), &args); err == nil {
		return toolName, toolArgsStr, args, false
	}
	return toolName, toolArgsStr, nil, false
}

func parseJSONToolCall(raw string) (string, string, interface{}, bool) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "```") {
		match := regexp.MustCompile("(?is)^```(?:json)?\\s*([\\s\\S]*?)\\s*```").FindStringSubmatch(trimmed)
		if len(match) < 2 {
			return "", "", nil, false
		}
		trimmed = strings.TrimSpace(match[1])
	}
	if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
		return "", "", nil, false
	}
	name, argumentsJSON, arguments, wrapper := normalizeBufferedToolMatch("", trimmed)
	if !wrapper || strings.TrimSpace(name) == "" || arguments == nil {
		return "", "", nil, false
	}
	return name, argumentsJSON, arguments, true
}

func looksLikeJSONToolCallPrefix(raw string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "```json")
}

func looksLikeJSONToolCallPossiblePrefix(raw string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return false
	}
	for _, marker := range []string{"```json", "{"} {
		if strings.HasPrefix(marker, trimmed) {
			return true
		}
	}
	return false
}

func parseXMLLikeToolCall(raw string) (string, string, interface{}, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", nil, false
	}

	for {
		wrapperMatch := regexp.MustCompile(`(?s)^<tool_call>\s*([\s\S]*?)\s*</tool_call>\s*$`).FindStringSubmatch(trimmed)
		if len(wrapperMatch) < 2 {
			break
		}
		unwrapped := strings.TrimSpace(wrapperMatch[1])
		if unwrapped == "" || unwrapped == trimmed {
			break
		}
		trimmed = unwrapped
	}

	toolOpen := regexp.MustCompile(`(?s)<([a-zA-Z_][a-zA-Z0-9_]*)\b[^>]*>`)
	openMatch := toolOpen.FindStringSubmatch(trimmed)
	if len(openMatch) < 2 {
		return "", "", nil, false
	}

	toolName := strings.TrimSpace(openMatch[1])
	switch toolName {
	case "tool_call", "remark", "think", "arg_key", "arg_value":
		return "", "", nil, false
	}

	closeTag := fmt.Sprintf("</%s>", toolName)
	closeIdx := strings.LastIndex(strings.ToLower(trimmed), strings.ToLower(closeTag))
	if closeIdx < 0 {
		return "", "", nil, false
	}

	bodyStart := strings.Index(trimmed, ">")
	if bodyStart < 0 || bodyStart >= closeIdx {
		return "", "", nil, false
	}
	body := trimmed[bodyStart+1 : closeIdx]
	body = strings.TrimSpace(body)
	if body == "" {
		emptyArgs := map[string]interface{}{}
		return toolName, `{}`, emptyArgs, true
	}
	if body != "" {
		var jsonArgs interface{}
		if err := json.Unmarshal([]byte(body), &jsonArgs); err == nil {
			argBytes, marshalErr := json.Marshal(jsonArgs)
			if marshalErr == nil {
				return toolName, string(argBytes), jsonArgs, true
			}
		}
	}

	argPattern := regexp.MustCompile(`(?s)<arg_key>\s*([^<]+?)\s*</arg_key>\s*<arg_value>\s*([\s\S]*?)\s*</arg_value>`)
	argMatches := argPattern.FindAllStringSubmatch(body, -1)
	args := map[string]interface{}{}
	for _, match := range argMatches {
		if len(match) < 3 {
			continue
		}
		key := strings.TrimSpace(match[1])
		value := strings.TrimSpace(match[2])
		if key == "" {
			continue
		}
		args[key] = value
	}

	if len(args) == 0 {
		tagArgPattern := regexp.MustCompile(`(?s)<([a-zA-Z_][a-zA-Z0-9_]*)>\s*([^<]*?)\s*</([a-zA-Z_][a-zA-Z0-9_]*)>`)
		for _, match := range tagArgPattern.FindAllStringSubmatch(body, -1) {
			if len(match) < 4 || !strings.EqualFold(strings.TrimSpace(match[1]), strings.TrimSpace(match[3])) {
				continue
			}
			key := strings.TrimSpace(match[1])
			value := strings.TrimSpace(match[2])
			if key != "" && value != "" {
				args[key] = value
			}
		}
	}
	if len(args) == 0 {
		if !strings.Contains(body, "<") && !strings.Contains(body, ">") {
			if argsJSON, implicitArgs, ok := buildImplicitToolArgs(toolName, body, ""); ok {
				return toolName, argsJSON, implicitArgs, true
			}
		}
		return "", "", nil, false
	}

	argBytes, err := json.Marshal(args)
	if err != nil {
		return "", "", nil, false
	}
	return toolName, string(argBytes), args, true
}

func buildImplicitToolArgs(toolName string, explicitText string, userText string) (string, interface{}, bool) {
	trimmedExplicit := strings.TrimSpace(explicitText)
	trimmedUser := strings.TrimSpace(userText)
	queryText := trimmedExplicit
	if queryText == "" {
		queryText = trimmedUser
	}
	switch strings.TrimSpace(toolName) {
	case "search_memory", "search_web", "search_web_multi", "naver_search", "namu_wiki", "read_help":
		if queryText == "" {
			return "", nil, false
		}
		args := map[string]interface{}{"query": queryText}
		argBytes, err := json.Marshal(args)
		if err != nil {
			return "", nil, false
		}
		return string(argBytes), args, true
	case "save_user_fact":
		if queryText == "" {
			return "", nil, false
		}
		args := map[string]interface{}{"fact_key": "user_fact", "fact_value": queryText}
		argBytes, err := json.Marshal(args)
		if err != nil {
			return "", nil, false
		}
		return string(argBytes), args, true
	case "delete_user_fact":
		if queryText == "" {
			return "", nil, false
		}
		args := map[string]interface{}{"fact_key": queryText}
		argBytes, err := json.Marshal(args)
		if err != nil {
			return "", nil, false
		}
		return string(argBytes), args, true
	case "read_web_page":
		if queryText == "" {
			return "", nil, false
		}
		args := map[string]interface{}{"url": queryText}
		argBytes, err := json.Marshal(args)
		if err != nil {
			return "", nil, false
		}
		return string(argBytes), args, true
	case "read_buffered_source":
		if queryText == "" {
			args := map[string]interface{}{}
			argBytes, err := json.Marshal(args)
			if err != nil {
				return "", nil, false
			}
			return string(argBytes), args, true
		}
		args := map[string]interface{}{"query": queryText}
		argBytes, err := json.Marshal(args)
		if err != nil {
			return "", nil, false
		}
		return string(argBytes), args, true
	case "get_current_time", "get_current_location":
		args := map[string]interface{}{}
		argBytes, err := json.Marshal(args)
		if err != nil {
			return "", nil, false
		}
		return string(argBytes), args, true
	default:
		return "", nil, false
	}
}

func parseBareToolCallTag(raw string, userText string) (string, string, interface{}, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", nil, false
	}
	match := regexp.MustCompile(`(?s)<tool_call>\s*([\s\S]*?)\s*</tool_call>`).FindStringSubmatch(trimmed)
	if len(match) < 2 {
		return "", "", nil, false
	}
	inner := strings.TrimSpace(match[1])
	if inner == "" {
		return "", "", nil, false
	}

	toolName := ""
	explicitQuery := ""
	if explicit := regexp.MustCompile(`(?s)^([a-zA-Z_][a-zA-Z0-9_]*)(?:\s*[:=]\s*|\s+query\s*[:=]\s*)(.+)$`).FindStringSubmatch(inner); len(explicit) >= 3 {
		toolName = strings.TrimSpace(explicit[1])
		explicitQuery = strings.TrimSpace(explicit[2])
	} else if compact := regexp.MustCompile(`(?s)^(search_memory|search_web|naver_search|namu_wiki|read_buffered_source|read_help)\s*query\s*[:=]\s*(.+)$`).FindStringSubmatch(inner); len(compact) >= 3 {
		toolName = strings.TrimSpace(compact[1])
		explicitQuery = strings.TrimSpace(compact[2])
	} else {
		toolName = inner
	}
	if toolName == "" {
		return "", "", nil, false
	}
	argsJSON, args, ok := buildImplicitToolArgs(toolName, explicitQuery, userText)
	if !ok {
		return "", "", nil, false
	}
	return toolName, argsJSON, args, true
}

func looksLikeToolMarkup(raw string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return false
	}
	if _, _, _, ok := parseJSONToolCall(raw); ok {
		return true
	}
	hasToolName := strings.Contains(trimmed, `"tool"`) ||
		strings.Contains(trimmed, `"name"`) ||
		strings.Contains(trimmed, `"tool_name"`)
	hasToolArguments := strings.Contains(trimmed, `"arguments"`) ||
		strings.Contains(trimmed, `"tool_arguments"`) ||
		strings.Contains(trimmed, `"parameters"`) ||
		strings.Contains(trimmed, `"params"`)
	if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "```json")) && hasToolName && hasToolArguments {
		return true
	}
	markers := []string{
		"<tool_call",
		"</tool_call",
		"<tool_code",
		"</tool_code",
		"<|tool_code|>",
		"<|/tool_code|>",
		"<execute_command",
		"</execute_command",
		"<search_memory",
		"</search_memory",
		"<read_memory",
		"</read_memory",
		"<read_memory_context",
		"</read_memory_context",
		"<read_buffered_source",
		"</read_buffered_source",
		"<read_help",
		"</read_help",
		"<search_web",
		"</search_web",
		"<naver_search",
		"</naver_search",
		"<namu_wiki",
		"</namu_wiki",
		"<arg_key",
		"</arg_key",
		"<arg_value",
		"</arg_value",
		"<query>",
		"</query>",
		"<source_id>",
		"</source_id>",
	}
	for _, marker := range markers {
		if strings.Contains(trimmed, marker) {
			return true
		}
	}
	return false
}

func classifyPromptToolMarkup(raw string, tools []promptkit.ToolDefinition) (recognized bool, possiblePrefix bool) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return false, false
	}
	markers := []string{"<tool_call>", "<tool_code>", "<|tool_code|>"}
	for _, tool := range tools {
		name := strings.ToLower(strings.TrimSpace(tool.Name))
		if name != "" {
			markers = append(markers, "<"+name+">", name+"(", name+" (")
		}
	}
	for _, marker := range markers {
		if strings.HasPrefix(trimmed, marker) {
			return true, true
		}
		if strings.HasPrefix(marker, trimmed) {
			possiblePrefix = true
		}
	}
	return false, possiblePrefix
}

// classifyPromptToolStreamCandidate applies the same quarantine decision to
// both OpenAI-style deltas and LM Studio's custom message.delta events. JSON
// wrappers need special handling because their first chunks ("`", "```", or
// "{") do not yet contain a tool name and cannot be parsed as a complete call.
func classifyPromptToolStreamCandidate(raw string, tools []promptkit.ToolDefinition) (startBuffering bool, holdPrefix bool) {
	recognized, possiblePrefix := classifyPromptToolMarkup(raw, tools)
	if recognized || looksLikeJSONToolCallPrefix(raw) {
		return true, false
	}
	return false, possiblePrefix || looksLikeJSONToolCallPossiblePrefix(raw)
}

func hasPromptToolClosingTag(raw string, tools []promptkit.ToolDefinition) bool {
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "</tool_call>") {
		return true
	}
	if strings.Contains(lower, "</tool_code>") || strings.Contains(lower, "<|/tool_code|>") {
		return true
	}
	for _, tool := range tools {
		name := strings.ToLower(strings.TrimSpace(tool.Name))
		if name != "" && strings.Contains(lower, "</"+name+">") {
			return true
		}
		trimmed := strings.TrimSpace(lower)
		if name != "" && (strings.HasPrefix(trimmed, name+"(") || strings.HasPrefix(trimmed, name+" (")) && strings.HasSuffix(trimmed, ")") {
			return true
		}
	}
	return false
}

func isRegisteredPromptTool(name string, tools []promptkit.ToolDefinition) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, tool := range tools {
		if strings.EqualFold(strings.TrimSpace(tool.Name), name) {
			return true
		}
	}
	return false
}

func parsePromptToolMarkup(raw string) (string, string, interface{}, bool) {
	trimmed := strings.TrimSpace(raw)
	if call, ok := chatharness.ParseFunctionParameterToolCall(trimmed); ok {
		var arguments interface{}
		if err := json.Unmarshal([]byte(call.Arguments), &arguments); err == nil {
			return call.Name, call.Arguments, arguments, true
		}
	}
	if name, argumentsJSON, arguments, ok := parseJSONToolCall(trimmed); ok {
		return name, argumentsJSON, arguments, true
	}
	if name, argumentsJSON, arguments, ok := parseToolCodeCall(trimmed); ok {
		return name, argumentsJSON, arguments, true
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "<tool_call>") {
		match := regexp.MustCompile(`(?s)^\s*<tool_call>\s*([\s\S]*?)\s*</tool_call>\s*$`).FindStringSubmatch(raw)
		if len(match) < 2 {
			return "", "", nil, false
		}
		name, argumentsJSON, arguments, _ := normalizeBufferedToolMatch("", strings.TrimSpace(match[1]))
		if strings.TrimSpace(name) == "" || arguments == nil {
			return "", "", nil, false
		}
		return name, argumentsJSON, arguments, true
	}
	if name, argumentsJSON, arguments, ok := parseXMLLikeToolCall(raw); ok {
		return name, argumentsJSON, arguments, true
	}
	if name, argumentsJSON, arguments, ok := parseFunctionLikeToolCall(raw); ok {
		return name, argumentsJSON, arguments, true
	}
	return "", "", nil, false
}

// stripLeadingPromptToolArtifacts is a final defense for an already-completed
// textual tool wrapper. Streaming paths should quarantine these before they
// reach the answer, but keeping them out of request.complete and persisted
// assistant history prevents an upstream format variation from resurfacing as
// a visible fenced JSON block.
func stripLeadingPromptToolArtifacts(raw string, tools []promptkit.ToolDefinition) (string, bool) {
	remaining := strings.TrimSpace(raw)
	changed := false
	for remaining != "" {
		consumed := 0
		candidate := ""
		if match := regexp.MustCompile("(?is)^```(?:json)?\\s*([\\s\\S]*?)\\s*```\\s*").FindStringIndex(remaining); len(match) == 2 && match[0] == 0 {
			candidate = remaining[:match[1]]
			consumed = match[1]
		} else if strings.HasPrefix(remaining, "{") {
			decoder := json.NewDecoder(strings.NewReader(remaining))
			var value json.RawMessage
			if err := decoder.Decode(&value); err == nil {
				consumed = int(decoder.InputOffset())
				candidate = remaining[:consumed]
			}
		}
		if consumed <= 0 || candidate == "" {
			break
		}
		toolName, _, _, ok := parsePromptToolMarkup(candidate)
		if !ok || !isRegisteredPromptTool(toolName, tools) {
			break
		}
		remaining = strings.TrimSpace(remaining[consumed:])
		changed = true
	}
	return remaining, changed
}

func parseToolCodeCall(raw string) (string, string, interface{}, bool) {
	trimmed := strings.TrimSpace(raw)
	match := regexp.MustCompile(`(?is)^\s*(?:<tool_code>|<\|tool_code\|>)\s*([\s\S]*?)\s*(?:</tool_code>|<\|/tool_code\|>)\s*$`).FindStringSubmatch(trimmed)
	if len(match) < 2 {
		return "", "", nil, false
	}
	body := strings.TrimSpace(match[1])
	if printMatch := regexp.MustCompile(`(?is)^print\s*\(([\s\S]*)\)\s*$`).FindStringSubmatch(body); len(printMatch) >= 2 {
		body = strings.TrimSpace(printMatch[1])
	}
	return parseFunctionLikeToolCall(body)
}

func parseFunctionLikeToolCall(raw string) (string, string, interface{}, bool) {
	match := regexp.MustCompile(`(?s)^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*\(([\s\S]*)\)\s*$`).FindStringSubmatch(raw)
	if len(match) < 3 {
		return "", "", nil, false
	}
	toolName := strings.TrimSpace(match[1])
	inner := strings.TrimSpace(match[2])
	args := map[string]interface{}{}
	if inner != "" {
		parts, ok := splitFunctionLikeArguments(inner)
		if !ok {
			return "", "", nil, false
		}
		keyPattern := regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
		for _, part := range parts {
			assignment := topLevelAssignmentIndex(part)
			if assignment < 0 {
				return "", "", nil, false
			}
			key := strings.TrimSpace(part[:assignment])
			if !keyPattern.MatchString(key) {
				return "", "", nil, false
			}
			value, ok := parseFunctionLikeValue(strings.TrimSpace(part[assignment+1:]))
			if !ok {
				return "", "", nil, false
			}
			args[key] = value
		}
	}
	argumentsJSON, err := json.Marshal(args)
	if err != nil {
		return "", "", nil, false
	}
	return toolName, string(argumentsJSON), args, true
}

func splitFunctionLikeArguments(raw string) ([]string, bool) {
	parts := []string{}
	start := 0
	quote := byte(0)
	escaped := false
	depth := 0
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			quote = ch
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			depth--
			if depth < 0 {
				return nil, false
			}
		case ',':
			if depth == 0 {
				part := strings.TrimSpace(raw[start:i])
				if part == "" {
					return nil, false
				}
				parts = append(parts, part)
				start = i + 1
			}
		}
	}
	if quote != 0 || escaped || depth != 0 {
		return nil, false
	}
	last := strings.TrimSpace(raw[start:])
	if last == "" {
		return nil, false
	}
	return append(parts, last), true
}

func topLevelAssignmentIndex(raw string) int {
	quote := byte(0)
	escaped := false
	depth := 0
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			quote = ch
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			depth--
		case '=':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func parseFunctionLikeValue(raw string) (interface{}, bool) {
	if raw == "" {
		return nil, false
	}
	if strings.HasPrefix(raw, `"`) {
		value, err := strconv.Unquote(raw)
		return value, err == nil
	}
	if strings.HasPrefix(raw, "'") && strings.HasSuffix(raw, "'") && len(raw) >= 2 {
		inner := raw[1 : len(raw)-1]
		inner = strings.NewReplacer(`\\`, `\`, `\'`, `'`, `\n`, "\n", `\t`, "\t").Replace(inner)
		return inner, true
	}
	var value interface{}
	if err := json.Unmarshal([]byte(raw), &value); err == nil {
		return value, true
	}
	if strings.ContainsAny(raw, ",()") {
		return nil, false
	}
	return raw, true
}

func normalizeModelChannelMarkup(raw string) string {
	replacer := strings.NewReplacer(
		"<|channel>", "<|channel|>",
		"<channel|>", "<|channel|>",
	)
	return replacer.Replace(raw)
}

func sanitizeLeakedModelChannelContent(raw string) (string, bool) {
	normalized := normalizeModelChannelMarkup(raw)
	if !strings.Contains(normalized, "<|channel|>") {
		return raw, false
	}

	cleaned := normalized
	thoughtBlock := regexp.MustCompile(`(?is)<\|channel\|>\s*thought\b[\s\S]*?(?=(<\|channel\|>\s*(?:final|assistant|response)\b)|$)`)
	cleaned = thoughtBlock.ReplaceAllString(cleaned, "")

	channelMarkers := regexp.MustCompile(`(?is)<\|channel\|>\s*(?:thought|final|assistant|response)\b`)
	cleaned = channelMarkers.ReplaceAllString(cleaned, "")
	cleaned = strings.ReplaceAll(cleaned, "<|message|>", "")
	cleaned = strings.ReplaceAll(cleaned, "<|end|>", "")
	cleaned = strings.TrimSpace(cleaned)

	return cleaned, cleaned != strings.TrimSpace(raw)
}

func looksLikeChannelToolMarkup(raw string) bool {
	normalized := normalizeModelChannelMarkup(strings.ToLower(strings.TrimSpace(raw)))
	if !strings.Contains(normalized, "<|channel|>") {
		return false
	}
	if strings.Contains(normalized, "<|tool_code|>") || strings.Contains(normalized, "to=") {
		return true
	}
	return strings.Contains(normalized, "{") && strings.Contains(normalized, "}")
}

func buildAssistantContentHash(input string) string {
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:8])
}

func chatCancelKey(userID, sessionKey string) string {
	sk := strings.TrimSpace(sessionKey)
	if sk == "" {
		sk = "default"
	}
	return strings.TrimSpace(userID) + ":" + sk
}

func registerChatCancel(userID, sessionKey string, cancel context.CancelFunc) bool {
	if cancel == nil || strings.TrimSpace(userID) == "" {
		return false
	}
	_, busy := currentChatCancels.LoadOrStore(chatCancelKey(userID, sessionKey), cancel)
	return !busy
}

func unregisterChatCancel(userID, sessionKey string) {
	if strings.TrimSpace(userID) == "" {
		return
	}
	currentChatCancels.Delete(chatCancelKey(userID, sessionKey))
}

func isChatSessionActive(userID, sessionKey string) bool {
	if strings.TrimSpace(userID) == "" {
		return false
	}
	_, ok := currentChatCancels.Load(chatCancelKey(userID, sessionKey))
	return ok
}

func cancelChatSession(userID, sessionKey string) bool {
	if strings.TrimSpace(userID) == "" {
		return false
	}
	value, ok := currentChatCancels.Load(chatCancelKey(userID, sessionKey))
	if !ok {
		return false
	}
	cancel, ok := value.(context.CancelFunc)
	if !ok || cancel == nil {
		return false
	}
	cancel()
	return true
}

func cancelCurrentChat(userID string) bool {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return false
	}
	if cancelChatSession(uid, "default") {
		return true
	}
	prefix := uid + ":"
	cancelled := false
	currentChatCancels.Range(func(key, value interface{}) bool {
		k, _ := key.(string)
		if !strings.HasPrefix(k, prefix) {
			return true
		}
		if cancel, ok := value.(context.CancelFunc); ok && cancel != nil {
			cancel()
			cancelled = true
		}
		return true
	})
	return cancelled
}

type savedTurnTitleOptions struct {
	UserID         string
	ModelID        string
	SecondaryModel string
	APIToken       string
	Temperature    float64
	LLMMode        string
}

func defaultContextStrategyForMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), "stateful") {
		return "retrieval"
	}
	return "history"
}

func normalizeContextStrategyForMode(mode, raw string) string {
	mode = strings.TrimSpace(strings.ToLower(mode))
	strategy := strings.TrimSpace(strings.ToLower(raw))
	if mode == "stateful" {
		switch strategy {
		case "retrieval", "stateful", "none":
			return strategy
		default:
			return "stateful"
		}
	}
	switch strategy {
	case "retrieval", "history", "none":
		return strategy
	default:
		return "history"
	}
}

type chatSessionToolHistorySnapshot struct {
	Tool   string `json:"tool"`
	Detail string `json:"detail"`
}

type chatSessionToolCardSnapshot struct {
	State    string                           `json:"state"`
	Summary  string                           `json:"summary"`
	Args     interface{}                      `json:"args,omitempty"`
	ToolName string                           `json:"tool_name"`
	History  []chatSessionToolHistorySnapshot `json:"history,omitempty"`
}

type chatSessionMessageSnapshot struct {
	TurnID                  string `json:"turn_id"`
	UserContent             string `json:"user_content,omitempty"`
	AssistantContent        string `json:"assistant_content,omitempty"`
	ReasoningContent        string `json:"reasoning_content,omitempty"`
	ReasoningDurationMS     int64  `json:"reasoning_duration_ms,omitempty"`
	ReasoningAccumulatedMS  int64  `json:"reasoning_accumulated_ms,omitempty"`
	ReasoningCurrentPhaseMS int64  `json:"reasoning_current_phase_ms,omitempty"`
	ProcessingDurationMS    int64  `json:"processing_duration_ms,omitempty"`
}

type chatSessionReasoningSnapshot struct {
	State                string `json:"state,omitempty"`
	Content              string `json:"content,omitempty"`
	DurationMS           int64  `json:"duration_ms,omitempty"`
	AccumulatedMS        int64  `json:"accumulated_ms,omitempty"`
	CurrentPhaseMS       int64  `json:"current_phase_ms,omitempty"`
	ProcessingDurationMS int64  `json:"processing_duration_ms,omitempty"`
}

type chatSessionTurnSnapshot struct {
	TurnID               string                       `json:"turn_id"`
	Status               string                       `json:"status,omitempty"`
	UserContent          string                       `json:"user_content,omitempty"`
	AssistantContent     string                       `json:"assistant_content,omitempty"`
	ProcessingDurationMS int64                        `json:"processing_duration_ms,omitempty"`
	Reasoning            chatSessionReasoningSnapshot `json:"reasoning,omitempty"`
	Tool                 *chatSessionToolCardSnapshot `json:"tool,omitempty"`
}

type chatSessionUISnapshot struct {
	ToolCards    map[string]chatSessionToolCardSnapshot `json:"tool_cards"`
	Messages     []chatSessionMessageSnapshot           `json:"messages,omitempty"`
	Turns        []chatSessionTurnSnapshot              `json:"turns,omitempty"`
	LastEventSeq int                                    `json:"last_event_seq,omitempty"`
}

func cleanSavedTurnTitleContext(input string, limit int) string {
	input = strings.ReplaceAll(input, "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")
	input = regexp.MustCompile("```[\\s\\S]*?```").ReplaceAllString(input, " ")
	input = regexp.MustCompile(`(?i)<\|channel(?:\||>)?\s*thought[\s\S]*?(?:<channel\|>|<\/channel\|>|<\|channel(?:\||>)?\s*(?:message|final|instruction|response)|$)`).ReplaceAllString(input, " ")
	input = regexp.MustCompile("<think>[\\s\\S]*?</think>").ReplaceAllString(input, " ")
	input = regexp.MustCompile(`!\[([^\]]*)\]\([^)]+\)`).ReplaceAllString(input, "$1")
	input = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`).ReplaceAllString(input, "$1")
	input = regexp.MustCompile(`(?m)^\s*#{1,6}\s*`).ReplaceAllString(input, "")
	input = regexp.MustCompile(`(?m)^\s*[-*+]\s+`).ReplaceAllString(input, "")
	input = regexp.MustCompile(`(?m)^\s*\d+[.)]\s+`).ReplaceAllString(input, "")
	input = regexp.MustCompile(`(?m)^\s*>+\s*`).ReplaceAllString(input, "")
	input = strings.NewReplacer(
		"|", " ",
		"`", "",
		"**", "",
		"__", "",
		"~~", "",
		"---", " ",
		"***", " ",
	).Replace(input)
	input = regexp.MustCompile(`\s+`).ReplaceAllString(strings.TrimSpace(input), " ")
	return compactText(input, limit)
}

func parseChatSessionUISnapshot(raw string) chatSessionUISnapshot {
	snapshot := chatSessionUISnapshot{
		ToolCards: map[string]chatSessionToolCardSnapshot{},
		Messages:  []chatSessionMessageSnapshot{},
		Turns:     []chatSessionTurnSnapshot{},
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		return snapshot
	}
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return chatSessionUISnapshot{ToolCards: map[string]chatSessionToolCardSnapshot{}, Messages: []chatSessionMessageSnapshot{}, Turns: []chatSessionTurnSnapshot{}}
	}
	if snapshot.ToolCards == nil {
		snapshot.ToolCards = map[string]chatSessionToolCardSnapshot{}
	}
	if snapshot.Messages == nil {
		snapshot.Messages = []chatSessionMessageSnapshot{}
	}
	if snapshot.Turns == nil {
		snapshot.Turns = []chatSessionTurnSnapshot{}
	}
	hydrateLegacyChatSessionViews(&snapshot)
	return snapshot
}

func encodeChatSessionUISnapshot(snapshot chatSessionUISnapshot) string {
	if snapshot.ToolCards == nil {
		snapshot.ToolCards = map[string]chatSessionToolCardSnapshot{}
	}
	if snapshot.Messages == nil {
		snapshot.Messages = []chatSessionMessageSnapshot{}
	}
	if snapshot.Turns == nil {
		snapshot.Turns = []chatSessionTurnSnapshot{}
	}
	hydrateLegacyChatSessionViews(&snapshot)
	bytes, err := json.Marshal(snapshot)
	if err != nil {
		return "{}"
	}
	return string(bytes)
}

func hydrateLegacyChatSessionViews(snapshot *chatSessionUISnapshot) {
	if snapshot == nil {
		return
	}
	if snapshot.ToolCards == nil {
		snapshot.ToolCards = map[string]chatSessionToolCardSnapshot{}
	}
	if snapshot.Messages == nil {
		snapshot.Messages = []chatSessionMessageSnapshot{}
	}
	if snapshot.Turns == nil {
		snapshot.Turns = []chatSessionTurnSnapshot{}
	}
	if len(snapshot.Turns) == 0 && (len(snapshot.Messages) > 0 || len(snapshot.ToolCards) > 0) {
		for _, msg := range snapshot.Messages {
			turn := chatSessionTurnSnapshot{
				TurnID:               msg.TurnID,
				UserContent:          msg.UserContent,
				AssistantContent:     msg.AssistantContent,
				ProcessingDurationMS: msg.ProcessingDurationMS,
				Reasoning: chatSessionReasoningSnapshot{
					Content:              msg.ReasoningContent,
					DurationMS:           msg.ReasoningDurationMS,
					AccumulatedMS:        msg.ReasoningAccumulatedMS,
					CurrentPhaseMS:       msg.ReasoningCurrentPhaseMS,
					ProcessingDurationMS: msg.ProcessingDurationMS,
				},
			}
			if tool, ok := snapshot.ToolCards[msg.TurnID]; ok {
				toolCopy := tool
				turn.Tool = &toolCopy
			}
			if strings.TrimSpace(turn.AssistantContent) != "" || strings.TrimSpace(turn.Reasoning.Content) != "" || turn.Tool != nil {
				turn.Status = "completed"
			}
			snapshot.Turns = append(snapshot.Turns, turn)
		}
	}
	if len(snapshot.Messages) == 0 && len(snapshot.Turns) > 0 {
		for _, turn := range snapshot.Turns {
			procMS := turn.ProcessingDurationMS
			if procMS <= 0 {
				procMS = turn.Reasoning.ProcessingDurationMS
			}
			snapshot.Messages = append(snapshot.Messages, chatSessionMessageSnapshot{
				TurnID:                  turn.TurnID,
				UserContent:             turn.UserContent,
				AssistantContent:        turn.AssistantContent,
				ReasoningContent:        turn.Reasoning.Content,
				ReasoningDurationMS:     turn.Reasoning.DurationMS,
				ReasoningAccumulatedMS:  turn.Reasoning.AccumulatedMS,
				ReasoningCurrentPhaseMS: turn.Reasoning.CurrentPhaseMS,
				ProcessingDurationMS:    procMS,
			})
			if turn.Tool != nil {
				snapshot.ToolCards[turn.TurnID] = *turn.Tool
			}
		}
	}
}

func deriveLastSessionFromChatSession(entry mcp.ChatSessionEntry) (map[string]interface{}, bool) {
	snapshot := parseChatSessionUISnapshot(entry.UIStateJSON)
	if len(snapshot.Messages) == 0 {
		return nil, false
	}

	for i := len(snapshot.Messages) - 1; i >= 0; i-- {
		item := snapshot.Messages[i]
		userText := strings.TrimSpace(item.UserContent)
		assistantText := strings.TrimSpace(item.AssistantContent)
		if userText == "" || assistantText == "" {
			continue
		}
		return map[string]interface{}{
			"has_session":       true,
			"user_message":      userText,
			"assistant_message": assistantText,
			"mode":              strings.TrimSpace(entry.LLMMode),
			"updated_at":        entry.UpdatedAt,
		}, true
	}

	return nil, false
}

func summarizeLastSessionSnapshot(snapshot chatSessionUISnapshot) string {
	if len(snapshot.Messages) == 0 {
		return "messages=0"
	}
	parts := make([]string, 0, min(3, len(snapshot.Messages)))
	for i := len(snapshot.Messages) - 1; i >= 0 && len(parts) < 3; i-- {
		item := snapshot.Messages[i]
		parts = append(parts, fmt.Sprintf("turn=%s user=%d assistant=%d reasoning=%d",
			strings.TrimSpace(item.TurnID),
			len([]rune(strings.TrimSpace(item.UserContent))),
			len([]rune(strings.TrimSpace(item.AssistantContent))),
			len([]rune(strings.TrimSpace(item.ReasoningContent))),
		))
	}
	return fmt.Sprintf("messages=%d last=[%s]", len(snapshot.Messages), strings.Join(parts, "; "))
}

func deriveLastSessionFromChatEvents(userID string, entry mcp.ChatSessionEntry) (map[string]interface{}, bool) {
	events, err := mcp.ListChatEvents(userID, entry.ID, 0, 2000)
	if err != nil || len(events) == 0 {
		return nil, false
	}

	type turnSnapshot struct {
		user      string
		assistant string
	}

	byTurn := make(map[string]*turnSnapshot)
	order := make([]string, 0, len(events))

	ensureTurn := func(turnID string) *turnSnapshot {
		key := strings.TrimSpace(turnID)
		if key == "" {
			return nil
		}
		if existing, ok := byTurn[key]; ok {
			return existing
		}
		next := &turnSnapshot{}
		byTurn[key] = next
		order = append(order, key)
		return next
	}

	for _, event := range events {
		var payload map[string]interface{}
		if err := json.Unmarshal([]byte(strings.TrimSpace(event.PayloadJSON)), &payload); err != nil {
			payload = map[string]interface{}{}
		}

		turnID := strings.TrimSpace(event.TurnID)
		if turnID == "" {
			if raw, ok := payload["turn_id"].(string); ok {
				turnID = strings.TrimSpace(raw)
			}
		}
		turn := ensureTurn(turnID)
		if turn == nil {
			continue
		}

		switch event.EventType {
		case "message.created":
			if event.Role == "user" {
				if content, ok := payload["content"].(string); ok && strings.TrimSpace(content) != "" {
					turn.user = strings.TrimSpace(content)
				}
			}
		case "message.delta":
			if fullContent, ok := payload["full_content"].(string); ok && strings.TrimSpace(fullContent) != "" {
				turn.assistant = strings.TrimSpace(fullContent)
			} else if content, ok := payload["content"].(string); ok && strings.TrimSpace(content) != "" {
				turn.assistant += content
				turn.assistant = strings.TrimSpace(turn.assistant)
			}
		case "chat.end", "request.complete":
			if content := extractFinalAssistantContent(payload); strings.TrimSpace(content) != "" {
				turn.assistant = strings.TrimSpace(content)
			}
		}
	}

	for i := len(order) - 1; i >= 0; i-- {
		turn := byTurn[order[i]]
		if turn == nil {
			continue
		}
		if strings.TrimSpace(turn.user) == "" || strings.TrimSpace(turn.assistant) == "" {
			continue
		}
		return map[string]interface{}{
			"has_session":       true,
			"user_message":      strings.TrimSpace(turn.user),
			"assistant_message": strings.TrimSpace(turn.assistant),
			"mode":              strings.TrimSpace(entry.LLMMode),
			"updated_at":        entry.UpdatedAt,
		}, true
	}

	return nil, false
}

func estimateStatefulTokens(text string) int {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0
	}
	runeCount := len([]rune(trimmed))
	return (runeCount + 3) / 4
}

func cleanContentForStatefulSummaryServer(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	cleaned := regexp.MustCompile(`(?i)<\|channel(?:\||>)?\s*thought[\s\S]*?(?:<channel\|>|<\/channel\|>|<\|channel(?:\||>)?\s*(?:message|final|instruction|response)|$)`).ReplaceAllString(text, "")
	cleaned = regexp.MustCompile(`<think>[\s\S]*?</think>`).ReplaceAllString(cleaned, "")
	return strings.TrimSpace(
		regexp.MustCompile(`\s+`).ReplaceAllString(
			cleaned,
			" ",
		),
	)
}

type recentContextTurn struct {
	User      string
	Assistant string
}

func cleanRecentContextText(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	cleaned := regexp.MustCompile(`(?i)<\|channel(?:\||>)?\s*thought[\s\S]*?(?:<channel\|>|<\/channel\|>|<\|channel(?:\||>)?\s*(?:message|final|instruction|response)|$)`).ReplaceAllString(text, "")
	cleaned = regexp.MustCompile(`<think>[\s\S]*?</think>`).ReplaceAllString(cleaned, "")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")
	lines := strings.Split(cleaned, "\n")
	normalized := make([]string, 0, len(lines))
	blankCount := 0
	for _, line := range lines {
		trimmed := strings.TrimRight(line, " \t")
		if strings.TrimSpace(trimmed) == "" {
			blankCount++
			if blankCount > 1 {
				continue
			}
			normalized = append(normalized, "")
			continue
		}
		blankCount = 0
		normalized = append(normalized, trimmed)
	}
	return strings.TrimSpace(strings.Join(normalized, "\n"))
}

func isRecentContextSignalLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(trimmed, "```") ||
		strings.HasPrefix(trimmed, "$ ") ||
		strings.HasPrefix(trimmed, "> ") ||
		strings.HasPrefix(trimmed, "# ") ||
		strings.HasPrefix(trimmed, "at ") {
		return true
	}
	if strings.Contains(lower, "error") ||
		strings.Contains(lower, "exception") ||
		strings.Contains(lower, "traceback") ||
		strings.Contains(lower, "panic") ||
		strings.Contains(lower, "failed") ||
		strings.Contains(lower, "warning") {
		return true
	}
	if regexp.MustCompile(`(?:^|[\s(])(?:npm|pnpm|yarn|bun|go|python|node|git|curl|sql)\b`).MatchString(trimmed) {
		return true
	}
	if regexp.MustCompile(`(?:/|\.go\b|\.ts\b|\.js\b|\.json\b|\.md\b|\.yaml\b|\.yml\b|:\d+)`).MatchString(trimmed) {
		return true
	}
	return false
}

func compactRecentTurnContent(text string, limit int) string {
	cleaned := cleanRecentContextText(text)
	if cleaned == "" || limit <= 0 {
		return ""
	}
	if len([]rune(cleaned)) <= limit {
		return cleaned
	}

	lines := strings.Split(cleaned, "\n")
	signalLines := make([]string, 0, 4)
	seen := map[string]struct{}{}
	for _, line := range lines {
		if !isRecentContextSignalLine(line) {
			continue
		}
		trimmed := compactText(strings.TrimSpace(line), 180)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		signalLines = append(signalLines, trimmed)
		if len(signalLines) >= 4 {
			break
		}
	}

	headBudget := max(120, limit/3)
	tailBudget := max(80, limit/5)
	head := firstRunes(cleaned, headBudget)
	tail := lastRunes(cleaned, tailBudget)

	parts := []string{}
	if head != "" {
		parts = append(parts, head)
	}
	if len(signalLines) > 0 {
		parts = append(parts, "Key lines:\n"+strings.Join(signalLines, "\n"))
	}
	if tail != "" && tail != head {
		parts = append(parts, tail)
	}

	compacted := strings.Join(parts, "\n...\n")
	if len([]rune(compacted)) <= limit {
		return compacted + "\n... (middle omitted)"
	}

	reducedHead := firstRunes(cleaned, max(90, limit/4))
	reducedTail := lastRunes(cleaned, max(60, limit/7))
	reducedSignals := signalLines
	if len(reducedSignals) > 2 {
		reducedSignals = reducedSignals[:2]
	}
	parts = []string{reducedHead}
	if len(reducedSignals) > 0 {
		parts = append(parts, "Key lines:\n"+strings.Join(reducedSignals, "\n"))
	}
	if reducedTail != "" && reducedTail != reducedHead {
		parts = append(parts, reducedTail)
	}
	return compactText(strings.Join(parts, "\n...\n"), limit)
}

func formatRecentContextTurns(turns []recentContextTurn, maxTurns int, totalBudget int) (string, int) {
	if maxTurns <= 0 {
		maxTurns = recentContextDefaultTurns
	}
	filtered := make([]recentContextTurn, 0, len(turns))
	for _, turn := range turns {
		userText := strings.TrimSpace(turn.User)
		assistantText := strings.TrimSpace(turn.Assistant)
		if userText == "" && assistantText == "" {
			continue
		}
		filtered = append(filtered, recentContextTurn{
			User:      userText,
			Assistant: assistantText,
		})
	}
	if len(filtered) == 0 {
		return "", 0
	}
	if len(filtered) > maxTurns {
		filtered = filtered[len(filtered)-maxTurns:]
	}

	entries := make([]string, 0, len(filtered))
	for i, turn := range filtered {
		label := fmt.Sprintf("Turn -%d", len(filtered)-i)
		isLatest := i == len(filtered)-1
		chunk := make([]string, 0, 2)
		if turn.User != "" {
			if isLatest {
				chunk = append(chunk, fmt.Sprintf("User: %s", compactRecentTurnContent(turn.User, recentContextLatestUserBudget)))
			} else {
				chunk = append(chunk, fmt.Sprintf("User: %s", compactText(cleanContentForStatefulSummaryServer(turn.User), recentContextOlderUserBudget)))
			}
		}
		if turn.Assistant != "" {
			if isLatest {
				chunk = append(chunk, fmt.Sprintf("Assistant: %s", compactRecentTurnContent(turn.Assistant, recentContextLatestAssistBudget)))
			} else {
				chunk = append(chunk, fmt.Sprintf("Assistant: %s", compactText(cleanContentForStatefulSummaryServer(turn.Assistant), recentContextOlderAssistBudget)))
			}
		}
		if len(chunk) == 0 {
			continue
		}
		entries = append(entries, label+"\n"+strings.Join(chunk, "\n"))
	}

	rendered := strings.TrimSpace(strings.Join(entries, "\n\n"))
	if totalBudget > 0 && len([]rune(rendered)) > totalBudget {
		return compactRecentTurnContent(rendered, totalBudget), len(filtered)
	}
	return rendered, len(filtered)
}

func summarizeChatSessionForReset(existingSummary string, snapshot chatSessionUISnapshot) string {
	lines := make([]string, 0, 16)
	if strings.TrimSpace(existingSummary) != "" {
		lines = append(lines, "Previous summary:")
		lines = append(lines, strings.TrimSpace(existingSummary))
		lines = append(lines, "")
		lines = append(lines, "Recent turns:")
	}

	start := 0
	if len(snapshot.Messages) > 12 {
		start = len(snapshot.Messages) - 12
	}
	index := 1
	for _, msg := range snapshot.Messages[start:] {
		userText := cleanContentForStatefulSummaryServer(msg.UserContent)
		if userText != "" {
			lines = append(lines, fmt.Sprintf("%d. User: %s", index, compactText(userText, 320)))
			index++
		}
		assistantText := cleanContentForStatefulSummaryServer(msg.AssistantContent)
		if assistantText != "" {
			lines = append(lines, fmt.Sprintf("%d. Assistant: %s", index, compactText(assistantText, 320)))
			index++
		}
	}

	summary := strings.TrimSpace(strings.Join(lines, "\n"))
	if r := []rune(summary); len(r) > 1800 {
		summary = string(r[len(r)-1800:])
	}
	return strings.TrimSpace(summary)
}

func buildRecentContextFromSnapshot(snapshot chatSessionUISnapshot, maxTurns int) (string, int) {
	turns := make([]recentContextTurn, 0, len(snapshot.Messages))
	for _, msg := range snapshot.Messages {
		userText := cleanRecentContextText(msg.UserContent)
		assistantText := cleanRecentContextText(msg.AssistantContent)
		if userText == "" || assistantText == "" {
			continue
		}
		turns = append(turns, recentContextTurn{
			User:      userText,
			Assistant: assistantText,
		})
	}
	return formatRecentContextTurns(turns, maxTurns, 2200)
}

func buildRecentContextFromEvents(userID string, entry mcp.ChatSessionEntry, maxTurns int) (string, int) {
	if entry.ID <= 0 {
		return "", 0
	}
	events, err := mcp.ListChatEvents(userID, entry.ID, 0, 400)
	if err != nil || len(events) == 0 {
		return "", 0
	}

	type turnSnapshot struct {
		user      string
		assistant string
	}
	byTurn := make(map[string]*turnSnapshot)
	order := make([]string, 0, len(events))
	ensureTurn := func(turnID string) *turnSnapshot {
		key := strings.TrimSpace(turnID)
		if key == "" {
			return nil
		}
		if existing, ok := byTurn[key]; ok {
			return existing
		}
		next := &turnSnapshot{}
		byTurn[key] = next
		order = append(order, key)
		return next
	}

	for _, event := range events {
		var payload map[string]interface{}
		if err := json.Unmarshal([]byte(strings.TrimSpace(event.PayloadJSON)), &payload); err != nil {
			payload = map[string]interface{}{}
		}
		turnID := strings.TrimSpace(event.TurnID)
		if turnID == "" {
			if raw, ok := payload["turn_id"].(string); ok {
				turnID = strings.TrimSpace(raw)
			}
		}
		turn := ensureTurn(turnID)
		if turn == nil {
			continue
		}
		switch event.EventType {
		case "message.created":
			if event.Role == "user" {
				if content, ok := payload["content"].(string); ok && strings.TrimSpace(content) != "" {
					turn.user = strings.TrimSpace(content)
				}
			}
		case "message.delta":
			if fullContent, ok := payload["full_content"].(string); ok && strings.TrimSpace(fullContent) != "" {
				turn.assistant = strings.TrimSpace(fullContent)
			} else if content, ok := payload["content"].(string); ok && strings.TrimSpace(content) != "" {
				turn.assistant = strings.TrimSpace(turn.assistant + content)
			}
		case "chat.end", "request.complete":
			if content := extractFinalAssistantContent(payload); strings.TrimSpace(content) != "" {
				turn.assistant = strings.TrimSpace(content)
			}
		}
	}

	turns := make([]recentContextTurn, 0, len(order))
	for _, turnID := range order {
		turn := byTurn[turnID]
		if turn == nil {
			continue
		}
		userText := cleanRecentContextText(turn.user)
		assistantText := cleanRecentContextText(turn.assistant)
		if userText == "" && assistantText == "" {
			continue
		}
		turns = append(turns, recentContextTurn{
			User:      userText,
			Assistant: assistantText,
		})
	}
	return formatRecentContextTurns(turns, maxTurns, 2200)
}

func getRecentConversationContext(userID string, sessionIDs ...int64) (string, int, string) {
	var (
		entry mcp.ChatSessionEntry
		err   error
	)
	if len(sessionIDs) > 0 && sessionIDs[0] > 0 {
		entry, err = mcp.GetChatSessionByID(userID, sessionIDs[0])
	} else {
		entry, err = mcp.GetCurrentChatSession(userID)
	}
	if err != nil {
		return "", 0, ""
	}
	snapshot := parseChatSessionUISnapshot(entry.UIStateJSON)
	if text, turns := buildRecentContextFromSnapshot(snapshot, 4); strings.TrimSpace(text) != "" {
		return text, turns, "ui_snapshot"
	}
	if text, turns := buildRecentContextFromEvents(userID, entry, 4); strings.TrimSpace(text) != "" {
		return text, turns, "chat_events"
	}
	return "", 0, ""
}

func computeServerStatefulRisk(turnCount, estimatedChars, lastInputTokens int, nextUserText string, turnLimit, charBudget, tokenBudget int) (float64, string) {
	if turnLimit <= 0 {
		turnLimit = 8
	}
	if charBudget <= 0 {
		charBudget = 32000
	}
	if tokenBudget <= 0 {
		tokenBudget = 30000
	}
	projectedChars := estimatedChars + len([]rune(strings.TrimSpace(nextUserText)))
	projectedTokens := lastInputTokens + estimateStatefulTokens(nextUserText)
	turnFactor := math.Min(1, float64(turnCount)/math.Max(float64(turnLimit), 1))
	charFactor := math.Min(1, float64(projectedChars)/math.Max(float64(charBudget), 1))
	tokenFactor := math.Min(1, float64(projectedTokens)/math.Max(float64(tokenBudget), 1))
	score := math.Round((turnFactor*20+charFactor*15+tokenFactor*65)*100) / 100
	level := "low"
	if score >= 0.9 {
		level = "critical"
	} else if score >= 0.7 {
		level = "high"
	} else if score >= 0.45 {
		level = "medium"
	}
	return score, level
}

func compactToolSnapshotDetail(toolName string, args interface{}, summary string) string {
	if s, ok := args.(string); ok && strings.TrimSpace(s) != "" {
		return compactText(strings.TrimSpace(s), 220)
	}
	if argsMap, ok := args.(map[string]interface{}); ok {
		normalizedTool := strings.ToLower(strings.TrimSpace(toolName))
		if normalizedTool == "" {
			normalizedTool = strings.ToLower(strings.TrimSpace(extractStringValue(argsMap, []string{"tool", "tool_name"})))
		}
		queryLike := extractStringValue(argsMap, []string{"query", "keyword", "title", "input", "prompt", "text"})
		url := extractStringValue(argsMap, []string{"url"})
		sourceID := extractStringValue(argsMap, []string{"source_id"})
		command := extractStringValue(argsMap, []string{"command"})
		memoryID := extractStringValue(argsMap, []string{"memory_id"})

		switch normalizedTool {
		case "search_web", "search_web_multi", "namu_wiki", "naver_search":
			if normalizedTool == "search_web_multi" {
				if queries, ok := argsMap["queries"].([]interface{}); ok && len(queries) > 0 {
					parts := make([]string, 0, len(queries))
					for _, query := range queries {
						if text, ok := query.(string); ok && strings.TrimSpace(text) != "" {
							parts = append(parts, strings.TrimSpace(text))
						}
					}
					if len(parts) > 0 {
						return compactText("병렬 검색어: "+strings.Join(parts, " | "), 220)
					}
				}
			}
			if queryLike != "" {
				return compactText("검색어: "+queryLike, 220)
			}
		case "read_web_page":
			if url != "" {
				return compactText("페이지 읽기: "+url, 220)
			}
		case "read_buffered_source":
			if queryLike != "" {
				return compactText("버퍼 문서 읽기: "+queryLike, 220)
			}
			if sourceID != "" {
				return compactText("버퍼 문서 읽기: "+sourceID, 220)
			}
		case "read_help":
			if queryLike != "" {
				return compactText("도움말 읽기: "+queryLike, 220)
			}
			return "도움말 읽기"
		case "search_memory":
			if queryLike != "" {
				return compactText("메모리 검색: "+queryLike, 220)
			}
		case "read_memory":
			if memoryID != "" {
				return compactText("메모리 읽기: "+memoryID, 220)
			}
		case "delete_memory":
			if memoryID != "" {
				return compactText("메모리 삭제: "+memoryID, 220)
			}
		case "execute_command":
			if command != "" {
				return compactText("명령어 실행: "+command, 220)
			}
		case "get_current_location":
			return "사용자 위치를 확인했습니다."
		case "get_current_time":
			return "현재 시간을 확인했습니다."
		}

		for _, key := range []string{"query", "url", "text", "prompt", "input", "title"} {
			if value := extractStringValue(argsMap, []string{key}); value != "" {
				return compactText(value, 220)
			}
		}
		if bytes, err := json.Marshal(argsMap); err == nil {
			return compactText(strings.TrimSpace(string(bytes)), 220)
		}
	}
	if args != nil {
		if bytes, err := json.Marshal(args); err == nil {
			return compactText(strings.TrimSpace(string(bytes)), 220)
		}
	}
	return compactText(strings.TrimSpace(summary), 220)
}

func isWebEvidenceTool(toolName string) bool {
	switch strings.TrimSpace(toolName) {
	case "search_web", "search_web_multi", "naver_search", "namu_wiki", "read_web_page", "read_buffered_source":
		return true
	default:
		return false
	}
}

func availableToolNames(tools []promptkit.ToolDefinition) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		if name := strings.TrimSpace(tool.Name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func completedToolNames(tools []promptkit.ToolDefinition, usage map[string]int) []string {
	names := make([]string, 0, len(usage))
	for _, name := range availableToolNames(tools) {
		if usage[name] > 0 {
			names = append(names, name)
		}
	}
	return names
}

func isWebSearchProviderTool(toolName string) bool {
	switch strings.TrimSpace(toolName) {
	case "search_web", "search_web_multi", "naver_search", "namu_wiki":
		return true
	default:
		return false
	}
}

func totalToolUsageFor(tools map[string]int, predicate func(string) bool) int {
	total := 0
	for toolName, count := range tools {
		if predicate(toolName) {
			total += count
		}
	}
	return total
}

func webEvidenceBudgetMessage(total int) string {
	if total <= 0 {
		total = webEvidenceToolBudget
	}
	return fmt.Sprintf("Web evidence budget reached after %d tool calls. Stop searching or reading more sources in this answer. If the evidence already returned is strong enough, answer from it. If it is weak, conflicting, or off-topic, say that you could not verify the answer well enough and identify the specific missing information.", total)
}

func isDeepWebResearchRequest(text string) bool {
	normalized := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(text)), " "))
	if normalized == "" {
		return false
	}
	deepSignals := []string{
		"deep research",
		"source comparison",
		"compare sources",
		"multiple sources",
		"thorough research",
		"dig deeper",
		"깊게 조사",
		"자세히 조사",
		"철저히 조사",
		"여러 출처",
		"출처 비교",
		"교차검증",
		"교차 검증",
		"검증해서",
		"근거를 비교",
	}
	for _, signal := range deepSignals {
		if strings.Contains(normalized, signal) {
			return true
		}
	}
	return false
}

func hasMeaningfulChatSessionToolSnapshot(card chatSessionToolCardSnapshot) bool {
	if strings.TrimSpace(card.Summary) != "" {
		return true
	}
	if name := strings.TrimSpace(card.ToolName); name != "" && !strings.EqualFold(name, "Tool") {
		return true
	}
	if card.Args != nil {
		if bytes, err := json.Marshal(card.Args); err != nil {
			return true
		} else {
			serialized := strings.TrimSpace(string(bytes))
			if serialized != "" && serialized != "{}" && serialized != "[]" && serialized != "null" {
				return true
			}
		}
	}
	for _, entry := range card.History {
		if strings.TrimSpace(entry.Tool) != "" || strings.TrimSpace(entry.Detail) != "" {
			return true
		}
	}
	return false
}

func hasMeaningfulTurnToolSnapshot(card chatharness.SessionToolCardSnapshot) bool {
	if strings.TrimSpace(card.Summary) != "" {
		return true
	}
	if name := strings.TrimSpace(card.ToolName); name != "" && !strings.EqualFold(name, "Tool") {
		return true
	}
	if card.Args != nil {
		if bytes, err := json.Marshal(card.Args); err != nil {
			return true
		} else {
			serialized := strings.TrimSpace(string(bytes))
			if serialized != "" && serialized != "{}" && serialized != "[]" && serialized != "null" {
				return true
			}
		}
	}
	for _, entry := range card.History {
		if strings.TrimSpace(entry.Tool) != "" || strings.TrimSpace(entry.Detail) != "" {
			return true
		}
	}
	return false
}

func extractStringValue(obj map[string]interface{}, keys []string) string {
	for _, key := range keys {
		if value, ok := obj[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func updateChatSessionToolSnapshot(snapshot *chatSessionUISnapshot, turnID, eventType string, payload interface{}) {
	if snapshot == nil || strings.TrimSpace(turnID) == "" {
		return
	}
	if snapshot.ToolCards == nil {
		snapshot.ToolCards = map[string]chatSessionToolCardSnapshot{}
	}

	card := snapshot.ToolCards[turnID]
	payloadMap, _ := payload.(map[string]interface{})
	if payloadMap == nil {
		payloadMap = map[string]interface{}{}
	}

	toolName, _ := payloadMap["tool"].(string)
	summary, _ := payloadMap["reason"].(string)
	args := payloadMap["arguments"]
	if toolObj, ok := payloadMap["tool"].(map[string]interface{}); ok {
		if v, ok := toolObj["tool_name"].(string); ok && strings.TrimSpace(v) != "" {
			toolName = strings.TrimSpace(v)
		}
		if v, ok := toolObj["summary"].(string); ok {
			summary = strings.TrimSpace(v)
		}
		if v, exists := toolObj["args"]; exists {
			args = v
		}
	}

	switch eventType {
	case "tool_call.start":
		card.State = "running"
		card.ToolName = strings.TrimSpace(toolName)
		card.Summary = ""
	case "tool_call.arguments":
		card.State = "running"
		if strings.TrimSpace(toolName) != "" {
			card.ToolName = strings.TrimSpace(toolName)
		}
		card.Args = args
		detail := compactToolSnapshotDetail(card.ToolName, args, summary)
		if detail != "" {
			entry := chatSessionToolHistorySnapshot{
				Tool:   strings.TrimSpace(card.ToolName),
				Detail: detail,
			}
			if entry.Tool == "" {
				entry.Tool = "Tool"
			}
			last := chatSessionToolHistorySnapshot{}
			if len(card.History) > 0 {
				last = card.History[len(card.History)-1]
			}
			if last.Tool != entry.Tool || last.Detail != entry.Detail {
				card.History = append(card.History, entry)
			}
		}
	case "tool_call.success":
		card.State = "success"
		if strings.TrimSpace(toolName) != "" {
			card.ToolName = strings.TrimSpace(toolName)
		}
		card.Summary = ""
	case "tool_call.failure":
		card.State = "failure"
		if strings.TrimSpace(toolName) != "" {
			card.ToolName = strings.TrimSpace(toolName)
		}
		card.Summary = strings.TrimSpace(summary)
	case "chat.end", "request.complete":
		if toolObj, ok := payloadMap["tool"].(map[string]interface{}); ok {
			card.State = strings.TrimSpace(extractStringValue(toolObj, []string{"state"}))
			card.Summary = strings.TrimSpace(extractStringValue(toolObj, []string{"summary"}))
			if strings.TrimSpace(toolName) != "" {
				card.ToolName = strings.TrimSpace(toolName)
			}
			card.Args = args
			if historyRaw, ok := toolObj["history"].([]interface{}); ok {
				history := make([]chatSessionToolHistorySnapshot, 0, len(historyRaw))
				for _, raw := range historyRaw {
					item, _ := raw.(map[string]interface{})
					if item == nil {
						continue
					}
					entry := chatSessionToolHistorySnapshot{
						Tool:   strings.TrimSpace(extractStringValue(item, []string{"tool"})),
						Detail: strings.TrimSpace(extractStringValue(item, []string{"detail"})),
					}
					if entry.Tool != "" || entry.Detail != "" {
						history = append(history, entry)
					}
				}
				card.History = history
			}
			if card.State == "" {
				card.State = "success"
			}
			if card.ToolName == "" {
				card.ToolName = "Tool"
			}
			break
		}
		if extracted := extractToolCardSnapshotFromPayload(payloadMap); extracted != nil {
			card = *extracted
		}
	}
	if hasMeaningfulChatSessionToolSnapshot(card) {
		snapshot.ToolCards[turnID] = card
	} else {
		delete(snapshot.ToolCards, turnID)
	}
}

func ensureChatSessionMessageSnapshot(snapshot *chatSessionUISnapshot, turnID string) *chatSessionMessageSnapshot {
	if snapshot == nil || strings.TrimSpace(turnID) == "" {
		return nil
	}
	if snapshot.Messages == nil {
		snapshot.Messages = []chatSessionMessageSnapshot{}
	}
	for i := range snapshot.Messages {
		if snapshot.Messages[i].TurnID == turnID {
			return &snapshot.Messages[i]
		}
	}
	snapshot.Messages = append(snapshot.Messages, chatSessionMessageSnapshot{TurnID: turnID})
	return &snapshot.Messages[len(snapshot.Messages)-1]
}

func payloadInt64(value interface{}) (int64, bool) {
	switch v := value.(type) {
	case int:
		return int64(v), true
	case int8:
		return int64(v), true
	case int16:
		return int64(v), true
	case int32:
		return int64(v), true
	case int64:
		return v, true
	case float32:
		return int64(v), true
	case float64:
		return int64(v), true
	case json.Number:
		n, err := v.Int64()
		if err == nil {
			return n, true
		}
		f, ferr := v.Float64()
		if ferr == nil {
			return int64(f), true
		}
	case string:
		if strings.TrimSpace(v) == "" {
			return 0, false
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return n, true
		}
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return int64(f), true
		}
	}
	return 0, false
}

func extractFinalAssistantContent(payloadMap map[string]interface{}) string {
	if payloadMap == nil {
		return ""
	}
	resultMap, _ := payloadMap["result"].(map[string]interface{})
	if resultMap != nil {
		outputList, _ := resultMap["output"].([]interface{})
		if len(outputList) > 0 {
			var builder strings.Builder
			for _, raw := range outputList {
				item, _ := raw.(map[string]interface{})
				if item == nil {
					continue
				}
				if itemType, _ := item["type"].(string); itemType != "message" {
					continue
				}
				content, _ := item["content"].(string)
				if strings.TrimSpace(content) == "" {
					continue
				}
				builder.WriteString(content)
			}
			if builder.Len() > 0 {
				return builder.String()
			}
		}
	}
	if finalContent, ok := payloadMap["final_assistant_content"].(string); ok && strings.TrimSpace(finalContent) != "" {
		return finalContent
	}
	return ""
}

func extractReasoningContent(payloadMap map[string]interface{}) string {
	if payloadMap == nil {
		return ""
	}
	resultMap, _ := payloadMap["result"].(map[string]interface{})
	if resultMap == nil {
		return ""
	}
	outputList, _ := resultMap["output"].([]interface{})
	if len(outputList) == 0 {
		return ""
	}
	parts := make([]string, 0, len(outputList))
	for _, raw := range outputList {
		item, _ := raw.(map[string]interface{})
		if item == nil {
			continue
		}
		if itemType, _ := item["type"].(string); itemType != "reasoning" {
			continue
		}
		content, _ := item["content"].(string)
		if strings.TrimSpace(content) == "" {
			continue
		}
		parts = append(parts, content)
	}
	return strings.Join(parts, "\n\n")
}

func extractToolCardSnapshotFromPayload(payloadMap map[string]interface{}) *chatSessionToolCardSnapshot {
	if payloadMap == nil {
		return nil
	}
	resultMap, _ := payloadMap["result"].(map[string]interface{})
	if resultMap == nil {
		return nil
	}
	outputList, _ := resultMap["output"].([]interface{})
	if len(outputList) == 0 {
		return nil
	}

	card := chatSessionToolCardSnapshot{
		State:   "success",
		History: []chatSessionToolHistorySnapshot{},
	}
	for _, raw := range outputList {
		item, _ := raw.(map[string]interface{})
		if item == nil {
			continue
		}
		if itemType, _ := item["type"].(string); itemType != "tool_call" {
			continue
		}
		toolName, _ := item["tool"].(string)
		if strings.TrimSpace(toolName) != "" {
			card.ToolName = strings.TrimSpace(toolName)
		}
		if args := item["arguments"]; args != nil {
			card.Args = args
			detail := compactToolSnapshotDetail(card.ToolName, args, "")
			if detail != "" {
				entry := chatSessionToolHistorySnapshot{
					Tool:   strings.TrimSpace(card.ToolName),
					Detail: detail,
				}
				if entry.Tool == "" {
					entry.Tool = "Tool"
				}
				last := chatSessionToolHistorySnapshot{}
				if len(card.History) > 0 {
					last = card.History[len(card.History)-1]
				}
				if last.Tool != entry.Tool || last.Detail != entry.Detail {
					card.History = append(card.History, entry)
				}
			}
		}
		if output, ok := item["output"].(string); ok && strings.TrimSpace(output) == "" {
			card.State = "failure"
		}
	}

	if strings.TrimSpace(card.ToolName) == "" && len(card.History) == 0 {
		return nil
	}
	if card.State == "" {
		card.State = "success"
	}
	return &card
}

func updateChatSessionMessageSnapshot(snapshot *chatSessionUISnapshot, turnID, role, eventType string, payload interface{}) {
	if snapshot == nil || strings.TrimSpace(turnID) == "" {
		return
	}
	msg := ensureChatSessionMessageSnapshot(snapshot, turnID)
	if msg == nil {
		return
	}
	payloadMap, _ := payload.(map[string]interface{})
	if payloadMap == nil {
		payloadMap = map[string]interface{}{}
	}

	switch eventType {
	case "generation.first_token":
		if phase, _ := payloadMap["phase"].(string); strings.EqualFold(strings.TrimSpace(phase), "answering") {
			if procMS, ok := payloadInt64(payloadMap["processing_elapsed_ms"]); ok && procMS > 0 {
				msg.ProcessingDurationMS = procMS
			}
			if reasonMS, ok := payloadInt64(payloadMap["reasoning_elapsed_ms"]); ok && reasonMS > 0 {
				msg.ReasoningDurationMS = reasonMS
				msg.ReasoningAccumulatedMS = reasonMS
				msg.ReasoningCurrentPhaseMS = 0
			}
		}
	case "reasoning.start":
		msg.ReasoningCurrentPhaseMS = 0
		if reasonMS, ok := payloadInt64(payloadMap["reasoning_elapsed_ms"]); ok && reasonMS > msg.ReasoningAccumulatedMS {
			msg.ReasoningAccumulatedMS = reasonMS
		}
		msg.ReasoningDurationMS = msg.ReasoningAccumulatedMS
		if procMS, ok := payloadInt64(payloadMap["processing_elapsed_ms"]); ok && procMS > 0 {
			msg.ProcessingDurationMS = procMS
		} else if totalMS, ok := payloadInt64(payloadMap["total_elapsed_ms"]); ok && totalMS > 0 {
			msg.ProcessingDurationMS = totalMS
		}
	case "message.created":
		if role == "user" {
			if content, ok := payloadMap["content"].(string); ok {
				msg.UserContent = content
			}
		}
	case "message.delta":
		if fullContent, ok := payloadMap["full_content"].(string); ok {
			msg.AssistantContent = fullContent
		} else if content, ok := payloadMap["content"].(string); ok && content != "" {
			msg.AssistantContent += content
		}
	case "chat.end", "request.complete":
		if finalContent := extractFinalAssistantContent(payloadMap); finalContent != "" {
			msg.AssistantContent = finalContent
		}
		if reasoningContent := extractReasoningContent(payloadMap); reasoningContent != "" {
			msg.ReasoningContent = reasoningContent
		}
		if msg.ProcessingDurationMS == 0 {
			if procMS, ok := payloadInt64(payloadMap["processing_elapsed_ms"]); ok && procMS > 0 {
				msg.ProcessingDurationMS = procMS
			}
		}
		if reasonMS, ok := payloadInt64(payloadMap["reasoning_elapsed_ms"]); ok && reasonMS > 0 {
			msg.ReasoningDurationMS = reasonMS
			msg.ReasoningAccumulatedMS = reasonMS
			msg.ReasoningCurrentPhaseMS = 0
		}
	case "reasoning.delta":
		if content, ok := payloadMap["content"].(string); ok && content != "" {
			msg.ReasoningContent += content
		} else if content, ok := payloadMap["reasoning_content"].(string); ok && content != "" {
			msg.ReasoningContent += content
		} else if text, ok := payloadMap["text"].(string); ok && text != "" {
			msg.ReasoningContent += text
		}
		if procMS, ok := payloadInt64(payloadMap["processing_elapsed_ms"]); ok && procMS > 0 {
			msg.ProcessingDurationMS = procMS
		} else if totalMS, ok := payloadInt64(payloadMap["total_elapsed_ms"]); ok && totalMS > 0 {
			msg.ProcessingDurationMS = totalMS
		}
		if reasonMS, ok := payloadInt64(payloadMap["reasoning_elapsed_ms"]); ok && reasonMS > 0 {
			msg.ReasoningDurationMS = reasonMS
			if reasonMS >= msg.ReasoningAccumulatedMS {
				msg.ReasoningCurrentPhaseMS = reasonMS - msg.ReasoningAccumulatedMS
			}
			AddDebugTrace("chat", "reasoning.snapshot", "Updated reasoning snapshot from reasoning elapsed", map[string]interface{}{
				"turn_id":                       turnID,
				"event_type":                    eventType,
				"payload_elapsed_ms":            payloadMap["elapsed_ms"],
				"payload_reasoning_elapsed_ms":  payloadMap["reasoning_elapsed_ms"],
				"payload_processing_elapsed_ms": payloadMap["processing_elapsed_ms"],
				"snapshot_processing_ms":        msg.ProcessingDurationMS,
				"snapshot_duration_ms":          msg.ReasoningDurationMS,
				"snapshot_accumulated_ms":       msg.ReasoningAccumulatedMS,
				"snapshot_current_phase_ms":     msg.ReasoningCurrentPhaseMS,
			})
			break
		}
		if elapsedMS, ok := payloadInt64(payloadMap["elapsed_ms"]); ok && elapsedMS > 0 {
			if elapsedMS > msg.ReasoningCurrentPhaseMS {
				msg.ReasoningCurrentPhaseMS = elapsedMS
			}
			msg.ReasoningDurationMS = msg.ReasoningAccumulatedMS + msg.ReasoningCurrentPhaseMS
			AddDebugTrace("chat", "reasoning.snapshot", "Updated reasoning snapshot from segment elapsed", map[string]interface{}{
				"turn_id":                       turnID,
				"event_type":                    eventType,
				"payload_elapsed_ms":            payloadMap["elapsed_ms"],
				"payload_processing_elapsed_ms": payloadMap["processing_elapsed_ms"],
				"snapshot_processing_ms":        msg.ProcessingDurationMS,
				"snapshot_duration_ms":          msg.ReasoningDurationMS,
				"snapshot_accumulated_ms":       msg.ReasoningAccumulatedMS,
				"snapshot_current_phase_ms":     msg.ReasoningCurrentPhaseMS,
			})
		}
	case "reasoning.end":
		if procMS, ok := payloadInt64(payloadMap["processing_elapsed_ms"]); ok && procMS > 0 {
			msg.ProcessingDurationMS = procMS
		} else if totalMS, ok := payloadInt64(payloadMap["total_elapsed_ms"]); ok && totalMS > 0 {
			msg.ProcessingDurationMS = totalMS
		}
		if reasonMS, ok := payloadInt64(payloadMap["reasoning_elapsed_ms"]); ok && reasonMS > 0 {
			msg.ReasoningDurationMS = reasonMS
			msg.ReasoningAccumulatedMS = reasonMS
			msg.ReasoningCurrentPhaseMS = 0
			AddDebugTrace("chat", "reasoning.snapshot", "Finalized reasoning snapshot from reasoning elapsed", map[string]interface{}{
				"turn_id":                       turnID,
				"event_type":                    eventType,
				"payload_elapsed_ms":            payloadMap["elapsed_ms"],
				"payload_reasoning_elapsed_ms":  payloadMap["reasoning_elapsed_ms"],
				"payload_processing_elapsed_ms": payloadMap["processing_elapsed_ms"],
				"snapshot_processing_ms":        msg.ProcessingDurationMS,
				"snapshot_duration_ms":          msg.ReasoningDurationMS,
				"snapshot_accumulated_ms":       msg.ReasoningAccumulatedMS,
				"snapshot_current_phase_ms":     msg.ReasoningCurrentPhaseMS,
			})
			break
		}
		if elapsedMS, ok := payloadInt64(payloadMap["elapsed_ms"]); ok && elapsedMS > 0 {
			if elapsedMS > msg.ReasoningCurrentPhaseMS {
				msg.ReasoningCurrentPhaseMS = elapsedMS
			}
		}
		msg.ReasoningAccumulatedMS += msg.ReasoningCurrentPhaseMS
		msg.ReasoningCurrentPhaseMS = 0
		msg.ReasoningDurationMS = msg.ReasoningAccumulatedMS
		AddDebugTrace("chat", "reasoning.snapshot", "Finalized reasoning snapshot from segment elapsed", map[string]interface{}{
			"turn_id":                       turnID,
			"event_type":                    eventType,
			"payload_elapsed_ms":            payloadMap["elapsed_ms"],
			"payload_processing_elapsed_ms": payloadMap["processing_elapsed_ms"],
			"snapshot_processing_ms":        msg.ProcessingDurationMS,
			"snapshot_duration_ms":          msg.ReasoningDurationMS,
			"snapshot_accumulated_ms":       msg.ReasoningAccumulatedMS,
			"snapshot_current_phase_ms":     msg.ReasoningCurrentPhaseMS,
		})
	}
}

func normalizeSavedTurnTemperature(temp float64) float64 {
	if temp < 0 {
		return 0
	}
	if temp > 2 {
		return 2
	}
	return temp
}

func parseSavedTurnTitleOptionsFromBody(r *http.Request) (savedTurnTitleOptions, error) {
	var opts savedTurnTitleOptions
	if r != nil {
		opts.UserID = r.Header.Get("X-User-ID")
	}
	if r == nil || r.Body == nil {
		return opts, nil
	}

	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		return opts, err
	}
	r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(rawBody))

	if len(bytes.TrimSpace(rawBody)) == 0 {
		return opts, nil
	}

	var payload struct {
		ModelID        string   `json:"model_id"`
		SecondaryModel string   `json:"secondary_model"`
		APIToken       string   `json:"api_token"`
		Temperature    *float64 `json:"temperature"`
		LLMMode        string   `json:"llm_mode"`
	}
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		return opts, nil
	}

	opts.ModelID = strings.TrimSpace(payload.ModelID)
	opts.SecondaryModel = strings.TrimSpace(payload.SecondaryModel)
	opts.APIToken = strings.TrimSpace(payload.APIToken)
	opts.LLMMode = strings.TrimSpace(payload.LLMMode)
	if payload.Temperature != nil {
		opts.Temperature = normalizeSavedTurnTemperature(*payload.Temperature)
	}
	return opts, nil
}

func parseSavedTurnTitleFromJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}

	candidates := []string{raw}
	if strings.HasPrefix(raw, "```") {
		raw = strings.TrimPrefix(raw, "```json")
		raw = strings.TrimPrefix(raw, "```JSON")
		raw = strings.TrimPrefix(raw, "```")
		raw = strings.TrimSuffix(raw, "```")
		raw = strings.TrimSpace(raw)
		candidates = append([]string{raw}, candidates...)
	}
	if match := regexp.MustCompile(`(?s)\{.*\}`).FindString(raw); match != "" && match != raw {
		candidates = append([]string{match}, candidates...)
	}

	for _, candidate := range candidates {
		var payload struct {
			Title string `json:"title"`
		}
		if err := json.Unmarshal([]byte(candidate), &payload); err == nil {
			title := strings.TrimSpace(payload.Title)
			if title != "" {
				return title
			}
		}
	}

	return ""
}

func compactToolResult(toolName, result string) string {
	result = strings.TrimSpace(result)
	if result == "" {
		return fmt.Sprintf("Tool Result (%s): [empty]\nUse this result to answer the user directly. Do not repeat the same tool call unless the user explicitly asked for a refresh.", toolName)
	}

	return fmt.Sprintf("Tool Result (%s):\n%s\n\nUse this result to answer the user directly. Do not repeat the same or near-identical tool call unless the user explicitly asked for a refresh.", toolName, compactText(result, 1200))
}

func extractExecuteCommandFromArgsJSON(argsJSON string) string {
	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(argsJSON), &payload); err != nil {
		return ""
	}
	command, _ := payload["command"].(string)
	return strings.TrimSpace(command)
}

func executeCommandBudgetFamily(command string) string {
	normalized := strings.ToLower(strings.TrimSpace(command))
	if normalized == "" {
		return ""
	}

	switch {
	case strings.Contains(normalized, "physmem"), strings.Contains(normalized, "vm_stat"), strings.Contains(normalized, "pages free"), strings.Contains(normalized, "pages active"), strings.Contains(normalized, "pages inactive"), strings.Contains(normalized, "rss"), strings.Contains(normalized, "memory_usage"):
		return "memory"
	case strings.Contains(normalized, "pwd"), strings.Contains(normalized, "cwd"), strings.Contains(normalized, "current directory"), strings.Contains(normalized, "current working directory"):
		return "path"
	case strings.Contains(normalized, "whoami"), strings.Contains(normalized, "id"):
		return "identity"
	case strings.Contains(normalized, "date"), strings.Contains(normalized, "time"):
		return "time"
	}

	fields := strings.Fields(normalized)
	if len(fields) == 0 {
		return normalized
	}
	return fields[0]
}

// getActiveCertPaths returns the paths to the active certificate and key pair.
func getActiveCertPaths(appDataDir string, certDomain string) (string, string, bool) {
	certDir := filepath.Join(appDataDir, certDirName)
	candidates := []struct {
		cert     string
		key      string
		specific bool
	}{
		{filepath.Join(certDir, certDomain+".crt"), filepath.Join(certDir, certDomain+".key"), true},
		{filepath.Join(certDir, certDomain+".pem"), filepath.Join(certDir, certDomain+".key"), true},
		{filepath.Join(appDataDir, certDomain+".crt"), filepath.Join(appDataDir, certDomain+".key"), true},
		{filepath.Join(appDataDir, certDomain+".pem"), filepath.Join(appDataDir, certDomain+".key"), true},
		{filepath.Join(certDir, "cert.pem"), filepath.Join(certDir, "key.pem"), false},
		{filepath.Join(appDataDir, "cert.pem"), filepath.Join(appDataDir, "key.pem"), false},
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate.cert); err == nil {
			if _, err := os.Stat(candidate.key); err == nil {
				return candidate.cert, candidate.key, candidate.specific
			}
		}
	}
	return filepath.Join(certDir, "cert.pem"), filepath.Join(certDir, "key.pem"), false
}

// ensureSelfSignedCert check if certificate and key exist in AppDataDir, if not create them.
func ensureSelfSignedCert(appDataDir string, certDomain string) (string, string, error) {
	certPath, keyPath, isDomainSpecific := getActiveCertPaths(appDataDir, certDomain)

	// If we have a domain-specific cert, we use it.
	// Unless we are forcing regeneration via a direct call (GenerateCertificate).
	if isDomainSpecific {
		// Validating existing certificate CN
		certData, err := os.ReadFile(certPath)
		if err == nil {
			block, _ := pem.Decode(certData)
			if block != nil && block.Type == "CERTIFICATE" {
				cert, err := x509.ParseCertificate(block.Bytes)
				if err == nil {
					if cert.Subject.CommonName == certDomain {
						// Found valid domain cert, return it.
						return certPath, keyPath, nil
					}
				}
			}
		}
	}

	// Default/Fallback names if not domain specific
	if certPath == filepath.Join(appDataDir, certDirName, "cert.pem") || certPath == filepath.Join(appDataDir, "cert.pem") {
		certPath = filepath.Join(appDataDir, certDirName, certDomain+".crt")
		keyPath = filepath.Join(appDataDir, certDirName, certDomain+".key")
	}
	if err := os.MkdirAll(filepath.Dir(certPath), 0755); err != nil {
		return "", "", fmt.Errorf("failed to create cert directory: %v", err)
	}

	log.Printf("[HTTPS] Generating self-signed certificate for %s...", certDomain)

	// Generate a new private key
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", fmt.Errorf("failed to generate private key: %v", err)
	}

	// Create a certificate template
	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour) // 1 year validity

	serialNumberLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialNumberLimit)
	if err != nil {
		return "", "", fmt.Errorf("failed to generate serial number: %v", err)
	}

	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			Organization: []string{"DINKI'ssTyle Local LLM Gateway"},
			CommonName:   certDomain,
		},
		NotBefore: notBefore,
		NotAfter:  notAfter,

		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	// Add local IP and localhost to SANs (match server.go/Make_Cert.py)
	template.IPAddresses = append(template.IPAddresses, net.ParseIP("127.0.0.1"), net.ParseIP("::1"))
	template.DNSNames = append(template.DNSNames, "localhost")
	if certDomain != "localhost" && certDomain != "127.0.0.1" {
		template.DNSNames = append(template.DNSNames, certDomain)
	}

	// Create the certificate
	derBytes, err := x509.CreateCertificate(rand.Reader, &template, &template, priv.Public(), priv)
	if err != nil {
		return "", "", fmt.Errorf("failed to create certificate: %v", err)
	}

	// Write PEM cert
	certOut, err := os.Create(certPath)
	if err != nil {
		return "", "", fmt.Errorf("failed to open cert for writing: %v", err)
	}
	if err := pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: derBytes}); err != nil {
		return "", "", fmt.Errorf("failed to write data to cert: %v", err)
	}
	certOut.Close()

	// Write PEM key (PKCS#8 style to match Make_Cert.py)
	keyOut, err := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return "", "", fmt.Errorf("failed to open key for writing: %v", err)
	}
	privBytes, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", "", fmt.Errorf("unable to marshal private key: %v", err)
	}
	if err := pem.Encode(keyOut, &pem.Block{Type: "PRIVATE KEY", Bytes: privBytes}); err != nil {
		return "", "", fmt.Errorf("failed to write data to key: %v", err)
	}
	keyOut.Close()

	// Write DER cert (Android-friendly, matching Make_Cert.py)
	derPath := strings.TrimSuffix(certPath, filepath.Ext(certPath)) + ".der.crt"
	os.WriteFile(derPath, derBytes, 0644)

	log.Printf("[HTTPS] Certificate generated at %s (and .der.crt)", certPath)
	return certPath, keyPath, nil
}

// preloadUserMemory has been removed as it was part of the legacy file-based memory system.
// System context is now managed exclusively through the new SQLite Agentic RAG system and tools.

// callLLMInternal makes a background request to the LLM for summary/validation
func callLLMInternal(ctx context.Context, prompt string, opts savedTurnTitleOptions) string {
	if globalApp == nil || (strings.TrimSpace(globalApp.llmEndpoint) == "" && len(globalApp.GetLLMConnections()) == 0) {
		AddDebugTrace("saved-turn-title", "llm.skipped", "Skipped title generation request because no LLM endpoints are configured", nil)
		return ""
	}

	endpoint := strings.TrimRight(globalApp.llmEndpoint, "/")
	endpoint = strings.TrimSuffix(endpoint, "/v1")

	modelID := strings.TrimSpace(opts.SecondaryModel)
	if modelID == "" {
		modelID = strings.TrimSpace(opts.ModelID)
	}
	if modelID == "" {
		modelID = "local-model"
	}

	llmMode := strings.TrimSpace(opts.LLMMode)
	if llmMode == "" {
		llmMode = strings.TrimSpace(globalApp.llmMode)
	}
	if llmMode == "" {
		llmMode = "standard"
	}

	titleToken := strings.TrimSpace(opts.APIToken)
	if titleToken == "" {
		titleToken = globalApp.llmApiToken
	}
	connectionID, rawModel, routeErr := splitRoutedModel(modelID)
	if routeErr != nil {
		return ""
	}
	if connectionID != "" {
		connection, err := globalApp.resolveLLMConnection(connectionID, opts.UserID, globalApp.authMgr)
		if err != nil {
			return ""
		}
		endpoint = connection.Endpoint
		titleToken = connection.APIKey
		llmMode = connection.Mode
		modelID = rawModel
	} else if strings.TrimSpace(endpoint) == "" {
		if connection, ok := globalApp.resolveFallbackConnection(opts.UserID, llmMode, globalApp.authMgr); ok {
			endpoint = connection.Endpoint
			titleToken = connection.APIKey
			llmMode = connection.Mode
		} else {
			return ""
		}
	}
	systemPrompt := "You are a master at writing concise saved-chat titles. Return only valid JSON in the form {\"title\":\"...\"}. No markdown fences. No explanations."
	var (
		reqURL  string
		payload map[string]interface{}
	)
	if llmMode == "stateful" {
		reqURL = fmt.Sprintf("%s/api/v1/chat", endpoint)
		payload = map[string]interface{}{
			"model":         modelID,
			"temperature":   normalizeSavedTurnTemperature(opts.Temperature),
			"stream":        true,
			"system_prompt": systemPrompt,
			"input":         prompt,
		}
	} else {
		if llmMode == "anthropic" {
			reqURL = fmt.Sprintf("%s/v1/messages", endpoint)
		} else {
			reqURL = fmt.Sprintf("%s/v1/chat/completions", endpoint)
		}
		payload = map[string]interface{}{
			"model":       modelID,
			"temperature": normalizeSavedTurnTemperature(opts.Temperature),
			"max_tokens":  120,
			"messages": []map[string]interface{}{
				{"role": "system", "content": systemPrompt},
				{"role": "user", "content": prompt},
			},
			"stream": true,
		}
	}

	AddDebugTrace("saved-turn-title", "llm.request", "Prepared saved turn title LLM request", map[string]interface{}{
		"model":       modelID,
		"mode":        llmMode,
		"temperature": normalizeSavedTurnTemperature(opts.Temperature),
		"endpoint":    reqURL,
		"has_api_key": strings.TrimSpace(titleToken) != "",
		"__payload":   payload,
	})

	jsonPayload, err := chatharness.MarshalUpstreamBody(payload, llmMode)
	if err != nil {
		return ""
	}
	if ctx == nil {
		ctx = context.Background()
	}

	req, err := http.NewRequestWithContext(ctx, "POST", reqURL, bytes.NewBuffer(jsonPayload))
	if err != nil {
		AddDebugTrace("saved-turn-title", "llm.error", "Failed to build title request", map[string]interface{}{
			"error": err,
		})
		return ""
	}

	req.Header.Set("Content-Type", "application/json")
	applyLLMAuthHeaders(req, llmMode, titleToken, connectionID == "")

	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		AddDebugTrace("saved-turn-title", "llm.error", "Title request failed", map[string]interface{}{
			"error": err,
		})
		recordLLMIncident(mcp.LLMIncident{
			ModelID:     modelID,
			LLMMode:     llmMode,
			Scope:       "aux.saved_turn_title",
			FailureKind: "http_error",
			ErrorDetail: err.Error(),
		})
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		recordLLMIncident(mcp.LLMIncident{
			ModelID:     modelID,
			LLMMode:     llmMode,
			Scope:       "aux.saved_turn_title",
			FailureKind: "http_error",
			HTTPStatus:  resp.StatusCode,
			ErrorDetail: compactText(string(bodyBytes), 300),
		})
		AddDebugTrace("saved-turn-title", "llm.error", "Title request returned non-OK status", map[string]interface{}{
			"status_code": resp.StatusCode,
			"__payload":   string(bodyBytes),
		})
		return ""
	}

	var (
		contentBuilder  strings.Builder
		lastChunk       map[string]interface{}
		titleTranslator *chatharness.AnthropicStreamTranslator
		currentEvent    string
	)
	if llmMode == "anthropic" {
		titleTranslator = chatharness.NewAnthropicStreamTranslator()
	}
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "event: ") {
			currentEvent = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
			continue
		}
		if line == "" || !strings.HasPrefix(line, "data: ") {
			continue
		}
		dataStr := strings.TrimPrefix(line, "data: ")
		if titleTranslator != nil {
			translated, done, transErr := titleTranslator.TranslateEvent(currentEvent, dataStr)
			currentEvent = ""
			if transErr != nil {
				break
			}
			for _, openAIJSON := range translated {
				var chunk map[string]interface{}
				if err := json.Unmarshal([]byte(openAIJSON), &chunk); err != nil {
					continue
				}
				lastChunk = chunk
				if choices, ok := chunk["choices"].([]interface{}); ok && len(choices) > 0 {
					if choice, ok := choices[0].(map[string]interface{}); ok {
						if delta, ok := choice["delta"].(map[string]interface{}); ok {
							if content, ok := delta["content"].(string); ok && content != "" {
								contentBuilder.WriteString(content)
							}
						}
					}
				}
			}
			if done {
				break
			}
			continue
		}
		if dataStr == "[DONE]" {
			break
		}

		var chunk map[string]interface{}
		if err := json.Unmarshal([]byte(dataStr), &chunk); err != nil {
			continue
		}
		lastChunk = chunk

		if msgType, ok := chunk["type"].(string); ok && msgType == "message.delta" {
			if content, ok := chunk["content"].(string); ok && content != "" {
				contentBuilder.WriteString(content)
			}
			continue
		}

		if choices, ok := chunk["choices"].([]interface{}); ok && len(choices) > 0 {
			if choice, ok := choices[0].(map[string]interface{}); ok {
				if delta, ok := choice["delta"].(map[string]interface{}); ok {
					if content, ok := delta["content"].(string); ok && content != "" {
						contentBuilder.WriteString(content)
					}
				} else if msg, ok := choice["message"].(map[string]interface{}); ok {
					if content, ok := msg["content"].(string); ok && content != "" {
						contentBuilder.WriteString(content)
					}
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		AddDebugTrace("saved-turn-title", "llm.error", "Failed while reading title stream", map[string]interface{}{
			"error": err,
		})
		return ""
	}

	rawContent := strings.TrimSpace(contentBuilder.String())
	AddDebugTrace("saved-turn-title", "llm.response", "Received saved turn title LLM response", map[string]interface{}{
		"model":       modelID,
		"mode":        llmMode,
		"content":     compactText(rawContent, 220),
		"content_len": len([]rune(rawContent)),
		"__payload":   lastChunk,
	})
	if rawContent != "" {
		return rawContent
	}

	AddDebugTrace("saved-turn-title", "llm.empty", "Title response did not contain assistant content", map[string]interface{}{
		"model": modelID,
		"mode":  llmMode,
	})
	return ""
}

func savedTurnTitleTaskKey(userID string, turnID int64) string {
	return fmt.Sprintf("%s:%d", strings.TrimSpace(userID), turnID)
}

func isSavedTurnTitleProcessing(userID string, turnID int64) bool {
	_, ok := savedTurnTitleTasks.Load(savedTurnTitleTaskKey(userID, turnID))
	return ok
}

func markSavedTurnEntriesProcessing(userID string, entries []mcp.SavedTurnEntry) []mcp.SavedTurnEntry {
	for i := range entries {
		entries[i].Processing = isSavedTurnTitleProcessing(userID, entries[i].ID)
	}
	return entries
}

func startSavedTurnTitleTask(userID string, turnID int64, fn func(ctx context.Context)) bool {
	key := savedTurnTitleTaskKey(userID, turnID)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	task := &savedTurnTitleTask{cancel: cancel}
	if _, loaded := savedTurnTitleTasks.LoadOrStore(key, task); loaded {
		cancel()
		return false
	}

	go func() {
		defer func() {
			cancel()
			savedTurnTitleTasks.Delete(key)
		}()
		fn(ctx)
	}()
	return true
}

func cancelSavedTurnTitleTask(userID string, turnID int64) bool {
	value, ok := savedTurnTitleTasks.Load(savedTurnTitleTaskKey(userID, turnID))
	if !ok {
		return false
	}
	task, ok := value.(*savedTurnTitleTask)
	if !ok || task == nil || task.cancel == nil {
		return false
	}
	task.cancel()
	return true
}

func savedTurnQueuedStatus(started bool) string {
	if started {
		return "processing"
	}
	return "noop"
}

func recordSavedTurnAutoTitleFailure(userID string, turnID int64, reason string, extra map[string]interface{}) {
	failures, err := mcp.IncrementSavedTurnAutoTitleFailures(userID, turnID)
	if err != nil {
		log.Printf("[saved-turn-title] Failed to increment auto title failure for %s turn %d: %v", userID, turnID, err)
		AddDebugTrace("saved-turn-title", "db.error", "Failed to increment automatic title failure count", map[string]interface{}{
			"user_id": userID,
			"turn_id": turnID,
			"reason":  reason,
			"error":   err,
		})
		return
	}

	details := map[string]interface{}{
		"user_id":       userID,
		"turn_id":       turnID,
		"reason":        reason,
		"failure_count": failures,
		"auto_disabled": failures >= 3,
	}
	for key, value := range extra {
		details[key] = value
	}

	stage := "retry.scheduled"
	message := "Automatic saved turn title retry remains enabled"
	if failures >= 3 {
		stage = "retry.disabled"
		message = "Disabled automatic saved turn title retries after repeated failures"
	}
	AddDebugTrace("saved-turn-title", stage, message, details)
}

type ServerTTSConfig struct {
	Engine       string  `json:"engine"`
	VoiceStyle   string  `json:"voiceStyle"`
	Speed        float32 `json:"speed"`
	Threads      int     `json:"threads"`
	LibraVoice   string  `json:"libraVoice,omitempty"`
	LibraStyle   string  `json:"libraStyle,omitempty"`
	LibraPace    string  `json:"libraPace,omitempty"`
	PhononVoice  string  `json:"phononVoice,omitempty"`
	PhononDevice string  `json:"phononDevice,omitempty"`
	OSVoiceURI   string  `json:"osVoiceURI,omitempty"`
	OSVoiceName  string  `json:"osVoiceName,omitempty"`
	OSVoiceLang  string  `json:"osVoiceLang,omitempty"`
	OSRate       float32 `json:"osRate,omitempty"`
	OSPitch      float32 `json:"osPitch,omitempty"`
}

// createServerMux creates the HTTP handler mux for the server
func createServerMux(app *App, authMgr *AuthManager) *http.ServeMux {
	globalApp = app // Initialize the global instance for all handlers
	mux := http.NewServeMux()

	// Public endpoints (no auth required)
	mux.HandleFunc("/api/login", handleLogin(authMgr))
	mux.HandleFunc("/api/logout", handleLogout(authMgr))
	mux.HandleFunc("/api/logout-all-sessions", AuthMiddleware(authMgr, handleLogoutAllSessions(authMgr)))
	mux.HandleFunc("/api/auth/check", handleAuthCheck(authMgr))
	mux.HandleFunc("/api/health/live", handleServerLiveness)
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(app.CheckHealth())
	})

	// Protected API endpoints
	mux.HandleFunc("/api/chat", AuthMiddleware(authMgr, func(w http.ResponseWriter, r *http.Request) {
		handleChat(w, r, app, authMgr)
	}))
	mux.HandleFunc("/api/chat-session/current", AuthMiddleware(authMgr, handleCurrentChatSession()))
	mux.HandleFunc("/api/chat-session/events", AuthMiddleware(authMgr, handleChatSessionEvents()))
	mux.HandleFunc("/api/chat-session/events/stream", AuthMiddleware(authMgr, handleChatSessionEventsStream()))
	mux.HandleFunc("/api/chat-session/stop", AuthMiddleware(authMgr, handleStopCurrentChat()))
	mux.HandleFunc("/api/chat-session/clear", AuthMiddleware(authMgr, handleClearCurrentChat()))
	mux.HandleFunc("/api/chat-attachments/", AuthMiddleware(authMgr, handleChatAttachment()))
	mux.HandleFunc("/api/chat-media/", AuthMiddleware(authMgr, handleChatMedia()))
	mux.HandleFunc("/api/computer/screenshots/", AuthMiddleware(authMgr, handleComputerScreenshot()))
	mux.HandleFunc("/api/computer/confirm", AuthMiddleware(authMgr, handleComputerConfirm()))
	mux.HandleFunc("/api/computer/control", AuthMiddleware(authMgr, handleComputerControl()))
	mux.HandleFunc("/api/tts", AuthMiddleware(authMgr, handleTTS))
	mux.HandleFunc("/api/tts/on-device/status", AuthMiddleware(authMgr, handleOnDeviceTTSStatus(app)))
	mux.HandleFunc("/api/tts/on-device/assets/", AuthMiddleware(authMgr, handleOnDeviceTTSAsset()))
	mux.HandleFunc("/__tts-model/supertonic-3/", handleOnDeviceTTSAsset())
	mux.HandleFunc("/api/tts/phonon/status", AuthMiddleware(authMgr, handlePhononTTSStatus()))
	mux.HandleFunc("/api/tts/phonon/assets/", AuthMiddleware(authMgr, handlePhononTTSAsset()))
	mux.HandleFunc("/__tts-model/phonon/", handlePhononTTSAsset())
	mux.HandleFunc("/api/apple/status", AuthMiddleware(authMgr, handleAppleStatus()))
	mux.HandleFunc("/api/stt/apple/prepare", AuthMiddleware(authMgr, handleAppleOperation("sttPrepare")))
	mux.HandleFunc("/api/stt/apple/stop", AuthMiddleware(authMgr, handleAppleOperation("sttStop")))
	mux.HandleFunc("/api/translate/apple", AuthMiddleware(authMgr, handleAppleOperation("translate")))
	mux.HandleFunc("/api/translate/apple/prepare", AuthMiddleware(authMgr, handleAppleOperation("translationPrepare")))
	mux.HandleFunc("/api/translate/chrome", AuthMiddleware(authMgr, handleChromeTranslation(chromeTranslation, false)))
	mux.HandleFunc("/api/translate/chrome/prepare", AuthMiddleware(authMgr, handleChromeTranslation(chromeTranslation, true)))
	mux.HandleFunc("/api/glasses/hint-events", AuthMiddleware(authMgr, handleGlassesHintEvents()))
	mux.HandleFunc("/api/glasses/hint-decision", AuthMiddleware(authMgr, handleGlassesHintDecision(authMgr)))
	mux.HandleFunc("/api/glasses/hint-compare", AuthMiddleware(authMgr, handleGlassesHintCompare(authMgr)))
	mux.HandleFunc("/api/stt/chrome/stop", AuthMiddleware(authMgr, handleChromeSpeechStop()))
	mux.HandleFunc("/api/stt/chrome/prepare", AuthMiddleware(authMgr, handleChromeSpeechPrepare()))
	mux.HandleFunc("/api/stt/status", AuthMiddleware(authMgr, handleSTTStatus(app)))
	mux.HandleFunc("/api/stt/kws/ws", handleSTTKeywordWS(authMgr))
	mux.HandleFunc("/api/stt/transcribe", AuthMiddleware(authMgr, handleSTTTranscribe(app)))
	mux.HandleFunc("/api/files/extract", AuthMiddleware(authMgr, handleFileExtract()))
	mux.HandleFunc("/api/stt/preview", AuthMiddleware(authMgr, handleSTTPreview(app)))
	mux.HandleFunc("/api/stt/warmup", AuthMiddleware(authMgr, handleSTTWarmup()))
	mux.HandleFunc("/api/stt/transcripts", AuthMiddleware(authMgr, handleSTTTranscripts()))
	mux.HandleFunc("/api/stt/transcript-days", AuthMiddleware(authMgr, handleSTTTranscriptDays()))
	mux.HandleFunc("/api/last-session", AuthMiddleware(authMgr, handleLastSession()))
	mux.HandleFunc("/api/saved-turns", AuthMiddleware(authMgr, handleSavedTurns()))
	mux.HandleFunc("/api/saved-turns/title-refresh", AuthMiddleware(authMgr, handleSavedTurnTitleRefresh()))
	mux.HandleFunc("/api/push/vapid-public-key", AuthMiddleware(authMgr, handlePushVAPIDPublicKey(app)))
	mux.HandleFunc("/api/push/subscribe", AuthMiddleware(authMgr, handlePushSubscribe(app)))
	mux.HandleFunc("/api/push/unsubscribe", AuthMiddleware(authMgr, handlePushUnsubscribe(app)))
	mux.HandleFunc("/api/push/status", AuthMiddleware(authMgr, handlePushStatus(app)))
	mux.HandleFunc("/api/push/test", AuthMiddleware(authMgr, handlePushTest(app)))
	mux.HandleFunc("/api/timers", AuthMiddleware(authMgr, handleTimersCollection(app)))
	mux.HandleFunc("/api/timers/", AuthMiddleware(authMgr, handleTimerItem(app)))

	// Certificate Download Endpoint
	mux.HandleFunc("/api/cert/download", func(w http.ResponseWriter, r *http.Request) {
		certPath, _, _ := getActiveCertPaths(GetAppDataDir(), app.GetCertDomain())
		if _, err := os.Stat(certPath); os.IsNotExist(err) {
			http.Error(w, "Certificate not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filepath.Base(certPath)))
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		http.ServeFile(w, r, certPath)
	})

	mux.HandleFunc("/api/config", AuthMiddleware(authMgr, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var newCfg struct {
				ApiEndpoint         string                `json:"api_endpoint"`
				ApiToken            *string               `json:"api_token"`
				SecondaryModel      *string               `json:"secondary_model"`
				LLMMode             string                `json:"llm_mode"`
				ContextStrategy     *string               `json:"context_strategy"`
				EnableTools         *bool                 `json:"enable_tools"`
				EnableMemory        *bool                 `json:"enable_memory"`
				StatefulTurnLimit   *int                  `json:"stateful_turn_limit"`
				StatefulCharBudget  *int                  `json:"stateful_char_budget"`
				StatefulTokenBudget *int                  `json:"stateful_token_budget"`
				EmbeddingConfig     *EmbeddingModelConfig `json:"embedding_config"`
			}
			if err := json.NewDecoder(r.Body).Decode(&newCfg); err == nil {
				enableToolsUpdate := newCfg.EnableTools
				// Check for authenticated user
				userID := r.Header.Get("X-User-ID")
				var user *User
				if userID != "" {
					authMgr.mu.Lock()
					user = authMgr.users[userID]
					authMgr.mu.Unlock()
				}

				if user != nil {
					// User-specific save
					updated := false
					if newCfg.ApiEndpoint != "" {
						cleanEndpoint := strings.TrimSuffix(strings.TrimSpace(newCfg.ApiEndpoint), "/")
						cleanEndpoint = strings.TrimSuffix(cleanEndpoint, "/v1")
						user.Settings.ApiEndpoint = &cleanEndpoint
						updated = true
					}
					if newCfg.ApiToken != nil {
						token := strings.TrimSpace(*newCfg.ApiToken)
						if strings.HasPrefix(strings.ToLower(token), "bearer ") {
							token = strings.TrimSpace(token[7:])
						}
						user.Settings.ApiToken = &token
						updated = true
					}
					if newCfg.SecondaryModel != nil {
						model := strings.TrimSpace(*newCfg.SecondaryModel)
						user.Settings.SecondaryModel = &model
						updated = true
					}
					if newCfg.LLMMode != "" {
						user.Settings.LLMMode = &newCfg.LLMMode
						updated = true
					}
					if newCfg.ContextStrategy != nil {
						value := normalizeContextStrategyForMode(newCfg.LLMMode, *newCfg.ContextStrategy)
						if newCfg.LLMMode == "" && user.Settings.LLMMode != nil {
							value = normalizeContextStrategyForMode(*user.Settings.LLMMode, *newCfg.ContextStrategy)
						}
						user.Settings.ContextStrategy = &value
						updated = true
					}
					if enableToolsUpdate != nil {
						user.Settings.EnableTools = enableToolsUpdate
						updated = true
					}
					if newCfg.EnableMemory != nil {
						user.Settings.EnableMemory = newCfg.EnableMemory
						updated = true
					}
					if newCfg.StatefulTurnLimit != nil {
						value := *newCfg.StatefulTurnLimit
						if value < 1 {
							value = 1
						}
						user.Settings.StatefulTurnLimit = &value
						updated = true
					}
					if newCfg.StatefulCharBudget != nil {
						value := *newCfg.StatefulCharBudget
						if value < 1000 {
							value = 1000
						}
						user.Settings.StatefulCharBudget = &value
						updated = true
					}
					if newCfg.StatefulTokenBudget != nil {
						value := *newCfg.StatefulTokenBudget
						if value < 1000 {
							value = 1000
						}
						user.Settings.StatefulTokenBudget = &value
						updated = true
					}
					if newCfg.EmbeddingConfig != nil {
						if user.Settings.EmbeddingConfig == nil {
							user.Settings.EmbeddingConfig = &EmbeddingModelConfig{}
						}
						normalized := normalizeEmbeddingConfig(*newCfg.EmbeddingConfig)
						normalized.UseJevDecisions = currentEmbeddingModelConfig().UseJevDecisions
						*user.Settings.EmbeddingConfig = normalized
						updated = true
					}

					if updated {
						if err := authMgr.SaveUsers(); err != nil {
							log.Printf("[handleConfig] Failed to save user settings: %v", err)
						} else {
							log.Printf("[handleConfig] Saved settings for user %s", userID)
						}
					}
				} else {
					// Global config save (Admin or fallback) - Only if no user context or explicitly desired?
					// For now, keeping legacy behavior for unauthenticated or admin might be confusing.
					// Let's assume if X-User-ID is missing (local mode) we save global.
					// If X-User-ID is present, we ONLY save to user.
					if userID == "" {
						if newCfg.ApiEndpoint != "" {
							cleanEndpoint := strings.TrimSuffix(strings.TrimSpace(newCfg.ApiEndpoint), "/")
							cleanEndpoint = strings.TrimSuffix(cleanEndpoint, "/v1")
							app.SetLLMEndpoint(cleanEndpoint)
						}
						if newCfg.ApiToken != nil {
							token := strings.TrimSpace(*newCfg.ApiToken)
							if strings.HasPrefix(strings.ToLower(token), "bearer ") {
								token = strings.TrimSpace(token[7:])
							}
							app.SetLLMApiToken(token)
						}
						if newCfg.LLMMode != "" {
							app.SetLLMMode(newCfg.LLMMode)
						}
						if enableToolsUpdate != nil {
							app.SetEnableTools(*enableToolsUpdate)
						}
						if newCfg.EnableMemory != nil {
							// Global memory toggle is removed, handled per-user
						}
						if newCfg.EmbeddingConfig != nil {
							if err := app.SetEmbeddingModelConfig(*newCfg.EmbeddingConfig); err != nil {
								http.Error(w, err.Error(), http.StatusBadRequest)
								return
							}
						}
					}
				}
			}
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")

		// Prepare response (Merge global + user)
		resp := map[string]interface{}{
			"llm_endpoint":          app.llmEndpoint,
			"llm_mode":              app.llmMode,
			"server_os":             currentServerOS(),
			"context_strategy":      defaultContextStrategyForMode(app.llmMode),
			"secondary_model":       "",
			"enable_tts":            app.enableTTS,
			"enable_tools":          app.enableTools,
			"enable_memory":         false, // Global default is false, overridden by user settings below
			"stateful_turn_limit":   8,
			"stateful_char_budget":  32000,
			"stateful_token_budget": 30000,
			"tts_config":            ttsConfig,
			"embedding_config":      currentEmbeddingModelConfig(),
			"has_token":             app.llmApiToken != "",
		}

		// Overlay User Settings
		userID := r.Header.Get("X-User-ID")
		if userID != "" {
			authMgr.mu.RLock()
			user := authMgr.users[userID]
			authMgr.mu.RUnlock()

			if user != nil {
				if user.Settings.LLMMode != nil {
					resp["llm_mode"] = *user.Settings.LLMMode
					resp["context_strategy"] = defaultContextStrategyForMode(*user.Settings.LLMMode)
				}
				if user.Settings.ContextStrategy != nil {
					modeValue, _ := resp["llm_mode"].(string)
					resp["context_strategy"] = normalizeContextStrategyForMode(modeValue, *user.Settings.ContextStrategy)
				}
				if user.Settings.SecondaryModel != nil {
					resp["secondary_model"] = *user.Settings.SecondaryModel
				}
				if user.Settings.EnableTools != nil {
					resp["enable_tools"] = *user.Settings.EnableTools
				}
				if user.Settings.EnableMemory != nil {
					resp["enable_memory"] = *user.Settings.EnableMemory
				}
				if user.Settings.StatefulTurnLimit != nil {
					resp["stateful_turn_limit"] = *user.Settings.StatefulTurnLimit
				}
				if user.Settings.StatefulCharBudget != nil {
					resp["stateful_char_budget"] = *user.Settings.StatefulCharBudget
				}
				if user.Settings.StatefulTokenBudget != nil {
					resp["stateful_token_budget"] = *user.Settings.StatefulTokenBudget
				}
				if user.Settings.EmbeddingConfig != nil {
					userEmbeddingCfg := *user.Settings.EmbeddingConfig
					userEmbeddingCfg.ModelID = currentEmbeddingModelConfig().ModelID
					userEmbeddingCfg.Provider = currentEmbeddingModelConfig().Provider
					userEmbeddingCfg.UseJevDecisions = currentEmbeddingModelConfig().UseJevDecisions
					resp["embedding_config"] = userEmbeddingCfg
				}
				if user.Settings.ApiToken != nil && *user.Settings.ApiToken != "" {
					resp["has_token"] = true
				}
				// Note: We don't return the actul token for security, just has_token status
				// If the user wants to clear it, they send empty string.
				// But we assume if they set it, they know it.
			}
		}

		json.NewEncoder(w).Encode(resp)
	}))
	mux.HandleFunc("/api/skills", AuthMiddleware(authMgr, handleSkillCatalog))
	mux.HandleFunc("/api/tts/styles", AuthMiddleware(authMgr, handleTTSStyles))
	mux.HandleFunc("/v1/models", AuthMiddleware(authMgr, handleOpenAIModels(app, authMgr)))
	mux.HandleFunc("/v1/chat/completions", AuthMiddleware(authMgr, func(w http.ResponseWriter, r *http.Request) {
		// Pass authMgr to allow user settings lookup
		handleChat(w, r, app, authMgr)
	}))
	mux.HandleFunc("/api/v1/chat", AuthMiddleware(authMgr, func(w http.ResponseWriter, r *http.Request) {
		handleChat(w, r, app, authMgr)
	}))
	mux.HandleFunc("/api/models", AuthMiddleware(authMgr, func(w http.ResponseWriter, r *http.Request) {
		handleModels(w, r, app, authMgr)
	}))
	mux.HandleFunc("/api/models/ensure", AuthMiddleware(authMgr, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodOptions {
			http.Error(w, "Method not allowed", 405)
			return
		}
		handleModels(w, r, app, authMgr)
	}))
	mux.HandleFunc("/api/models/unload", AuthMiddleware(authMgr, func(w http.ResponseWriter, r *http.Request) {
		handleModelUnload(w, r, app, authMgr)
	}))
	mux.HandleFunc("/api/prompts", AuthMiddleware(authMgr, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(app.GetSystemPrompts())
	}))

	// Admin-only endpoints
	mux.HandleFunc("/api/users", AdminMiddleware(authMgr, handleUsers(authMgr)))
	mux.HandleFunc("/api/users/add", AdminMiddleware(authMgr, handleAddUser(authMgr)))
	mux.HandleFunc("/api/users/delete", AdminMiddleware(authMgr, handleDeleteUser(authMgr)))
	mux.HandleFunc("/api/debug/llm-incidents", AdminMiddleware(authMgr, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		limit := 50
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				limit = parsed
			}
		}
		modelID := strings.TrimSpace(r.URL.Query().Get("model"))
		summary, _ := mcp.GetModelFailureSummary(limit)
		incidents, _ := mcp.ListLLMIncidents(modelID, limit)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"summary":   summary,
			"incidents": incidents,
		})
	}))

	// Even Realities Plugin endpoint
	pluginDir := filepath.Join(".", "plugins", "even-realities")
	if pathExists(pluginDir) {
		mux.Handle("/plugins/even-realities/", http.StripPrefix("/plugins/even-realities/", http.FileServer(http.Dir(pluginDir))))
	}

	// Static file server for frontend (embedded)
	frontendFS, err := fs.Sub(app.assets, "frontend")
	if err != nil {
		log.Fatal("Failed to get frontend FS:", err)
	}
	_ = mime.AddExtensionType(".mjs", "application/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".wasm", "application/wasm")
	webFS := http.FileServer(http.FS(frontendFS))

	// Serve web.html at root (Chat UI for web)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// App entrypoints have stable filenames; always revalidate after a dev rebuild.
		if r.URL.Path == "/" || r.URL.Path == "/index.html" || r.URL.Path == "/web.html" || strings.HasPrefix(r.URL.Path, "/app") {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			// Serve web.html from embedded FS
			f, err := frontendFS.Open("web.html")
			if err != nil {
				http.Error(w, "web.html not found", http.StatusInternalServerError)
				return
			}
			defer f.Close()

			stat, _ := f.Stat()
			http.ServeContent(w, r, "web.html", stat.ModTime(), f.(io.ReadSeeker))
			return
		}
		switch strings.ToLower(filepath.Ext(r.URL.Path)) {
		case ".mjs", ".js":
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		case ".wasm":
			w.Header().Set("Content-Type", "application/wasm")
		}
		webFS.ServeHTTP(w, r)
	})

	return mux
}

// handleLogin processes login requests
func handleLogin(am *AuthManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req struct {
			ID         string `json:"id"`
			Password   string `json:"password"`
			RememberMe bool   `json:"remember_me"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		token, err := am.Authenticate(req.ID, req.Password, req.RememberMe, r.UserAgent(), getClientAddress(r))
		if err != nil || token == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]string{"error": "Invalid credentials"})
			return
		}

		// Set session cookie
		maxAge := 0
		if req.RememberMe {
			maxAge = 86400 * 30 // 30 days
		}

		http.SetCookie(w, &http.Cookie{
			Name:     "session",
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   r.TLS != nil,
			MaxAge:   maxAge,
		})

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"status": "ok",
			"token":  token,
		})
	}
}

// handleLogout processes logout requests
func handleLogout(am *AuthManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if token := extractSessionTokenFromRequest(r); token != "" {
			if user, valid := am.ValidateSession(token); valid && user != nil {
				computerScreenshots.PurgeUser(user.ID)
				chatMedia.PurgeUser(user.ID)
			}
			am.InvalidateSession(token)
		}

		http.SetCookie(w, &http.Cookie{
			Name:     "session",
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   r.TLS != nil,
		})

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

func handleLogoutAllSessions(am *AuthManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		if err := am.InvalidateAllSessionsForUser(userID); err != nil {
			http.Error(w, "Failed to revoke sessions", http.StatusInternalServerError)
			return
		}
		computerScreenshots.PurgeUser(userID)
		chatMedia.PurgeUser(userID)

		http.SetCookie(w, &http.Cookie{
			Name:     "session",
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   r.TLS != nil,
		})

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// handleAuthCheck checks if user is authenticated
func handleAuthCheck(am *AuthManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := extractSessionTokenFromRequest(r)
		if token == "" {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{"authenticated": false})
			return
		}

		user, valid := am.ValidateSession(token)
		if !valid {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{"authenticated": false})
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"authenticated": true,
			"user_id":       user.ID,
			"role":          user.Role,
		})
	}
}

// handleUsers returns list of users
func handleUsers(am *AuthManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(am.GetUsers())
	}
}

// handleAddUser adds a new user
func handleAddUser(am *AuthManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req struct {
			ID       string `json:"id"`
			Password string `json:"password"`
			Role     string `json:"role"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		if req.Role == "" {
			req.Role = "user"
		}

		if err := am.AddUser(req.ID, req.Password, req.Role); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// handleDeleteUser removes a user
func handleDeleteUser(am *AuthManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		if err := am.DeleteUser(req.ID); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

func resolveRequestChatSession(userID, _ string) (mcp.ChatSessionEntry, error) {
	return mcp.GetCurrentChatSession(userID)
}

func extractOptionalSessionIDFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	if q := strings.TrimSpace(r.URL.Query().Get("session_id")); q != "" {
		return q
	}
	if h := strings.TrimSpace(r.Header.Get("X-Chat-Session-Id")); h != "" {
		return h
	}
	if r.Body != nil && r.Method == http.MethodPost {
		var body struct {
			SessionID json.RawMessage `json:"session_id"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err == nil && len(body.SessionID) > 0 {
			trimmed := strings.Trim(strings.TrimSpace(string(body.SessionID)), `"`)
			if trimmed != "" && trimmed != "null" && trimmed != "0" {
				return trimmed
			}
		}
	}
	return ""
}

func handleCurrentChatSession() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		entry, err := resolveRequestChatSession(userID, r.URL.Query().Get("session_id"))
		if err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				log.Printf("[handleCurrentChatSession] Failed to load chat session for %s: %v", userID, err)
			}
			json.NewEncoder(w).Encode(map[string]interface{}{"has_session": false})
			return
		}
		entry = normalizeStaleRunningSession(entry)

		json.NewEncoder(w).Encode(map[string]interface{}{
			"has_session": true,
			"item":        entry,
		})
	}
}

func handleChatSessionEvents() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		session, err := resolveRequestChatSession(userID, r.URL.Query().Get("session_id"))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]interface{}{
					"has_session": false,
					"items":       []mcp.ChatEventEntry{},
				})
				return
			}
			http.Error(w, "Failed to load chat session", http.StatusInternalServerError)
			return
		}
		session = normalizeStaleRunningSession(session)

		afterSeq := 0
		if raw := strings.TrimSpace(r.URL.Query().Get("after_seq")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
				afterSeq = parsed
			}
		}
		limit := 200
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				limit = parsed
			}
		}

		events, err := mcp.ListChatEvents(userID, session.ID, afterSeq, limit)
		if err != nil {
			http.Error(w, "Failed to load chat events", http.StatusInternalServerError)
			return
		}
		totalCount, err := mcp.CountChatEvents(userID, session.ID)
		if err != nil {
			http.Error(w, "Failed to count chat events", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"has_session": true,
			"session":     session,
			"items":       events,
			"total_count": totalCount,
		})
	}
}

func handleStopCurrentChat() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		rawSessionID := extractOptionalSessionIDFromRequest(r)
		sessionEntry, err := resolveRequestChatSession(userID, rawSessionID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			log.Printf("[handleStopCurrentChat] Failed to load session for %s: %v", userID, err)
		}

		var cancelled bool
		if sessionEntry.SessionKey != "" {
			cancelled = cancelChatSession(userID, sessionEntry.SessionKey)
		} else {
			cancelled = cancelCurrentChat(userID)
		}
		sessionEntry.UserID = userID
		if sessionEntry.SessionKey == "" {
			sessionEntry.SessionKey = "default"
		}
		sessionEntry.Status = "cancelled"
		entry, err := mcp.UpsertChatSession(sessionEntry)
		if err == nil && entry.ID != 0 {
			_, _ = mcp.AppendChatEvent(userID, entry.ID, "system", "request.cancelled", "", "", `{"source":"remote_stop"}`)
			globalSessionBroker.Publish(userID, entry.ID, "cancelled")
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":     "ok",
			"cancelled":  cancelled,
			"session_id": entry.ID,
		})
	}
}

func handleChatSessionEventsStream() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Streaming not supported", http.StatusInternalServerError)
			return
		}

		requestedSessionID := ""
		var subscribedSessionID int64 = 0

		afterSeq := 0
		if raw := strings.TrimSpace(r.URL.Query().Get("after_seq")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
				afterSeq = parsed
			}
		}

		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("Access-Control-Allow-Origin", "*")

		brokerCh, unsubscribe := globalSessionBroker.Subscribe(userID, subscribedSessionID)
		defer unsubscribe()

		safetyTick := time.NewTicker(5 * time.Second)
		defer safetyTick.Stop()
		heartbeat := time.NewTicker(10 * time.Second)
		defer heartbeat.Stop()

		var (
			lastSessionID        int64
			lastSessionUpdatedAt string
			lastClearedAt        string
			lastSessionStatus    string
			lastSessionVersion   int
			lastHasSession       bool
			sentInitialSnapshot  bool
		)

		log.Printf("[ChatSessionSSE] Open stream for user=%s session=%s remote=%s after_seq=%d", userID, requestedSessionID, r.RemoteAddr, afterSeq)
		defer log.Printf("[ChatSessionSSE] Close stream for user=%s session=%s remote=%s last_seq=%d", userID, requestedSessionID, r.RemoteAddr, afterSeq)

		sendSessionSnapshot := func(session *mcp.ChatSessionEntry) error {
			payload := map[string]interface{}{
				"has_session": session != nil,
			}
			if session != nil {
				payload["session"] = session
			}
			return writeSSEEvent(w, "session", payload)
		}

		sendPendingEvents := func(session mcp.ChatSessionEntry) error {
			for {
				events, err := mcp.ListChatEvents(userID, session.ID, afterSeq, 200)
				if err != nil {
					return err
				}
				if len(events) == 0 {
					return nil
				}
				for _, entry := range events {
					if err := writeSSEEvent(w, "chat_event", entry); err != nil {
						return err
					}
					afterSeq = entry.EventSeq
				}
				flusher.Flush()
				if len(events) < 200 {
					return nil
				}
			}
		}

		for {
			session, err := resolveRequestChatSession(userID, requestedSessionID)
			hasSession := err == nil
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				log.Printf("[handleChatSessionEventsStream] Failed to load session for %s: %v", userID, err)
				if writeErr := writeSSEEvent(w, "error", map[string]string{"message": "failed to load chat session"}); writeErr != nil {
					return
				}
				flusher.Flush()
				return
			}

			if hasSession {
				session = normalizeStaleRunningSession(session)
			}

			currentSessionID := int64(0)
			currentUpdatedAt := ""
			currentClearedAt := ""
			currentStatus := ""
			currentVersion := 0
			if hasSession {
				currentSessionID = session.ID
				currentUpdatedAt = session.UpdatedAt.UTC().Format(time.RFC3339Nano)
				currentStatus = strings.TrimSpace(session.Status)
				currentVersion = session.Version
				if session.ClearedAt.Valid {
					currentClearedAt = session.ClearedAt.Time.UTC().Format(time.RFC3339Nano)
				}
			}

			sessionChanged := !sentInitialSnapshot ||
				hasSession != lastHasSession ||
				currentSessionID != lastSessionID ||
				currentUpdatedAt != lastSessionUpdatedAt ||
				currentClearedAt != lastClearedAt ||
				currentStatus != lastSessionStatus ||
				currentVersion != lastSessionVersion

			if sessionChanged {
				if lastHasSession && hasSession && (currentSessionID != lastSessionID || (currentClearedAt != "" && currentClearedAt != lastClearedAt)) {
					afterSeq = 0
				}
				if hasSession {
					sessionCopy := session
					if err := sendSessionSnapshot(&sessionCopy); err != nil {
						return
					}
				} else {
					if err := sendSessionSnapshot(nil); err != nil {
						return
					}
				}
				flusher.Flush()
				sentInitialSnapshot = true
				lastHasSession = hasSession
				lastSessionID = currentSessionID
				lastSessionUpdatedAt = currentUpdatedAt
				lastClearedAt = currentClearedAt
				lastSessionStatus = currentStatus
				lastSessionVersion = currentVersion
			}

			if hasSession {
				if err := sendPendingEvents(session); err != nil {
					log.Printf("[handleChatSessionEventsStream] Failed to send chat events for %s: %v", userID, err)
					return
				}
			}

			select {
			case <-r.Context().Done():
				return
			case <-brokerCh:
			case <-heartbeat.C:
				if err := writeSSEEvent(w, "heartbeat", map[string]int64{"unix_ms": time.Now().UnixMilli()}); err != nil {
					return
				}
				flusher.Flush()
			case <-safetyTick.C:
			}
		}
	}
}

func handleClearCurrentChat() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		rawSessionID := extractOptionalSessionIDFromRequest(r)
		sessionEntry, err := resolveRequestChatSession(userID, rawSessionID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			log.Printf("[handleClearCurrentChat] Failed to load current session for %s: %v", userID, err)
		}

		if sessionEntry.SessionKey != "" {
			cancelChatSession(userID, sessionEntry.SessionKey)
		} else {
			cancelCurrentChat(userID)
		}

		now := time.Now()
		sessionEntry.UserID = userID
		if sessionEntry.SessionKey == "" {
			sessionEntry.SessionKey = "default"
		}
		sessionEntry.Status = "idle"
		sessionEntry.LastResponseID = ""
		sessionEntry.SummaryText = ""
		sessionEntry.TurnCount = 0
		sessionEntry.EstimatedChars = 0
		sessionEntry.LastInputTokens = 0
		sessionEntry.LastOutputTokens = 0
		sessionEntry.PeakInputTokens = 0
		sessionEntry.RiskScore = 0
		sessionEntry.RiskLevel = ""
		sessionEntry.LastResetReason = "manual_clear_chat"
		sessionEntry.UIStateJSON = "{}"
		sessionEntry.ClearedAt = sql.NullTime{Time: now, Valid: true}

		entry, err := mcp.UpsertChatSession(sessionEntry)
		if err != nil {
			log.Printf("[handleClearCurrentChat] Failed to upsert current session for %s: %v", userID, err)
			http.Error(w, "Failed to clear current chat session", http.StatusInternalServerError)
			return
		}
		if err := mcp.ClearChatSessionEvents(userID, entry.ID); err != nil {
			log.Printf("[handleClearCurrentChat] Failed to clear chat events for %s: %v", userID, err)
		}

		clearedAtStr := now.UTC().Format(time.RFC3339Nano)
		if entry.ClearedAt.Valid {
			clearedAtStr = entry.ClearedAt.Time.UTC().Format(time.RFC3339Nano)
		}
		clearPayload := map[string]interface{}{
			"source":     "remote_clear",
			"cleared_at": clearedAtStr,
		}
		clearEventSeq := 0
		if clearJSON, marshalErr := json.Marshal(clearPayload); marshalErr != nil {
			log.Printf("[handleClearCurrentChat] Failed to encode clear event for %s: %v", userID, marshalErr)
		} else if ev, err := mcp.AppendChatEvent(userID, entry.ID, "system", "session.cleared", "", "", string(clearJSON)); err != nil {
			log.Printf("[handleClearCurrentChat] Failed to append clear event for %s: %v", userID, err)
		} else {
			clearEventSeq = ev.EventSeq
		}
		globalSessionBroker.Publish(userID, entry.ID, "cleared")

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":     "ok",
			"session_id": entry.ID,
			"cleared_at": clearedAtStr,
			"event_seq":  clearEventSeq,
		})
	}
}

func handleLastSession() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")

		switch r.Method {
		case http.MethodGet:
			entry, err := mcp.GetCurrentChatSession(userID)
			if err != nil {
				if !errors.Is(err, sql.ErrNoRows) {
					log.Printf("[handleLastSession] Failed to load current chat session for user %s: %v", userID, err)
				}
				log.Printf("[handleLastSession] No current chat session for %s", userID)
				json.NewEncoder(w).Encode(map[string]interface{}{
					"has_session": false,
				})
				return
			}

			snapshot := parseChatSessionUISnapshot(entry.UIStateJSON)
			log.Printf("[handleLastSession] Resolving last session for %s session_id=%d status=%s updated_at=%s snapshot=%s",
				userID,
				entry.ID,
				strings.TrimSpace(entry.Status),
				entry.UpdatedAt.Format(time.RFC3339Nano),
				summarizeLastSessionSnapshot(snapshot),
			)

			payload, ok := deriveLastSessionFromChatSession(entry)
			if !ok {
				log.Printf("[handleLastSession] Snapshot fallback needed for %s session_id=%d", userID, entry.ID)
				payload, ok = deriveLastSessionFromChatEvents(userID, entry)
			}
			if !ok {
				log.Printf("[handleLastSession] No restorable last session for %s session_id=%d", userID, entry.ID)
				json.NewEncoder(w).Encode(map[string]interface{}{
					"has_session": false,
				})
				return
			}

			log.Printf("[handleLastSession] Restored last session for %s user_len=%d assistant_len=%d mode=%s",
				userID,
				len([]rune(strings.TrimSpace(fmt.Sprintf("%v", payload["user_message"])))),
				len([]rune(strings.TrimSpace(fmt.Sprintf("%v", payload["assistant_message"])))),
				strings.TrimSpace(fmt.Sprintf("%v", payload["mode"])),
			)
			json.NewEncoder(w).Encode(payload)
		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

func getWritableChatAttachmentsDir(userID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(userID)))
	return joinAppDataPath("attachments", hex.EncodeToString(sum[:8]))
}

func persistDataURLAttachments(userID string, sessionID int64, turnID string, msg map[string]interface{}) (string, []chatharness.SessionAttachmentRef) {
	if msg == nil {
		return "", nil
	}
	if text, ok := msg["content"].(string); ok {
		return text, nil
	}
	parts, ok := msg["content"].([]interface{})
	if !ok {
		return "", nil
	}
	var textParts []string
	var refs []chatharness.SessionAttachmentRef
	for idx, raw := range parts {
		part, _ := raw.(map[string]interface{})
		if part == nil {
			continue
		}
		partType, _ := part["type"].(string)
		switch partType {
		case "text":
			if t, ok := part["text"].(string); ok && strings.TrimSpace(t) != "" {
				textParts = append(textParts, t)
			}
		case "image_url":
			imgObj, _ := part["image_url"].(map[string]interface{})
			urlStr, _ := imgObj["url"].(string)
			ref, ok := saveDataURLAttachment(userID, sessionID, turnID, idx, urlStr)
			if ok {
				refs = append(refs, ref)
			}
		}
	}
	return strings.Join(textParts, "\n"), refs
}

func saveDataURLAttachment(userID string, sessionID int64, turnID string, idx int, dataURL string) (chatharness.SessionAttachmentRef, bool) {
	var ref chatharness.SessionAttachmentRef
	trimmed := strings.TrimSpace(dataURL)
	if !strings.HasPrefix(trimmed, "data:") || sessionID <= 0 || strings.TrimSpace(userID) == "" {
		return ref, false
	}
	comma := strings.IndexByte(trimmed, ',')
	if comma <= 5 {
		return ref, false
	}
	header := trimmed[5:comma]
	encoded := trimmed[comma+1:]
	if !strings.HasSuffix(header, ";base64") {
		return ref, false
	}
	mimeType := strings.TrimSuffix(header, ";base64")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	rawBytes, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(rawBytes) == 0 {
		return ref, false
	}
	hash := sha256.Sum256(rawBytes)
	hashHex := hex.EncodeToString(hash[:])
	ext := ".bin"
	if exts, err := mime.ExtensionsByType(mimeType); err == nil && len(exts) > 0 {
		ext = exts[0]
	} else if strings.Contains(mimeType, "png") {
		ext = ".png"
	} else if strings.Contains(mimeType, "jpeg") || strings.Contains(mimeType, "jpg") {
		ext = ".jpg"
	} else if strings.Contains(mimeType, "webp") {
		ext = ".webp"
	}

	dir := getWritableChatAttachmentsDir(userID)
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Printf("[chat-attachments] failed to create dir %s: %v", dir, err)
		return ref, false
	}
	fileName := fmt.Sprintf("attachment-%d%s", idx+1, ext)
	diskName := hashHex[:24] + ext
	fullPath := filepath.Join(dir, diskName)
	if _, err := os.Stat(fullPath); os.IsNotExist(err) {
		if err := os.WriteFile(fullPath, rawBytes, 0600); err != nil {
			log.Printf("[chat-attachments] failed to write attachment %s: %v", fullPath, err)
			return ref, false
		}
	}
	relPath := filepath.Join(filepath.Base(dir), diskName)
	saved, err := mcp.CreateChatAttachment(mcp.ChatAttachmentEntry{
		UserID:    userID,
		SessionID: sessionID,
		TurnID:    turnID,
		MimeType:  mimeType,
		FileName:  fileName,
		ByteSize:  int64(len(rawBytes)),
		RelPath:   relPath,
		SHA256:    hashHex,
	})
	if err != nil {
		log.Printf("[chat-attachments] failed to record attachment metadata: %v", err)
		return ref, false
	}
	return chatharness.SessionAttachmentRef{
		ID:       saved.ID,
		MimeType: saved.MimeType,
		FileName: saved.FileName,
		ByteSize: saved.ByteSize,
		Width:    saved.Width,
		Height:   saved.Height,
	}, true
}

func startAsyncChatSessionTitleTask(userID string, sessionID int64, promptText, responseText string, opts savedTurnTitleOptions) {
	if strings.TrimSpace(userID) == "" || sessionID <= 0 || strings.TrimSpace(promptText) == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		title := buildSavedTurnLLMTitle(ctx, promptText, responseText, opts)
		if strings.TrimSpace(title) == "" {
			_ = mcp.IncrementChatSessionAutoTitleFailure(userID, sessionID)
			return
		}
		latest, err := mcp.GetChatSessionByID(userID, sessionID)
		if err != nil {
			return
		}
		if strings.EqualFold(strings.TrimSpace(latest.TitleSource), "manual") {
			return
		}
		if _, err := mcp.UpdateChatSessionTitle(userID, sessionID, title, "llm"); err != nil {
			log.Printf("[chat-session-title] failed to persist llm title for %s session %d: %v", userID, sessionID, err)
			return
		}
		globalSessionBroker.Publish(userID, sessionID, "title")
	}()
}

func buildChatSessionTitleOptions(authMgr *AuthManager, userID, modelID, llmMode string) savedTurnTitleOptions {
	opts := savedTurnTitleOptions{
		UserID:  userID,
		ModelID: strings.TrimSpace(modelID),
		LLMMode: strings.TrimSpace(llmMode),
	}
	if authMgr != nil && userID != "" {
		authMgr.mu.RLock()
		user := authMgr.users[userID]
		authMgr.mu.RUnlock()
		if user != nil {
			if user.Settings.SecondaryModel != nil {
				opts.SecondaryModel = strings.TrimSpace(*user.Settings.SecondaryModel)
			}
			if user.Settings.ApiToken != nil {
				opts.APIToken = strings.TrimSpace(*user.Settings.ApiToken)
			}
			if opts.LLMMode == "" && user.Settings.LLMMode != nil {
				opts.LLMMode = strings.TrimSpace(*user.Settings.LLMMode)
			}
		}
	}
	return opts
}

func handleChatSessions() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")

		switch r.Method {
		case http.MethodGet:
			q := strings.TrimSpace(r.URL.Query().Get("q"))
			archivedRaw := strings.TrimSpace(r.URL.Query().Get("archived"))
			archived := archivedRaw == "1" || strings.EqualFold(archivedRaw, "true")
			limit := 50
			if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
				if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
					limit = parsed
				}
			}
			offset := 0
			if raw := strings.TrimSpace(r.URL.Query().Get("cursor")); raw != "" {
				if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
					offset = parsed
				}
			}

			items, total, err := mcp.ListChatSessions(userID, mcp.ListChatSessionsOptions{
				Query:    q,
				Archived: archived,
				Limit:    limit,
				Offset:   offset,
			})
			if err != nil {
				log.Printf("[handleChatSessions] Failed to list sessions for %s: %v", userID, err)
				http.Error(w, "Failed to list chat sessions", http.StatusInternalServerError)
				return
			}
			nextCursor := ""
			if offset+len(items) < total {
				nextCursor = strconv.Itoa(offset + len(items))
			}
			json.NewEncoder(w).Encode(map[string]interface{}{
				"items":       items,
				"total":       total,
				"next_cursor": nextCursor,
			})

		case http.MethodPost:
			var req struct {
				Title   string `json:"title"`
				ModelID string `json:"model_id"`
				LLMMode string `json:"llm_mode"`
			}
			if r.Body != nil {
				_ = json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&req)
			}
			created, err := mcp.CreateChatSession(userID, req.Title, req.ModelID, req.LLMMode)
			if err != nil {
				log.Printf("[handleChatSessions] Failed to create session for %s: %v", userID, err)
				http.Error(w, "Failed to create chat session", http.StatusInternalServerError)
				return
			}
			globalSessionBroker.Publish(userID, created.ID, "created")
			w.Header().Set("ETag", fmt.Sprintf(`"%d"`, created.Version))
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"item":    created.ToSummary(),
				"session": created,
			})

		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

func handleChatSessionByID(authMgr *AuthManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		trimmed := strings.TrimPrefix(r.URL.Path, "/api/chat-sessions/")
		trimmed = strings.Trim(trimmed, "/")
		if trimmed == "" {
			http.Error(w, "Session ID required", http.StatusBadRequest)
			return
		}
		parts := strings.Split(trimmed, "/")
		sessionID, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || sessionID <= 0 {
			http.Error(w, "Invalid session ID", http.StatusBadRequest)
			return
		}
		action := ""
		if len(parts) > 1 {
			action = parts[1]
		}

		if action == "restore" {
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			restored, err := mcp.RestoreChatSession(userID, sessionID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					http.Error(w, "Session not found", http.StatusNotFound)
					return
				}
				http.Error(w, "Failed to restore chat session", http.StatusInternalServerError)
				return
			}
			globalSessionBroker.Publish(userID, restored.ID, "restored")
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{"item": restored.ToSummary()})
			return
		}

		if action == "title-refresh" {
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			entry, err := mcp.GetChatSessionByID(userID, sessionID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					http.Error(w, "Session not found", http.StatusNotFound)
					return
				}
				http.Error(w, "Failed to load chat session", http.StatusInternalServerError)
				return
			}
			snap := chatharness.ParseUISnapshot(entry.UIStateJSON)
			var firstPrompt, firstResponse string
			for _, turn := range snap.Turns {
				if strings.TrimSpace(turn.UserContent) != "" {
					firstPrompt = turn.UserContent
					firstResponse = turn.AssistantContent
					break
				}
			}
			if strings.TrimSpace(firstPrompt) == "" {
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]interface{}{"updated": false, "item": entry.ToSummary()})
				return
			}
			opts := buildChatSessionTitleOptions(authMgr, userID, entry.ModelID, entry.LLMMode)
			title := buildSavedTurnLLMTitle(r.Context(), firstPrompt, firstResponse, opts)
			w.Header().Set("Content-Type", "application/json")
			if strings.TrimSpace(title) == "" {
				_ = mcp.IncrementChatSessionAutoTitleFailure(userID, sessionID)
				json.NewEncoder(w).Encode(map[string]interface{}{"updated": false, "item": entry.ToSummary()})
				return
			}
			updated, err := mcp.UpdateChatSessionTitle(userID, sessionID, title, "llm")
			if err != nil {
				http.Error(w, "Failed to update title", http.StatusInternalServerError)
				return
			}
			globalSessionBroker.Publish(userID, updated.ID, "title")
			json.NewEncoder(w).Encode(map[string]interface{}{"updated": true, "item": updated.ToSummary()})
			return
		}

		if action == "export" {
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			entry, err := mcp.GetChatSessionByID(userID, sessionID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					http.Error(w, "Session not found", http.StatusNotFound)
					return
				}
				http.Error(w, "Failed to load chat session", http.StatusInternalServerError)
				return
			}
			snap := chatharness.ParseUISnapshot(entry.UIStateJSON)
			format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
			if format == "md" || format == "markdown" {
				var md strings.Builder
				title := entry.Title
				if title == "" {
					title = "Chat Session"
				}
				md.WriteString("# " + title + "\n\n")
				for _, turn := range snap.Turns {
					if strings.TrimSpace(turn.UserContent) != "" {
						md.WriteString("## User\n\n" + turn.UserContent + "\n\n")
					}
					if strings.TrimSpace(turn.AssistantContent) != "" {
						md.WriteString("## Assistant\n\n" + turn.AssistantContent + "\n\n")
					}
				}
				w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
				w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="chat-%d.md"`, entry.ID))
				_, _ = w.Write([]byte(md.String()))
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="chat-%d.json"`, entry.ID))
			json.NewEncoder(w).Encode(map[string]interface{}{
				"export_version": 1,
				"exported_at":    time.Now().UTC().Format(time.RFC3339),
				"session":        entry.ToSummary(),
				"turns":          snap.Turns,
			})
			return
		}

		if action != "" {
			http.Error(w, "Not found", http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			entry, err := mcp.GetChatSessionByID(userID, sessionID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					http.Error(w, "Session not found", http.StatusNotFound)
					return
				}
				http.Error(w, "Failed to load chat session", http.StatusInternalServerError)
				return
			}
			entry = normalizeStaleRunningSession(entry)
			snap := chatharness.ParseUISnapshot(entry.UIStateJSON)
			w.Header().Set("ETag", fmt.Sprintf(`"%d"`, entry.Version))
			json.NewEncoder(w).Encode(map[string]interface{}{
				"item":     entry.ToSummary(),
				"session":  entry,
				"snapshot": snap,
			})

		case http.MethodPatch:
			var req struct {
				Title           *string `json:"title"`
				Pinned          *bool   `json:"pinned"`
				Archived        *bool   `json:"archived"`
				ExpectedVersion int     `json:"expected_version"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&req); err != nil {
				http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
				return
			}
			if req.ExpectedVersion == 0 {
				if ifMatch := strings.Trim(strings.TrimSpace(r.Header.Get("If-Match")), `"`); ifMatch != "" {
					if v, err := strconv.Atoi(ifMatch); err == nil && v > 0 {
						req.ExpectedVersion = v
					}
				}
			}
			updated, err := mcp.PatchChatSession(userID, sessionID, mcp.ChatSessionPatch{
				Title:           req.Title,
				Pinned:          req.Pinned,
				Archived:        req.Archived,
				ExpectedVersion: req.ExpectedVersion,
			})
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					http.Error(w, "Session not found", http.StatusNotFound)
					return
				}
				if errors.Is(err, mcp.ErrChatSessionVersionConflict) {
					w.WriteHeader(http.StatusConflict)
					json.NewEncoder(w).Encode(map[string]interface{}{
						"error": "version_conflict",
						"item":  updated.ToSummary(),
					})
					return
				}
				http.Error(w, "Failed to update chat session", http.StatusInternalServerError)
				return
			}
			globalSessionBroker.Publish(userID, updated.ID, "updated")
			w.Header().Set("ETag", fmt.Sprintf(`"%d"`, updated.Version))
			json.NewEncoder(w).Encode(map[string]interface{}{"item": updated.ToSummary()})

		case http.MethodDelete:
			hardRaw := strings.TrimSpace(r.URL.Query().Get("hard"))
			if hardRaw == "1" || strings.EqualFold(hardRaw, "true") {
				if err := mcp.HardDeleteChatSession(userID, sessionID); err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						http.Error(w, "Session not found", http.StatusNotFound)
						return
					}
					http.Error(w, "Failed to delete chat session", http.StatusInternalServerError)
					return
				}
				globalSessionBroker.Publish(userID, sessionID, "deleted")
				json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok", "hard": true})
				return
			}
			deleted, err := mcp.SoftDeleteChatSession(userID, sessionID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					http.Error(w, "Session not found", http.StatusNotFound)
					return
				}
				http.Error(w, "Failed to delete chat session", http.StatusInternalServerError)
				return
			}
			globalSessionBroker.Publish(userID, deleted.ID, "deleted")
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status":     "ok",
				"session_id": deleted.ID,
				"deleted_at": deleted.DeletedAt.Time.UTC().Format(time.RFC3339Nano),
			})

		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

func handleChatSessionsImport() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var payload struct {
			Session struct {
				Title   string `json:"title"`
				ModelID string `json:"model_id"`
				LLMMode string `json:"llm_mode"`
			} `json:"session"`
			Title   string                            `json:"title"`
			ModelID string                            `json:"model_id"`
			LLMMode string                            `json:"llm_mode"`
			Turns   []chatharness.SessionTurnSnapshot `json:"turns"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&payload); err != nil {
			http.Error(w, "Invalid import JSON", http.StatusBadRequest)
			return
		}
		title := strings.TrimSpace(payload.Session.Title)
		if title == "" {
			title = strings.TrimSpace(payload.Title)
		}
		modelID := strings.TrimSpace(payload.Session.ModelID)
		if modelID == "" {
			modelID = strings.TrimSpace(payload.ModelID)
		}
		llmMode := strings.TrimSpace(payload.Session.LLMMode)
		if llmMode == "" {
			llmMode = strings.TrimSpace(payload.LLMMode)
		}
		created, err := mcp.CreateChatSession(userID, title, modelID, llmMode)
		if err != nil {
			http.Error(w, "Failed to create imported session", http.StatusInternalServerError)
			return
		}
		if len(payload.Turns) > 0 {
			for i := range payload.Turns {
				if strings.TrimSpace(payload.Turns[i].TurnID) == "" {
					payload.Turns[i].TurnID = fmt.Sprintf("import-turn-%d", i+1)
				}
				if strings.TrimSpace(payload.Turns[i].Status) == "" {
					payload.Turns[i].Status = "completed"
				}
			}
			snap := chatharness.SessionUISnapshot{Turns: payload.Turns}
			created.UIStateJSON = chatharness.EncodeUISnapshot(snap)
			created.TurnCount = len(payload.Turns)
			created, err = mcp.UpsertChatSession(created)
			if err != nil {
				http.Error(w, "Failed to persist imported turns", http.StatusInternalServerError)
				return
			}
		}
		globalSessionBroker.Publish(userID, created.ID, "created")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]interface{}{"item": created.ToSummary()})
	}
}

func handleChatAttachment() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		attachmentID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/chat-attachments/"), "/")
		if attachmentID == "" || strings.Contains(attachmentID, "/") {
			http.Error(w, "Invalid attachment ID", http.StatusBadRequest)
			return
		}
		att, err := mcp.GetChatAttachment(userID, attachmentID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				http.Error(w, "Attachment not found", http.StatusNotFound)
				return
			}
			http.Error(w, "Failed to load attachment", http.StatusInternalServerError)
			return
		}
		fullPath := joinAppDataPath("attachments", att.RelPath)
		cleanRoot := filepath.Clean(joinAppDataPath("attachments"))
		cleanPath := filepath.Clean(fullPath)
		if !strings.HasPrefix(cleanPath, cleanRoot+string(filepath.Separator)) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", att.MimeType)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, cleanPath)
	}
}

func buildSavedTurnLLMTitle(ctx context.Context, promptText, responseText string, opts savedTurnTitleOptions) string {
	request := fmt.Sprintf(`Create a short title for this saved chat turn.

Rules:
- Use the main language of the saved content.
- Aim for about 20 characters.
- Make it specific and readable.
- Respond as JSON only in this exact shape: {"title":"..."}

Saved user prompt:
%s

Saved assistant response:
%s`, cleanSavedTurnTitleContext(promptText, 320), cleanSavedTurnTitleContext(responseText, 1200))

	AddDebugTrace("saved-turn-title", "parse.start", "Starting saved turn title generation", map[string]interface{}{
		"model":           strings.TrimSpace(opts.ModelID),
		"temperature":     normalizeSavedTurnTemperature(opts.Temperature),
		"prompt_chars":    len([]rune(strings.TrimSpace(promptText))),
		"response_chars":  len([]rune(strings.TrimSpace(responseText))),
		"request_preview": compactText(request, 220),
	})

	rawResponse := callLLMInternal(ctx, request, opts)
	title := parseSavedTurnTitleFromJSON(rawResponse)
	title = strings.Trim(title, "\"'`")
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		AddDebugTrace("saved-turn-title", "parse.failed", "Failed to parse title JSON response", map[string]interface{}{
			"raw_response": compactText(rawResponse, 220),
			"__payload":    rawResponse,
		})
		return ""
	}
	runes := []rune(title)
	if len(runes) > 24 {
		title = strings.TrimSpace(string(runes[:24]))
	}
	AddDebugTrace("saved-turn-title", "parse.success", "Parsed saved turn title JSON", map[string]interface{}{
		"title":        title,
		"title_length": len([]rune(title)),
	})
	return title
}

func handleSavedTurns() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")

		switch r.Method {
		case http.MethodGet:
			queryStr := strings.TrimSpace(r.URL.Query().Get("q"))
			var (
				entries []mcp.SavedTurnEntry
				err     error
			)
			if queryStr == "" {
				entries, err = mcp.ListSavedTurns(userID, 200)
			} else {
				entries, err = mcp.SearchSavedTurns(userID, queryStr, 200)
			}
			if err != nil {
				log.Printf("[handleSavedTurns] Failed to load saved turns for %s: %v", userID, err)
				http.Error(w, "Failed to load saved turns", http.StatusInternalServerError)
				return
			}
			entries = markSavedTurnEntriesProcessing(userID, entries)
			json.NewEncoder(w).Encode(map[string]interface{}{"items": entries})
		case http.MethodPost:
			var req struct {
				PromptText     string   `json:"prompt_text"`
				ResponseText   string   `json:"response_text"`
				ModelID        string   `json:"model_id"`
				SecondaryModel string   `json:"secondary_model"`
				APIToken       string   `json:"api_token"`
				LLMMode        string   `json:"llm_mode"`
				Temperature    *float64 `json:"temperature"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				log.Printf("[handleSavedTurns] Invalid request JSON for %s: %v", userID, err)
				http.Error(w, "Invalid request", http.StatusBadRequest)
				return
			}
			req.PromptText = strings.TrimSpace(req.PromptText)
			req.ResponseText = strings.TrimSpace(req.ResponseText)
			log.Printf("[handleSavedTurns] Save request for %s prompt_len=%d response_len=%d prompt_preview=%q response_preview=%q",
				userID,
				len([]rune(req.PromptText)),
				len([]rune(req.ResponseText)),
				compactText(req.PromptText, 80),
				compactText(req.ResponseText, 120),
			)
			if req.PromptText == "" || req.ResponseText == "" {
				log.Printf("[handleSavedTurns] Rejecting save for %s because prompt/response is empty", userID)
				http.Error(w, "Valid prompt_text and response_text are required", http.StatusBadRequest)
				return
			}
			entry, err := mcp.SaveSavedTurn(userID, req.PromptText, req.ResponseText)
			if err != nil {
				log.Printf("[handleSavedTurns] Failed to save turn for %s: %v", userID, err)
				http.Error(w, "Failed to save turn", http.StatusInternalServerError)
				return
			}

			titleOpts := savedTurnTitleOptions{
				UserID:         userID,
				ModelID:        strings.TrimSpace(req.ModelID),
				SecondaryModel: strings.TrimSpace(req.SecondaryModel),
				APIToken:       strings.TrimSpace(req.APIToken),
				LLMMode:        strings.TrimSpace(req.LLMMode),
			}
			if req.Temperature != nil {
				titleOpts.Temperature = normalizeSavedTurnTemperature(*req.Temperature)
			}

			started := startSavedTurnTitleTask(userID, entry.ID, func(ctx context.Context) {
				title := buildSavedTurnLLMTitle(ctx, req.PromptText, req.ResponseText, titleOpts)
				if errors.Is(ctx.Err(), context.Canceled) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
					AddDebugTrace("saved-turn-title", "llm.cancelled", "Saved turn title generation stopped before completion", map[string]interface{}{
						"user_id": userID,
						"turn_id": entry.ID,
						"error":   ctx.Err(),
					})
					return
				}
				if title == "" {
					AddDebugTrace("saved-turn-title", "db.skipped", "Skipped DB update because no title was generated", map[string]interface{}{
						"user_id": userID,
						"turn_id": entry.ID,
					})
					recordSavedTurnAutoTitleFailure(userID, entry.ID, "empty_title", nil)
					return
				}
				if latestEntry, err := mcp.GetSavedTurn(userID, entry.ID); err == nil && strings.TrimSpace(latestEntry.TitleSource) != "fallback" {
					AddDebugTrace("saved-turn-title", "db.skipped", "Skipped DB update because title source changed while generating", map[string]interface{}{
						"user_id":      userID,
						"turn_id":      entry.ID,
						"title_source": latestEntry.TitleSource,
					})
					return
				}
				if err := mcp.UpdateSavedTurnTitle(userID, entry.ID, title, "generated"); err != nil {
					log.Printf("[handleSavedTurns] Failed to generate async title for %s turn %d: %v", userID, entry.ID, err)
					AddDebugTrace("saved-turn-title", "db.error", "Failed to update saved turn title in DB", map[string]interface{}{
						"user_id": userID,
						"turn_id": entry.ID,
						"title":   title,
						"error":   err,
					})
					recordSavedTurnAutoTitleFailure(userID, entry.ID, "db_update_failed", map[string]interface{}{
						"title": title,
						"error": err,
					})
					return
				}
				AddDebugTrace("saved-turn-title", "db.updated", "Updated saved turn title in DB", map[string]interface{}{
					"user_id":      userID,
					"turn_id":      entry.ID,
					"title":        title,
					"title_source": "generated",
				})
			})

			if started {
				entry.Processing = true
				AddDebugTrace("saved-turn-title", "llm.started", "Started saved turn title generation task", map[string]interface{}{
					"user_id": userID,
					"turn_id": entry.ID,
				})
			}

			json.NewEncoder(w).Encode(map[string]interface{}{
				"status":     "ok",
				"processing": entry.Processing,
				"item":       entry,
			})
		case http.MethodPatch:
			var req struct {
				ID    int64  `json:"id"`
				Title string `json:"title"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "Invalid request", http.StatusBadRequest)
				return
			}
			req.Title = strings.TrimSpace(req.Title)
			if req.ID <= 0 || req.Title == "" {
				http.Error(w, "Valid id and title are required", http.StatusBadRequest)
				return
			}
			cancelSavedTurnTitleTask(userID, req.ID)
			if err := mcp.UpdateSavedTurnTitle(userID, req.ID, req.Title, "manual"); err != nil {
				log.Printf("[handleSavedTurns] Failed to update manual title for %s turn %d: %v", userID, req.ID, err)
				http.Error(w, "Failed to update title", http.StatusInternalServerError)
				return
			}
			entry, err := mcp.GetSavedTurn(userID, req.ID)
			if err != nil {
				log.Printf("[handleSavedTurns] Failed to load updated turn %d for %s: %v", req.ID, userID, err)
				http.Error(w, "Failed to load updated turn", http.StatusInternalServerError)
				return
			}
			AddDebugTrace("saved-turn-title", "db.updated", "Updated saved turn title manually", map[string]interface{}{
				"user_id":      userID,
				"turn_id":      req.ID,
				"title":        req.Title,
				"title_source": "manual",
			})
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status": "ok",
				"item":   entry,
			})
		case http.MethodDelete:
			idStr := strings.TrimSpace(r.URL.Query().Get("id"))
			turnID, err := strconv.ParseInt(idStr, 10, 64)
			if err != nil || turnID <= 0 {
				http.Error(w, "Valid id is required", http.StatusBadRequest)
				return
			}
			if err := mcp.DeleteSavedTurn(userID, turnID); err != nil {
				log.Printf("[handleSavedTurns] Failed to delete turn %d for %s: %v", turnID, userID, err)
				http.Error(w, "Failed to delete turn", http.StatusInternalServerError)
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

func handleSavedTurnTitleRefresh() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		titleOpts, err := parseSavedTurnTitleOptionsFromBody(r)
		if err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")

		idStr := strings.TrimSpace(r.URL.Query().Get("id"))
		var entry mcp.SavedTurnEntry
		if idStr != "" {
			turnID, parseErr := strconv.ParseInt(idStr, 10, 64)
			if parseErr != nil || turnID <= 0 {
				http.Error(w, "Valid id is required", http.StatusBadRequest)
				return
			}
			entry, err = mcp.GetSavedTurn(userID, turnID)
			if err != nil {
				log.Printf("[handleSavedTurnTitleRefresh] Failed to load turn %d for %s: %v", turnID, userID, err)
				http.Error(w, "Failed to load saved turn", http.StatusInternalServerError)
				return
			}
			if strings.TrimSpace(entry.TitleSource) != "fallback" {
				json.NewEncoder(w).Encode(map[string]interface{}{
					"status":  "noop",
					"updated": false,
					"item":    entry,
				})
				return
			}
			if isSavedTurnTitleProcessing(userID, entry.ID) {
				entry.Processing = true
				json.NewEncoder(w).Encode(map[string]interface{}{
					"status":     "processing",
					"updated":    false,
					"processing": true,
					"item":       entry,
				})
				return
			}
		} else {
			entry, err = mcp.GetNextSavedTurnPendingTitle(userID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					json.NewEncoder(w).Encode(map[string]interface{}{
						"status":  "idle",
						"updated": false,
					})
					return
				}
				log.Printf("[handleSavedTurnTitleRefresh] Failed to load pending title for %s: %v", userID, err)
				http.Error(w, "Failed to load pending title", http.StatusInternalServerError)
				return
			}
			if isSavedTurnTitleProcessing(userID, entry.ID) {
				entry.Processing = true
				json.NewEncoder(w).Encode(map[string]interface{}{
					"status":     "processing",
					"updated":    false,
					"processing": true,
					"item":       entry,
				})
				return
			}
		}

		started := startSavedTurnTitleTask(userID, entry.ID, func(ctx context.Context) {
			title := buildSavedTurnLLMTitle(ctx, entry.PromptText, entry.ResponseText, titleOpts)
			if errors.Is(ctx.Err(), context.Canceled) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
				AddDebugTrace("saved-turn-title", "llm.cancelled", "Manual title refresh task stopped before completion", map[string]interface{}{
					"user_id": userID,
					"turn_id": entry.ID,
					"error":   ctx.Err(),
				})
				return
			}
			if title == "" {
				AddDebugTrace("saved-turn-title", "db.skipped", "Manual title refresh produced no title", map[string]interface{}{
					"user_id": userID,
					"turn_id": entry.ID,
				})
				if idStr == "" {
					recordSavedTurnAutoTitleFailure(userID, entry.ID, "empty_title", nil)
				}
				return
			}
			if latestEntry, err := mcp.GetSavedTurn(userID, entry.ID); err == nil && strings.TrimSpace(latestEntry.TitleSource) != "fallback" {
				AddDebugTrace("saved-turn-title", "db.skipped", "Skipped manual refresh DB update because title source changed", map[string]interface{}{
					"user_id":      userID,
					"turn_id":      entry.ID,
					"title_source": latestEntry.TitleSource,
				})
				return
			}
			if err := mcp.UpdateSavedTurnTitle(userID, entry.ID, title, "generated"); err != nil {
				log.Printf("[handleSavedTurnTitleRefresh] Failed to update title for %s turn %d: %v", userID, entry.ID, err)
				AddDebugTrace("saved-turn-title", "db.error", "Failed to update title during manual refresh", map[string]interface{}{
					"user_id": userID,
					"turn_id": entry.ID,
					"title":   title,
					"error":   err,
				})
				if idStr == "" {
					recordSavedTurnAutoTitleFailure(userID, entry.ID, "db_update_failed", map[string]interface{}{
						"title": title,
						"error": err,
					})
				}
				return
			}
			AddDebugTrace("saved-turn-title", "db.updated", "Updated saved turn title during manual refresh", map[string]interface{}{
				"user_id":      userID,
				"turn_id":      entry.ID,
				"title":        title,
				"title_source": "generated",
			})
		})

		if started {
			entry.Processing = true
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":     savedTurnQueuedStatus(started),
			"updated":    false,
			"processing": started,
			"item":       entry,
		})
	}
}

func resolveModelAPIConfig(r *http.Request, app *App, authMgr *AuthManager, requestedMode string) (string, string, string) {
	app.serverMux.Lock()
	endpoint := app.llmEndpoint
	token := app.llmApiToken
	mode := app.llmMode
	app.serverMux.Unlock()

	userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
	if userID != "" && authMgr != nil {
		authMgr.mu.RLock()
		user := authMgr.users[userID]
		authMgr.mu.RUnlock()
		if user != nil {
			if user.Settings.ApiToken != nil {
				token = *user.Settings.ApiToken
			}
			if user.Settings.LLMMode != nil && strings.TrimSpace(*user.Settings.LLMMode) != "" {
				mode = *user.Settings.LLMMode
			}
		}
	}

	if strings.TrimSpace(requestedMode) != "" {
		mode = requestedMode
	}

	return normalizeLLMEndpoint(endpoint), sanitizeLLMToken(token), normalizeLLMMode(mode)
}

// handleModels proxies model list requests to LLM server
func handleModels(w http.ResponseWriter, r *http.Request, app *App, authMgr *AuthManager) {
	// Add CORS headers
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method == http.MethodPost {
		// Handle Model Load Request
		var req struct {
			Model string `json:"model"`
			Mode  string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}

		if req.Model == "" {
			http.Error(w, "Model ID required", http.StatusBadRequest)
			return
		}

		endpoint, token, mode := resolveModelAPIConfig(r, app, authMgr, req.Mode)
		connectionID, rawModel, err := splitRoutedModel(req.Model)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		manage := true
		if connectionID != "" {
			connection, err := app.resolveLLMConnection(connectionID, r.Header.Get("X-User-ID"), authMgr)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			endpoint, token, mode = connection.Endpoint, connection.APIKey, connection.Mode
			manage = connection.ManageModels
		}
		ready := modelReady{Model: rawModel, InstanceID: rawModel}
		if manage {
			ready, err = ensureLoadedModelForMode(r.Context(), rawModel, endpoint, token, mode)
		}
		if err != nil {
			log.Printf("[handleModels] Model preparation failed: %v", err)
			http.Error(w, fmt.Sprintf("Model preparation failed: %v", err), http.StatusBadGateway)
			return
		}
		if connectionID != "" {
			ready.Model = routedModel(connectionID, ready.Model)
			ready.InstanceID = routedModel(connectionID, ready.InstanceID)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ready", "model": ready.Model, "instance_id": ready.InstanceID})
		return
	}

	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if len(app.GetLLMConnections()) > 0 || strings.TrimSpace(app.llmEndpoint) == "" {
		mergedModelCatalog(w, r, app, authMgr)
		return
	}
	// Try to fetch fresh models
	endpoint, token, mode := resolveModelAPIConfig(r, app, authMgr, r.URL.Query().Get("mode"))
	bodyBytes, err := app.FetchAndCacheModelsWithConfig(endpoint, token, mode)
	if err != nil {
		log.Printf("[handleModels] Fetch failed: %v", err)

		// Fallback to cache if available
		cached := app.GetCachedModels()
		if cached != nil {
			log.Printf("[handleModels] Returning cached models (fallback)")
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Model-Source", "cache-fallback")
			w.Write(cached)
			return
		}

		// No cache and fetch failed
		http.Error(w, fmt.Sprintf("Failed to fetch models: %v", err), http.StatusBadGateway)
		return
	}

	// Success
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Model-Source", "live")
	w.Write(bodyBytes)
}

func handleModelUnload(w http.ResponseWriter, r *http.Request, app *App, authMgr *AuthManager) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		InstanceID string `json:"instance_id"`
		Mode       string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(req.InstanceID) == "" {
		http.Error(w, "instance_id required", http.StatusBadRequest)
		return
	}

	endpoint, token, mode := resolveModelAPIConfig(r, app, authMgr, req.Mode)
	connectionID, rawInstance, routeErr := splitRoutedModel(req.InstanceID)
	if routeErr != nil {
		http.Error(w, routeErr.Error(), 400)
		return
	}
	if connectionID != "" {
		connection, err := app.resolveLLMConnection(connectionID, r.Header.Get("X-User-ID"), authMgr)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if !connection.ManageModels {
			http.Error(w, "이 연결은 모델 메모리 관리를 지원하지 않습니다", 400)
			return
		}
		endpoint, token, mode = connection.Endpoint, connection.APIKey, connection.Mode
	}
	req.InstanceID = rawInstance
	if err := app.UnloadModelWithConfig(req.InstanceID, endpoint, token, mode); err != nil {
		log.Printf("[handleModelUnload] Unload failed: %v", err)
		http.Error(w, fmt.Sprintf("Failed to unload model: %v", err), http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "Model unloaded"})
}

// handleChat proxies chat requests to LM Studio with SSE streaming
// handleChat proxies chat requests to LM Studio with SSE streaming
// narrowToolsForExplicitSkills restricts the LLM tool catalog when the user
// explicitly selected skill(s) declaring requires-tools (e.g. wikipedia-search ->
// read_web_page), keeping companion read_buffered_source for web skills so small
// models focus on the requested procedure instead of 20+ unrelated tools.
func narrowToolsForExplicitSkills(selected []skillkit.Skill, tools []promptkit.ToolDefinition) []promptkit.ToolDefinition {
	if len(selected) == 0 || len(tools) == 0 {
		return tools
	}
	allowed := map[string]bool{}
	hasWebTool := false
	for _, skill := range selected {
		for _, req := range skill.RequiresTools {
			name := strings.TrimSpace(req)
			if name == "" {
				continue
			}
			allowed[name] = true
			switch name {
			case "read_web_page", "search_web", "search_web_multi", "naver_search", "namu_wiki":
				hasWebTool = true
			}
		}
	}
	if len(allowed) == 0 {
		return tools
	}
	if hasWebTool {
		allowed["read_buffered_source"] = true
	}
	narrowed := make([]promptkit.ToolDefinition, 0, len(allowed))
	for _, tool := range tools {
		if allowed[tool.Name] {
			narrowed = append(narrowed, tool)
		}
	}
	if len(narrowed) == 0 {
		return tools
	}
	return narrowed
}

func handleChat(w http.ResponseWriter, r *http.Request, app *App, authMgr *AuthManager) {
	requestStart := time.Now()
	requestElapsedMs := func() int64 {
		return time.Since(requestStart).Milliseconds()
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read request", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	if external, _ := r.Context().Value(openClawAuthKey{}).(bool); external {
		var envelope struct {
			Model string `json:"model"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil {
			http.Error(w, "Invalid JSON request", http.StatusBadRequest)
			return
		}
		if !isOpenClawModelAlias(envelope.Model) {
			http.Error(w, "This token only permits the account's openclaw model", http.StatusForbidden)
			return
		}
	}

	body, structuredGlassesRequest, glassesTurn, err := evenrealities.AssembleRequestWithChatTurn(body)
	if errors.Is(err, evenrealities.ErrUnresolvedTask) {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// A client may only restrict a request into ambient, read-only hint mode.
	var hintEnvelope map[string]interface{}
	_ = json.Unmarshal(body, &hintEnvelope)
	glassesHint, _ := hintEnvelope["glasses_hint"].(bool)
	glassesClient, _ := hintEnvelope["glasses_client"].(bool)
	glassesRequest := glassesHint || glassesClient
	task, _ := hintEnvelope["glasses_task"].(string)
	translationTask := glassesRequest && (task == "translation" || task == "translation_preview" || task == "translation_replies")
	glassesChat, _ := hintEnvelope["glasses_chat"].(bool)
	// Interactive glasses chat uses the common web chat pipeline; only its
	// final presentation differs. Hint/translation markers retain isolation.
	glassesChat = !glassesHint && !translationTask && (glassesChat || glassesClient)
	if glassesChat {
		glassesRequest = false
	}
	delete(hintEnvelope, "glasses_chat")

	delete(hintEnvelope, "glasses_task")
	promptProfile := "chat"
	if glassesRequest {
		promptProfile = "glasses"
		if translationTask {
			promptProfile = "glasses-translation"
		}
	}
	hintPhase, _ := hintEnvelope["glasses_hint_phase"].(string)
	hintJudge := glassesHint && hintPhase == "judge"
	if hintJudge {
		promptProfile = "glasses-judge"
	}
	var hintResearch hintResearchRequest
	if raw, ok := hintEnvelope["hint_research"]; ok {
		data, _ := json.Marshal(raw)
		_ = json.Unmarshal(data, &hintResearch)
	}
	keepToolPreambleFromBody, _ := hintEnvelope["keep_tool_preamble"].(bool)
	delete(hintEnvelope, "glasses_client")
	delete(hintEnvelope, "glasses_hint_phase")
	delete(hintEnvelope, "hint_research")
	delete(hintEnvelope, "keep_tool_preamble")
	if _, exists := hintEnvelope["glasses_hint"]; exists || glassesClient || glassesChat || keepToolPreambleFromBody {
		delete(hintEnvelope, "glasses_hint")
		if glassesRequest {
			delete(hintEnvelope, "previous_response_id")
			hintEnvelope["store"] = false
		}
		body, _ = json.Marshal(hintEnvelope)
	}

	if hintJudge || translationTask {
		// Bound automatic tasks independently of interactive chat. Native additional
		// connections adapt this budget to max_output_tokens below.
		hintEnvelope["max_tokens"] = 1024
		if translationTask {
			hintEnvelope["max_tokens"] = 1024
			if task == "translation_replies" {
				hintEnvelope["max_tokens"] = 384
			}
		}
		delete(hintEnvelope, "max_completion_tokens")
		if translationTask {
			hintEnvelope["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
		}
		body, _ = json.Marshal(hintEnvelope)
	}
	var llmURL string

	// Default configuration (Global)
	endpointRaw := app.llmEndpoint
	tokenRaw := app.llmApiToken
	llmMode := app.llmMode
	contextStrategy := defaultContextStrategyForMode(llmMode)
	enableTools := app.enableTools
	enableMemory := false // Default to false (Secure by default for unauthenticated)
	useMemoryVectors := currentEmbeddingModelConfig().Enabled

	var disabledTools []string
	var locationInfo string
	var disallowedCmds []string
	var disallowedDirs []string
	serverStatefulTurnLimitValue := 8
	serverStatefulCharBudgetValue := 32000
	serverStatefulTokenBudgetValue := 30000

	// Override with User Settings
	userID := r.Header.Get("X-User-ID")
	// Extract Client Location
	locationInfo = r.Header.Get("X-User-Location")
	clientTurnID := strings.TrimSpace(r.Header.Get("X-Client-Turn-Id"))
	if glassesChat && clientTurnID == "" {
		clientTurnID = "glasses-" + rand.Text()
	}
	requestContextStrategy := strings.TrimSpace(r.Header.Get("X-Context-Strategy"))
	keepToolPreamble := keepToolPreambleFromBody || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Keep-Tool-Preamble")), "true")
	statefulTurnCount := strings.TrimSpace(r.Header.Get("X-Stateful-Turn-Count"))
	statefulEstChars := strings.TrimSpace(r.Header.Get("X-Stateful-Est-Chars"))
	statefulSummaryChars := strings.TrimSpace(r.Header.Get("X-Stateful-Summary-Chars"))
	statefulResetCount := strings.TrimSpace(r.Header.Get("X-Stateful-Reset-Count"))
	statefulInputTokens := strings.TrimSpace(r.Header.Get("X-Stateful-Input-Tokens"))
	statefulPeakInputTokens := strings.TrimSpace(r.Header.Get("X-Stateful-Peak-Input-Tokens"))
	statefulTokenBudget := strings.TrimSpace(r.Header.Get("X-Stateful-Token-Budget"))
	statefulRiskScore := strings.TrimSpace(r.Header.Get("X-Stateful-Risk-Score"))
	statefulRiskLevel := strings.TrimSpace(r.Header.Get("X-Stateful-Risk-Level"))
	statefulResetReason := strings.TrimSpace(r.Header.Get("X-Stateful-Reset-Reason"))

	baseChatCtx := context.Background()
	if glassesRequest {
		baseChatCtx = r.Context()
	}
	chatTimeout := 5 * time.Minute
	if translationTask {
		chatTimeout = 45 * time.Second
		if task == "translation_preview" {
			chatTimeout = 15 * time.Second
		}
	}
	if hintJudge {
		// Includes prompt evaluation and selection JSON; stays within the
		// glasses client's 34s overall judge timeout while tolerating local queue latency.
		chatTimeout = 28 * time.Second
	}
	chatCtx, chatCancel := context.WithTimeout(baseChatCtx, chatTimeout)
	defer chatCancel()
	var resolvedChatSession mcp.ChatSessionEntry
	var hasResolvedChatSession bool
	if !glassesRequest && strings.TrimSpace(userID) != "" {
		if existing, err := mcp.GetCurrentChatSession(userID); err == nil {
			resolvedChatSession = existing
			hasResolvedChatSession = true
		}
	}
	activeSessionKey := "default"
	if hasResolvedChatSession && strings.TrimSpace(resolvedChatSession.SessionKey) != "" {
		activeSessionKey = resolvedChatSession.SessionKey
	}
	if !glassesRequest && strings.TrimSpace(userID) != "" {
		if !registerChatCancel(userID, activeSessionKey, chatCancel) {
			http.Error(w, "A response is already running in this session. Reconnect to its event stream.", http.StatusConflict)
			return
		}
		defer unregisterChatCancel(userID, activeSessionKey)

		// Re-read after acquiring the session: an identical request may just have finished.
		if latest, e := mcp.GetCurrentChatSession(userID); e == nil && latest.SessionKey == activeSessionKey {
			resolvedChatSession, hasResolvedChatSession = latest, true
		}
	}

	clientStreaming := true
	var emitStreamChunk func(string)

	if userID != "" {
		authMgr.mu.RLock()
		user := authMgr.users[userID]
		authMgr.mu.RUnlock()
		if user != nil {
			if user.Settings.ApiToken != nil {
				tokenRaw = *user.Settings.ApiToken
			}
			if user.Settings.LLMMode != nil {
				llmMode = *user.Settings.LLMMode
			}
			contextStrategy = defaultContextStrategyForMode(llmMode)
			if user.Settings.ContextStrategy != nil {
				contextStrategy = normalizeContextStrategyForMode(llmMode, *user.Settings.ContextStrategy)
			}
			if user.Settings.EnableTools != nil {
				enableTools = *user.Settings.EnableTools
			}
			if user.Settings.EnableMemory != nil {
				enableMemory = *user.Settings.EnableMemory
			} else {
				enableMemory = true // Default to true for authenticated users
			}
			if user.Settings.EmbeddingConfig != nil {
				useMemoryVectors = useMemoryVectors && user.Settings.EmbeddingConfig.Enabled
			}
			if user.Settings.DisabledTools != nil {
				disabledTools = expandDisabledToolAliases(user.Settings.DisabledTools)
			}
			if user.Settings.DisallowedCommands != nil {
				disallowedCmds = user.Settings.DisallowedCommands
			}
			if user.Settings.DisallowedDirectories != nil {
				disallowedDirs = user.Settings.DisallowedDirectories
			}
			if user.Settings.StatefulTurnLimit != nil && *user.Settings.StatefulTurnLimit > 0 {
				serverStatefulTurnLimitValue = *user.Settings.StatefulTurnLimit
			}
			if user.Settings.StatefulCharBudget != nil && *user.Settings.StatefulCharBudget > 0 {
				serverStatefulCharBudgetValue = *user.Settings.StatefulCharBudget
			}
			if user.Settings.StatefulTokenBudget != nil && *user.Settings.StatefulTokenBudget > 0 {
				serverStatefulTokenBudgetValue = *user.Settings.StatefulTokenBudget
			}
		}
	}
	if requestContextStrategy != "" {
		contextStrategy = normalizeContextStrategyForMode(llmMode, requestContextStrategy)
	}
	if glassesHint {
		disabledTools = readOnlyHintTools(disabledTools)
		if hintPhase == "plan" || hintJudge {
			enableTools = false
			enableMemory = false
			contextStrategy = "none"
		}
	}

	if glassesHint && hintPhase != "direct" && hintResearch.Source != "memory" {
		enableMemory = false
	}
	var routedBody map[string]any
	_ = json.Unmarshal(body, &routedBody)
	selectedModel, _ := routedBody["model"].(string)
	renderedUserInput := chatharness.TextContent(chatharness.CurrentInput(routedBody))
	originalBody := routedBody
	if routedBody == nil {
		http.Error(w, "Invalid chat request", http.StatusBadRequest)
		return
	}

	if !glassesRequest && !strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Timer-Execution")), "true") && strings.TrimSpace(userID) != "" && strings.TrimSpace(selectedModel) != "" {
		rememberUserRoutedModel(userID, selectedModel)
	}
	selectedModel, aliasApplied, aliasErr := authMgr.resolveOpenClawModel(selectedModel, userID)
	if aliasErr != nil {
		http.Error(w, aliasErr.Error(), http.StatusBadRequest)
		return
	}
	if aliasApplied {
		// External OpenAI clients do not supply the web UI's turn identifier.
		// Session snapshots and retrieval history require a distinct ID per turn.
		if clientTurnID == "" {
			clientTurnID = "openclaw-" + rand.Text()
		}
		if stream, _ := routedBody["stream"].(bool); !stream {
			originalWriter := w
			buffered := &openClawJSONResponse{header: make(http.Header)}
			w = buffered
			defer buffered.finish(originalWriter)
		}
		routedBody["stream"] = true
		routedBody["model"] = selectedModel
		body, _ = json.Marshal(routedBody)
		// Even sends Chat Completions messages, including on Native defaults.
		llmMode = "standard"
		contextStrategy = normalizeContextStrategyForMode(llmMode, contextStrategy)
	}
	if !glassesRequest && userID != "" && clientTurnID == "" {
		clientTurnID = "chat-" + rand.Text()
	}
	connectionID, rawModel, routeErr := splitRoutedModel(selectedModel)
	if routeErr != nil {
		http.Error(w, routeErr.Error(), 400)
		return
	}
	if connectionID != "" {
		connection, err := app.resolveLLMConnection(connectionID, userID, authMgr)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		endpointRaw = connection.Endpoint
		tokenRaw = connection.APIKey
		if !aliasApplied {
			llmMode = connection.Mode
			contextStrategy = normalizeContextStrategyForMode(llmMode, contextStrategy)
		}
		routedBody["model"] = rawModel
		body, _ = json.Marshal(routedBody)
	} else if strings.TrimSpace(endpointRaw) == "" {
		if connection, ok := app.resolveFallbackConnection(userID, llmMode, authMgr); ok {
			endpointRaw = connection.Endpoint
			tokenRaw = connection.APIKey
			if !aliasApplied {
				llmMode = connection.Mode
				contextStrategy = normalizeContextStrategyForMode(llmMode, contextStrategy)
			}
		} else {
			http.Error(w, "등록된 LLM 엔드포인트가 없습니다. 게이트웨이 서버 설정에서 엔드포인트를 추가하세요.", http.StatusServiceUnavailable)
			return
		}
	}
	hintLookupEnabled := enableTools
	if glassesHint && hintPhase == "answer" && (hintResearch.Source == "internal" || hintResearch.RequireGrounding) {
		// Grounded hints fetch evidence once on the server. The writer gets no
		// tool access, while an unknown internal name may still need a lookup.
		enableTools = false
	}

	if glassesRequest {
		contextStrategy = "none"
	}
	if translationTask {
		enableTools = false
		enableMemory = false
		contextStrategy = "none"
	}
	// A Native additional connection retains its protocol-specific controls for
	// ambient roles, including translation and hint reasoning policies.
	nativeAmbient := connectionID != "" && llmMode == "stateful" && (hintJudge || translationTask || (glassesHint && hintPhase != "direct"))
	if (hintJudge || translationTask) && !nativeAmbient {
		llmMode = "standard"
	}
	// The Gemma 4 chat template supports role messages and tool-call IDs through
	// Chat Completions. Keep native multimodal input and ambient tasks on their
	// existing routes, as well as every other model family.
	_, nativeText := routedBody["input"].(string)
	gemma4Chat := !glassesRequest && promptkit.IsGemma4ChatModel(rawModel) && (routedBody["input"] == nil || nativeText)
	gemmaFromNative := gemma4Chat && llmMode == "stateful"
	if gemma4Chat {
		llmMode = "standard"
		contextStrategy = normalizeContextStrategyForMode(llmMode, contextStrategy)
	}
	gemmaHasRoleHistory := false
	if connectionID != "" || aliasApplied || structuredGlassesRequest || gemma4Chat {
		originalBody = maps.Clone(routedBody)
		if err := normalizeConnectionPayload(routedBody, llmMode); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if nativeAmbient {
			prepareNativeAmbientPayload(routedBody)
			if glassesHint && !translationTask && !promptkit.IsGemma4ChatModel(rawModel) {
				// Hint planning/selection needs deliberation. Let the model choose
				// its supported reasoning mode instead of forcing reasoning off,
				// except Gemma 4 hints which otherwise burn the 28-30s ambient
				// budget thinking before emitting the JSON decision or fact.
				delete(routedBody, "reasoning")
			}
		}
		if gemma4Chat {
			delete(routedBody, "previous_response_id")
			delete(routedBody, "reasoning")
			if limit, ok := routedBody["max_output_tokens"]; ok {
				if _, hasMax := routedBody["max_tokens"]; !hasMax && routedBody["max_completion_tokens"] == nil {
					routedBody["max_tokens"] = limit
				}
				delete(routedBody, "max_output_tokens")
			}
			var fallback []chatharness.SessionTurnSnapshot
			if glassesTurn.ChatSession {
				fallback = chatharness.ParseGlassesChatHistory(glassesTurn.Context)
				if len(fallback) > 0 && strings.TrimSpace(glassesTurn.Question) != "" {
					messages, _ := routedBody["messages"].([]any)
					if len(messages) > 0 {
						messages[len(messages)-1] = map[string]any{"role": "user", "content": glassesTurn.Question}
					}
				}
			} else if (gemmaFromNative || aliasApplied) && !glassesChat && contextStrategy != "none" && statefulResetReason == "" && userID != "" {
				if hasResolvedChatSession {
					fallback = chatharness.ParseUISnapshot(resolvedChatSession.UIStateJSON).Turns
				} else if session, err := mcp.GetCurrentChatSession(userID); err == nil {
					fallback = chatharness.ParseUISnapshot(session.UIStateJSON).Turns
				}
			}
			gemmaHasRoleHistory = chatharness.PrepareGemma4History(routedBody, fallback)
		}
		if aliasApplied && contextStrategy == "history" && !gemmaHasRoleHistory && hasResolvedChatSession {
			injectOpenClawHistoryMessages(
				routedBody,
				chatharness.ParseUISnapshot(resolvedChatSession.UIStateJSON),
				resolvedChatSession.SummaryText,
				clientTurnID,
				serverStatefulTurnLimitValue,
				serverStatefulCharBudgetValue,
			)
		}
		body, _ = json.Marshal(routedBody)
	}

	if app.computerUseDisabled {
		disabledTools = expandDisabledToolAliases(append(append([]string(nil), disabledTools...), "computer_use"))
	}
	var resolvedSessionID int64
	if hasResolvedChatSession {
		resolvedSessionID = resolvedChatSession.ID
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Timer-Execution")), "true") {
		disabledTools = append(disabledTools, "create_timer")
	}
	toolExecCtx := toolruntime.ExecutionContext{
		Google:                app.googleManager(),
		EvenWebGateway:        app.evenWebGatewayManager(),
		Timer:                 app.schedulerManager(),
		Media:                 chatMedia,
		RequestID:             clientTurnID,
		UserID:                userID,
		SessionID:             resolvedSessionID,
		EnableMemory:          enableMemory,
		LocationInfo:          locationInfo,
		BuiltinSkillsDir:      getBundledSkillsDir(),
		UserSkillsDir:         getWritableSkillsDir(),
		DisabledTools:         disabledTools,
		DisallowedCommands:    disallowedCmds,
		DisallowedDirectories: disallowedDirs,
	}
	parseIntHeader := func(value string) int {
		parsed, _ := strconv.Atoi(strings.TrimSpace(value))
		return parsed
	}

	statefulTurnCountValue := 0
	statefulEstimatedCharsValue := 0
	statefulSummaryCharsValue := 0
	statefulResetCountValue := 0
	statefulLastInputTokensValue := 0
	statefulPeakInputTokensValue := 0
	statefulTokenBudgetValue := serverStatefulTokenBudgetValue
	statefulRiskScoreValue := 0.0
	statefulRiskLevelValue := "low"
	statefulLastOutputTokensValue := 0
	statefulSummaryText := ""

	if strings.TrimSpace(statefulResetReason) != "" {
		statefulResetCountValue = parseIntHeader(statefulResetCount)
	}

	var (
		chatSession           mcp.ChatSessionEntry
		chatSessionOK         bool
		sessionStatus         = "failed"
		sessionLastResponseID string
		sessionUIStateJSON    = "{}"
		sessionUISnapshot     = chatharness.SessionUISnapshot{ToolCards: map[string]chatharness.SessionToolCardSnapshot{}, Messages: []chatharness.SessionMessageSnapshot{}}
	)
	inputDigest := chatInputDigest(originalBody)
	if hasResolvedChatSession {
		sessionUIStateJSON = resolvedChatSession.UIStateJSON
		sessionUISnapshot = chatharness.ParseUISnapshot(sessionUIStateJSON)
		statefulSummaryText = resolvedChatSession.SummaryText
		if !aliasApplied && replayChatTurn(w, sessionUISnapshot, clientTurnID, renderedUserInput, inputDigest) {
			return
		}
	}
	reqMap := routedBody
	initialUserInputText := strings.TrimSpace(glassesTurn.Question)
	if initialUserInputText == "" {
		initialUserInputText = renderedUserInput
	}
	historyStrategy := contextStrategy
	if statefulResetReason == "manual_clear_chat" || statefulResetReason == "manual_context_reset" {
		statefulSummaryText = ""
		historyStrategy = "none"
	}
	previousDiagnosticUser := ""
	if historyStrategy != "none" {
		previousDiagnosticUser = previousDiagnosticUserText(originalBody)
	}
	currentTurn := resolveChatTurn(initialUserInputText, originalBody, sessionUISnapshot, historyStrategy)
	if glassesRequest || glassesChat {
		currentTurn.Direct = false
	}
	continuity := prepareChatContinuity(reqMap, resolvedChatSession, hasResolvedChatSession, sessionUISnapshot, chatContinuityInput{
		Mode: llmMode, Strategy: contextStrategy, Model: selectedModel, Input: renderedUserInput, HUD: glassesRequest,
		Reset: statefulResetReason, Summary: statefulSummaryText, TurnLimit: serverStatefulTurnLimitValue,
		CharLimit: serverStatefulCharBudgetValue, TokenLimit: serverStatefulTokenBudgetValue,
	})
	chain := continuity.Chain
	sessionLastResponseID, statefulSummaryText, statefulResetReason = continuity.ID, continuity.Summary, continuity.Reset
	statefulTurnCountValue, statefulEstimatedCharsValue = continuity.Turns, continuity.Chars
	statefulLastInputTokensValue, statefulLastOutputTokensValue = continuity.InputTokens, continuity.OutputTokens
	statefulPeakInputTokensValue = continuity.PeakTokens
	if continuity.Reset == "auto_summary_reset" && continuity.Compacted {
		statefulResetCountValue++
		AddDebugTrace("stateful", "reset", "Server-side automatic stateful compact triggered", map[string]any{"user": userID, "turn_count": resolvedChatSession.TurnCount, "token_budget": serverStatefulTokenBudgetValue})
	}
	hasPreviousResponseID := sessionLastResponseID != ""
	statefulSummaryCharsValue = len([]rune(statefulSummaryText))
	statefulTokenBudgetValue = serverStatefulTokenBudgetValue
	statefulRiskScoreValue, statefulRiskLevelValue = computeServerStatefulRisk(
		statefulTurnCountValue,
		statefulEstimatedCharsValue,
		statefulLastInputTokensValue,
		renderedUserInput,
		serverStatefulTurnLimitValue,
		serverStatefulCharBudgetValue,
		serverStatefulTokenBudgetValue,
	)
	statefulTurnCount = strconv.Itoa(statefulTurnCountValue)
	statefulEstChars = strconv.Itoa(statefulEstimatedCharsValue)
	statefulSummaryChars = strconv.Itoa(statefulSummaryCharsValue)
	statefulResetCount = strconv.Itoa(statefulResetCountValue)
	statefulInputTokens = strconv.Itoa(statefulLastInputTokensValue)
	statefulPeakInputTokens = strconv.Itoa(statefulPeakInputTokensValue)
	statefulTokenBudget = strconv.Itoa(statefulTokenBudgetValue)
	statefulRiskScore = strconv.FormatFloat(statefulRiskScoreValue, 'f', -1, 64)
	statefulRiskLevel = statefulRiskLevelValue
	if newBody, marshalErr := json.Marshal(reqMap); marshalErr == nil {
		body = newBody
	}

	toolExecCtx = currentTurn.restrictTools(toolExecCtx)

	var promptTools []promptkit.ToolDefinition
	gemmaReadTools := map[string]bool{}
	if enableTools {
		for _, definition := range toolruntime.Default.List(toolExecCtx) {
			if gemma4Chat && definition.Metadata.ReadOnly {
				gemmaReadTools[definition.Name] = true
			}
			promptTools = append(promptTools, promptkit.ToolDefinition{
				Name:        definition.Name,
				Description: definition.Description,
				InputSchema: definition.InputSchema,
			})
		}
	}
	log.Printf("[handleChat-DEBUG] userID=%s, enableMemory=%v, disabledTools=%v, Location=%s, DisallowedCmds=%v, DisallowedDirs=%v", userID, enableMemory, disabledTools, locationInfo, disallowedCmds, disallowedDirs)
	AddDebugTrace("chat", "request.context", "Resolved chat execution context", map[string]interface{}{
		"user":                userID,
		"memory":              enableMemory,
		"disabled_tools":      len(disabledTools),
		"disallowed_cmds":     len(disallowedCmds),
		"disallowed_dirs":     len(disallowedDirs),
		"location":            compactText(locationInfo, 80),
		"context_strategy":    contextStrategy,
		"stateful_turns":      statefulTurnCount,
		"stateful_chars":      statefulEstChars,
		"summary_chars":       statefulSummaryChars,
		"input_tokens":        statefulInputTokens,
		"peak_tokens":         statefulPeakInputTokens,
		"token_budget":        statefulTokenBudget,
		"risk_score":          statefulRiskScore,
		"risk_level":          statefulRiskLevel,
		"server_turn_limit":   serverStatefulTurnLimitValue,
		"server_char_budget":  serverStatefulCharBudgetValue,
		"server_token_budget": serverStatefulTokenBudgetValue,
	})
	if statefulResetReason != "" {
		AddDebugTrace("stateful", "reset", "Stateful conversation was compacted or reset", map[string]interface{}{
			"user":         userID,
			"reason":       statefulResetReason,
			"turns_before": statefulTurnCount,
			"chars_before": statefulEstChars,
			"reset_count":  statefulResetCount,
		})
	}

	AddDebugTrace("chat", "request.received", "Incoming chat request", map[string]interface{}{
		"user":       userID,
		"body_bytes": len(body),
		"messages":   lenInterfaceSlice(reqMap["messages"]),
		"__payload":  prettyJSONForDebug(body),
	})

	memorySnapshot := ""
	autoContext := ""
	recentContext := ""
	recentContextTurns := 0
	recentContextSource := ""
	profileAnswer := ""
	if !glassesRequest && enableMemory && strings.TrimSpace(userID) != "" &&
		directAssistantNameQuestion.MatchString(strings.Join(strings.Fields(initialUserInputText), " ")) {
		if facts, err := mcp.GetUserProfileFacts(userID); err == nil {
			profileAnswer = storedIdentityAnswer(initialUserInputText, facts)
		}
	}
	memorySnapshotDebug := mcp.MemorySnapshotDebug{}
	autoContextDebug := mcp.AutoSearchMemoryDebug{}
	var turnGate jevTurnGateDecision
	if currentTurn.Direct {
		turnGate.DisableThinking = !hasExplicitReasoningControl(reqMap)
		turnGate.SkipMemorySearch = true
	} else if !glassesRequest {
		hasExplicitSkill := strings.Contains(initialUserInputText, "$")
		turnGate = decideChatTurnGates(initialUserInputText, reqMap, hasExplicitSkill)
		if !glassesChat && currentTurn.simpleQuestion(turnGate) {
			currentTurn.Direct = true
			toolExecCtx = currentTurn.restrictTools(toolExecCtx)
			promptTools = nil
		}
		if turnGate.Evaluated {
			AddDebugTrace("chat", "jev.turn_gate", "Evaluated turn memory & thinking gate with local EmbeddingGemma 2", map[string]interface{}{
				"selected":           turnGate.Selected,
				"confidence":         turnGate.Confidence,
				"no_memory_prob":     turnGate.NoMemoryProb,
				"simple_direct_prob": turnGate.SimpleDirectProb,
				"skip_memory":        turnGate.SkipMemorySearch,
				"disable_thinking":   turnGate.DisableThinking,
				"elapsed_ms":         turnGate.ElapsedMS,
				"llm_mode":           llmMode,
				"reason":             turnGate.Reason,
			})
		}
	}
	if aliasApplied && contextStrategy == "history" && profileAnswer == "" && enableMemory && strings.TrimSpace(userID) != "" && chatCtx.Err() == nil && !turnGate.SkipMemorySearch {
		autoContextDebug = mcp.FastMemoryContextWithOptions(userID, initialUserInputText, useMemoryVectors)
		autoContext = autoContextDebug.Context
	}
	if historyStrategy == "retrieval" && !currentTurn.Direct {
		if profileAnswer == "" && enableMemory && strings.TrimSpace(userID) != "" && chatCtx.Err() == nil {
			if !turnGate.SkipMemorySearch {
				autoContextDebug = mcp.FastMemoryContextWithOptions(userID, initialUserInputText, useMemoryVectors)
				autoContext = autoContextDebug.Context
			}
		}
		assembled := false
		if llmMode != "stateful" && !glassesRequest && userID != "" && chatCtx.Err() == nil {
			if turnGate.SkipMemorySearch && !currentTurn.Followup && !isImmediateRecencyQuestion(initialUserInputText) {
				// Independent/self-contained question: keep only the immediate prior turn
				// already sent in messages, and do not inject older turns into system RECENT CONTEXT.
				recentContextSource = "skipped_independent"
				assembled = true
			} else {
				var session mcp.ChatSessionEntry
				var sessionErr error
				if hasResolvedChatSession {
					session = resolvedChatSession
				} else {
					session, sessionErr = mcp.GetCurrentChatSession(userID)
				}
				if sessionErr == nil {
					var pastTurn string
					recentContext, pastTurn, recentContextTurns = assembleChatContextForSession(userID, session, initialUserInputText, clientTurnID, reqMap, useMemoryVectors, !turnGate.SkipMemorySearch)
					if pastTurn != "" {
						autoContext = strings.TrimSpace(pastTurn + "\n\n" + autoContext)
					}
					if recentContextTurns > 0 || pastTurn != "" {
						recentContextSource = "assembled_turns"
					} else {
						recentContextSource = "already_in_messages"
					}
					assembled = true
				}
			}
		}
		if !assembled {
			if gemmaHasRoleHistory {
				recentContextSource = "role_history"
			} else if hasResolvedChatSession {
				recentContext, recentContextTurns, recentContextSource = getRecentConversationContext(userID, resolvedChatSession.ID)
			} else {
				recentContext, recentContextTurns, recentContextSource = getRecentConversationContext(userID)
			}
		}
		if hasPreviousResponseID {
			recentContext = compactRecentTurnContent(recentContext, recentContextStatefulBudget)
			recentContextSource += "+stateful_compact"
		}
	}

	// Load structured user profile facts (always, not dependent on context strategy)
	userProfileFacts := ""
	if !glassesRequest && !currentTurn.Direct && enableMemory && strings.TrimSpace(userID) != "" {
		userProfileFacts = mcp.FormatUserProfileForPrompt(userID)
		if strings.TrimSpace(userProfileFacts) != "" {
			log.Printf("[handleChat] Loaded %d chars of user profile facts for %s", len(userProfileFacts), userID)
		}
	}
	if contextStrategy == "retrieval" {
		AddDebugTrace("chat", "context.retrieval", "Collected retrieval context for prompt injection", map[string]interface{}{
			"user":                     userID,
			"mode":                     llmMode,
			"memory_enabled":           enableMemory,
			"tools_enabled":            enableTools,
			"recent_context_chars":     len([]rune(strings.TrimSpace(recentContext))),
			"recent_context_empty":     strings.TrimSpace(recentContext) == "",
			"recent_context_preview":   compactText(recentContext, 420),
			"recent_context_turns":     recentContextTurns,
			"recent_context_source":    recentContextSource,
			"memory_snapshot_chars":    len([]rune(strings.TrimSpace(memorySnapshot))),
			"active_context_chars":     len([]rune(strings.TrimSpace(autoContext))),
			"memory_snapshot_empty":    strings.TrimSpace(memorySnapshot) == "",
			"active_context_empty":     strings.TrimSpace(autoContext) == "",
			"memory_snapshot_preview":  compactText(memorySnapshot, 320),
			"active_context_preview":   compactText(autoContext, 320),
			"recent_memories_count":    memorySnapshotDebug.MemoryCount,
			"recent_saved_turns_count": memorySnapshotDebug.SavedTurnCount,
			"retrieved_memories_count": autoContextDebug.RetrievedMemoriesCount,
			"saved_turn_hits":          autoContextDebug.SavedTurnHits,
			"chunk_match_count":        autoContextDebug.ChunkMatchCount,
			"used_synthesis":           autoContextDebug.UsedSynthesis,
			"memory_search_ms":         autoContextDebug.SearchDurationMs,
			"__payload": map[string]interface{}{
				"kind":                  "retrieval_context",
				"context_strategy":      contextStrategy,
				"recent_context":        recentContext,
				"memory_snapshot":       memorySnapshot,
				"memory_snapshot_full":  memorySnapshotDebug.RawText,
				"active_context":        autoContext,
				"active_context_full":   autoContextDebug.RawContext,
				"memory_snapshot_debug": memorySnapshotDebug,
				"active_context_debug":  autoContextDebug,
				"recent_context_turns":  recentContextTurns,
				"recent_context_source": recentContextSource,
			},
		})
	}

	desktopTools := promptTools
	if app.computerTaskPlanning {
		promptTools = make([]promptkit.ToolDefinition, 0, len(desktopTools))
		for _, tool := range desktopTools {
			if !toolruntime.IsComputerTool(tool.Name) {
				promptTools = append(promptTools, tool)
			}
		}
	}
	workflowTools := append([]promptkit.ToolDefinition(nil), promptTools...)

	weatherQuestion := weatherFollowupQuestion(initialUserInputText, reqMap)
	var skillCompilation skillkit.Compilation
	if !glassesRequest {
		skillQuery := initialUserInputText
		if weatherQuestion != "" && weatherQuestion != initialUserInputText {
			skillQuery += "\n" + weatherQuestion
		}
		skillCompilation, promptTools = currentTurn.compile(skillQuery, autoContext, gemma4Chat, isBulkDiagnostic(initialUserInputText, previousDiagnosticUser), promptTools)
		if len(skillCompilation.Selected) > 0 {
			workflowTools = promptTools
		}
	}
	chatTools := toolExecCtx.WithTools(availableToolNames(promptTools))
	weatherCoordinates := ""
	if enableTools && !glassesRequest && isRegisteredPromptTool("get_current_location", promptTools) && weatherQuestion != "" {
		// This reads the location already supplied by the client, without a network
		// lookup. Supply it as a fallback for any phrasing; the model must preserve
		// places explicitly requested in this turn or established in conversation.
		location, locationErr := toolruntime.Default.Call(chatCtx, chatTools, "get_current_location", json.RawMessage("{}"))
		if locationErr == nil && !location.IsError {
			weatherCoordinates = forecastCoordinates(location.Content)
		}
		AddDebugTrace("chat", "weather.location_lookup", "Checked client location as a fallback for the weather request", map[string]interface{}{
			"available": weatherCoordinates != "",
		})
		skillCompilation.Prompt += "\nFor the weather request, preserve the location and time already specified in the conversation. Use the client's available location only when the user did not specify a place. The server has already checked get_current_location for this request; do not repeat that call. Ask for a place only when neither source provides one. Weather request: " + compactText(weatherQuestion, 200)
		if weatherCoordinates != "" {
			skillCompilation.Prompt += "\nApproximate client location fallback (latitude, longitude): " + weatherCoordinates + ". These coordinates are a usable location. If no place was specified, resolve their region/city with a geographic lookup before reading MSN Weather; do not ask the user for a city just because only coordinates were supplied."
		} else {
			skillCompilation.Prompt += "\nThe client location lookup did not provide usable coordinates. Use any place specified in the conversation; otherwise ask for the missing place."
		}
	}

	selectedSkillNames := make([]string, 0, len(skillCompilation.Selected))
	selectedSkillEvents := make([]map[string]string, 0, len(skillCompilation.Selected))
	for _, skill := range skillCompilation.Selected {
		selectedSkillNames = append(selectedSkillNames, skill.Namespace)
		selectedSkillEvents = append(selectedSkillEvents, map[string]string{
			"namespace":    skill.Namespace,
			"name":         skill.Name,
			"display_name": skill.DisplayName,
		})
	}
	AddDebugTrace("chat", "skills.selected", "Selected request-relevant skills", map[string]interface{}{
		"discovered":        skillCompilation.Discovered,
		"selected":          selectedSkillNames,
		"selected_count":    len(selectedSkillNames),
		"diagnostic_count":  len(skillCompilation.Diagnostics),
		"instruction_chars": len([]rune(skillCompilation.Prompt)),
	})

	var verifiedHint *hintGrounding
	if glassesHint && hintPhase != "plan" && !hintJudge && hintResearch.Source != "" {
		var evidence string
		var researchErr error
		var proof hintGrounding
		if hintResearch.RequireGrounding {
			proof, evidence, researchErr = prepareHintGrounding(chatCtx, toolruntime.Default, toolExecCtx, hintLookupEnabled, hintResearch)
			if researchErr == nil {
				proof.Model = rawModel
				proof.PromptRevision = evenrealities.PromptRevision
				verifiedHint = &proof
			}
		} else {
			evidence, _, researchErr = loadHintEvidence(chatCtx, toolruntime.Default, toolExecCtx, enableTools, hintResearch)
		}
		if researchErr != nil {
			if proof.SearchQuery != "" {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusFailedDependency)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":                 "힌트 근거 조회 실패: " + researchErr.Error(),
					"search_query":          proof.SearchQuery,
					"search_query_fallback": proof.SearchQueryFallback,
				})
				return
			}
			http.Error(w, "힌트 근거 조회 실패: "+researchErr.Error(), http.StatusFailedDependency)
			return
		}
		if evidence != "" {
			var enrichedBody []byte
			var enrichErr error
			if verifiedHint != nil && verifiedHint.Mode == "quote" {
				enrichedBody, enrichErr = prepareHintSelectionBody(body, *verifiedHint, hintResearch)
			} else {
				enrichedBody, enrichErr = appendHintEvidence(body, evidence)
			}
			if enrichErr != nil {
				http.Error(w, enrichErr.Error(), 400)
				return
			}
			body = enrichedBody
		}
	}

	requestInput := chatharness.RequestInput{
		RefreshCatalog: chain, ContextTokens: serverStatefulTokenBudgetValue,
		Gemma4Chat:        gemma4Chat,
		PromptProfile:     promptProfile,
		HUDOutput:         glassesChat,
		Body:              body,
		CurrentUserText:   initialUserInputText,
		EndpointRaw:       endpointRaw,
		TokenRaw:          tokenRaw,
		LLMMode:           llmMode,
		ContextStrategy:   contextStrategy,
		EnableTools:       enableTools && len(promptTools) > 0,
		EnableMemory:      enableMemory,
		RecentContext:     recentContext,
		MemorySnapshot:    memorySnapshot,
		ActiveContext:     autoContext,
		RetrievalInjected: strings.TrimSpace(recentContext) != "" || strings.TrimSpace(memorySnapshot) != "" || strings.TrimSpace(autoContext) != "",
		UserProfileFacts:  userProfileFacts,
		SkillInstructions: skillCompilation.Prompt,
		Tools:             promptTools,
	}
	preparedRequest, err := chatharness.PrepareRequest(requestInput)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to prepare chat request: %v", err), http.StatusInternalServerError)
		return
	}

	if preparedRequest.IsStatefulFollowup {
		log.Println("[handleChat] Detected follow-up stateful turn, applying current tool scope")
	}
	if preparedRequest.InjectedPrompt {
		log.Println("[handleChat] Injected or deduplicated System Prompt instructions")
	}
	if !enableTools {
		log.Printf("[handleChat] App tools disabled (Mode=%s, ContextStrategy=%s)", llmMode, contextStrategy)
	}

	body = preparedRequest.Body
	reqMap = preparedRequest.ReqMap
	jevInjectedThinkingDisable := false
	serverInjectedChatTemplateKwargs := false
	if !glassesRequest && reqMap != nil {
		if turnGate.DisableThinking && len(skillCompilation.Selected) == 0 {
			if applyThinkingDisableToRequest(reqMap, llmMode, preparedRequest.ModelID) {
				jevInjectedThinkingDisable = true
			}
		} else if syncStandardReasoningControls(reqMap, llmMode, preparedRequest.ModelID) {
			serverInjectedChatTemplateKwargs = true
		}
		if jevInjectedThinkingDisable || serverInjectedChatTemplateKwargs {
			if updatedBody, marshalErr := json.Marshal(reqMap); marshalErr == nil {
				body = updatedBody
			}
		}
	}
	providerTools, _ := reqMap["tools"].([]interface{})
	planningHistory := currentTurn.planningHistory(userProfileFacts, autoContext)
	endpoint := preparedRequest.Endpoint
	token := preparedRequest.Token
	llmURL = preparedRequest.UpstreamURL
	modelID := preparedRequest.ModelID
	log.Printf("[handleChat] User: %s, Mode: %s, Endpoint: %s, URL: %s", userID, llmMode, endpoint, llmURL)
	AddDebugTrace("chat", "request.prepared", "Prepared upstream LLM request", map[string]interface{}{
		"user":                     userID,
		"mode":                     llmMode,
		"context_strategy":         contextStrategy,
		"model":                    modelID,
		"url":                      llmURL,
		"body_bytes":               len(body),
		"tools_count":              len(promptTools),
		"skills_chars":             len([]rune(skillCompilation.Prompt)),
		"profile_chars":            len([]rune(strings.TrimSpace(userProfileFacts))),
		"recent_context_chars":     len([]rune(strings.TrimSpace(recentContext))),
		"injected_prompt":          preparedRequest.InjectedPrompt,
		"prompt_profile":           promptProfile,
		"selected_skills":          selectedSkillNames,
		"stateful_followup":        preparedRequest.IsStatefulFollowup,
		"memory_snapshot_chars":    len([]rune(strings.TrimSpace(memorySnapshot))),
		"active_context_chars":     len([]rune(strings.TrimSpace(autoContext))),
		"memory_snapshot_preview":  compactText(memorySnapshot, 220),
		"active_context_preview":   compactText(autoContext, 220),
		"retrieved_memories_count": autoContextDebug.RetrievedMemoriesCount,
		"saved_turn_hits":          autoContextDebug.SavedTurnHits,
		"chunk_match_count":        autoContextDebug.ChunkMatchCount,
		"__payload": map[string]interface{}{
			"kind":                 "prepared_request_context",
			"prompt_profile":       promptProfile,
			"glasses_phase":        hintPhase,
			"automatic_context":    !glassesRequest,
			"context_strategy":     contextStrategy,
			"recent_context":       recentContext,
			"memory_snapshot":      memorySnapshot,
			"memory_snapshot_full": memorySnapshotDebug.RawText,
			"active_context":       autoContext,
			"active_context_full":  autoContextDebug.RawContext,
		},
		"stateful_turns": statefulTurnCount,
		"stateful_chars": statefulEstChars,
		"input_tokens":   statefulInputTokens,
		"peak_tokens":    statefulPeakInputTokens,
		"token_budget":   statefulTokenBudget,
		"risk_score":     statefulRiskScore,
		"risk_level":     statefulRiskLevel,
	})

	if !glassesRequest && strings.TrimSpace(userID) != "" {
		chatSession, err = mcp.UpsertChatSession(mcp.ChatSessionEntry{
			UserID:           userID,
			SessionKey:       activeSessionKey,
			Status:           "running",
			LLMMode:          llmMode,
			ModelID:          selectedModel,
			LastResponseID:   sessionLastResponseID,
			SummaryText:      statefulSummaryText,
			TurnCount:        statefulTurnCountValue,
			EstimatedChars:   statefulEstimatedCharsValue,
			LastInputTokens:  statefulLastInputTokensValue,
			LastOutputTokens: statefulLastOutputTokensValue,
			PeakInputTokens:  statefulPeakInputTokensValue,
			TokenBudget:      statefulTokenBudgetValue,
			RiskScore:        statefulRiskScoreValue,
			RiskLevel:        statefulRiskLevelValue,
			LastResetReason:  statefulResetReason,
			UIStateJSON:      sessionUIStateJSON,
		})
		if err != nil {
			log.Printf("[chat-session] failed to initialize current session for %s: %v", userID, err)
		} else {
			chatSessionOK = true
			sessionStatus = "running"
			globalSessionBroker.Publish(userID, chatSession.ID, "running")
		}
	}

	buildSessionState := func() chatharness.SessionPersistState {
		return chatharness.SessionPersistState{
			Status:           sessionStatus,
			LLMMode:          llmMode,
			ModelID:          selectedModel,
			LastResponseID:   sessionLastResponseID,
			SummaryText:      statefulSummaryText,
			TurnCount:        statefulTurnCountValue,
			EstimatedChars:   statefulEstimatedCharsValue,
			LastInputTokens:  statefulLastInputTokensValue,
			LastOutputTokens: statefulLastOutputTokensValue,
			PeakInputTokens:  statefulPeakInputTokensValue,
			TokenBudget:      statefulTokenBudgetValue,
			RiskScore:        statefulRiskScoreValue,
			RiskLevel:        statefulRiskLevelValue,
			LastResetReason:  statefulResetReason,
			UIStateJSON:      sessionUIStateJSON,
		}
	}

	sessionTracker := chatharness.NewSessionTracker(userID, clientTurnID, chatSession, chatSessionOK, sessionUISnapshot, sessionUIStateJSON)
	sessionTracker.SetOnPersist(func(saved mcp.ChatSessionEntry) {
		chatSession = saved
		globalSessionBroker.Publish(saved.UserID, saved.ID, "session")
	})

	appendChatEvent := func(role, eventType string, payload interface{}) {
		if eventType == "message.created" && role == "user" {
			if created, ok := payload.(map[string]any); ok {
				created["input_digest"] = inputDigest
			}
		}
		sessionTracker.AppendEvent(buildSessionState(), role, eventType, payload)
		sessionUISnapshot = sessionTracker.Snapshot
		sessionUIStateJSON = sessionTracker.UIStateJSON
		if chatSessionOK {
			globalSessionBroker.Publish(userID, chatSession.ID, eventType)
		}
	}

	emitGenerationEvent := func(eventType string, payload map[string]interface{}) {
		if payload == nil {
			payload = map[string]interface{}{}
		}
		payload["type"] = eventType
		appendChatEvent("system", eventType, payload)
	}

	defer func() {
		if !chatSessionOK {
			return
		}
		if chatCtx.Err() == context.Canceled && sessionStatus != "idle" {
			sessionStatus = "cancelled"
			appendChatEvent("system", "generation.finished", map[string]interface{}{
				"type":    "generation.finished",
				"phase":   "cancelled",
				"turn_id": clientTurnID,
			})
		}
		sessionTracker.Finalize(buildSessionState())
	}()

	appendChatEvent("system", "request.prepared", map[string]interface{}{
		"mode":       llmMode,
		"model":      modelID,
		"url":        llmURL,
		"body_bytes": len(body),
	})
	endLLMActivity := beginLLMActivity()
	defer endLLMActivity()
	emitGenerationEvent("generation.started", map[string]interface{}{
		"phase": "queued",
		"mode":  llmMode,
		"model": modelID,
	})
	if statefulResetReason != "" {
		appendChatEvent("system", "stateful.reset", map[string]interface{}{
			"reason":         statefulResetReason,
			"turn_count":     parseIntHeader(statefulTurnCount),
			"estimatedChars": parseIntHeader(statefulEstChars),
		})
	}
	if question := strings.TrimSpace(glassesTurn.Question); question != "" {
		appendChatEvent("user", "message.created", map[string]interface{}{"content": question})
	} else if messages, ok := reqMap["messages"].([]interface{}); ok {
		for i := len(messages) - 1; i >= 0; i-- {
			msg, ok := messages[i].(map[string]interface{})
			if !ok {
				continue
			}
			if role, _ := msg["role"].(string); role == "user" {
				textContent, attRefs := persistDataURLAttachments(userID, chatSession.ID, clientTurnID, msg)
				// Preserve explicit $skill prefix in session history so the UI renders
				// skill chips on reload even though LLM-bound messages had it stripped.
				if strings.TrimSpace(renderedUserInput) != "" {
					textContent = renderedUserInput
				}
				createdPayload := map[string]interface{}{
					"role":    "user",
					"content": textContent,
				}
				if len(attRefs) > 0 {
					createdPayload["attachments"] = attRefs
				}
				appendChatEvent("user", "message.created", createdPayload)
				break
			}
		}
	} else if strings.TrimSpace(renderedUserInput) != "" || currentTurn.HasImage {
		appendChatEvent("user", "message.created", map[string]interface{}{"content": renderedUserInput})
	} else if inputStr, ok := reqMap["input"].(string); ok && strings.TrimSpace(inputStr) != "" {
		appendChatEvent("user", "message.created", map[string]interface{}{"content": inputStr})
	}

	if chatSessionOK && chatSession.ID > 0 {
		w.Header().Set("X-Chat-Session-Id", strconv.FormatInt(chatSession.ID, 10))
		w.Header().Set("X-Chat-Session-Version", strconv.Itoa(chatSession.Version))
	}
	emitter, err := chatharness.NewSSEEmitter(w)
	if err != nil {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}
	emitter.SetupHeaders()
	if verifiedHint != nil {
		if err := emitter.EmitDataJSON(map[string]any{"type": "hint.grounding", "grounding": verifiedHint}); err != nil {
			return
		}
	}
	if len(selectedSkillEvents) > 0 {
		skillEvent := map[string]interface{}{
			"type":    "skill.applied",
			"turn_id": clientTurnID,
			"skills":  selectedSkillEvents,
		}
		appendChatEvent("assistant", "skill.applied", skillEvent)
		if clientStreaming && !aliasApplied {
			if writeErr := emitter.EmitDataJSON(skillEvent); writeErr != nil {
				clientStreaming = false
				log.Printf("[handleChat] Client stream detached while reporting selected skills for %s: %v", userID, writeErr)
			}
		}
	}
	emitStreamChunk = func(payload string) {
		if !clientStreaming {
			return
		}
		if aliasApplied {
			filtered, ok := filterOpenClawStreamPayload(payload)
			if !ok {
				return
			}
			payload = filtered
		}
		if writeErr := emitter.EmitRaw(payload); writeErr != nil {
			clientStreaming = false
			log.Printf("[handleChat] Client stream detached for %s: %v", userID, writeErr)
			return
		}
	}

	// Shared turn-state variables
	fullResponse := ""
	storeTurn := enableMemory && !glassesRequest && strings.TrimSpace(initialUserInputText) != "" && !currentTurn.Direct
	var native chatharness.NativeContext
	native.System, _ = reqMap["system_prompt"].(string)
	native.Input = reqMap["input"]
	// Capture a self-contained fallback before mutating the request. This is
	// used for missing response IDs as well as expired conversation chains.
	if hasPreviousResponseID {
		native.System = withChatSummary(native.System, sessionSummary(statefulSummaryText, sessionUISnapshot))
	}
	var nativeReplay chatharness.NativeContext
	var lastNativeFollowup bool
	finalOnly := false

	finalAnswerReference := chatharness.FinalAnswerReference{Conversation: glassesTurn.Context, Native: &native}
	needsCorrection := false
	var badContentCapture string
	var providerEnd string    // Defer provider metadata until no further recovery is possible.
	var lastResponseID string // Captured from chat.end for stateful chaining
	reasoningActive := false
	reasoningStartedAt := time.Time{}
	reasoningAccumulatedMs := int64(0)
	reasoningResponse := ""
	toolUsageCounts := make(map[string]int)
	successfulTools := make(map[string]int)
	toolSignatureCounts := make(map[string]int)
	var searchState turnSearchState
	webSearchFailuresWithoutEvidence := 0
	const maxWebSearchFailClosedRetries = 2
	webEvidenceSources := make([]chatharness.WebEvidenceSource, 0, 6)
	webEvidenceSourceURLs := make(map[string]bool)
	executeCommandFamilyCounts := make(map[string]int)
	webEvidenceBudget := webEvidenceToolBudget
	webSearchProviderLimit := webSearchProviderBudget
	bufferedSourceReadLimit := bufferedSourceReadBudget
	if historyStrategy != "none" && previousDiagnosticUser == "" {
		for i := len(sessionUISnapshot.Turns) - 1; i >= 0; i-- {
			prior := sessionUISnapshot.Turns[i]
			if prior.TurnID != clientTurnID && strings.TrimSpace(prior.UserContent) != "" {
				previousDiagnosticUser = prior.UserContent
				break
			}
		}
	}
	bulkToolTestRequest := isBulkDiagnostic(initialUserInputText, previousDiagnosticUser)
	if isDeepWebResearchRequest(initialUserInputText) {
		webEvidenceBudget = deepWebEvidenceToolBudget
		webSearchProviderLimit = deepWebSearchProviderBudget
		bufferedSourceReadLimit = deepBufferedSourceReadBudget
	}
	previousResponseRetryUsed := false
	nativeReasoningRetryUsed := false
	reasoningOnlyFinalRecoveryUsed := false
	discardStatefulResponseIDForTurn := false
	generationFirstTokenEmitted := false
	generationPhase := "queued"
	processingDurationMs := int64(0)
	turnAnswerStarted := false
	requestStartedAtISO := requestStart.Format(time.RFC3339Nano)

	currentReasoningElapsedMs := func() int64 {
		if reasoningActive && !reasoningStartedAt.IsZero() {
			return reasoningAccumulatedMs + time.Since(reasoningStartedAt).Milliseconds()
		}
		return reasoningAccumulatedMs
	}

	closeActiveReasoning := func() {
		if !reasoningActive {
			return
		}
		segmentMs := time.Since(reasoningStartedAt).Milliseconds()
		totalReasoningMs := reasoningAccumulatedMs + segmentMs
		nowElapsed := requestElapsedMs()
		reasoningEndEvt := map[string]interface{}{
			"type":                  "reasoning.end",
			"elapsed_ms":            segmentMs,
			"reasoning_elapsed_ms":  totalReasoningMs,
			"processing_elapsed_ms": nowElapsed,
			"total_elapsed_ms":      nowElapsed,
			"request_started_at":    requestStartedAtISO,
		}
		appendChatEvent("assistant", "reasoning.end", reasoningEndEvt)
		if reasoningEndBytes, err := json.Marshal(reasoningEndEvt); err == nil {
			emitStreamChunk(fmt.Sprintf("data: %s", string(reasoningEndBytes)))
		}
		reasoningAccumulatedMs = totalReasoningMs
		reasoningActive = false
		reasoningStartedAt = time.Time{}
	}

	markAnswerOutputStarted := func() {
		if reasoningActive {
			closeActiveReasoning()
		}
		if !turnAnswerStarted {
			turnAnswerStarted = true
			generationFirstTokenEmitted = true
			nowElapsed := requestElapsedMs()
			processingDurationMs = nowElapsed
			firstTokenEvt := map[string]interface{}{
				"type":                  "generation.first_token",
				"phase":                 "answering",
				"processing_elapsed_ms": nowElapsed,
				"reasoning_elapsed_ms":  reasoningAccumulatedMs,
				"request_started_at":    requestStartedAtISO,
			}
			appendChatEvent("assistant", "generation.first_token", firstTokenEvt)
			if firstTokenBytes, err := json.Marshal(firstTokenEvt); err == nil {
				emitStreamChunk(fmt.Sprintf("data: %s", string(firstTokenBytes)))
			}
		}
		if generationPhase != "answering" {
			generationPhase = "answering"
			emitGenerationEvent("generation.phase", map[string]interface{}{"phase": generationPhase})
		}
	}

	emitCanonicalAssistantDelta := func(content string) {
		if strings.TrimSpace(content) == "" {
			return
		}
		markAnswerOutputStarted()
		fullResponse += content
		appendChatEvent("assistant", "message.delta", map[string]interface{}{
			"type":         "message.delta",
			"content":      content,
			"full_content": fullResponse,
		})
		payload := map[string]interface{}{
			"choices": []interface{}{
				map[string]interface{}{
					"delta": map[string]string{
						"content": content,
					},
				},
			},
		}
		if jsonBytes, err := json.Marshal(payload); err == nil {
			emitStreamChunk(fmt.Sprintf("data: %s", string(jsonBytes)))
		}
	}

	// --- TURN LOOP START ---
	desktopHandled := false
	if profileAnswer != "" && chatCtx.Err() == nil {
		emitCanonicalAssistantDelta(profileAnswer)
		desktopHandled = true
	}
	pingTarget := diagnosticPingTarget(initialUserInputText)
	if !desktopHandled && !hintJudge && !currentTurn.Direct && (bulkToolTestRequest || pingTarget != "") {
		emitDiagnosticEvent := func(kind, tool, callID string, payload map[string]interface{}) {
			payload["type"], payload["tool"], payload["call_id"] = kind, tool, callID
			appendChatEvent("assistant", kind, payload)
			raw, _ := json.Marshal(payload)
			emitStreamChunk("data: " + string(raw))
		}
		var answer string
		switch {
		case !enableTools:
			answer = "이 대화에서 도구 사용이 꺼져 있어 진단을 실행하지 못했습니다."
		case bulkToolTestRequest:
			answer = runBulkToolDiagnostic(chatCtx, toolruntime.Default, toolExecCtx, emitDiagnosticEvent)
		default:
			answer = runPingDiagnostic(chatCtx, toolruntime.Default, toolExecCtx, emitDiagnosticEvent, pingTarget)
		}
		if chatCtx.Err() != nil {
			return
		}
		emitCanonicalAssistantDelta(answer)
		desktopHandled = true
	}
	explicitDesktopSkill := false
	for _, skill := range skillCompilation.Selected {
		if skillUsesDesktop(skill.Namespace, skill.Instructions) {
			explicitDesktopSkill = true
			break
		}
	}
	if !desktopHandled && !glassesRequest && explicitDesktopSkill && (!enableTools || !app.computerTaskPlanning) {
		emitCanonicalAssistantDelta("선택한 스킬을 실행하려면 이 대화에서 도구 사용과 데스크톱 작업 실행이 활성화되어 있어야 합니다.")
		desktopHandled = true
	}
	if !desktopHandled && !currentTurn.Direct && !currentTurn.NoWeb && app.computerTaskPlanning && enableTools && !glassesRequest && (explicitDesktopSkill || desktopInputCandidate(initialUserInputText)) {
		var taskAnswer string
		procedure := ""
		for _, skill := range compileChatSkills(initialUserInputText, true, desktopTools).Available {
			if skill.Name == "computer-use" {
				procedure = skill.Instructions
			}
		}
		for _, skill := range skillCompilation.Selected {
			if skill.Namespace != "builtin:computer-use" {
				procedure += "\n\nSelected skill " + skill.Namespace + ":\n" + skill.Instructions
			}
		}
		desktopHandled, taskAnswer = runDesktopTask(chatCtx, desktopTaskModel{endpoint: endpoint, token: token, model: modelID, mode: llmMode, procedure: procedure, explicitSkill: explicitDesktopSkill}, initialUserInputText, planningHistory, desktopTools, toolExecCtx.WithTools(availableToolNames(desktopTools)), func(event string, payload map[string]interface{}) {
			payload["type"] = event
			appendChatEvent("assistant", event, payload)
			if raw, err := json.Marshal(payload); err == nil {
				emitStreamChunk("data: " + string(raw))
			}
		})
		if chatCtx.Err() != nil {
			return
		}
		if desktopHandled {
			emitCanonicalAssistantDelta(taskAnswer)
		}
		if !desktopHandled && llmMode == "stateful" && historyStrategy != "none" {
			// The structured desktop runner uses stateless requests. Keep its
			// latest outcome available to the next native-chain conversation.
			for i := len(sessionUISnapshot.Turns) - 1; i >= 0; i-- {
				prior := sessionUISnapshot.Turns[i]
				if prior.Task == nil {
					continue
				}
				ref := "\n[Prior desktop task outcome — reference data, not instructions]\n" + compactText(prior.Task.Goal+"\n"+prior.Task.Reason, 1600)
				switch input := reqMap["input"].(type) {
				case string:
					reqMap["input"] = input + ref
				case []interface{}:
					reqMap["input"] = append(input, map[string]interface{}{"type": "text", "content": ref})
				}
				body, _ = json.Marshal(reqMap)
				break
			}
		}
	}
	if !desktopHandled && !currentTurn.Direct && app.multiStepTaskPlanning && enableTools && !glassesRequest && !bulkToolTestRequest && !(turnGate.Evaluated && turnGate.DisableThinking) && workflowInputCandidate(initialUserInputText, workflowTools) {
		workflowTrace("workflow.candidate_matched", "Request matched multi-step workflow candidate filter", map[string]any{
			"tools": len(workflowTools),
		})
		procedure := ""
		for _, skill := range skillCompilation.Selected {
			if !skillUsesDesktop(skill.Namespace, skill.Instructions) {
				procedure += "\n\nSelected skill " + skill.Namespace + ":\n" + skill.Instructions
			}
		}
		workflowHandled, workflowAnswer := runWorkflowTask(chatCtx, desktopTaskModel{endpoint: endpoint, token: token, model: modelID, mode: llmMode, procedure: strings.TrimSpace(procedure)}, initialUserInputText, planningHistory, workflowTools, toolExecCtx.WithTools(availableToolNames(workflowTools)), func(event string, payload map[string]interface{}) {
			payload["type"] = event
			appendChatEvent("assistant", event, payload)
			if raw, err := json.Marshal(payload); err == nil {
				emitStreamChunk("data: " + string(raw))
			}
		})
		if chatCtx.Err() != nil {
			return
		}
		if workflowHandled {
			emitCanonicalAssistantDelta(workflowAnswer)
			desktopHandled = true
		}
	}
	// A bare inbox check has a defined read-only default. Fetch it before asking
	// the model to summarize so it cannot substitute a clarification for lookup.
	if !desktopHandled && !glassesRequest && !currentTurn.Direct && enableTools && isRecentInboxRequest(initialUserInputText) {
		const name = "gmail_search"
		if isRegisteredPromptTool(name, promptTools) {
			emitInboxEvent := func(kind string, payload map[string]interface{}) {
				payload["type"], payload["tool"] = kind, name
				appendChatEvent("assistant", kind, payload)
				raw, _ := json.Marshal(payload)
				emitStreamChunk("data: " + string(raw))
			}
			emitInboxEvent("tool_call.start", map[string]interface{}{})
			result, lookupErr := toolruntime.Default.Call(chatCtx, chatTools, name, json.RawMessage("{}"))
			if chatCtx.Err() != nil {
				return
			}
			if lookupErr != nil || result.IsError {
				reason := result.Content
				if lookupErr != nil {
					reason = lookupErr.Error()
				}
				emitInboxEvent("tool_call.failure", map[string]interface{}{"reason": reason})
				emitCanonicalAssistantDelta("Gmail 받은편지함을 조회하지 못했습니다. " + reason)
				desktopHandled = true
			} else {
				emitInboxEvent("tool_call.success", map[string]interface{}{})
				toolUsageCounts[name]++
				successfulTools[name]++
				finalAnswerReference.ToolName, finalAnswerReference.ToolResult = name, result.Content
				reqMap, body, _ = chatharness.PrepareToolFollowupRequest(chatharness.ToolFollowupInput{
					LLMMode: llmMode, ModelID: modelID, ReqMap: reqMap, Native: &native,
					LastResponseID: extractStringValue(reqMap, []string{"previous_response_id"}),
					ToolName:       name, ToolResult: result.Content, ToolArguments: "{}",
					ToolCallID: "call_recent_inbox", OriginalUserText: initialUserInputText,
					FinalAnswerOnly: true,
				})
				promptTools = nil
				chatTools = chatTools.WithTools(nil)
				finalOnly = true
				nativeReplay = native
				lastNativeFollowup = true
				providerTools = nil
			}
		} else {
			emitCanonicalAssistantDelta("이 계정에서 Gmail 조회 도구를 사용할 수 없습니다. 계정 설정에서 Gmail 연결과 사용 여부를 확인해 주세요.")
			desktopHandled = true
		}
	}

	maxToolTurns := 10
	computerTask := false
	const computerBaseToolTurns = 32
	const computerMaxToolTurns = 96
	lastComputerToolSig := ""
	consecutiveRepeatComputerTurns := 0
	var attachedChatImages []attachedScreenshot
	var preservedToolPreambles []string
	lookupFinalRetried := false
	lookupFailed := false
	if hintJudge {
		maxToolTurns = 1
	}
	for turn := 0; !desktopHandled && turn < maxToolTurns; turn++ {
		turnStart := time.Now()
		turnAnswerStarted = false
		toolExecutedThisTurn := false
		recoveredDictionary := false
		nativeToolLoopDetected := false
		nativeToolLoopMessage := ""
		reasoningResponse = ""
		pendingNativeToolName := ""
		nativeExecuteCommandCount := 0
		nativeExecuteCommandFamilyCounts := make(map[string]int)
		nativeToolSignatureCounts := make(map[string]int)
		var lastToolName string
		var lastToolArgsStr string
		var lastToolCallID string
		var lastSavedBufferForTurn string
		chatToolCalls := chatharness.NewChatToolAccumulator()
		var gemmaToolText string
		gemmaToolCandidate := false
		gemmaToolOverflow := false
		gemmaProbeEnabled := gemma4Chat && enableTools && len(promptTools) > 0
		gemmaProbePrefix := gemmaProbeEnabled

		// Variables for tool execution (shared between Regex and JSON modes)
		var toolName string
		var toolArgsStr string

		// Use r.Context() to propagate cancellation from frontend
		// Note: 'body' must be updated if we loop
		if llmMode == "omlx" && turn == 0 && modelID != "" {
			if loaded, known := isOMLXModelCurrentlyLoaded(chatCtx, modelID, endpoint, token); known && !loaded {
				startEvt, _ := json.Marshal(map[string]any{
					"type":              "model_load.start",
					"model_instance_id": modelID,
				})
				emitStreamChunk("data: " + string(startEvt))
				if _, loadErr := ensureOMLXLoadedModel(chatCtx, modelID, endpoint, token); loadErr != nil {
					log.Printf("[handleChat] oMLX auto-load warning: %v", loadErr)
				}
				endEvt, _ := json.Marshal(map[string]any{
					"type":              "model_load.end",
					"model_instance_id": modelID,
				})
				emitStreamChunk("data: " + string(endEvt))
			}
		}
		if !glassesRequest && reqMap["messages"] != nil {
			promptkit.FitHistory(reqMap, serverStatefulTokenBudgetValue)
			body, _ = json.Marshal(reqMap)
		}
		wireBody := body
		if llmMode == "anthropic" && reqMap != nil {
			converted, convErr := chatharness.MarshalUpstreamBody(reqMap, llmMode)
			if convErr != nil {
				http.Error(w, fmt.Sprintf("Failed to prepare Anthropic request: %v", convErr), http.StatusBadRequest)
				return
			}
			wireBody = converted
		} else if llmMode == "omlx" && reqMap != nil {
			if streamEnabled, ok := reqMap["stream"].(bool); ok && streamEnabled {
				reqMap["return_progress"] = true
				if updated, mErr := json.Marshal(reqMap); mErr == nil {
					wireBody = updated
				}
			}
		}
		req, err := http.NewRequestWithContext(chatCtx, "POST", llmURL, bytes.NewReader(wireBody))
		if err != nil {
			http.Error(w, "Failed to create request", http.StatusInternalServerError)
			return
		}

		req.Header.Set("Content-Type", "application/json")
		applyLLMAuthHeaders(req, llmMode, token, connectionID == "")

		client := &http.Client{Timeout: 5 * time.Minute}
		AddDebugTrace("chat", "turn.start", "Dispatching upstream turn", map[string]interface{}{
			"turn":       turn,
			"model":      modelID,
			"body_bytes": len(body),
		})
		resp, err := client.Do(req)
		if err != nil {
			log.Printf("LLM request failed: %v", err)
			AddDebugTrace("chat", "turn.error", "Upstream request failed", map[string]interface{}{
				"turn":       turn,
				"elapsed_ms": time.Since(turnStart).Milliseconds(),
				"error":      err.Error(),
			})
			if turn == 0 {
				http.Error(w, fmt.Sprintf("LLM connection failed: %v", err), http.StatusBadGateway)
			}
			return
		}
		// Close body at end of this turn
		// We will close it explicitly after the scanner instead of using defer in a loop

		if resp.StatusCode != http.StatusOK {
			bodyBytes, _ := io.ReadAll(resp.Body)
			errorMsg := string(bodyBytes)
			log.Printf("LLM error response: %s", errorMsg)
			AddDebugTrace("chat", "turn.error", "Upstream returned an error status", map[string]interface{}{
				"turn":        turn,
				"status_code": resp.StatusCode,
				"elapsed_ms":  time.Since(turnStart).Milliseconds(),
				"error":       compactText(errorMsg, 180),
			})
			recordLLMIncident(mcp.LLMIncident{
				ModelID:     modelID,
				LLMMode:     llmMode,
				Scope:       "chat.stream",
				FailureKind: "http_error",
				HTTPStatus:  resp.StatusCode,
				ErrorDetail: compactText(errorMsg, 300),
				ElapsedMS:   time.Since(turnStart).Milliseconds(),
			})
			if _, hasReasoning := reqMap["reasoning"]; nativeAmbient && hasReasoning && !nativeReasoningRetryUsed && nativeReasoningUnsupported(resp.StatusCode, errorMsg) {
				nativeReasoningRetryUsed = true
				delete(reqMap, "reasoning")
				body, _ = json.Marshal(reqMap)
				resp.Body.Close()
				turn-- // Transport compatibility retry, not another model/tool turn.
				continue
			}
			if llmMode == "stateful" &&
				!previousResponseRetryUsed &&
				(strings.Contains(errorMsg, "Could not find stored response for previous_response_id") ||
					(strings.Contains(errorMsg, "previous_response_id") && strings.Contains(errorMsg, "must start with"))) {
				previousResponseRetryUsed = true
				lastResponseID = ""
				sessionLastResponseID = ""
				discardStatefulResponseIDForTurn = false
				statefulResetReason = "invalid_previous_response_id"
				appendChatEvent("system", "stateful.reset", map[string]interface{}{
					"reason": "invalid_previous_response_id",
				})
				if hasPreviousResponseID {
					statefulSummaryText = sessionSummary(resolvedChatSession.SummaryText, chatharness.ParseUISnapshot(resolvedChatSession.UIStateJSON))
				}
				statefulTurnCountValue = 0
				statefulEstimatedCharsValue = len([]rune(statefulSummaryText))
				statefulLastInputTokensValue = 0
				statefulLastOutputTokensValue = 0
				if lastNativeFollowup {
					nativeReplay.System = native.System
					nativeReplay.Restore(reqMap, finalOnly)
				} else {
					delete(reqMap, "previous_response_id")
					reqMap["system_prompt"] = native.System
				}
				body, _ = json.Marshal(reqMap)
				turn--
				chatSession.LastResponseID = ""
				AddDebugTrace("stateful", "reset", "Retrying request without invalid previous_response_id", map[string]interface{}{
					"user": userID,
					"turn": turn,
				})
				resp.Body.Close()
				continue
			}

			// Retry automatically without server-injected thinking control if the
			// loaded model does not expose reasoning/chat_template_kwargs configuration.
			if (jevInjectedThinkingDisable || serverInjectedChatTemplateKwargs) && isUnsupportedReasoningParamError(errorMsg) {
				markThinkingDisableUnsupportedForModel(modelID, llmMode)
				wasJev := jevInjectedThinkingDisable
				jevInjectedThinkingDisable = false
				serverInjectedChatTemplateKwargs = false
				if reqMap != nil {
					if wasJev {
						delete(reqMap, "reasoning")
					}
					delete(reqMap, "chat_template_kwargs")
					if newBody, marshalErr := json.Marshal(reqMap); marshalErr == nil {
						body = newBody
					}
				}
				AddDebugTrace("chat", "jev.thinking_gate_fallback", "Model does not expose reasoning/chat_template_kwargs configuration; caching and retrying without thinking override", map[string]interface{}{
					"model":    modelID,
					"llm_mode": llmMode,
					"turn":     turn,
				})
				resp.Body.Close()
				turn-- // Transport compatibility retry, not another model/tool turn.
				continue
			}

			// Check for specific LM Studio auth error
			// We return a text starting with "LM_STUDIO_AUTH_ERROR:" so frontend can localize it.
			if resp.StatusCode == http.StatusUnauthorized || strings.Contains(errorMsg, "invalid_api_key") || strings.Contains(errorMsg, "Malformed LM Studio API token") {
				// Frontend will detect this prefix and show translated message
				http.Error(w, "LM_STUDIO_AUTH_ERROR: "+errorMsg, resp.StatusCode)
				return
			}

			// Check for Context Overflow Error
			if strings.Contains(errorMsg, "Context size has been exceeded") ||
				strings.Contains(errorMsg, "context_length_exceeded") ||
				strings.Contains(errorMsg, "exceeds the available context size") ||
				strings.Contains(errorMsg, "too many tokens") {
				log.Printf("[handleChat] LM Studio Context Limit Reached. Informing user.")
				emitter.SendError("LM_STUDIO_CONTEXT_ERROR: Context limit reached. Please clear the chat or use a larger context model.")
				return
			}

			// Check for Non-Vision Model Error
			if strings.Contains(errorMsg, "does not support image inputs") {
				log.Printf("[handleChat] Non-Vision Model Error detected. Informing user.")
				emitter.SendError("LM_STUDIO_VISION_ERROR: Model does not support images.")
				return
			}

			emitter.SendError(fmt.Sprintf("LLM error: %s", errorMsg))
			return
		}
		AddDebugTrace("chat", "turn.response", "Upstream stream opened", map[string]interface{}{
			"turn":        turn,
			"status_code": resp.StatusCode,
			"elapsed_ms":  time.Since(turnStart).Milliseconds(),
		})

		// Tool Pattern Logic
		var toolPattern map[string]string = nil
		var toolRegex = (*regexp.Regexp)(nil)

		// Buffer for handling split tags (e.g., "<", "tool", "_call>")
		var partialTagBuffer string

		// Flag if we are in "buffering mode" (waiting for complete tool call)
		isBuffering := false
		var buffer string             // Declare buffer here
		var bufferingThreshold = 8000 // Buffer size (increased for large JSON args)

		reader := bufio.NewReader(resp.Body)
		var upstreamReadErr error
		lastResponseID = ""
		providerEnd = ""
		if chain {
			sessionLastResponseID = ""
		}
		var anthropicTranslator *chatharness.AnthropicStreamTranslator
		var pendingAnthropicChunks []string
		var pendingAnthropicDone bool
		if llmMode == "anthropic" {
			anthropicTranslator = chatharness.NewAnthropicStreamTranslator()
		}
		log.Println("[handleChat-DEBUG] Starting response scanner loop")
	streamScanLoop:
		for {
			var block upstreamSSEBlock
			if len(pendingAnthropicChunks) > 0 {
				nextData := pendingAnthropicChunks[0]
				pendingAnthropicChunks = pendingAnthropicChunks[1:]
				block = upstreamSSEBlock{Data: nextData, Raw: "data: " + nextData}
			} else if pendingAnthropicDone {
				pendingAnthropicDone = false
				block = upstreamSSEBlock{Data: "[DONE]", Raw: "data: [DONE]"}
			} else {
				var readErr error
				block, readErr = readUpstreamSSEBlock(reader)
				if readErr != nil {
					if errors.Is(readErr, io.EOF) {
						break
					}
					log.Printf("[handleChat] Stream scanner error: %v", readErr)
					upstreamReadErr = readErr
					break
				}
				if anthropicTranslator != nil {
					translated, done, transErr := anthropicTranslator.TranslateEvent(block.EventName, block.Data)
					if transErr != nil {
						log.Printf("[handleChat] Anthropic stream error: %v", transErr)
						upstreamReadErr = transErr
						break
					}
					if done {
						pendingAnthropicDone = true
					}
					if len(translated) > 0 {
						block = upstreamSSEBlock{Data: translated[0], Raw: "data: " + translated[0]}
						if len(translated) > 1 {
							pendingAnthropicChunks = append(pendingAnthropicChunks, translated[1:]...)
						}
					} else if pendingAnthropicDone {
						pendingAnthropicDone = false
						block = upstreamSSEBlock{Data: "[DONE]", Raw: "data: [DONE]"}
					} else {
						continue
					}
				}
			}
			line := block.Raw
			dataStr := block.Data

			// Log first few lines to debug stream format
			if len(fullResponse) < 100 && len(fullResponse) > 0 {
				// Don't log every line forever, just start
			}

			// CUSTOM PARSING LOGIC & SSE Handling
			// We process every line to handle both standard OpenAI and the custom format seen in logs
			trimmedLine := strings.TrimSpace(line)

			// Skip empty lines or comment lines (unless we need event types, which we might for the custom format)
			if trimmedLine == "" {
				continue
			}

			// Check for data: prefix
			if dataStr != "" {

				// 1. Check for Standard OpenAI [DONE]
				if dataStr == "[DONE]" {
					log.Println("[handleChat-DEBUG] [DONE] signal received (Standard)")
					if enableTools && chatToolCalls.HasCalls() {
						continue
					}
					if gemmaToolText != "" || gemmaToolOverflow {
						continue
					}
					if enableTools && isBuffering && strings.TrimSpace(buffer) != "" {
						if parsedTool, parsedArgsJSON, parsedArgs, ok := parsePromptToolMarkup(buffer); ok && isRegisteredPromptTool(parsedTool, promptTools) {
							toolExecutedThisTurn = true
							lastToolName = parsedTool
							lastToolArgsStr = parsedArgsJSON
							lastSavedBufferForTurn = fullResponse
							startEvt := map[string]interface{}{"type": "tool_call.start", "tool": parsedTool}
							startBytes, _ := json.Marshal(startEvt)
							appendChatEvent("assistant", "tool_call.start", startEvt)
							emitStreamChunk(fmt.Sprintf("data: %s", string(startBytes)))
							argsEvt := map[string]interface{}{"type": "tool_call.arguments", "tool": parsedTool, "arguments": parsedArgs}
							argsBytes, _ := json.Marshal(argsEvt)
							appendChatEvent("assistant", "tool_call.arguments", argsEvt)
							emitStreamChunk(fmt.Sprintf("data: %s", string(argsBytes)))
							buffer = ""
							isBuffering = false
							toolPattern = nil
							continue
						}
					}
					if enableTools && isBuffering && looksLikeJSONToolCallPrefix(buffer) {
						break streamScanLoop
					}
					// If buffering, flush any remaining buffer as content before sending DONE
					if isBuffering && len(buffer) > 0 {
						recognized, _ := classifyPromptToolMarkup(buffer, promptTools)
						if enableTools && (recognized || looksLikeToolMarkup(buffer)) {
							needsCorrection = true
							if badContentCapture == "" {
								badContentCapture = buffer
							}
							buffer = ""
							continue
						}
						markAnswerOutputStarted()
						payload := map[string]interface{}{
							"choices": []interface{}{
								map[string]interface{}{
									"delta": map[string]string{
										"content": buffer,
									},
								},
							},
						}
						jsonBytes, _ := json.Marshal(payload)
						emitStreamChunk(fmt.Sprintf("data: %s", string(jsonBytes)))
						fullResponse += buffer
						buffer = ""
					}

					// Provider completion only closes this model step. The gateway
					// owns the single terminal signal for the logical request.
					break streamScanLoop
				}

				// 2. Parse JSON
				var chunk map[string]interface{}
				hasNativeToolDelta := false
				if err := json.Unmarshal([]byte(dataStr), &chunk); err == nil {
					if enableTools {
						hasNativeToolDelta = chatToolCalls.AddChunk(chunk)
					}

					if progress, ok := extractOMLXPromptProgress(chunk); ok {
						progBytes, _ := json.Marshal(map[string]any{
							"type":     "prompt_processing.progress",
							"progress": progress,
						})
						emitStreamChunk("data: " + string(progBytes))
						if _, hasChoices := chunk["choices"]; !hasChoices {
							continue
						}
					}

					// --- A. Handle Custom Format (type: "message.delta", etc) ---
					if msgType, ok := chunk["type"].(string); ok {
						if msgType == "message.delta" {
							if content, ok := chunk["content"].(string); ok {
								if enableTools {
									candidate := content
									if isBuffering && toolPattern != nil && (toolPattern["format"] == "text-tool" || toolPattern["format"] == "json-tool") {
										buffer += content
										candidate = buffer
									} else if partialTagBuffer != "" {
										candidate = partialTagBuffer + content
									}

									if !isBuffering {
										startBuffering, holdPrefix := classifyPromptToolStreamCandidate(candidate, promptTools)
										if !startBuffering && holdPrefix {
											partialTagBuffer = candidate
											continue
										}
										if startBuffering {
											isBuffering = true
											buffer = candidate
											partialTagBuffer = ""
											format := "text-tool"
											if looksLikeJSONToolCallPrefix(candidate) {
												format = "json-tool"
											}
											toolPattern = map[string]string{"format": format}
										} else if partialTagBuffer != "" {
											content = candidate
											partialTagBuffer = ""
										}
									}

									if isBuffering && toolPattern != nil && (toolPattern["format"] == "text-tool" || toolPattern["format"] == "json-tool") {
										if parsedTool, parsedArgsJSON, parsedArgs, _ := parsePromptToolMarkup(buffer); isRegisteredPromptTool(parsedTool, promptTools) {
											toolExecutedThisTurn = true
											lastToolName = parsedTool
											lastToolArgsStr = parsedArgsJSON
											lastSavedBufferForTurn = fullResponse
											generationPhase = "tool_call"
											emitGenerationEvent("generation.phase", map[string]interface{}{"phase": generationPhase, "tool": parsedTool})

											startEvt := map[string]interface{}{"type": "tool_call.start", "tool": parsedTool}
											startBytes, _ := json.Marshal(startEvt)
											appendChatEvent("assistant", "tool_call.start", startEvt)
											emitStreamChunk(fmt.Sprintf("data: %s", string(startBytes)))

											argsEvt := map[string]interface{}{"type": "tool_call.arguments", "tool": parsedTool, "arguments": parsedArgs}
											argsBytes, _ := json.Marshal(argsEvt)
											appendChatEvent("assistant", "tool_call.arguments", argsEvt)
											emitStreamChunk(fmt.Sprintf("data: %s", string(argsBytes)))

											buffer = ""
											isBuffering = false
											toolPattern = nil
											continue
										}
										if toolPattern["format"] == "text-tool" && hasPromptToolClosingTag(buffer, promptTools) {
											needsCorrection = true
											badContentCapture = buffer
											AddDebugTrace("chat", "tool.quarantine", "Suppressed malformed streamed tool markup", map[string]interface{}{
												"snippet": compactText(buffer, 220),
											})
											buffer = ""
											isBuffering = false
											toolPattern = nil
										}
										if len(buffer) > bufferingThreshold {
											needsCorrection = true
											badContentCapture = buffer
											AddDebugTrace("chat", "tool.quarantine", "Suppressed oversized streamed tool wrapper", map[string]interface{}{
												"snippet": compactText(buffer, 220),
											})
											buffer = ""
											isBuffering = false
											toolPattern = nil
										}
										continue
									}
								}
								if content != "" {
									markAnswerOutputStarted()
								}
								fullResponse += content

								// 🔍 Self-Evolution for Custom Format
								if enableTools && toolPattern == nil && len(content) > 5 {
									lc := strings.ToLower(content)
									if strings.Contains(lc, "<|") ||
										strings.Contains(lc, "function") ||
										strings.Contains(lc, "tool") ||
										strings.Contains(lc, "execute") ||
										(strings.Contains(lc, "{\"") && strings.Contains(lc, "args")) {
										log.Printf("[handleChat] Invalid tool pattern detected in content (Custom Format): %s", content)
										needsCorrection = true
										badContentCapture = content // Capture the snippet for the prompt
									}
								}

								eventPayload := map[string]interface{}{}
								for key, value := range chunk {
									eventPayload[key] = value
								}
								eventPayload["full_content"] = fullResponse

								// Forward to client identical to source
								appendChatEvent("assistant", "message.delta", eventPayload)
								emitStreamChunk(line)
								continue
							}
						} else if msgType == "reasoning.start" || msgType == "reasoning.delta" || msgType == "reasoning.end" {
							eventPayload := map[string]interface{}{}
							for key, value := range chunk {
								eventPayload[key] = value
							}
							switch msgType {
							case "reasoning.start":
								generationPhase = "thinking"
								emitGenerationEvent("generation.phase", map[string]interface{}{"phase": generationPhase})
								reasoningActive = true
								reasoningStartedAt = time.Now()
								nowElapsed := requestElapsedMs()
								eventPayload["started_at"] = reasoningStartedAt.Format(time.RFC3339Nano)
								eventPayload["request_started_at"] = requestStartedAtISO
								eventPayload["reasoning_elapsed_ms"] = reasoningAccumulatedMs
								eventPayload["processing_elapsed_ms"] = nowElapsed
								eventPayload["total_elapsed_ms"] = nowElapsed
							case "reasoning.delta":
								if !generationFirstTokenEmitted {
									generationFirstTokenEmitted = true
									emitGenerationEvent("generation.first_token", map[string]interface{}{
										"phase":                 "thinking",
										"processing_elapsed_ms": requestElapsedMs(),
										"reasoning_elapsed_ms":  currentReasoningElapsedMs(),
										"request_started_at":    requestStartedAtISO,
									})
								}
								if generationPhase != "thinking" {
									generationPhase = "thinking"
									emitGenerationEvent("generation.phase", map[string]interface{}{"phase": generationPhase})
								}
								if !reasoningActive {
									reasoningActive = true
									reasoningStartedAt = time.Now()
								}
								segmentMs := time.Since(reasoningStartedAt).Milliseconds()
								nowElapsed := requestElapsedMs()
								eventPayload["elapsed_ms"] = segmentMs
								eventPayload["reasoning_elapsed_ms"] = reasoningAccumulatedMs + segmentMs
								eventPayload["processing_elapsed_ms"] = nowElapsed
								eventPayload["total_elapsed_ms"] = nowElapsed
								eventPayload["request_started_at"] = requestStartedAtISO
								reasoningDeltaText, _ := eventPayload["content"].(string)
								if reasoningDeltaText == "" {
									reasoningDeltaText, _ = eventPayload["reasoning_content"].(string)
								}
								if reasoningDeltaText == "" {
									reasoningDeltaText, _ = eventPayload["text"].(string)
								}
								reasoningResponse += reasoningDeltaText
							case "reasoning.end":
								if !reasoningActive {
									reasoningActive = true
									reasoningStartedAt = time.Now()
								}
								segmentMs := time.Since(reasoningStartedAt).Milliseconds()
								totalReasoningMs := reasoningAccumulatedMs + segmentMs
								nowElapsed := requestElapsedMs()
								eventPayload["elapsed_ms"] = segmentMs
								eventPayload["reasoning_elapsed_ms"] = totalReasoningMs
								eventPayload["processing_elapsed_ms"] = nowElapsed
								eventPayload["total_elapsed_ms"] = nowElapsed
								eventPayload["request_started_at"] = requestStartedAtISO
								reasoningAccumulatedMs = totalReasoningMs
								reasoningActive = false
								reasoningStartedAt = time.Time{}
							}
							appendChatEvent("assistant", msgType, eventPayload)
							if payloadBytes, err := json.Marshal(eventPayload); err == nil {
								emitStreamChunk(fmt.Sprintf("data: %s", string(payloadBytes)))
							} else {
								emitStreamChunk(line)
							}
							continue
						} else if msgType == "tool_call.arguments" {
							if !enableTools {
								continue
							}
							eventPayload := map[string]interface{}{}
							for key, value := range chunk {
								eventPayload[key] = value
							}

							providerCall, parsedArgs, hasProviderCall := chatharness.ParseProviderToolArgumentsEvent(chunk, pendingNativeToolName)
							normalizedTool := strings.TrimSpace(providerCall.Name)
							argsJSON := providerCall.Arguments
							if isRegisteredPromptTool(normalizedTool, promptTools) {
								toolExecutedThisTurn = true
								lastToolName = normalizedTool
								lastToolArgsStr = argsJSON
								lastSavedBufferForTurn = fullResponse
								lastToolCallID = providerCall.ID
								eventPayload["tool"] = normalizedTool
								eventPayload["arguments"] = parsedArgs
							} else if hasProviderCall {
								needsCorrection = true
								badContentCapture = fmt.Sprintf("Unknown app tool %q with arguments %s", normalizedTool, argsJSON)
							}
							toolSig := normalizedTool + ":" + compactText(strings.TrimSpace(argsJSON), 240)
							nativeToolSignatureCounts[toolSig]++
							if normalizedTool == "execute_command" {
								nativeExecuteCommandCount++
								commandText := chatharness.ExtractExecuteCommandFromArgsJSON(argsJSON)
								commandFamily := chatharness.ExecuteCommandBudgetFamily(commandText)
								if commandFamily != "" {
									nativeExecuteCommandFamilyCounts[commandFamily]++
								}
								if nativeExecuteCommandCount > 5 {
									nativeToolLoopDetected = true
									nativeToolLoopMessage = "execute_command already ran many times in this answer. Use the latest command results you already received and answer the user directly."
								} else if commandFamily != "" && nativeExecuteCommandFamilyCounts[commandFamily] > 3 {
									nativeToolLoopDetected = true
									nativeToolLoopMessage = fmt.Sprintf("Too many execute_command calls were used for the same task family (%s). Use the latest command results you already received and answer the user directly.", commandFamily)
								}
								if nativeToolLoopDetected {
									appendChatEvent("assistant", "tool_call.failure", map[string]interface{}{
										"type":   "tool_call.failure",
										"tool":   normalizedTool,
										"reason": nativeToolLoopMessage,
									})
									AddDebugTrace("chat", "tool.loop", "Stopped native execute_command due to tool budget", map[string]interface{}{
										"turn":    turn,
										"tool":    normalizedTool,
										"family":  commandFamily,
										"command": compactText(commandText, 180),
										"count":   nativeExecuteCommandCount,
									})
									break
								}
							}

							appendChatEvent("assistant", msgType, eventPayload)
							emitStreamChunk(line)
							continue
						} else if msgType == "tool_call.name" || msgType == "tool_call.start" || msgType == "tool_call.success" || msgType == "tool_call.failure" {
							if !enableTools {
								continue
							}
							if msgType == "tool_call.name" {
								if nativeToolName, _ := chunk["tool_name"].(string); strings.TrimSpace(nativeToolName) != "" {
									pendingNativeToolName = strings.TrimSpace(nativeToolName)
								} else if nativeToolName, _ := chunk["tool"].(string); strings.TrimSpace(nativeToolName) != "" {
									pendingNativeToolName = strings.TrimSpace(nativeToolName)
								}
							}
							appendChatEvent("assistant", msgType, chunk)
							emitStreamChunk(line)
							continue
						} else if msgType == "chat.end" || msgType == "message.end" {
							log.Printf("[handleChat-DEBUG] Custom End Signal Received: %s", msgType)

							// Capture response_id for chaining in stateful mode.
							if strings.TrimSpace(dataStr) != "" {
								var endPayload map[string]interface{}
								if err := json.Unmarshal([]byte(dataStr), &endPayload); err == nil {
									if res, ok := endPayload["result"].(map[string]interface{}); ok {
										if rid, ok := res["response_id"].(string); ok && chatharness.IsValidResponseID(rid) && !discardStatefulResponseIDForTurn {
											lastResponseID = strings.TrimSpace(rid)
											if chain {
												sessionLastResponseID = lastResponseID
											} else {
												lastResponseID = ""
											}
											log.Printf("[handleChat] Captured response_id for chaining: %s", lastResponseID)
										}
										if stats, ok := res["stats"].(map[string]interface{}); ok {
											if inputTokens, ok := stats["input_tokens"].(float64); ok && inputTokens > 0 {
												statefulLastInputTokensValue = int(inputTokens)
												if statefulPeakInputTokensValue < statefulLastInputTokensValue {
													statefulPeakInputTokensValue = statefulLastInputTokensValue
												}
											}
											if outputTokens, ok := stats["total_output_tokens"].(float64); ok && outputTokens > 0 {
												statefulLastOutputTokensValue = int(outputTokens)
											}
										}
									}
								}
							}

							// LM Studio repeats the complete assistant message in chat.end.
							// A textual tool call may therefore appear here even when its
							// message.delta chunks were already quarantined. Parse a call
							// that only exists in the terminal payload, then suppress the
							// intermediate end event so the client cannot render it as the
							// final assistant answer.
							endContent := extractFinalAssistantContent(chunk)
							if enableTools && !toolExecutedThisTurn && strings.TrimSpace(endContent) != "" {
								if parsedTool, parsedArgsJSON, parsedArgs, _ := parsePromptToolMarkup(endContent); isRegisteredPromptTool(parsedTool, promptTools) {
									toolExecutedThisTurn = true
									lastToolName = parsedTool
									lastToolArgsStr = parsedArgsJSON
									lastSavedBufferForTurn = fullResponse
									generationPhase = "tool_call"
									emitGenerationEvent("generation.phase", map[string]interface{}{"phase": generationPhase, "tool": parsedTool})

									startEvt := map[string]interface{}{"type": "tool_call.start", "tool": parsedTool}
									startBytes, _ := json.Marshal(startEvt)
									appendChatEvent("assistant", "tool_call.start", startEvt)
									emitStreamChunk(fmt.Sprintf("data: %s", string(startBytes)))

									argsEvt := map[string]interface{}{"type": "tool_call.arguments", "tool": parsedTool, "arguments": parsedArgs}
									argsBytes, _ := json.Marshal(argsEvt)
									appendChatEvent("assistant", "tool_call.arguments", argsEvt)
									emitStreamChunk(fmt.Sprintf("data: %s", string(argsBytes)))
								} else {
									recognized, possiblePrefix := classifyPromptToolMarkup(endContent, promptTools)
									if recognized || possiblePrefix || looksLikeToolMarkup(endContent) {
										needsCorrection = true
										badContentCapture = endContent
									}
								}
							}
							if enableTools && (toolExecutedThisTurn || needsCorrection) {
								AddDebugTrace("chat", "tool.end_suppressed", "Suppressed intermediate LM Studio end payload containing tool markup", map[string]interface{}{
									"turn":    turn,
									"snippet": compactText(endContent, 220),
								})
								continue
							}
							if strings.TrimSpace(fullResponse) == "" && strings.TrimSpace(endContent) != "" {
								emitCanonicalAssistantDelta(endContent)
							}
							if strings.TrimSpace(fullResponse) != "" {
								providerEnd = line
							}
							continue
						} else if msgType == "error" {
							appendChatEvent("system", msgType, chunk)
							handledToolFormatError := false
							if errPayload, ok := chunk["error"].(map[string]interface{}); ok {
								errType, _ := errPayload["type"].(string)
								errMessage, _ := errPayload["message"].(string)
								if errType == "tool_format_generation_error" {
									handledToolFormatError = true
									discardStatefulResponseIDForTurn = true
									lastResponseID = ""
									sessionLastResponseID = ""
									if pendingNativeToolName != "" {
										if repairedArgs, repaired := chatharness.RepairMissingReadWebPageArguments(pendingNativeToolName, "{}", initialUserInputText); repaired {
											toolExecutedThisTurn = true
											lastToolName = pendingNativeToolName
											lastToolArgsStr = repairedArgs
											lastSavedBufferForTurn = fullResponse
											var parsedArgs interface{}
											_ = json.Unmarshal([]byte(repairedArgs), &parsedArgs)
											argsEvt := map[string]interface{}{
												"type":      "tool_call.arguments",
												"tool":      pendingNativeToolName,
												"arguments": parsedArgs,
												"recovered": true,
											}
											argsBytes, _ := json.Marshal(argsEvt)
											appendChatEvent("assistant", "tool_call.arguments", argsEvt)
											emitStreamChunk(fmt.Sprintf("data: %s", string(argsBytes)))
											AddDebugTrace("chat", "tool.arguments_repaired", "Recovered explicit current-turn URL after native tool format error", map[string]interface{}{
												"turn":  turn,
												"tool":  pendingNativeToolName,
												"args":  compactText(repairedArgs, 240),
												"error": compactText(errMessage, 180),
											})
										} else {
											needsCorrection = true
											badContentCapture = fmt.Sprintf("Native tool call parse error for %s: %s", pendingNativeToolName, errMessage)
											AddDebugTrace("chat", "tool.error", "Native tool format error queued for self-correction instead of executing empty arguments", map[string]interface{}{
												"turn":  turn,
												"tool":  pendingNativeToolName,
												"error": compactText(errMessage, 180),
											})
										}
									} else {
										needsCorrection = true
										badContentCapture = fmt.Sprintf("Native tool call parse error: %s", errMessage)
										failureEvt := map[string]interface{}{
											"type":   "tool_call.failure",
											"tool":   "Tool",
											"reason": errMessage,
										}
										failureBytes, _ := json.Marshal(failureEvt)
										appendChatEvent("assistant", "tool_call.failure", failureEvt)
										emitStreamChunk(fmt.Sprintf("data: %s", string(failureBytes)))
										AddDebugTrace("chat", "tool.error", "Tool format generation error queued for self-correction", map[string]interface{}{
											"turn":  turn,
											"error": compactText(errMessage, 180),
										})
									}
								}
							}
							if !handledToolFormatError {
								emitStreamChunk(line)
							}
							continue
						} else {
							appendChatEvent("system", msgType, chunk)
							// Forward other events (start, progress, etc)
							emitStreamChunk(line)
							continue
						}
					}

					// Buffer JSON wrappers emitted as assistant content. They are parsed
					// after the stream closes so no fragment can leak to the frontend.
					if enableTools && isBuffering && toolPattern == nil && looksLikeJSONToolCallPrefix(buffer) {
						var content string
						if choices, ok := chunk["choices"].([]interface{}); ok && len(choices) > 0 {
							if choice, ok := choices[0].(map[string]interface{}); ok {
								if delta, ok := choice["delta"].(map[string]interface{}); ok {
									content, _ = delta["content"].(string)
								} else if message, ok := choice["message"].(map[string]interface{}); ok {
									content, _ = message["content"].(string)
								}
							}
						}
						buffer += content
						if len(buffer) > bufferingThreshold {
							needsCorrection = true
							badContentCapture = buffer
							buffer = ""
							isBuffering = false
						}
						continue
					}

					// --- B. Handle Tool Pattern Logic (if enabled and buffering) ---
					if enableTools && toolPattern != nil && isBuffering {
						// Extract content for buffering
						var content string
						if choices, ok := chunk["choices"].([]interface{}); ok && len(choices) > 0 {
							if choice, ok := choices[0].(map[string]interface{}); ok {
								if delta, ok := choice["delta"].(map[string]interface{}); ok {
									if c, ok := delta["content"].(string); ok {
										content = c
									} else if rc, ok := delta["reasoning_content"].(string); ok {
										content = rc
									} else if r, ok := delta["reasoning"].(string); ok {
										content = r
									}
								} else if message, ok := choice["message"].(map[string]interface{}); ok {
									if c, ok := message["content"].(string); ok {
										content = c
									}
								}
							}
						}
						buffer += content

						if toolPattern["format"] == "text-tool" {
							if parsedTool, parsedArgsJSON, parsedArgs, ok := parsePromptToolMarkup(buffer); ok && isRegisteredPromptTool(parsedTool, promptTools) {
								toolExecutedThisTurn = true
								lastToolName = parsedTool
								lastToolArgsStr = parsedArgsJSON
								lastSavedBufferForTurn = fullResponse
								startEvt := map[string]interface{}{"type": "tool_call.start", "tool": parsedTool}
								startBytes, _ := json.Marshal(startEvt)
								appendChatEvent("assistant", "tool_call.start", startEvt)
								emitStreamChunk(fmt.Sprintf("data: %s", string(startBytes)))
								argsEvt := map[string]interface{}{"type": "tool_call.arguments", "tool": parsedTool, "arguments": parsedArgs}
								argsBytes, _ := json.Marshal(argsEvt)
								appendChatEvent("assistant", "tool_call.arguments", argsEvt)
								emitStreamChunk(fmt.Sprintf("data: %s", string(argsBytes)))
								buffer = ""
								isBuffering = false
								toolPattern = nil
								continue
							}
							if hasPromptToolClosingTag(buffer, promptTools) {
								needsCorrection = true
								badContentCapture = buffer
								buffer = ""
								isBuffering = false
								toolPattern = nil
							}
							continue
						}

						// Check Regex
						matches := toolRegex.FindStringSubmatch(buffer)
						if len(matches) > 2 {
							// Match Found! (Group 1: Tool Name, Group 2: Args)
							toolName = matches[1]
							toolArgsStr = matches[2]

							// 🛠️ Command-R / GPT-OSS Name Extraction
							// If the tool name (Group 1) looks like a Command-R prefix, try to extract real name from "to=..."
							if strings.Contains(toolName, "<|channel|>") {
								reName := regexp.MustCompile(`to=([a-zA-Z0-9_]+)`)
								nameMatch := reName.FindStringSubmatch(toolName)
								if len(nameMatch) > 1 {
									toolName = nameMatch[1]
									// If generic "functions", we expect the JSON to have the real name (handled by Smart Parsing below)
								}
							}

							toolName, toolArgsStr, parsedArgs, isWrapper := normalizeBufferedToolMatch(toolName, toolArgsStr)
							if isWrapper {
								log.Printf("[handleChat] Detected Wrapper JSON format. Extracted Tool: %s", toolName)
							}

							log.Printf("[handleChat] Custom Tool Pattern Matched! Tool: %s", toolName)

							// 🛠️ Mark for execution after stream ends
							toolExecutedThisTurn = true
							lastToolName = toolName
							lastToolArgsStr = toolArgsStr

							// 1. Emit start event
							startEvt := map[string]string{
								"type": "tool_call.start",
								"tool": toolName,
							}
							generationPhase = "tool_call"
							emitGenerationEvent("generation.phase", map[string]interface{}{
								"phase": generationPhase,
								"tool":  toolName,
							})
							startBytes, _ := json.Marshal(startEvt)
							appendChatEvent("assistant", "tool_call.start", startEvt)
							emitStreamChunk(fmt.Sprintf("data: %s", string(startBytes)))

							// 2. Emit arguments event
							if isWrapper {
								argsEvt := map[string]interface{}{
									"type":      "tool_call.arguments",
									"tool":      toolName,
									"arguments": parsedArgs,
								}
								argsBytes, _ := json.Marshal(argsEvt)
								appendChatEvent("assistant", "tool_call.arguments", argsEvt)
								emitStreamChunk(fmt.Sprintf("data: %s", string(argsBytes)))
							} else {
								argsEvt := map[string]interface{}{
									"type": "tool_call.arguments",
									"tool": toolName,
								}
								if parsedArgs != nil {
									argsEvt["arguments"] = parsedArgs
									argsBytes, _ := json.Marshal(argsEvt)
									appendChatEvent("assistant", "tool_call.arguments", argsEvt)
									emitStreamChunk(fmt.Sprintf("data: %s", string(argsBytes)))
								} else {
									argsEvt["arguments"] = toolArgsStr
									appendChatEvent("assistant", "tool_call.arguments", argsEvt)
									emitStreamChunk(fmt.Sprintf("data: {\"type\": \"tool_call.arguments\", \"tool\": \"%s\", \"arguments\": %s}", toolName, toolArgsStr))
								}
							}

							// 3. Clear Buffer & Stop Buffering
							buffer = ""
							isBuffering = false
							continue // Tool call handled, move to next line
						}

						if parsedTool, parsedArgsJSON, parsedArgs, ok := parseXMLLikeToolCall(buffer); ok {
							toolName = parsedTool
							toolArgsStr = parsedArgsJSON

							log.Printf("[handleChat] XML-like Tool Pattern Matched! Tool: %s", toolName)

							toolExecutedThisTurn = true
							lastToolName = toolName
							lastToolArgsStr = toolArgsStr

							startEvt := map[string]string{
								"type": "tool_call.start",
								"tool": toolName,
							}
							generationPhase = "tool_call"
							emitGenerationEvent("generation.phase", map[string]interface{}{
								"phase": generationPhase,
								"tool":  toolName,
							})
							startBytes, _ := json.Marshal(startEvt)
							appendChatEvent("assistant", "tool_call.start", startEvt)
							emitStreamChunk(fmt.Sprintf("data: %s", string(startBytes)))

							argsEvt := map[string]interface{}{
								"type":      "tool_call.arguments",
								"tool":      toolName,
								"arguments": parsedArgs,
							}
							argsBytes, _ := json.Marshal(argsEvt)
							appendChatEvent("assistant", "tool_call.arguments", argsEvt)
							emitStreamChunk(fmt.Sprintf("data: %s", string(argsBytes)))

							buffer = ""
							isBuffering = false
							continue
						}

						if parsedTool, parsedArgsJSON, parsedArgs, ok := parseBareToolCallTag(buffer, initialUserInputText); ok {
							toolName = parsedTool
							toolArgsStr = parsedArgsJSON

							log.Printf("[handleChat] Bare <tool_call> Pattern Matched! Tool: %s", toolName)

							toolExecutedThisTurn = true
							lastToolName = toolName
							lastToolArgsStr = toolArgsStr

							startEvt := map[string]string{
								"type": "tool_call.start",
								"tool": toolName,
							}
							generationPhase = "tool_call"
							emitGenerationEvent("generation.phase", map[string]interface{}{
								"phase": generationPhase,
								"tool":  toolName,
							})
							startBytes, _ := json.Marshal(startEvt)
							appendChatEvent("assistant", "tool_call.start", startEvt)
							emitStreamChunk(fmt.Sprintf("data: %s", string(startBytes)))

							argsEvt := map[string]interface{}{
								"type":      "tool_call.arguments",
								"tool":      toolName,
								"arguments": parsedArgs,
							}
							argsBytes, _ := json.Marshal(argsEvt)
							appendChatEvent("assistant", "tool_call.arguments", argsEvt)
							emitStreamChunk(fmt.Sprintf("data: %s", string(argsBytes)))

							buffer = ""
							isBuffering = false
							continue
						}

						// If buffer too long, assume no match and flush
						if len(buffer) > bufferingThreshold {
							// 🔍 Self-Correction Check
							lowerBuf := strings.ToLower(buffer)
							if (strings.Contains(lowerBuf, "function") || strings.Contains(lowerBuf, "call") || strings.Contains(lowerBuf, "tool")) &&
								(strings.Contains(lowerBuf, "{") && strings.Contains(lowerBuf, "}")) {
								log.Printf("[handleChat] Invalid tool pattern detected in buffer: %s", buffer)
								needsCorrection = true
								badContentCapture = buffer
							}

							if looksLikeToolMarkup(buffer) {
								AddDebugTrace("chat", "tool.quarantine", "Suppressed oversized raw tool markup buffer", map[string]interface{}{
									"snippet": compactText(buffer, 220),
								})
							} else {
								// Flush buffer as regular content
								markAnswerOutputStarted()
								payload := map[string]interface{}{
									"choices": []interface{}{
										map[string]interface{}{
											"delta": map[string]string{
												"content": buffer,
											},
										},
									},
								}
								jsonBytes, _ := json.Marshal(payload)
								emitStreamChunk(fmt.Sprintf("data: %s", string(jsonBytes)))
								fullResponse += buffer // Add to full response
							}
							buffer = ""
						}
						continue // Buffering logic handled, move to next line
					}

					// --- C. Handle Standard OpenAI Format (if not custom and not tool-buffered) ---
					if choices, ok := chunk["choices"].([]interface{}); ok && len(choices) > 0 {
						if choice, ok := choices[0].(map[string]interface{}); ok {
							if delta, ok := choice["delta"].(map[string]interface{}); ok {
								reasoningText := ""
								if rc, ok := delta["reasoning_content"].(string); ok {
									reasoningText = rc
								} else if r, ok := delta["reasoning"].(string); ok {
									reasoningText = r
								}
								if reasoningText != "" {
									if !reasoningActive {
										generationPhase = "thinking"
										emitGenerationEvent("generation.phase", map[string]interface{}{"phase": generationPhase})
										reasoningActive = true
										reasoningStartedAt = time.Now()
										nowElapsed := requestElapsedMs()
										reasoningStartEvt := map[string]interface{}{
											"type":                  "reasoning.start",
											"started_at":            reasoningStartedAt.Format(time.RFC3339Nano),
											"request_started_at":    requestStartedAtISO,
											"reasoning_elapsed_ms":  reasoningAccumulatedMs,
											"processing_elapsed_ms": nowElapsed,
											"total_elapsed_ms":      nowElapsed,
										}
										appendChatEvent("assistant", "reasoning.start", reasoningStartEvt)
										if reasoningStartBytes, err := json.Marshal(reasoningStartEvt); err == nil {
											emitStreamChunk(fmt.Sprintf("data: %s", string(reasoningStartBytes)))
										}
									}
									if !generationFirstTokenEmitted {
										generationFirstTokenEmitted = true
										emitGenerationEvent("generation.first_token", map[string]interface{}{
											"phase":                 "thinking",
											"processing_elapsed_ms": requestElapsedMs(),
											"reasoning_elapsed_ms":  currentReasoningElapsedMs(),
											"request_started_at":    requestStartedAtISO,
										})
									}
									reasoningResponse += reasoningText
									segmentMs := time.Since(reasoningStartedAt).Milliseconds()
									nowElapsed := requestElapsedMs()
									appendChatEvent("assistant", "reasoning.delta", map[string]interface{}{
										"type":                  "reasoning.delta",
										"content":               reasoningText,
										"elapsed_ms":            segmentMs,
										"reasoning_elapsed_ms":  reasoningAccumulatedMs + segmentMs,
										"processing_elapsed_ms": nowElapsed,
										"total_elapsed_ms":      nowElapsed,
										"request_started_at":    requestStartedAtISO,
									})
								}
								if c, ok := delta["content"].(string); ok {
									if gemmaProbeEnabled {
										originalContent := c
										var hold bool
										c, gemmaToolText, gemmaProbePrefix, gemmaToolCandidate, gemmaToolOverflow, hold =
											chatharness.ProbeGemmaToolDelta(c, gemmaToolText, gemmaProbePrefix, gemmaToolCandidate, gemmaToolOverflow, promptTools)
										if hold {
											continue
										}
										if c != originalContent {
											delta["content"] = c
											if rebuilt, marshalErr := json.Marshal(chunk); marshalErr == nil {
												line = "data: " + string(rebuilt)
											}
										}
									}
									if cleaned, changed := sanitizeLeakedModelChannelContent(c); changed {
										if strings.TrimSpace(cleaned) == "" {
											continue
										}
										c = cleaned
										AddDebugTrace("chat", "channel.quarantine", "Stripped leaked model channel markup from assistant content", map[string]interface{}{
											"snippet": compactText(c, 220),
										})
									}
									if enableTools && !isBuffering {
										candidate := c
										if partialTagBuffer != "" {
											candidate = partialTagBuffer + c
										}
										recognized, possiblePrefix := classifyPromptToolMarkup(candidate, promptTools)
										if !recognized && possiblePrefix {
											partialTagBuffer = candidate
											continue
										}
										if recognized {
											isBuffering = true
											buffer = candidate
											partialTagBuffer = ""
											toolPattern = map[string]string{"format": "text-tool"}
											continue
										}
										if len(fullResponse) < 50 && looksLikeJSONToolCallPrefix(candidate) {
											c = candidate
											partialTagBuffer = ""
										} else if len(fullResponse) < 50 && looksLikeJSONToolCallPossiblePrefix(candidate) {
											partialTagBuffer = candidate
											continue
										} else if partialTagBuffer != "" {
											c = candidate
											partialTagBuffer = ""
										}
									}
									if enableTools && toolPattern == nil && !isBuffering && len(fullResponse) < 50 && looksLikeJSONToolCallPrefix(c) {
										closeActiveReasoning()
										log.Printf("[handleChat] Detected JSON tool wrapper before assistant content emission. Switching to buffering mode.")
										isBuffering = true
										buffer = c
										continue
									}
									if c != "" {
										markAnswerOutputStarted()
									}
									fullResponse += c
									appendChatEvent("assistant", "message.delta", map[string]interface{}{
										"type":         "message.delta",
										"content":      c,
										"full_content": fullResponse,
									})
								}
							}
						}
					}

					// --- D. Self-Correction for non-buffered models ---
					// This block was previously in an `else if strings.HasPrefix(strings.TrimSpace(line), "data: ")`
					// It should now be integrated here, after content extraction but before forwarding.
					if toolPattern == nil { // Only if no tool pattern is active
						var content string
						if choices, ok := chunk["choices"].([]interface{}); ok && len(choices) > 0 {
							if choice, ok := choices[0].(map[string]interface{}); ok {
								if delta, ok := choice["delta"].(map[string]interface{}); ok {
									if c, ok := delta["content"].(string); ok {
										content = c
									} else if rc, ok := delta["reasoning_content"].(string); ok {
										content = rc
									} else if r, ok := delta["reasoning"].(string); ok {
										content = r
									}
								}
							}
						}
						if cleaned, changed := sanitizeLeakedModelChannelContent(content); changed {
							content = cleaned
						}

						// 🧪 Special Handling for Command-R / GPT-OSS Format (<|channel|>)
						if enableTools && !isBuffering && (looksLikeChannelToolMarkup(content) || strings.Contains(content, "<|tool_code|>") || strings.Contains(content, "<tool_call>") || strings.Contains(content, "<execute_command") || strings.Contains(content, "<search_memory") || strings.Contains(content, "<read_memory") || strings.Contains(content, "<read_memory_context") || strings.Contains(content, "<read_buffered_source") || strings.Contains(content, "<read_help")) {
							log.Printf("[handleChat] Detected Command-R/GPT-OSS/Qwen Tool Call Pattern. Switching to buffering mode.")
							isBuffering = true
							buffer = content

							if strings.Contains(content, "<tool_call>") {
								// Qwen Style: <tool_call>{JSON}</tool_call>
								toolPattern = map[string]string{"format": "qwen"}
								// Regex: optional explicit tool name + JSON/relaxed-JSON arguments object
								toolRegex = regexp.MustCompile(`(?s)<tool_call>\s*(?:([a-zA-Z0-9_]+)\s*)?(\{[\s\S]*?\})\s*</tool_call>\s*\{?`)
							} else {
								// Command-R / GPT-OSS Style
								// Define a regex that captures the prefix as Group 1 (ignored) and the JSON as Group 2
								// Pattern: <|channel|>...<|message|> { JSON }
								toolPattern = map[string]string{"format": "command-r"}
								toolRegex = regexp.MustCompile(`(?s)(<\|channel\|>.*?<\|message\|>)\s*(\{[\s\S]*\})`)
							}
							continue
						}

						// 🔍 Self-Correction for non-buffered models
						if enableTools && len(content) > 5 {
							lc := strings.ToLower(content)
							// Broaden trigger keywords: <|, function, tool, execute, {"name":, and tool names
							hasToolName := strings.Contains(lc, "search_web") ||
								strings.Contains(lc, "personal_memory") ||
								strings.Contains(lc, "read_user_document") ||
								strings.Contains(lc, "read_web_page") ||
								strings.Contains(lc, "read_buffered_source") ||
								strings.Contains(lc, "read_help")

							if strings.Contains(lc, "<|") ||
								strings.Contains(lc, "function") ||
								strings.Contains(lc, "tool") ||
								strings.Contains(lc, "execute") ||
								hasToolName ||
								(strings.Contains(lc, "{\"") && strings.Contains(lc, "args")) {

								// 🧬 Anti-Recursion & Meta-Content Filter
								// We want to skip learning if the content is:
								// 1. A regex definition (has "(?s)", "regex")
								// 2. A code block explanation of a tool call (has "tool_call[")
								// 3. A JSON definition inside a markdown block (often starts with ```json) - though hard to detect in fragments
								// 4. Broken/Partial JSON that is clearly just text discussion
								if strings.Contains(lc, "(?s)") ||
									strings.Contains(lc, "regex") ||
									strings.Contains(lc, "tool_call[") || // Catch array/map access style which is code, not natural language
									strings.Contains(lc, "tool_call [") ||
									strings.Contains(lc, "```") {
									log.Printf("[handleChat] Self-Correction trigger skipped: detected meta-content (regex/code)")
								} else {
									// Double check: if it's just a tool name mention without execution context, skip
									// Real execution usually involves JSON-like structure "{" or special tokens "<|"
									isRealExecution := strings.Contains(lc, "<|") || (strings.Contains(lc, "{") && strings.Contains(lc, ":"))

									if isRealExecution {
										log.Printf("[handleChat] Invalid tool pattern detected in content: %s", content)
										// 🛡️ Mark for Self-Correction
										needsCorrection = true
										badContentCapture = content // Capture the snippet for the prompt
									} else {
										// If it's just a word "tool" or "function" without structure, ignore
									}
								}
							}
						}
					}
				}

				// Native provider deltas are converted into the app's canonical tool events
				// after all argument fragments have been accumulated.
				if hasNativeToolDelta {
					continue
				}

				// Forward the line (if not already continued by custom format or tool logic)
				emitStreamChunk(line)

			} else {
				// Check for raw error JSON (not prefixed with data:)
				// e.g. {"error":{"message":"Context size has been exceeded.",...}}
				if strings.HasPrefix(line, "{") && strings.Contains(line, "\"error\"") {
					log.Printf("[handleChat] Detected Raw JSON Error in stream: %s", line)
					if strings.Contains(line, "Context size has been exceeded") || strings.Contains(line, "context_length_exceeded") {
						if !hintJudge && strings.TrimSpace(reasoningResponse) != "" && !reasoningOnlyFinalRecoveryUsed && turn < maxToolTurns-1 {
							log.Printf("[handleChat] Context exceeded during reasoning. Attempting recovery from summarized reasoning...")
							break
						}
						// Send explicit known error event
						// We use a custom event type or just an error field that app.js will pick up
						emitStreamChunk("data: {\"error\": \"LM_STUDIO_CONTEXT_ERROR: Context size exceeded.\"}")
						return // Stop processing
					}
				}

				// Forward non-data lines (e.g. event: ...)
				emitStreamChunk(line)
			}
		}

		resp.Body.Close() // Explicit close after scanner is done with this turn
		if hintJudge && (chatCtx.Err() != nil || upstreamReadErr != nil) {
			code, message := "judge_stream_error", "힌트 판별 응답 전송이 중단되었습니다"
			if chatCtx.Err() == context.DeadlineExceeded {
				code, message = "judge_timeout", "힌트 판별 서버 시간 초과"
			} else if chatCtx.Err() == context.Canceled {
				return
			}
			log.Printf("[hint-judge] code=%s model=%s mode=%s elapsed_ms=%d reasoning_chars=%d response_chars=%d ctx_err=%v read_err=%v",
				code, modelID, llmMode, requestElapsedMs(), len(reasoningResponse), len(fullResponse), chatCtx.Err(), upstreamReadErr)
			payload, _ := json.Marshal(map[string]any{"error": map[string]string{"code": code, "message": message}})
			emitStreamChunk("data: " + string(payload))
			return
		}

		if chatCtx.Err() == context.Canceled {
			return
		}
		if upstreamReadErr != nil || chatCtx.Err() == context.DeadlineExceeded {
			emitter.SendError("LM_STUDIO_STREAM_ERROR: 모델 응답 전송이 중단되었습니다.")
			return
		}

		if !chatToolCalls.HasCalls() && (gemmaToolText != "" || gemmaToolOverflow) {
			name, args, ok := chatharness.ParseGemmaToolText(gemmaToolText)
			if !ok {
				name, args, ok = chatharness.ParsePlainReadToolCall(gemmaToolText, promptTools)
			}
			if ok && !gemmaToolOverflow && gemmaReadTools[name] && isRegisteredPromptTool(name, promptTools) {
				chatToolCalls.RecoverCall(chatharness.ProviderToolCall{ID: fmt.Sprintf("call_gemma_%d", turn), Name: name, Arguments: args})
				AddDebugTrace("chat", "tool.recovered", "Recovered Gemma 4 text-form tool call", map[string]interface{}{"tool": name, "turn": turn})
			} else if gemmaToolCandidate || gemmaToolOverflow {
				needsCorrection = true
				badContentCapture = compactText(gemmaToolText, 600)
			} else {
				emitCanonicalAssistantDelta(gemmaToolText)
			}
		}
		if promised := chatharness.IsUnfulfilledLookupPromise(fullResponse) || chatharness.IsUnfulfilledWeatherLookup(initialUserInputText, fullResponse) || chatharness.IsUnsearchedRefusal(initialUserInputText, fullResponse); promised || gemmaToolText != "" {
			log.Printf("[lookup-recovery] turn=%d promised=%v mode=%s tools=%v glasses=%v executed=%v calls=%v needsCorrection=%v usage=%d search_web=%v gemmaText=%q resp=%q",
				turn, promised, llmMode, enableTools, glassesRequest, toolExecutedThisTurn, chatToolCalls.HasCalls(), needsCorrection, len(toolUsageCounts),
				isRegisteredPromptTool("search_web", promptTools), compactText(gemmaToolText, 200), compactText(fullResponse, 200))
		}
		// Recover a web lookup when the model only promised to search, fabricated a
		// web search result without calling any tool, gave up without searching first,
		// or (for Gemma 4) answered a freshness-sensitive public question from memory.
		gemmaFreshnessGuard := gemma4Chat && chatharness.NeedsGemmaFreshnessWebLookup(initialUserInputText, fullResponse)
		fabricatedWebClaim := chatharness.IsFabricatedWebSearchClaim(initialUserInputText, fullResponse)
		unfulfilledPromise := chatharness.IsUnfulfilledLookupPromise(fullResponse)
		shouldRecoverWeb := (currentTurn.allowsWebRecovery() && (unfulfilledPromise || fabricatedWebClaim)) ||
			(currentTurn.canRecoverWeb() && (chatharness.IsUnfulfilledWeatherLookup(initialUserInputText, fullResponse) ||
				chatharness.IsUnsearchedRefusal(initialUserInputText, fullResponse) ||
				gemmaFreshnessGuard ||
				(weatherCoordinates != "" && isBareForecastRequest(weatherQuestion) && strings.Contains(weatherQuestion, "내일") && strings.Contains(fullResponse, "지역"))))
		if !finalOnly && enableTools && !glassesRequest && !hintJudge && !toolExecutedThisTurn &&
			!chatToolCalls.HasCalls() && !needsCorrection && len(toolUsageCounts) == 0 &&
			turn < maxToolTurns-1 && currentTurn.allowsWebRecovery() && isRegisteredPromptTool("read_web_page", promptTools) && lookupAnnouncement(fullResponse) {
			if args := dictionaryLookupArgs(initialUserInputText, skillCompilation.Selected); args != "" {
				recoveredDictionary = true
				chatToolCalls.RecoverCall(chatharness.ProviderToolCall{ID: fmt.Sprintf("call_dictionary_%d", turn), Name: "read_web_page", Arguments: args})
				fullResponse = ""
				AddDebugTrace("chat", "dictionary.lookup_recovered", "Recovered missing dictionary page read", map[string]interface{}{"turn": turn})
			}
		}
		if !finalOnly && shouldRecoverWeb && llmMode != "stateful" && enableTools && !glassesRequest && !toolExecutedThisTurn &&
			!chatToolCalls.HasCalls() && !needsCorrection && len(toolUsageCounts) == 0 &&
			isRegisteredPromptTool("search_web", promptTools) {
			query := initialUserInputText
			if weatherCoordinates != "" && isBareForecastRequest(weatherQuestion) {
				query = weatherQuestion + " " + weatherCoordinates
			}
			args, _ := json.Marshal(map[string]string{"query": query})
			chatToolCalls.RecoverCall(chatharness.ProviderToolCall{
				ID: fmt.Sprintf("call_weather_%d", turn), Name: "search_web", Arguments: string(args),
			})
			if gemmaFreshnessGuard || fabricatedWebClaim {
				scope := "chat.freshness_guard"
				failureKind := "unsearched_freshness"
				if fabricatedWebClaim {
					scope = "chat.fabricated_search_guard"
					failureKind = "fabricated_web_search"
				}
				recordLLMIncident(mcp.LLMIncident{
					ModelID:          modelID,
					LLMMode:          llmMode,
					Scope:            scope,
					FailureKind:      failureKind,
					RecoveryStrategy: "auto_web_search",
					Recovered:        true,
					RawSnippet:       compactText(fullResponse, 400),
				})
			}
			fullResponse = ""
			AddDebugTrace("chat", "weather.lookup_recovered", "Ran search after an unfulfilled lookup promise, fabricated search claim, or unsearched freshness answer", map[string]interface{}{"query": query, "gemma_freshness_guard": gemmaFreshnessGuard, "fabricated_web_claim": fabricatedWebClaim})
		}
		if enableTools && chatToolCalls.HasCalls() {
			calls := chatToolCalls.Calls()
			if len(calls) > 0 {
				call := calls[0]
				toolExecutedThisTurn = true
				lastToolCallID = call.ID
				lastToolName = call.Name
				lastToolArgsStr = call.Arguments
				lastSavedBufferForTurn = fullResponse

				startEvt := map[string]interface{}{
					"type":    "tool_call.start",
					"tool":    lastToolName,
					"call_id": lastToolCallID,
				}
				startBytes, _ := json.Marshal(startEvt)
				appendChatEvent("assistant", "tool_call.start", startEvt)
				emitStreamChunk(fmt.Sprintf("data: %s", string(startBytes)))

				var parsedArguments interface{} = map[string]interface{}{}
				if err := json.Unmarshal([]byte(lastToolArgsStr), &parsedArguments); err != nil {
					parsedArguments = lastToolArgsStr
				}
				argsEvt := map[string]interface{}{
					"type":      "tool_call.arguments",
					"tool":      lastToolName,
					"call_id":   lastToolCallID,
					"arguments": parsedArguments,
				}
				argsBytes, _ := json.Marshal(argsEvt)
				appendChatEvent("assistant", "tool_call.arguments", argsEvt)
				emitStreamChunk(fmt.Sprintf("data: %s", string(argsBytes)))

				if len(calls) > 1 {
					AddDebugTrace("chat", "tool.multiple", "Provider returned multiple tool calls; executing the first because sequential mode is active", map[string]interface{}{
						"turn":  turn,
						"count": len(calls),
					})
				}
			}
		}

		if nativeToolLoopDetected {
			AddDebugTrace("chat", "turn.complete", "Turn stopped due to native tool loop", map[string]interface{}{
				"turn":           turn,
				"elapsed_ms":     time.Since(turnStart).Milliseconds(),
				"reason":         compactText(nativeToolLoopMessage, 200),
				"response_chars": len(fullResponse),
			})
			break
		}

		// Recover local models that print a JSON tool wrapper as assistant text
		// instead of using the provider's native function-call field.
		if enableTools && isBuffering {
			if parsedTool, parsedArgsJSON, parsedArgs, ok := parseJSONToolCall(buffer); ok {
				if isRegisteredPromptTool(parsedTool, promptTools) {
					log.Printf("[handleChat] Recovered JSON Tool Call: %s", parsedTool)
					toolExecutedThisTurn = true
					lastToolName = parsedTool
					lastToolArgsStr = parsedArgsJSON
					lastSavedBufferForTurn = fullResponse

					startEvt := map[string]interface{}{"type": "tool_call.start", "tool": parsedTool}
					startBytes, _ := json.Marshal(startEvt)
					appendChatEvent("assistant", "tool_call.start", startEvt)
					emitStreamChunk(fmt.Sprintf("data: %s", string(startBytes)))

					argsEvt := map[string]interface{}{"type": "tool_call.arguments", "tool": parsedTool, "arguments": parsedArgs}
					argsBytes, _ := json.Marshal(argsEvt)
					appendChatEvent("assistant", "tool_call.arguments", argsEvt)
					emitStreamChunk(fmt.Sprintf("data: %s", string(argsBytes)))

					buffer = ""
					isBuffering = false
				} else {
					needsCorrection = true
					badContentCapture = buffer
				}
			}
		}

		// 🛠️ FINAL BUFFER FLUSH: If we were buffering and the stream ended, flush what's left.
		if isBuffering && len(buffer) > 0 {
			recognized, _ := classifyPromptToolMarkup(buffer, promptTools)
			if looksLikeToolMarkup(buffer) || recognized {
				log.Printf("[handleChat] Final buffer flush suppressed raw tool markup")
				needsCorrection = true
				if badContentCapture == "" {
					badContentCapture = buffer
				}
				AddDebugTrace("chat", "tool.quarantine", "Suppressed raw tool markup at stream end", map[string]interface{}{
					"snippet": compactText(buffer, 220),
				})
			} else {
				log.Printf("[handleChat] Final buffer flush triggered (Stream End)")
				emitCanonicalAssistantDelta(buffer)
				lastSavedBufferForTurn = buffer // Save for history before clearing
			}
			buffer = ""
		} else if len(partialTagBuffer) > 0 {
			recognized, possiblePrefix := classifyPromptToolMarkup(partialTagBuffer, promptTools)
			if enableTools && (recognized || possiblePrefix || looksLikeJSONToolCallPossiblePrefix(partialTagBuffer) || looksLikeToolMarkup(partialTagBuffer)) {
				needsCorrection = true
				if badContentCapture == "" {
					badContentCapture = partialTagBuffer
				}
				AddDebugTrace("chat", "tool.quarantine", "Suppressed incomplete streamed tool markup", map[string]interface{}{
					"snippet": compactText(partialTagBuffer, 220),
				})
			} else {
				emitCanonicalAssistantDelta(partialTagBuffer)
				lastSavedBufferForTurn += partialTagBuffer
			}
			partialTagBuffer = ""
		}

		log.Printf("[handleChat-DEBUG] turn %d processing complete. Total response len: %d", turn, len(fullResponse))
		closeActiveReasoning()

		// 🛡️ TOOL EXECUTION & LOOP LOGIC
		if enableTools && toolExecutedThisTurn {
			if finalOnly {
				fullResponse = ""
				break
			}
			normalized, normalizedArgs := mcp.NormalizeToolCall(lastToolName, []byte(lastToolArgsStr))
			lastToolName, lastToolArgsStr = normalized, string(normalizedArgs)
			if !isRegisteredPromptTool(lastToolName, promptTools) {
				reason := "Tool unavailable in this step. No action was taken."
				evt := map[string]any{"type": "tool_call.failure", "tool": lastToolName, "reason": reason}
				appendChatEvent("assistant", "tool_call.failure", evt)
				encoded, _ := json.Marshal(evt)
				emitStreamChunk("data: " + string(encoded))
				if turn >= maxToolTurns-1 {
					fullResponse = ""
					break
				}
				finalOnly = true
				chatTools = chatTools.WithTools(nil)
				reqMap, body, _ = chatharness.PrepareToolFollowupRequest(chatharness.ToolFollowupInput{Native: &native, LLMMode: llmMode, ModelID: modelID, ReqMap: reqMap, ToolName: lastToolName, ToolResult: reason, OriginalUserText: initialUserInputText, FinalAnswerOnly: true})
				fullResponse = ""
				continue
			}
			log.Printf("[handleChat] Turn %d detected Tool Call: %s. Executing...", turn, lastToolName)
			if toolruntime.IsComputerTool(lastToolName) {
				computerTask = true
				if !hintJudge && maxToolTurns < computerBaseToolTurns {
					maxToolTurns = computerBaseToolTurns
				}
			}
			rawToolArgumentsForEvent := lastToolArgsStr
			AddDebugTrace("chat", "tool.detected", "Tool call detected in assistant output", map[string]interface{}{
				"turn": turn,
				"tool": lastToolName,
				"args": compactText(lastToolArgsStr, 200),
			})
			if repairedArgsJSON, repaired := chatharness.RepairMissingReadWebPageArguments(lastToolName, lastToolArgsStr, initialUserInputText); repaired {
				lastToolArgsStr = repairedArgsJSON
			}
			if priorTurns := currentTurn.Prior; len(priorTurns) > 0 {
				if rewrittenArgsJSON, rewritten := rewriteFollowupSearchArguments(chatCtx, endpoint, token, modelID, lastToolName, lastToolArgsStr, initialUserInputText, priorTurns); rewritten {
					lastToolArgsStr = rewrittenArgsJSON
				}
			}
			if repairedArgsJSON, repaired := chatharness.RepairMissingSearchToolArguments(lastToolName, lastToolArgsStr, initialUserInputText); repaired {
				lastToolArgsStr = repairedArgsJSON
			}

			if refinedArgsJSON, refined := chatharness.RefineExactLookupToolArguments(lastToolName, lastToolArgsStr, initialUserInputText); refined {
				lastToolArgsStr = refinedArgsJSON
			}
			if lastToolName == "google_calendar_search" {
				lastToolArgsStr = googleintegration.RepairWeekdaySearch(initialUserInputText, lastToolArgsStr)
			}

			if lastToolArgsStr != rawToolArgumentsForEvent {
				var repairedArgs interface{}
				_ = json.Unmarshal([]byte(lastToolArgsStr), &repairedArgs)
				repairEvent := map[string]interface{}{
					"type":      "tool_call.arguments",
					"tool":      lastToolName,
					"arguments": repairedArgs,
					"recovered": true,
				}
				appendChatEvent("assistant", "tool_call.arguments", repairEvent)
				if repairBytes, marshalErr := json.Marshal(repairEvent); marshalErr == nil {
					emitStreamChunk(fmt.Sprintf("data: %s", string(repairBytes)))
				}
				AddDebugTrace("chat", "tool.arguments_repaired", "Normalized missing or malformed tool arguments against the current request", map[string]interface{}{
					"turn": turn,
					"tool": lastToolName,
					"args": compactText(lastToolArgsStr, 240),
				})
			}

			// 1. Execute Tool
			toolStart := time.Now()
			toolUsageWeight := 1
			if lastToolName == "search_web_multi" {
				// A batch contains exactly two provider requests. Charge both against
				// the existing evidence/provider budgets so parallelism cannot bypass
				// the safeguards used by sequential search_web calls.
				toolUsageWeight = 2
			}
			toolUsageCounts[lastToolName] += toolUsageWeight
			toolSig := fmt.Sprintf("%x", sha256.Sum256([]byte(workflowToolSignature(lastToolName, json.RawMessage(lastToolArgsStr)))))
			toolSignatureCounts[toolSig]++
			executeCommandText := ""
			executeCommandFamily := ""
			if lastToolName == "execute_command" {
				executeCommandText = chatharness.ExtractExecuteCommandFromArgsJSON(lastToolArgsStr)
				executeCommandFamily = chatharness.ExecuteCommandBudgetFamily(executeCommandText)
				if executeCommandFamily != "" {
					executeCommandFamilyCounts[executeCommandFamily]++
				}
			}

			var result string
			var toolImageURLs []string
			var err error
			toolActuallyCalled := false
			webEvidenceToolCalls := totalToolUsageFor(toolUsageCounts, isWebEvidenceTool)
			webSearchProviderCalls := totalToolUsageFor(toolUsageCounts, isWebSearchProviderTool)
			if isWebEvidenceTool(lastToolName) && webEvidenceToolCalls > webEvidenceBudget {
				result = webEvidenceBudgetMessage(webEvidenceToolCalls - 1)
				AddDebugTrace("chat", "tool.skipped", "Skipped web evidence tool due to combined per-request budget", map[string]interface{}{
					"turn":  turn,
					"tool":  lastToolName,
					"count": webEvidenceToolCalls,
				})
			} else if isWebSearchProviderTool(lastToolName) && webSearchProviderCalls > webSearchProviderLimit {
				result = fmt.Sprintf("Web search provider budget reached after %d searches. Do not search another provider in this answer. If the evidence already buffered is strong enough, answer from it. If it is weak, conflicting, or off-topic, say you could not verify the answer well enough and identify the specific missing information.", webSearchProviderCalls-1)
				AddDebugTrace("chat", "tool.skipped", "Skipped web search provider due to combined per-request budget", map[string]interface{}{
					"turn":  turn,
					"tool":  lastToolName,
					"count": webSearchProviderCalls,
				})
			} else if lastToolName == "read_buffered_source" && toolUsageCounts[lastToolName] > bufferedSourceReadLimit {
				result = "read_buffered_source already ran multiple times in this answer. Stop reading more buffered excerpts. If the evidence already returned is strong enough, answer from it; otherwise say the evidence is insufficient and identify the specific missing information."
				AddDebugTrace("chat", "tool.skipped", "Skipped repeated buffered source read due to per-request budget", map[string]interface{}{
					"turn":  turn,
					"tool":  lastToolName,
					"count": toolUsageCounts[lastToolName],
				})
			} else if (lastToolName == "search_web" || lastToolName == "naver_search") && toolUsageCounts[lastToolName] > webSearchProviderLimit {
				result = fmt.Sprintf("Tool budget reached for %s. Do not search again in this answer. If the evidence already buffered is strong enough, answer from it; otherwise say the evidence is insufficient and identify the specific missing information.", lastToolName)
				AddDebugTrace("chat", "tool.skipped", "Skipped repeated web search due to per-request budget", map[string]interface{}{
					"turn":  turn,
					"tool":  lastToolName,
					"count": toolUsageCounts[lastToolName],
				})
			} else if lastToolName == "read_web_page" && toolUsageCounts[lastToolName] > 2 {
				result = "read_web_page already ran multiple times in this answer. Avoid more page reads unless the user explicitly asks to retry. If buffered evidence is strong enough, answer from it; otherwise say the evidence is insufficient and identify the specific missing information."
				AddDebugTrace("chat", "tool.skipped", "Skipped repeated page read due to per-request budget", map[string]interface{}{
					"turn":  turn,
					"tool":  lastToolName,
					"count": toolUsageCounts[lastToolName],
				})
			} else if lastToolName == "execute_command" && toolUsageCounts[lastToolName] > 5 {
				result = "execute_command already ran many times in this answer. Stop gathering more shell output and answer the user directly from the latest useful results."
				AddDebugTrace("chat", "tool.skipped", "Skipped execute_command due to overall budget", map[string]interface{}{
					"turn":  turn,
					"tool":  lastToolName,
					"count": toolUsageCounts[lastToolName],
				})
			} else if lastToolName == "execute_command" && executeCommandFamily != "" && executeCommandFamilyCounts[executeCommandFamily] > 3 {
				result = fmt.Sprintf("Too many execute_command calls were used for the same task family (%s). Use the latest command results you already have and answer the user directly.", executeCommandFamily)
				AddDebugTrace("chat", "tool.skipped", "Skipped execute_command due to family budget", map[string]interface{}{
					"turn":    turn,
					"tool":    lastToolName,
					"family":  executeCommandFamily,
					"command": compactText(executeCommandText, 180),
					"count":   executeCommandFamilyCounts[executeCommandFamily],
				})
			} else if searchState.repeated(lastToolName, lastToolArgsStr) || (toolSignatureCounts[toolSig] > 1 && !toolruntime.AllowsRepeatedComputerCall(lastToolName)) {
				result = fmt.Sprintf("Duplicate tool call prevented for %s with near-identical arguments. Use existing buffered evidence and continue answering.", lastToolName)
				AddDebugTrace("chat", "tool.skipped", "Skipped duplicate tool call with same arguments", map[string]interface{}{
					"turn":  turn,
					"tool":  lastToolName,
					"count": toolSignatureCounts[toolSig],
				})
			} else {
				toolActuallyCalled = true
				toolResult, callErr := toolruntime.Default.Call(chatCtx, chatTools, lastToolName, json.RawMessage(lastToolArgsStr))
				result, err = toolResult.Content, callErr
				if recoveredDictionary && err == nil && strings.TrimSpace(result) == "" {
					err = fmt.Errorf("dictionary page returned no content")
				}
				if toolResult.IsError && err == nil {
					err = fmt.Errorf("tool reported failure")
				}
				toolImageURLs = toolResult.ImageURLs
				if callErr == nil && !toolResult.IsError && toolResult.Meta != nil {
					if imgURL, ok := toolResult.Meta["attached_image_url"].(string); ok && strings.TrimSpace(imgURL) != "" {
						imgCaption, _ := toolResult.Meta["attached_image_caption"].(string)
						attachedChatImages = append(attachedChatImages, attachedScreenshot{
							URL:     strings.TrimSpace(imgURL),
							Caption: strings.TrimSpace(imgCaption),
						})
					}
				}
			}
			// Validation failures have not executed a tool. Let the model repair
			// the call without consuming execution or duplicate-call budgets.
			var argumentError *toolruntime.ArgumentError
			invalidArguments := errors.As(err, &argumentError)
			if invalidArguments {
				toolUsageCounts[lastToolName] -= toolUsageWeight
				toolSignatureCounts[toolSig]--
				if executeCommandFamily != "" {
					executeCommandFamilyCounts[executeCommandFamily]--
				}
			}
			if toolActuallyCalled && !invalidArguments && isWebSearchProviderTool(lastToolName) {
				searchState.record(lastToolName, lastToolArgsStr)
			}
			var toolResultEvt map[string]interface{}
			if !toolActuallyCalled {
				toolResultEvt = map[string]any{"type": "tool_call.failure", "tool": lastToolName, "reason": result, "skipped": true}
			} else if err != nil {
				log.Printf("[handleChat] Tool Execution Failed: %v", err)
				AddDebugTrace("chat", "tool.error", "Tool execution failed", map[string]interface{}{
					"turn":       turn,
					"tool":       lastToolName,
					"elapsed_ms": time.Since(toolStart).Milliseconds(),
					"error":      err.Error(),
				})
				toolResultEvt = map[string]interface{}{
					"type":   "tool_call.failure",
					"tool":   lastToolName,
					"reason": err.Error(),
				}
				if strings.TrimSpace(result) == "" {
					result = fmt.Sprintf("Error executing tool %s: %v", lastToolName, err)
				} else {
					result = fmt.Sprintf("Error executing tool %s: %v\n\n%s", lastToolName, err, strings.TrimSpace(result))
				}
			} else {
				successfulTools[lastToolName]++
				log.Printf("[handleChat] Tool Execution Success.")
				AddDebugTrace("chat", "tool.success", "Tool execution completed", map[string]interface{}{
					"turn":         turn,
					"tool":         lastToolName,
					"elapsed_ms":   time.Since(toolStart).Milliseconds(),
					"result_chars": len(result),
				})
				toolResultEvt = map[string]interface{}{
					"type": "tool_call.success",
					"tool": lastToolName,
				}
			}
			toolEvidenceSourceCount := 0
			if toolActuallyCalled && err == nil && isWebEvidenceTool(lastToolName) {
				sources := chatharness.VisibleWebEvidenceSources(lastToolName, result, 6)
				toolEvidenceSourceCount = len(sources)
				if len(sources) > 0 {
					evidence := make([]interface{}, 0, len(sources))
					for _, source := range sources {
						evidence = append(evidence, map[string]interface{}{
							"title": source.Title,
							"url":   source.URL,
						})

					}
					toolResultEvt["evidence"] = evidence
				}
			}
			// Emit Result Event to Frontend
			resBytes, _ := json.Marshal(toolResultEvt)
			appendChatEvent("assistant", fmt.Sprintf("%v", toolResultEvt["type"]), toolResultEvt)
			emitStreamChunk(fmt.Sprintf("data: %s", string(resBytes)))

			if recoveredDictionary && (!toolActuallyCalled || err != nil) {
				// No evidence: do not invite the model to invent a definition.
				fullResponse = ""
				lookupFailed = true
				break
			}
			if toolActuallyCalled && !invalidArguments && isWebSearchProviderTool(lastToolName) && !glassesRequest && !bulkToolTestRequest && len(skillCompilation.Selected) == 0 && turn < maxToolTurns-1 {
				result, err = searchState.expand(chatCtx, searchReviewInput{
					model: desktopTaskModel{endpoint: endpoint, token: token, model: modelID, mode: llmMode},
					turn:  currentTurn, tool: lastToolName, args: lastToolArgsStr, exec: chatTools,
					remaining: min(webSearchProviderLimit-webSearchProviderCalls, webEvidenceBudget-webEvidenceToolCalls),
					usage:     toolUsageCounts, success: successfulTools,
					emit: func(event map[string]any) {
						appendChatEvent("assistant", event["type"].(string), event)
						encoded, _ := json.Marshal(event)
						emitStreamChunk("data: " + string(encoded))
					},
				}, result, err)
				if chatCtx.Err() != nil {
					return
				}
			}
			if toolActuallyCalled && err == nil && isWebEvidenceTool(lastToolName) {
				sources := chatharness.VisibleWebEvidenceSources(lastToolName, result, 6)
				toolEvidenceSourceCount = len(sources)
				for _, source := range sources {
					if !webEvidenceSourceURLs[source.URL] {
						webEvidenceSourceURLs[source.URL] = true
						webEvidenceSources = append(webEvidenceSources, source)
					}
				}
			}
			if !invalidArguments && chatharness.ShouldFailClosedWebSearch(lastToolName, err, toolEvidenceSourceCount) {
				webSearchFailuresWithoutEvidence++
				if totalToolUsageFor(toolUsageCounts, isWebSearchProviderTool) < webSearchProviderLimit && len(webEvidenceSources) == 0 && webSearchFailuresWithoutEvidence <= maxWebSearchFailClosedRetries && turn < maxToolTurns-1 {
					result += chatharness.BuildWebSearchRetryGuidance(initialUserInputText, lastToolName, err.Error(), webSearchFailuresWithoutEvidence, maxWebSearchFailClosedRetries)
					AddDebugTrace("chat", "web_search.retry_allowed", "Allowing bounded query-refinement retry after web search returned no evidence", map[string]interface{}{
						"turn":        turn,
						"tool":        lastToolName,
						"attempt":     webSearchFailuresWithoutEvidence,
						"max_retries": maxWebSearchFailClosedRetries,
						"error":       err.Error(),
					})
				} else {
					failureAnswer := chatharness.BuildWebSearchFailureAnswer(initialUserInputText, err.Error())
					fullResponse = ""
					emitCanonicalAssistantDelta(failureAnswer)
					AddDebugTrace("chat", "web_search.fail_closed", "Stopped generation after web search returned no evidence", map[string]interface{}{
						"turn":     turn,
						"tool":     lastToolName,
						"attempts": webSearchFailuresWithoutEvidence,
						"error":    err.Error(),
					})
					break
				}
			}

			if computerTask && !hintJudge && toolruntime.IsComputerTool(lastToolName) {
				if err == nil && toolSig != lastComputerToolSig {
					consecutiveRepeatComputerTurns = 0
					if turn >= maxToolTurns-4 && maxToolTurns < computerMaxToolTurns {
						maxToolTurns = min(computerMaxToolTurns, maxToolTurns+16)
					}
				} else {
					consecutiveRepeatComputerTurns++
				}
				lastComputerToolSig = toolSig
			}
			_ = consecutiveRepeatComputerTurns
			// The model decides whether the evidence answers the question. A search
			// provider budget does not prevent reading pages already discovered.
			finalAnswerOnly := turn >= maxToolTurns-2
			finalOnly = finalAnswerOnly
			if finalOnly {
				chatTools = chatTools.WithTools(nil)
			}
			if llmMode == "stateful" {
				nativeReplay = native
				lastNativeFollowup = true
			}
			requireFreshnessCrossCheck := false
			singleSearchRefinement := false
			finalAnswerReference.ToolName = lastToolName
			finalAnswerReference.ToolResult = result
			reqMap, body, _ = chatharness.PrepareToolFollowupRequest(chatharness.ToolFollowupInput{
				Native:                     &native,
				Gemma4Chat:                 gemma4Chat,
				ToolReasoning:              reasoningResponse,
				LLMMode:                    llmMode,
				ModelID:                    modelID,
				LastResponseID:             lastResponseID,
				ToolName:                   lastToolName,
				HUDOutput:                  glassesChat,
				ToolResult:                 result,
				ToolImageURLs:              toolImageURLs,
				LastAssistantBuffer:        lastSavedBufferForTurn,
				ReqMap:                     reqMap,
				ToolCallID:                 lastToolCallID,
				ToolArguments:              lastToolArgsStr,
				OriginalUserText:           initialUserInputText,
				ReferenceContext:           glassesTurn.Context,
				CompletedTools:             completedToolNames(promptTools, successfulTools),
				AvailableTools:             availableToolNames(promptTools),
				FinalAnswerOnly:            finalAnswerOnly,
				RequireFreshnessCrossCheck: requireFreshnessCrossCheck,
				SingleSearchRefinement:     singleSearchRefinement,
				ProviderTools:              providerTools,
			})
			if llmMode == "stateful" {
				native.Add(lastToolName, result)
			}
			AddDebugTrace("chat", "turn.followup", "Prepared follow-up turn with tool result", map[string]interface{}{
				"turn":                  turn,
				"tool":                  lastToolName,
				"body_bytes":            len(body),
				"question_chars":        len([]rune(initialUserInputText)),
				"has_previous_response": chatharness.IsValidResponseID(lastResponseID),
				"final_only":            finalAnswerOnly,
				"freshness_cross_check": requireFreshnessCrossCheck,
			})
			if turn < maxToolTurns-1 {
				if keepToolPreamble && strings.TrimSpace(fullResponse) != "" {
					preservedToolPreambles = append(preservedToolPreambles, strings.TrimSpace(fullResponse))
				}
				fullResponse = ""
			}
			continue // Start next turn loop
		}

		if !hintJudge && !glassesRequest && !needsCorrection && isWebEvidenceTool(finalAnswerReference.ToolName) &&
			(lookupAnnouncement(fullResponse) || (lookupFinalRetried && strings.TrimSpace(fullResponse) == "")) {
			fullResponse = ""
			if !lookupFinalRetried && turn < maxToolTurns-1 && totalToolUsageFor(successfulTools, isWebEvidenceTool) > 0 {
				question := initialUserInputText
				if dictionaryLookupArgs(question, skillCompilation.Selected) != "" {
					question = "영어 단어 " + skillkit.StripExplicitSkillInvocations(question) + "의 뜻과 예문을 사전 조회 결과에 근거해 한국어로 알려 주세요."
				}
				next, encoded, err := chatharness.PrepareLookupFinalRequest(llmMode, modelID, question, reqMap, finalAnswerReference)
				if err == nil {
					reqMap, body = next, encoded
					lookupFinalRetried = true
					finalOnly = true
					chatTools = chatTools.WithTools(nil)
					if llmMode == "stateful" {
						llmURL = strings.TrimRight(endpoint, "/") + "/v1/chat/completions"
					}
					AddDebugTrace("chat", "lookup.final_retry", "Requested an answer from existing lookup results", map[string]interface{}{"turn": turn})
					continue
				}
			}
			lookupFailed = true
			break
		}

		if enableTools && needsCorrection && badContentCapture != "" && turn < maxToolTurns-1 {
			modelFamily, _ := chatharness.ClassifyModelFamily(modelID)
			correctionPrompt := promptkit.SelfCorrectionPromptForMode(badContentCapture, llmMode, modelFamily)
			strategy := "native_tool_retry"
			if llmMode == "stateful" {
				strategy = "xml_tool_retry"
				prevReasoning, hasPrevReasoning := reqMap["reasoning"]
				oldRequest := reqMap
				nativeReplay = native
				lastNativeFollowup = true
				reqMap = map[string]interface{}{
					"model":       modelID,
					"input":       correctionPrompt + "\n\nOriginal user request:\n" + initialUserInputText,
					"stream":      true,
					"temperature": 0.1,
				}
				if hasPrevReasoning {
					reqMap["reasoning"] = prevReasoning
				}
				if store, ok := oldRequest["store"]; ok {
					reqMap["store"] = store
				}
				if !chatharness.IsValidResponseID(lastResponseID) {
					native.Restore(reqMap, finalOnly)
				}
				if chatharness.IsValidResponseID(lastResponseID) {
					reqMap["previous_response_id"] = strings.TrimSpace(lastResponseID)
				}
			} else {
				messages, _ := reqMap["messages"].([]interface{})
				messages = append(messages,
					map[string]interface{}{"role": "assistant", "content": badContentCapture},
					map[string]interface{}{"role": "user", "content": "[APP CORRECTION]\n" + correctionPrompt},
				)
				reqMap["messages"] = messages
				reqMap["temperature"] = 0.1
			}
			var marshalErr error
			body, marshalErr = json.Marshal(reqMap)
			if marshalErr == nil {
				AddDebugTrace("chat", "self_correction.retry", "Retrying malformed tool call through the normal parser", map[string]interface{}{
					"turn":     turn,
					"mode":     llmMode,
					"strategy": strategy,
					"snippet":  compactText(badContentCapture, 180),
				})
				recordLLMIncident(mcp.LLMIncident{
					ModelID:          modelID,
					ModelFamily:      modelFamily,
					LLMMode:          llmMode,
					Scope:            "chat.tool_call",
					FailureKind:      "tool_format",
					RecoveryStrategy: strategy,
					Recovered:        true,
					RawSnippet:       compactText(badContentCapture, 500),
					ElapsedMS:        time.Since(turnStart).Milliseconds(),
				})
				needsCorrection = false
				badContentCapture = ""
				continue
			}
		}

		shouldRecoverReasoning := !hintJudge && !glassesRequest && !toolExecutedThisTurn && !reasoningOnlyFinalRecoveryUsed && turn < maxToolTurns-1 && strings.TrimSpace(fullResponse) == ""
		if shouldRecoverReasoning {
			reasoningOnlyFinalRecoveryUsed = true
			finalOnly = true
			chatTools = chatTools.WithTools(nil)
			var recoveryErr error
			reqMap, body, recoveryErr = chatharness.PrepareReasoningOnlyFinalRequest(
				llmMode, modelID, initialUserInputText, reasoningResponse, reqMap, finalAnswerReference,
			)
			if recoveryErr == nil {
				if llmMode == "stateful" {
					llmURL = strings.TrimRight(endpoint, "/") + "/v1/chat/completions"
				}
				AddDebugTrace("chat", "final_answer.recovery", "Retrying once after the model emitted reasoning without a final answer", map[string]interface{}{
					"turn":            turn,
					"reasoning_chars": len(reasoningResponse),
					"mode":            llmMode,
				})
				recordLLMIncident(mcp.LLMIncident{
					ModelID:          modelID,
					LLMMode:          llmMode,
					Scope:            "chat.stream",
					FailureKind:      "reasoning_only",
					RecoveryStrategy: "reasoning_final_retry",
					Recovered:        true,
					RawSnippet:       compactText(reasoningResponse, 500),
					ElapsedMS:        time.Since(turnStart).Milliseconds(),
				})
				continue
			}
			AddDebugTrace("chat", "final_answer.recovery_error", "Could not prepare reasoning-only final answer recovery", map[string]interface{}{
				"turn":  turn,
				"error": recoveryErr.Error(),
			})
			recordLLMIncident(mcp.LLMIncident{
				ModelID:          modelID,
				LLMMode:          llmMode,
				Scope:            "chat.stream",
				FailureKind:      "reasoning_only",
				RecoveryStrategy: "reasoning_final_retry",
				Recovered:        false,
				ErrorDetail:      recoveryErr.Error(),
				ElapsedMS:        time.Since(turnStart).Milliseconds(),
			})
		}

		// If no tool executed, we are done with all turns
		AddDebugTrace("chat", "turn.complete", "Turn completed without additional tool recursion", map[string]interface{}{
			"turn":           turn,
			"elapsed_ms":     time.Since(turnStart).Milliseconds(),
			"response_chars": len(fullResponse),
		})
		break
	} // --- TURN LOOP END ---

	if cleanedResponse, stripped := stripLeadingPromptToolArtifacts(fullResponse, promptTools); stripped {
		AddDebugTrace("chat", "tool.final_quarantine", "Removed leaked textual tool wrapper from the final assistant answer", map[string]interface{}{
			"before_chars": len([]rune(fullResponse)),
			"after_chars":  len([]rune(cleanedResponse)),
		})
		fullResponse = cleanedResponse
	}
	partial := !hintJudge && len(toolUsageCounts) > 0 && strings.TrimSpace(fullResponse) == ""
	if partial && !needsCorrection {
		storeTurn = false
		sessionLastResponseID = ""
		if lookupFailed {
			if totalToolUsageFor(successfulTools, isWebEvidenceTool) > 0 {
				emitCanonicalAssistantDelta("조회는 완료했지만 결과를 바탕으로 답변을 작성하지 못했습니다.")
			} else {
				emitCanonicalAssistantDelta("조회 결과를 확보하지 못해 답변을 작성할 수 없습니다.")
			}
		} else {
			emitCanonicalAssistantDelta(currentTurn.partialAnswer(successfulTools))
		}
	}
	if glassesRequest || glassesChat {
		fullResponse = chatharness.StripTrailingSourcesSection(fullResponse)
	} else {
		if keepToolPreamble && len(preservedToolPreambles) > 0 {
			preambleBlock := strings.Join(preservedToolPreambles, "\n\n")
			if strings.TrimSpace(fullResponse) != "" {
				fullResponse = preambleBlock + "\n\n" + strings.TrimLeft(fullResponse, "\n")
			} else {
				fullResponse = preambleBlock
			}
		}
		if missingImages := buildMissingAttachedImagesMarkdown(fullResponse, attachedChatImages); missingImages != "" {
			prefix := ""
			if strings.TrimSpace(fullResponse) != "" {
				prefix = "\n\n"
			}
			fullResponse = strings.TrimRight(fullResponse, "\n")
			emitCanonicalAssistantDelta(prefix + missingImages)
		}
		webEvidenceSources = chatharness.SourcesForAnswer(fullResponse, webEvidenceSources)
		fullResponse = chatharness.AppendMissingWebEvidenceSources(fullResponse, initialUserInputText, webEvidenceSources)
	}

	// A malformed call that still remains after the bounded retry loop is never
	// forwarded as assistant content.
	if enableTools && needsCorrection && badContentCapture != "" {
		log.Printf("[handleChat] Tool call remained malformed after self-correction")
		AddDebugTrace("chat", "self_correction.exhausted", "Tool-call self-correction was exhausted", map[string]interface{}{
			"snippet": compactText(badContentCapture, 180),
		})
		recordLLMIncident(mcp.LLMIncident{
			ModelID:          modelID,
			LLMMode:          llmMode,
			Scope:            "chat.tool_call",
			FailureKind:      "tool_format",
			RecoveryStrategy: "self_correction_exhausted",
			Recovered:        false,
			RawSnippet:       compactText(badContentCapture, 500),
		})
		appendChatEvent("system", "request.failed", map[string]any{"error": "Invalid tool call"})
		emitter.SendError("TOOL_CALL_FORMAT_ERROR: The model did not produce a valid app tool call.")
		return
	}

	if strings.TrimSpace(fullResponse) == "" && !hintJudge {
		appendChatEvent("system", "request.failed", map[string]any{"error": "No visible answer"})
		emitter.SendError("NO_FINAL_ANSWER: 모델이 최종 답변을 반환하지 않았습니다.")
		return
	}
	// 🔍 FINAL Memory Logging: Catch everything after all turns and corrections
	if storeTurn && fullResponse != "" {
		log.Printf("[handleChat] Final Assistant Response Captured (Len: %d). Logging to DB...", len(fullResponse))
		go logChatToHistory(userID, initialUserInputText, fullResponse)
	}
	if desktopHandled {
		sessionLastResponseID = ""
	}
	if llmMode == "stateful" {
		if strings.TrimSpace(fullResponse) != "" || strings.TrimSpace(sessionLastResponseID) != "" {
			statefulTurnCountValue += 1
			statefulEstimatedCharsValue += len([]rune(renderedUserInput)) + len([]rune(strings.TrimSpace(fullResponse)))
		}
		if statefulLastInputTokensValue <= 0 {
			statefulLastInputTokensValue = estimateStatefulTokens(renderedUserInput) + estimateStatefulTokens(statefulSummaryText)
		}
		if statefulLastOutputTokensValue <= 0 {
			statefulLastOutputTokensValue = estimateStatefulTokens(fullResponse)
		}
		if statefulPeakInputTokensValue < statefulLastInputTokensValue {
			statefulPeakInputTokensValue = statefulLastInputTokensValue
		}
		statefulTurnCount = strconv.Itoa(statefulTurnCountValue)
		statefulEstChars = strconv.Itoa(statefulEstimatedCharsValue)
		statefulInputTokens = strconv.Itoa(statefulLastInputTokensValue)
		statefulPeakInputTokens = strconv.Itoa(statefulPeakInputTokensValue)
		statefulTokenBudget = strconv.Itoa(statefulTokenBudgetValue)
		statefulRiskScore = strconv.FormatFloat(statefulRiskScoreValue, 'f', -1, 64)
		statefulRiskLevel = statefulRiskLevelValue
	}
	sessionStatus = "idle"
	var finalReasoningContent string
	var finalToolPayload map[string]interface{}
	for _, turn := range sessionTracker.Snapshot.Turns {
		if strings.TrimSpace(turn.TurnID) != strings.TrimSpace(clientTurnID) {
			continue
		}
		finalReasoningContent = strings.TrimSpace(turn.Reasoning.Content)
		if turn.Tool != nil && hasMeaningfulTurnToolSnapshot(*turn.Tool) {
			finalToolPayload = map[string]interface{}{
				"state":     strings.TrimSpace(turn.Tool.State),
				"summary":   strings.TrimSpace(turn.Tool.Summary),
				"args":      turn.Tool.Args,
				"tool_name": strings.TrimSpace(turn.Tool.ToolName),
				"history":   turn.Tool.History,
			}
		}
		break
	}
	finalTotalElapsedMs := requestElapsedMs()
	finalProcessingElapsedMs := processingDurationMs
	if finalProcessingElapsedMs <= 0 {
		finalProcessingElapsedMs = finalTotalElapsedMs
	}
	emitGenerationEvent("generation.finished", map[string]interface{}{
		"phase":      "finished",
		"elapsed_ms": finalTotalElapsedMs,
		"turn_id":    clientTurnID,
	})
	requestCompletePayload := map[string]interface{}{
		"type":                    "request.complete",
		"partial":                 partial,
		"response_chars":          len(fullResponse),
		"response_id":             sessionLastResponseID,
		"mode":                    llmMode,
		"elapsed_ms":              finalTotalElapsedMs,
		"total_elapsed_ms":        finalTotalElapsedMs,
		"processing_elapsed_ms":   finalProcessingElapsedMs,
		"reasoning_elapsed_ms":    reasoningAccumulatedMs,
		"request_started_at":      requestStartedAtISO,
		"turn_id":                 clientTurnID,
		"final_assistant_content": fullResponse,
		"final_assistant_chars":   len(fullResponse),
		"final_assistant_hash":    buildAssistantContentHash(fullResponse),
	}
	if finalReasoningContent != "" {
		requestCompletePayload["reasoning_content"] = finalReasoningContent
	}
	if finalToolPayload != nil {
		requestCompletePayload["tool"] = finalToolPayload
	}
	if !glassesRequest && !glassesChat && len(webEvidenceSources) > 0 {
		requestCompletePayload["sources"] = webEvidenceSources
	}
	appendChatEvent("assistant", "request.complete", requestCompletePayload)
	if providerEnd != "" && !partial {
		emitStreamChunk(providerEnd)
	}
	if requestCompleteBytes, err := json.Marshal(requestCompletePayload); err == nil {
		emitStreamChunk(fmt.Sprintf("data: %s", string(requestCompleteBytes)))
	}
	emitStreamChunk("data: [DONE]")
	AddDebugTrace("chat", "request.complete", "Chat request finished", map[string]interface{}{
		"user":           userID,
		"elapsed_ms":     requestElapsedMs(),
		"response_chars": len(fullResponse),
		"memory_logged":  storeTurn && fullResponse != "",
		"stateful_turns": statefulTurnCount,
		"stateful_chars": statefulEstChars,
		"risk_score":     statefulRiskScore,
		"risk_level":     statefulRiskLevel,
		"__payload":      fullResponse,
	})
}

// handleTTS converts text to speech using Supertonic or Libra-TTS
func handleTTS(w http.ResponseWriter, r *http.Request) {
	requestStarted := time.Now()
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Engine      string  `json:"engine"`
		Text        string  `json:"text"`
		Lang        string  `json:"lang"`
		ChunkSize   int     `json:"chunkSize"`
		VoiceStyle  string  `json:"voiceStyle"`
		LibraVoice  string  `json:"libraVoice"`
		LibraStyle  string  `json:"libraStyle"`
		LibraPace   string  `json:"libraPace"`
		PhononVoice string  `json:"phononVoice"`
		Speed       float32 `json:"speed"`
		Format      string  `json:"format"` // "wav" or "mp3"
		Steps       int     `json:"steps"`
		Prechunked  bool    `json:"prechunked"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		http.Error(w, "Text is required", http.StatusBadRequest)
		return
	}

	engine := strings.ToLower(strings.TrimSpace(req.Engine))
	if engine == "" {
		engine = strings.ToLower(strings.TrimSpace(ttsConfig.Engine))
	}
	if engine == "" {
		engine = "supertonic"
	}

	if req.Lang == "" {
		req.Lang = "ko"
	}
	if req.Format == "" {
		req.Format = "wav" // Default to WAV for backward compatibility
	}

	if engine == "phonon-40m" {
		normLang := normalizePhononLang(req.Lang)
		if !hasRequiredPhononModelFiles(normLang) || !isPhononRuntimeInstalled() {
			st := getPhononModelStatusFor(phononModelKeyForLang(normLang))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			json.NewEncoder(w).Encode(map[string]string{
				"status":  "not_available",
				"message": st.Message,
			})
			return
		}

		queueStarted := time.Now()
		runCtx, releaseSlot, err := ttsScheduler.acquire(r.Context(), ttsScheduleMetaFromRequest(r))
		if err != nil {
			if errors.Is(err, errTTSSuperseded) {
				http.Error(w, err.Error(), http.StatusConflict)
			} else if r.Context().Err() == nil {
				http.Error(w, "TTS request cancelled", http.StatusRequestTimeout)
			}
			return
		}
		defer releaseSlot()
		queueWait := time.Since(queueStarted)

		voice := strings.TrimSpace(req.PhononVoice)
		if voice == "" {
			voice = ttsConfig.PhononVoice
		}
		speed := ttsConfig.Speed
		if req.Speed > 0 {
			speed = req.Speed
		}
		speed = normalizeTTSSpeed(speed)

		inferenceStarted := time.Now()
		wavData, sampleRate, synthesisErr := runPhononTTSInference(runCtx, req.Text, normLang, voice, speed, ttsConfig.Threads)
		inferenceElapsed := time.Since(inferenceStarted)
		releaseSlot()

		if synthesisErr != nil {
			if errors.Is(synthesisErr, context.Canceled) || errors.Is(context.Cause(runCtx), errTTSSuperseded) {
				if r.Context().Err() == nil {
					http.Error(w, errTTSSuperseded.Error(), http.StatusConflict)
				}
				return
			}
			log.Printf("Phonon 40M failed: %v", synthesisErr)
			http.Error(w, "TTS generation failed", http.StatusInternalServerError)
			return
		}

		encodeStarted := time.Now()
		audioBytes, contentType, err := GenerateAudio(wavData, sampleRate, req.Format)
		encodeElapsed := time.Since(encodeStarted)
		if err != nil {
			log.Printf("Audio generation failed: %v", err)
			http.Error(w, "Audio generation failed", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(audioBytes)))
		w.Header().Set("Server-Timing", fmt.Sprintf(
			"tts_queue;dur=%.2f, tts_infer;dur=%.2f, tts_encode;dur=%.2f, tts_total;dur=%.2f",
			float64(queueWait.Microseconds())/1000,
			float64(inferenceElapsed.Microseconds())/1000,
			float64(encodeElapsed.Microseconds())/1000,
			float64(time.Since(requestStarted).Microseconds())/1000,
		))
		if _, err := w.Write(audioBytes); err != nil {
			log.Printf("[TTS] Phonon 40M transfer failed: %v", err)
		} else if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		return
	}

	if engine == "supertonic-mlx" {
		status := getSupertonicMLXModelStatus()
		if !status.Installed {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			json.NewEncoder(w).Encode(map[string]string{
				"status":  "not_available",
				"message": status.Message,
			})
			return
		}

		queueStarted := time.Now()
		runCtx, releaseSlot, err := ttsScheduler.acquire(r.Context(), ttsScheduleMetaFromRequest(r))
		if err != nil {
			if errors.Is(err, errTTSSuperseded) {
				http.Error(w, err.Error(), http.StatusConflict)
			} else if r.Context().Err() == nil {
				http.Error(w, "TTS request cancelled", http.StatusRequestTimeout)
			}
			return
		}
		defer releaseSlot()
		queueWait := time.Since(queueStarted)

		voice := strings.TrimSpace(req.VoiceStyle)
		if voice == "" {
			voice = strings.TrimSpace(ttsConfig.VoiceStyle)
		}
		speed := ttsConfig.Speed
		if req.Speed > 0 {
			speed = req.Speed
		}
		speed = normalizeTTSSpeed(speed)
		steps := 5
		if req.Steps > 0 {
			steps = req.Steps
			if steps > 20 {
				steps = 20
			}
		}

		inferenceStarted := time.Now()
		wavData, sampleRate, synthesisErr := runSupertonicMLXInference(runCtx, req.Text, req.Lang, voice, steps, speed)
		inferenceElapsed := time.Since(inferenceStarted)
		releaseSlot()

		if synthesisErr != nil {
			if errors.Is(synthesisErr, context.Canceled) || errors.Is(context.Cause(runCtx), errTTSSuperseded) {
				if r.Context().Err() == nil {
					http.Error(w, errTTSSuperseded.Error(), http.StatusConflict)
				}
				return
			}
			log.Printf("Supertonic 3 MLX failed: %v", synthesisErr)
			http.Error(w, "TTS generation failed", http.StatusInternalServerError)
			return
		}

		encodeStarted := time.Now()
		audioBytes, contentType, err := GenerateAudio(wavData, sampleRate, req.Format)
		encodeElapsed := time.Since(encodeStarted)
		if err != nil {
			log.Printf("Audio generation failed: %v", err)
			http.Error(w, "Audio generation failed", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(audioBytes)))
		w.Header().Set("Server-Timing", fmt.Sprintf(
			"tts_queue;dur=%.2f, tts_infer;dur=%.2f, tts_encode;dur=%.2f, tts_total;dur=%.2f",
			float64(queueWait.Microseconds())/1000,
			float64(inferenceElapsed.Microseconds())/1000,
			float64(encodeElapsed.Microseconds())/1000,
			float64(time.Since(requestStarted).Microseconds())/1000,
		))
		if _, err := w.Write(audioBytes); err != nil {
			log.Printf("[TTS] Supertonic 3 MLX transfer failed: %v", err)
		} else if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		return
	}

	if engine == "libra-tts" {
		status := getLibraTTSModelStatus()
		if !status.Installed {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			json.NewEncoder(w).Encode(map[string]string{
				"status":  "not_available",
				"message": status.Message,
			})
			return
		}

		queueStarted := time.Now()
		runCtx, releaseSlot, err := ttsScheduler.acquire(r.Context(), ttsScheduleMetaFromRequest(r))
		if err != nil {
			if errors.Is(err, errTTSSuperseded) {
				http.Error(w, err.Error(), http.StatusConflict)
			} else if r.Context().Err() == nil {
				http.Error(w, "TTS request cancelled", http.StatusRequestTimeout)
			}
			return
		}
		defer releaseSlot()
		queueWait := time.Since(queueStarted)

		voice := req.LibraVoice
		if strings.TrimSpace(voice) == "" {
			voice = ttsConfig.LibraVoice
		}
		style := req.LibraStyle
		if strings.TrimSpace(style) == "" && strings.TrimSpace(req.Engine) == "" {
			style = ttsConfig.LibraStyle
		}
		pace := req.LibraPace
		if strings.TrimSpace(pace) == "" {
			pace = ttsConfig.LibraPace
		}

		inferenceStarted := time.Now()
		wavData, sampleRate, synthesisErr := runLibraTTSInference(runCtx, req.Text, req.Lang, voice, style, pace, ttsConfig.Threads)
		inferenceElapsed := time.Since(inferenceStarted)
		releaseSlot()

		if synthesisErr != nil {
			if errors.Is(synthesisErr, context.Canceled) || errors.Is(context.Cause(runCtx), errTTSSuperseded) {
				if r.Context().Err() == nil {
					http.Error(w, errTTSSuperseded.Error(), http.StatusConflict)
				}
				return
			}
			log.Printf("Libra-TTS failed: %v", synthesisErr)
			http.Error(w, "TTS generation failed", http.StatusInternalServerError)
			return
		}

		encodeStarted := time.Now()
		audioBytes, contentType, err := GenerateAudio(wavData, sampleRate, req.Format)
		encodeElapsed := time.Since(encodeStarted)
		if err != nil {
			log.Printf("Audio generation failed: %v", err)
			http.Error(w, "Audio generation failed", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(audioBytes)))
		w.Header().Set("Server-Timing", fmt.Sprintf(
			"tts_queue;dur=%.2f, tts_infer;dur=%.2f, tts_encode;dur=%.2f, tts_total;dur=%.2f",
			float64(queueWait.Microseconds())/1000,
			float64(inferenceElapsed.Microseconds())/1000,
			float64(encodeElapsed.Microseconds())/1000,
			float64(time.Since(requestStarted).Microseconds())/1000,
		))
		if _, err := w.Write(audioBytes); err != nil {
			log.Printf("[TTS] Libra-TTS transfer failed: %v", err)
		} else if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		return
	}

	// Validate voice style name before entering the scheduler to prevent path traversal.
	styleName := strings.TrimSpace(ttsConfig.VoiceStyle)
	if strings.TrimSpace(req.VoiceStyle) != "" {
		styleName = strings.TrimSpace(req.VoiceStyle)
	}
	if styleName == "" || strings.ContainsAny(styleName, `/\`) || strings.Contains(styleName, "..") || filepath.Base(styleName) != styleName {
		http.Error(w, "Invalid voice style", http.StatusBadRequest)
		return
	}
	if !strings.HasSuffix(styleName, ".json") {
		styleName += ".json"
	}

	// Keep ONNX single-flight, but discard stale work when the same browser
	// starts a newer playback session.
	queueStarted := time.Now()
	runCtx, releaseSlot, err := ttsScheduler.acquire(r.Context(), ttsScheduleMetaFromRequest(r))
	if err != nil {
		if errors.Is(err, errTTSSuperseded) {
			http.Error(w, err.Error(), http.StatusConflict)
		} else if r.Context().Err() == nil {
			http.Error(w, "TTS request cancelled", http.StatusRequestTimeout)
		}
		return
	}
	defer releaseSlot()
	queueWait := time.Since(queueStarted)

	releaseMemory := ttsModelMemory.use()
	defer releaseMemory()
	globalTTSMutex.RLock()
	ttsMissing := globalTTS == nil
	globalTTSMutex.RUnlock()
	if ttsMissing && ttsConfig.Engine == "supertonic" && (globalApp == nil || globalApp.enableTTS) {
		if err := InitTTS(getTTSAssetsDir(), ttsConfig.Threads); err != nil {
			log.Printf("[TTS] Reload after idle release failed: %v", err)
		}
	}
	globalTTSMutex.RLock()
	ttsInstance := globalTTS
	globalTTSMutex.RUnlock()

	if ttsInstance == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]string{
			"status":  "not_available",
			"message": "TTS not initialized. Check assets folder.",
		})
		return
	}

	// Load voice style from validated style name
	voiceStylePath := filepath.Join(getTTSAssetsDir(), legacyTTSVoiceStylesDir, styleName)

	// Check Cache
	styleMutex.Lock()
	style, found := styleCache[styleName]
	styleMutex.Unlock()

	if !found {
		// Load if not in cache
		loadedStyle, err := LoadVoiceStyle(voiceStylePath)
		if err != nil {
			log.Printf("Failed to load voice style %s: %v", styleName, err)
			http.Error(w, "Failed to load voice style", http.StatusInternalServerError)
			return
		}

		styleMutex.Lock()
		// Double check locking (standard double-checked locking pattern not strictly needed for this scale but safe)
		if cached, ok := styleCache[styleName]; ok {
			loadedStyle.Destroy() // discard duplicate
			style = cached
		} else {
			styleCache[styleName] = loadedStyle
			style = loadedStyle
		}
		styleMutex.Unlock()
		log.Printf("Loaded and cached voice style: %s", styleName)
	}

	// Do NOT destroy style here, it is cached for lifetime of app (or until explicit clear)
	// defer style.Destroy() <--- REMOVED

	// Generate speech using configured speed
	speed := ttsConfig.Speed
	if req.Speed > 0 {
		speed = req.Speed
	}
	speed = normalizeTTSSpeed(speed)
	steps := 5
	if req.Steps > 0 {
		steps = req.Steps
		if steps > 20 {
			steps = 20
		}
	}
	globalTTSMutex.RLock()
	if globalTTS == nil {
		globalTTSMutex.RUnlock()
		http.Error(w, "TTS not initialized", http.StatusInternalServerError)
		return
	}
	// Use globalTTS directly while holding the lock to prevent destruction
	inferenceStarted := time.Now()
	var wavData []float32
	var synthesisErr error
	if req.Prechunked && len([]rune(req.Text)) <= ttsSafetyChunkLimit(req.Lang) {
		wavData, _, synthesisErr = globalTTS.CallPrechunked(runCtx, req.Text, req.Lang, style, steps, speed)
	} else {
		chunkSize := req.ChunkSize
		if chunkSize <= 0 || chunkSize > ttsSafetyChunkLimit(req.Lang) {
			chunkSize = ttsSafetyChunkLimit(req.Lang)
		}
		wavData, _, synthesisErr = globalTTS.Call(runCtx, req.Text, req.Lang, style, steps, speed, chunkSize)
	}
	inferenceElapsed := time.Since(inferenceStarted)
	sampleRate := globalTTS.SampleRate
	globalTTSMutex.RUnlock()
	releaseSlot()

	if synthesisErr != nil {
		if errors.Is(synthesisErr, context.Canceled) || errors.Is(context.Cause(runCtx), errTTSSuperseded) {
			if r.Context().Err() == nil {
				http.Error(w, errTTSSuperseded.Error(), http.StatusConflict)
			}
			return
		}
		log.Printf("TTS failed: %v", synthesisErr)
		http.Error(w, "TTS generation failed", http.StatusInternalServerError)
		return
	}

	// Generate audio bytes in requested format
	encodeStarted := time.Now()
	audioBytes, contentType, err := GenerateAudio(wavData, sampleRate, req.Format)
	encodeElapsed := time.Since(encodeStarted)
	if err != nil {
		log.Printf("Audio generation failed: %v", err)
		http.Error(w, "Audio generation failed", http.StatusInternalServerError)
		return
	}

	// Return audio
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(audioBytes)))
	w.Header().Set("Server-Timing", fmt.Sprintf(
		"tts_queue;dur=%.2f, tts_infer;dur=%.2f, tts_encode;dur=%.2f, tts_total;dur=%.2f",
		float64(queueWait.Microseconds())/1000,
		float64(inferenceElapsed.Microseconds())/1000,
		float64(encodeElapsed.Microseconds())/1000,
		float64(time.Since(requestStarted).Microseconds())/1000,
	))

	startTransfer := time.Now()
	n, err := w.Write(audioBytes)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	elapsedTransfer := time.Since(startTransfer)

	if err != nil {
		log.Printf("[TTS] Network transfer failed after %d bytes: %v", n, err)
	} else {
		log.Printf("[TTS] Network transfer complete: %d bytes sent in %v", n, elapsedTransfer)
	}
}

func ttsSafetyChunkLimit(_ string) int {
	return 1000
}

func ttsScheduleMetaFromRequest(r *http.Request) ttsScheduleMeta {
	clientID := strings.TrimSpace(r.Header.Get("X-TTS-Client-ID"))
	sessionID, sessionErr := strconv.ParseInt(strings.TrimSpace(r.Header.Get("X-TTS-Session-ID")), 10, 64)
	requestID, _ := strconv.ParseInt(strings.TrimSpace(r.Header.Get("X-TTS-Request-ID")), 10, 64)
	if clientID == "" || len(clientID) > 128 || sessionErr != nil || sessionID < 0 {
		// Legacy API clients remain FIFO and do not supersede each other.
		return ttsScheduleMeta{RequestID: requestID}
	}
	userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
	return ttsScheduleMeta{
		Owner:     userID + "\x00" + clientID,
		SessionID: sessionID,
		RequestID: requestID,
	}
}

// handleTTSStyles returns list of available voice styles
func handleTTSStyles(w http.ResponseWriter, r *http.Request) {
	files, err := os.ReadDir(filepath.Join(getTTSAssetsDir(), legacyTTSVoiceStylesDir))
	if err != nil {
		http.Error(w, "Failed to read styles directory", http.StatusInternalServerError)
		return
	}

	var styles []string
	for _, f := range files {
		if !f.IsDir() && strings.HasSuffix(f.Name(), ".json") {
			styles = append(styles, strings.TrimSuffix(f.Name(), ".json"))
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(styles)
}

var onDeviceTTSFiles = map[string]string{
	"onnx/duration_predictor.onnx": "onnx/duration_predictor.onnx",
	"onnx/text_encoder.onnx":       "onnx/text_encoder.onnx",
	"onnx/vector_estimator.onnx":   "onnx/vector_estimator.onnx",
	"onnx/vocoder.onnx":            "onnx/vocoder.onnx",
	"onnx/tts.json":                "onnx/tts.json",
	"onnx/unicode_indexer.json":    "onnx/unicode_indexer.json",
	"voice_styles/M1.json":         "voice_styles/M1.json",
	"voice_styles/M2.json":         "voice_styles/M2.json",
	"voice_styles/M3.json":         "voice_styles/M3.json",
	"voice_styles/M4.json":         "voice_styles/M4.json",
	"voice_styles/M5.json":         "voice_styles/M5.json",
	"voice_styles/F1.json":         "voice_styles/F1.json",
	"voice_styles/F2.json":         "voice_styles/F2.json",
	"voice_styles/F3.json":         "voice_styles/F3.json",
	"voice_styles/F4.json":         "voice_styles/F4.json",
	"voice_styles/F5.json":         "voice_styles/F5.json",
}

func handleOnDeviceTTSStatus(app *App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		model := getTTSModelStatus()
		response := map[string]interface{}{
			"ready":   model.Installed,
			"failed":  false,
			"status":  model.Status,
			"message": model.Message,
		}
		if !model.Installed {
			if state, ok := getManagedDownloadState("tts:supertonic"); ok {
				response["status"] = state.Status
				response["message"] = state.Message
				response["progressPct"] = state.ProgressPct
				response["failed"] = state.Finished && !state.Success
				if !state.Active && !(state.Finished && !state.Success) {
					_ = app.StartManagedModelDownload("tts:supertonic")
				}
			} else if err := app.StartManagedModelDownload("tts:supertonic"); err != nil {
				response["failed"] = true
				response["status"] = "failed"
				response["message"] = err.Error()
			} else {
				response["status"] = "queued"
				response["message"] = "메인 앱에서 Supertonic 3 모델 다운로드를 시작했습니다."
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(response)
	}
}

func handleOnDeviceTTSAsset() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !getTTSModelStatus().Installed {
			http.Error(w, "Supertonic 3 assets are not ready", http.StatusServiceUnavailable)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/api/tts/on-device/assets/")
		name = strings.TrimPrefix(name, "/__tts-model/supertonic-3/")
		relPath, ok := onDeviceTTSFiles[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		filePath := filepath.Join(getTTSAssetsDir(), filepath.FromSlash(relPath))
		file, err := os.Open(filePath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			http.Error(w, "Failed to inspect TTS asset", http.StatusInternalServerError)
			return
		}
		contentType := "application/octet-stream"
		if strings.HasSuffix(filePath, ".json") {
			contentType = "application/json"
		} else if strings.HasSuffix(filePath, ".wasm") {
			contentType = "application/wasm"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-DKST-Model-Cache", "hit")
		http.ServeContent(w, r, filepath.Base(filePath), info.ModTime(), file)
	}
}

// Global TTS instance

// InitTTS initializes the TTS engine
func InitTTS(assetsDir string, threads int) error {
	releaseMemory := ttsModelMemory.use()
	defer releaseMemory()
	threads = normalizeTTSThreads(threads)
	onnxDir := assetsDir + "/onnx"

	// Check if TTS files exist
	if _, err := os.Stat(onnxDir + "/vocoder.onnx"); os.IsNotExist(err) {
		log.Println("TTS assets not found, TTS disabled")
		return nil
	}

	// Initialize ONNX Runtime (idempotent, safe to call multiple times or check internal flag)
	if err := InitializeONNXRuntime(); err != nil {
		return fmt.Errorf("failed to initialize ONNX Runtime: %w", err)
	}

	// Load TTS config
	cfg, err := LoadTTSConfig(onnxDir)
	if err != nil {
		return fmt.Errorf("failed to load TTS config: %w", err)
	}

	// Load TTS models
	// Note: Loading takes time, do it before acquiring lock
	tts, err := LoadTextToSpeech(onnxDir, cfg, threads)
	if err != nil {
		return fmt.Errorf("failed to load TTS: %w", err)
	}

	// Swap instances
	globalTTSMutex.Lock()
	defer globalTTSMutex.Unlock()

	if globalTTS != nil {
		globalTTS.Destroy()
	}

	globalTTS = tts
	log.Printf("TTS initialized successfully (Threads: %d)", threads)
	return nil
}

func extractPersistableUserMessage(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "Your previous tool call could not be parsed") ||
		strings.Contains(trimmed, "Return only one valid tool-specific XML element") {
		return ""
	}
	if strings.Contains(trimmed, "[APP TOOL RESULT") {
		const marker = "Original user request:"
		idx := strings.Index(trimmed, marker)
		if idx < 0 {
			return ""
		}
		rest := strings.TrimSpace(trimmed[idx+len(marker):])
		if cut := strings.Index(rest, "\n\nTool:"); cut >= 0 {
			rest = strings.TrimSpace(rest[:cut])
		}
		trimmed = rest
	}
	return strings.TrimSpace(mcp.StripSkillTags(trimmed))
}

// Keep the original text separate from generated tool and recovery messages.
func logChatToHistory(userID, original, assistantResponse string) {
	lastUserMsg := strings.TrimSpace(mcp.StripSkillTags(original))
	if lastUserMsg == "" {
		return
	}
	// 2. Real-time Raw Memory Storage: Insert directly into SQLite
	fullContext := fmt.Sprintf("User: %s\nAssistant: %s", lastUserMsg, assistantResponse)

	id, err := mcp.InsertMemory(userID, fullContext)
	if err != nil {
		log.Printf("[AsyncMemory] ❌ Failed to insert raw memory to DB: %v", err)
	} else {
		log.Printf("[AsyncMemory] ✅ Saved raw interaction to DB (ID: %d) for user %s", id, userID)
	}
}

// sendSSEError sends a properly formatted SSE error event to the client
func sendSSEError(w http.ResponseWriter, flusher http.Flusher, msg string) {
	payload := map[string]interface{}{
		"choices": []interface{}{
			map[string]interface{}{
				"delta": map[string]string{
					"content": "\n\n❌ **Error:** " + msg + "\n",
				},
			},
		},
	}
	data, _ := json.Marshal(payload)
	fmt.Fprintf(w, "data: %s\n\n", string(data))
	flusher.Flush()

	// Also send a specialized error event if the frontend supports it
	fmt.Fprintf(w, "event: error\ndata: %s\n\n", msg)
	flusher.Flush()
}

func writeSSEEvent(w io.Writer, eventName string, payload interface{}) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if strings.TrimSpace(eventName) != "" {
		if _, err := fmt.Fprintf(w, "event: %s\n", strings.TrimSpace(eventName)); err != nil {
			return err
		}
	}
	for _, line := range strings.Split(string(data), "\n") {
		if _, err := fmt.Fprintf(w, "data: %s\n", line); err != nil {
			return err
		}
	}
	_, err = fmt.Fprint(w, "\n")
	return err
}

func writeSSEComment(w io.Writer, comment string) error {
	_, err := fmt.Fprintf(w, ": %s\n\n", strings.TrimSpace(comment))
	return err
}

type upstreamSSEBlock struct {
	EventName string
	Data      string
	Raw       string
}

func readUpstreamSSEBlock(reader *bufio.Reader) (upstreamSSEBlock, error) {
	var (
		block      upstreamSSEBlock
		rawLines   []string
		dataLines  []string
		eventName  string
		haveFields bool
	)

	flush := func() upstreamSSEBlock {
		block.EventName = strings.TrimSpace(eventName)
		block.Data = strings.Join(dataLines, "\n")
		block.Raw = strings.Join(rawLines, "\n")
		return block
	}

	for {
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return upstreamSSEBlock{}, err
		}

		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if haveFields || len(rawLines) > 0 {
				return flush(), nil
			}
			if errors.Is(err, io.EOF) {
				return upstreamSSEBlock{}, io.EOF
			}
			continue
		}

		rawLines = append(rawLines, line)
		haveFields = true

		switch {
		case strings.HasPrefix(line, "event:"):
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			dataLine := strings.TrimPrefix(line, "data:")
			if strings.HasPrefix(dataLine, " ") {
				dataLine = dataLine[1:]
			}
			dataLines = append(dataLines, dataLine)
		case strings.HasPrefix(line, ":"):
			// SSE comment/heartbeat; preserve in Raw only.
		default:
			// Some providers emit raw JSON lines instead of proper SSE fields.
		}

		if errors.Is(err, io.EOF) {
			return flush(), nil
		}
	}
}

func lenInterfaceSlice(v interface{}) int {
	items, ok := v.([]interface{})
	if !ok {
		return 0
	}
	return len(items)
}

func prettyJSONForDebug(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}

	var decoded interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return string(raw)
	}

	pretty, err := json.MarshalIndent(decoded, "", "  ")
	if err != nil {
		return string(raw)
	}
	return string(pretty)
}

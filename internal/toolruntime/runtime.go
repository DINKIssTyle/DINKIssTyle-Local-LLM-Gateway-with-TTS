// Package toolruntime owns provider-independent tool discovery, policy checks,
// validation, and in-process execution for the chat server.
package toolruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"dinkisstyle-chat/internal/computeruse"
	"dinkisstyle-chat/internal/mcp"
)

type Metadata struct {
	Category       string `json:"category,omitempty"`
	ReadOnly       bool   `json:"readOnly,omitempty"`
	SideEffecting  bool   `json:"sideEffecting,omitempty"`
	ParallelSafe   bool   `json:"parallelSafe,omitempty"`
	RequiresMemory bool   `json:"requiresMemory,omitempty"`
}

type Definition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Metadata    Metadata        `json:"metadata,omitempty"`
}

type GoogleAccess interface {
	Allowed(userID, service string) bool
	Execute(context.Context, string, string, json.RawMessage) (string, error)
}

type ExecutionContext struct {
	SearchLanguages map[string]string // normalized query -> language, scoped to a single call
	Google          GoogleAccess
	EvenWebGateway  EvenWebGatewayAccess
	Timer           TimerAccess
	// TimerOperation is authored by the workflow executor, never by the model.
	TimerOperation   *TimerOperationContext
	Media            MediaAttacher
	RequestID        string
	UserID           string
	SessionID        int64
	EnableMemory     bool
	LocationInfo     string
	BuiltinSkillsDir string
	UserSkillsDir    string
	DisabledTools    []string
	// AllowedTools is the intersection of the request and current phase catalogs. A non-nil empty set denies every call.
	AllowedTools          map[string]bool
	DisallowedCommands    []string
	DisallowedDirectories []string
}

type Result struct {
	Content   string                 `json:"content"`
	ImageURLs []string               `json:"image_urls,omitempty"`
	IsError   bool                   `json:"isError,omitempty"`
	Meta      map[string]interface{} `json:"meta,omitempty"`
}

// ArgumentError means validation rejected the call before its handler ran.
type ArgumentError struct {
	Tool  string
	Cause error
}

func (e *ArgumentError) Error() string {
	return fmt.Sprintf("invalid arguments for %s: %v", e.Tool, e.Cause)
}

func (e *ArgumentError) Unwrap() error { return e.Cause }

type Handler func(context.Context, ExecutionContext, json.RawMessage) (Result, error)

type registeredTool struct {
	definition Definition
	handler    Handler
}

type Registry struct {
	mu    sync.RWMutex
	order []string
	tools map[string]registeredTool
}

func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]registeredTool)}
}

func (r *Registry) Register(definition Definition, handler Handler) error {
	name := strings.TrimSpace(definition.Name)
	if name == "" {
		return fmt.Errorf("tool name is required")
	}
	if handler == nil {
		return fmt.Errorf("tool %q handler is required", name)
	}
	if len(definition.InputSchema) == 0 || !json.Valid(definition.InputSchema) {
		return fmt.Errorf("tool %q has an invalid input schema", name)
	}

	definition.Name = name
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.tools[name]; exists {
		return fmt.Errorf("tool %q is already registered", name)
	}
	r.tools[name] = registeredTool{definition: definition, handler: handler}
	r.order = append(r.order, name)
	return nil
}

func (r *Registry) List(execCtx ExecutionContext) []Definition {
	r.mu.RLock()
	defer r.mu.RUnlock()
	disabled := stringSet(execCtx.DisabledTools)
	definitions := make([]Definition, 0, len(r.order))
	for _, name := range r.order {
		tool := r.tools[name]
		if (execCtx.AllowedTools != nil && !execCtx.AllowedTools[name]) || !googleToolAllowed(execCtx, name) || !evenWebGatewayToolAllowed(execCtx, name) || !timerToolAllowed(execCtx, name) || disabled[name] || (tool.definition.Metadata.RequiresMemory && !execCtx.EnableMemory) {
			continue
		}
		definitions = append(definitions, tool.definition)
	}
	return definitions
}

func (r *Registry) Call(ctx context.Context, execCtx ExecutionContext, name string, arguments json.RawMessage) (result Result, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = Result{IsError: true}
			err = fmt.Errorf("tool %q panicked: %v", name, recovered)
		}
	}()
	name = strings.TrimSpace(name)
	name, normalizedArguments := mcp.NormalizeToolCall(name, arguments)
	arguments = json.RawMessage(normalizedArguments)
	if execCtx.AllowedTools != nil && !execCtx.AllowedTools[name] {
		return Result{IsError: true}, fmt.Errorf("tool %q is unavailable in this step; use only the tools provided for this request", name)
	}
	r.mu.RLock()
	tool, ok := r.tools[name]
	r.mu.RUnlock()
	if !ok {
		var available []string
		for _, definition := range r.List(execCtx) {
			available = append(available, definition.Name)
		}
		feedback := "No tool was executed. Call only a tool from the provided tool definitions. Skill IDs (builtin:... or user:...) identify instructions, not callable tools; follow the skill using its prescribed real tools. Continue with the corrected tool call rather than promising to retry in a final answer."
		if len(available) > 0 {
			feedback += " Available tool names: " + strings.Join(available, ", ")
		}
		return Result{IsError: true, Content: feedback}, fmt.Errorf("tool not found: %s", name)
	}
	if !googleToolAllowed(execCtx, name) {
		return Result{IsError: true}, fmt.Errorf("Google tool is not connected and enabled for this account")
	}
	if !evenWebGatewayToolAllowed(execCtx, name) {
		return Result{IsError: true}, fmt.Errorf("Even Web Gateway tool is not connected and enabled for this account")
	}
	if !timerToolAllowed(execCtx, name) {
		return Result{IsError: true}, fmt.Errorf("Timer tool is not available for this account")
	}
	if stringSet(execCtx.DisabledTools)[name] {
		return Result{IsError: true}, fmt.Errorf("tool %q is disabled for this user", name)
	}
	if tool.definition.Metadata.RequiresMemory && !execCtx.EnableMemory {
		return Result{IsError: true}, fmt.Errorf("memory feature is disabled by user settings")
	}
	if len(arguments) == 0 {
		arguments = json.RawMessage(`{}`)
	}
	arguments = coerceArgumentsToSchema(tool.definition.InputSchema, arguments)
	if err := validateRequiredArguments(tool.definition.InputSchema, arguments); err != nil {
		feedback := fmt.Sprintf("The tool was not executed. Correct the arguments using this input schema and call the tool again if needed: %s\nUse values supported by the conversation or previous tool results. Do not invent missing values; search for them or ask the user when necessary. This is an argument validation failure, not evidence that the service is unavailable.", tool.definition.InputSchema)
		return Result{IsError: true, Content: feedback}, &ArgumentError{Tool: name, Cause: err}
	}
	if err := ctx.Err(); err != nil {
		return Result{IsError: true}, err
	}
	return tool.handler(ctx, execCtx, arguments)
}

func NewDefaultRegistry() *Registry {
	registry := NewRegistry()
	for _, legacy := range mcp.GetToolList() {
		if !supportedByGateway(legacy.Name) {
			continue
		}
		schema, err := json.Marshal(legacy.InputSchema)
		if err != nil {
			continue
		}
		definition := Definition{
			Name:        legacy.Name,
			Description: legacy.Description,
			InputSchema: schema,
			Metadata:    metadataFor(legacy.Name),
		}
		name := definition.Name
		_ = registry.Register(definition, func(ctx context.Context, execCtx ExecutionContext, arguments json.RawMessage) (Result, error) {
			content, callErr := mcp.ExecuteToolWithContext(name, arguments, mcp.ToolContext{
				SearchContext: ctx, SearchLanguages: execCtx.SearchLanguages,
				RequestID:      execCtx.RequestID,
				UserID:         execCtx.UserID,
				EnableMemory:   execCtx.EnableMemory,
				DisabledTools:  execCtx.DisabledTools,
				LocationInfo:   execCtx.LocationInfo,
				DisallowedCmds: execCtx.DisallowedCommands,
				DisallowedDirs: execCtx.DisallowedDirectories,
			})
			return Result{Content: content, IsError: callErr != nil}, callErr
		})
	}
	registerGoogleTools(registry)
	registerEvenWebGatewayTools(registry)
	registerTimerTools(registry)
	registerTranscriptTools(registry)
	registerSessionTurnTools(registry)
	registerSkillTools(registry)
	registerMediaTools(registry)
	registerComputerTools(registry, computeruse.Default)
	return registry
}

func supportedByGateway(name string) bool {
	switch name {
	case "send_keys", "read_terminal_tail":
		return false
	default:
		return true
	}
}

func metadataFor(name string) Metadata {
	switch name {
	case "search_memory", "read_memory", "read_memory_context":
		return Metadata{Category: "memory", ReadOnly: true, ParallelSafe: true, RequiresMemory: true}
	case "delete_memory", "save_user_fact", "delete_user_fact":
		return Metadata{Category: "memory", SideEffecting: true, RequiresMemory: true}
	case "search_web", "search_web_multi", "read_web_page", "read_buffered_source", "read_help", "naver_search", "namu_wiki":
		return Metadata{Category: "web", ReadOnly: true, ParallelSafe: true}
	case "get_current_time", "get_current_location":
		return Metadata{Category: "context", ReadOnly: true, ParallelSafe: true}
	case "execute_command", "send_keys":
		return Metadata{Category: "system", SideEffecting: true}
	default:
		return Metadata{Category: "general"}
	}
}

func stringSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			set[value] = true
		}
	}
	return set
}

// coerceArgumentsToSchema converts stringified integers, numbers, and booleans
// (commonly emitted by local LLM XML/JSON tool parsers such as Qwen <parameter=pid>4925</parameter>)
// into their schema-declared JSON types before validation and handler unmarshaling.
func coerceArgumentsToSchema(schemaJSON, argumentsJSON json.RawMessage) json.RawMessage {
	var schema struct {
		Properties map[string]struct {
			Type string `json:"type"`
		} `json:"properties"`
	}
	if json.Unmarshal(schemaJSON, &schema) != nil || len(schema.Properties) == 0 {
		return argumentsJSON
	}
	var arguments map[string]interface{}
	if json.Unmarshal(argumentsJSON, &arguments) != nil || len(arguments) == 0 {
		return argumentsJSON
	}
	changed := false
	for name, prop := range schema.Properties {
		raw, exists := arguments[name]
		if !exists || raw == nil {
			continue
		}
		text, isStr := raw.(string)
		if !isStr {
			continue
		}
		trimmed := strings.TrimSpace(text)
		switch prop.Type {
		case "integer":
			if parsed, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
				arguments[name] = parsed
				changed = true
			}
		case "number":
			if parsed, err := strconv.ParseFloat(trimmed, 64); err == nil {
				arguments[name] = parsed
				changed = true
			}
		case "boolean":
			if strings.EqualFold(trimmed, "true") {
				arguments[name] = true
				changed = true
			} else if strings.EqualFold(trimmed, "false") {
				arguments[name] = false
				changed = true
			}
		}
	}
	if !changed {
		return argumentsJSON
	}
	marshaled, err := json.Marshal(arguments)
	if err != nil {
		return argumentsJSON
	}
	return marshaled
}

func validateRequiredArguments(schemaJSON, argumentsJSON json.RawMessage) error {
	var schema struct {
		Type       string   `json:"type"`
		Required   []string `json:"required"`
		Properties map[string]struct {
			Type     string `json:"type"`
			MinItems int    `json:"minItems"`
			MaxItems int    `json:"maxItems"`
			Items    *struct {
				Type string `json:"type"`
			} `json:"items"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schemaJSON, &schema); err != nil {
		return fmt.Errorf("invalid tool schema: %w", err)
	}
	var arguments map[string]interface{}
	if err := json.Unmarshal(argumentsJSON, &arguments); err != nil {
		return err
	}
	if strings.TrimSpace(schema.Type) == "object" && arguments == nil {
		return fmt.Errorf("arguments must be an object")
	}
	for _, name := range schema.Required {
		value, exists := arguments[name]
		if !exists || value == nil {
			return fmt.Errorf("argument %q is required", name)
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			return fmt.Errorf("argument %q cannot be empty", name)
		}
	}
	for name, property := range schema.Properties {
		value, exists := arguments[name]
		if !exists || value == nil {
			continue
		}
		switch property.Type {
		case "string":
			if _, ok := value.(string); !ok {
				return fmt.Errorf("argument %q must be a string", name)
			}
		case "integer":
			number, ok := value.(float64)
			if !ok || number != float64(int64(number)) {
				return fmt.Errorf("argument %q must be an integer", name)
			}
		case "array":
			items, ok := value.([]interface{})
			if !ok {
				return fmt.Errorf("argument %q must be an array", name)
			}
			if property.MinItems > 0 && len(items) < property.MinItems {
				return fmt.Errorf("argument %q must contain at least %d items", name, property.MinItems)
			}
			if property.MaxItems > 0 && len(items) > property.MaxItems {
				return fmt.Errorf("argument %q must contain at most %d items", name, property.MaxItems)
			}
			if property.Items != nil && property.Items.Type == "string" {
				for _, item := range items {
					if text, ok := item.(string); !ok || strings.TrimSpace(text) == "" {
						return fmt.Errorf("argument %q must contain non-empty strings", name)
					}
				}
			}
		}
	}
	return nil
}

var Default = NewDefaultRegistry()

// WithTools restricts a copy for a particular phase. A child cannot re-enable
// an excluded capability, even through an alias or a dynamically loaded skill.
func (e ExecutionContext) WithTools(names []string) ExecutionContext {
	allowed := make(map[string]bool, len(names))
	for _, name := range names {
		if e.AllowedTools == nil || e.AllowedTools[name] {
			allowed[name] = true
		}
	}
	e.AllowedTools = allowed
	return e
}

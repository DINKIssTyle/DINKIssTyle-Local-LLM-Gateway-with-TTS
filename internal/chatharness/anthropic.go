package chatharness

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const (
	AnthropicAPIVersion       = "2023-06-01"
	DefaultAnthropicMaxTokens = 8192
)

// ApplyAnthropicHeaders sets required Anthropic Messages API authentication and version headers.
func ApplyAnthropicHeaders(req *http.Request, token string) {
	if req == nil {
		return
	}
	req.Header.Del("Authorization")
	if t := sanitizeToken(token); t != "" {
		req.Header.Set("x-api-key", t)
	}
	req.Header.Set("anthropic-version", AnthropicAPIVersion)
}

// MarshalUpstreamBody serializes a prepared OpenAI-shaped request map into the
// wire format expected by the selected upstream LLM mode.
func MarshalUpstreamBody(reqMap map[string]interface{}, llmMode string) ([]byte, error) {
	if strings.EqualFold(strings.TrimSpace(llmMode), "anthropic") {
		converted, err := ConvertOpenAIToAnthropicRequest(reqMap)
		if err != nil {
			return nil, err
		}
		return json.Marshal(converted)
	}
	return json.Marshal(reqMap)
}

// ConvertOpenAIToAnthropicRequest translates an OpenAI Chat Completions style
// request payload into an Anthropic Messages API (/v1/messages) payload.
func ConvertOpenAIToAnthropicRequest(reqMap map[string]interface{}) (map[string]interface{}, error) {
	if reqMap == nil {
		return nil, fmt.Errorf("request payload is empty")
	}

	// Normalize typed Go slices (e.g. []map[string]string) into generic JSON types.
	rawBytes, err := json.Marshal(reqMap)
	if err != nil {
		return nil, fmt.Errorf("marshal source request: %w", err)
	}
	var src map[string]interface{}
	if err := json.Unmarshal(rawBytes, &src); err != nil {
		return nil, fmt.Errorf("unmarshal normalized request: %w", err)
	}

	out := make(map[string]interface{})
	if model, ok := src["model"].(string); ok && strings.TrimSpace(model) != "" {
		out["model"] = strings.TrimSpace(model)
	}
	if stream, ok := src["stream"].(bool); ok {
		out["stream"] = stream
	}

	maxTokens := extractPositiveInt(src["max_tokens"])
	if maxTokens == 0 {
		maxTokens = extractPositiveInt(src["max_completion_tokens"])
	}
	if maxTokens == 0 {
		maxTokens = DefaultAnthropicMaxTokens
	}

	var systemParts []string
	if sys, ok := src["system_prompt"].(string); ok && strings.TrimSpace(sys) != "" {
		systemParts = append(systemParts, strings.TrimSpace(sys))
	}

	// Translate response_format json_schema into a system output contract.
	if rf, ok := src["response_format"].(map[string]interface{}); ok {
		if rfType, _ := rf["type"].(string); rfType == "json_schema" {
			if spec, ok := rf["json_schema"].(map[string]interface{}); ok {
				if schema, ok := spec["schema"]; ok {
					if schemaBytes, err := json.Marshal(schema); err == nil {
						systemParts = append(systemParts, "Return only valid JSON matching this schema (no markdown fences, no extra prose):\n"+string(schemaBytes))
					}
				}
			}
		} else if rfType == "json_object" {
			systemParts = append(systemParts, "Return only a valid JSON object with no markdown fences or extra prose.")
		}
	}

	var anthropicMessages []map[string]interface{}
	appendMessage := func(role string, blocks []map[string]interface{}) {
		if len(blocks) == 0 {
			return
		}
		if len(anthropicMessages) > 0 && anthropicMessages[len(anthropicMessages)-1]["role"] == role {
			existing, _ := anthropicMessages[len(anthropicMessages)-1]["content"].([]map[string]interface{})
			anthropicMessages[len(anthropicMessages)-1]["content"] = append(existing, blocks...)
			return
		}
		anthropicMessages = append(anthropicMessages, map[string]interface{}{
			"role":    role,
			"content": blocks,
		})
	}

	if rawMsgs, ok := src["messages"].([]interface{}); ok {
		for _, raw := range rawMsgs {
			msg, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			role, _ := msg["role"].(string)
			role = strings.ToLower(strings.TrimSpace(role))

			switch role {
			case "system", "developer":
				if text := extractTextFromContent(msg["content"]); strings.TrimSpace(text) != "" {
					systemParts = append(systemParts, strings.TrimSpace(text))
				}

			case "tool":
				toolUseID, _ := msg["tool_call_id"].(string)
				toolUseID = strings.TrimSpace(toolUseID)
				if toolUseID == "" {
					toolUseID = "tool_call"
				}
				contentText := extractTextFromContent(msg["content"])
				appendMessage("user", []map[string]interface{}{
					{
						"type":        "tool_result",
						"tool_use_id": toolUseID,
						"content":     contentText,
					},
				})

			case "assistant":
				blocks := convertContentToAnthropicBlocks(msg["content"])
				if toolCalls, ok := msg["tool_calls"].([]interface{}); ok {
					for idx, tcRaw := range toolCalls {
						tc, ok := tcRaw.(map[string]interface{})
						if !ok {
							continue
						}
						fn, _ := tc["function"].(map[string]interface{})
						if fn == nil {
							continue
						}
						name, _ := fn["name"].(string)
						if strings.TrimSpace(name) == "" {
							continue
						}
						id, _ := tc["id"].(string)
						if strings.TrimSpace(id) == "" {
							id = fmt.Sprintf("toolu_%d", idx+1)
						}
						inputObj := map[string]interface{}{}
						if argStr, ok := fn["arguments"].(string); ok && strings.TrimSpace(argStr) != "" {
							var parsed map[string]interface{}
							if err := json.Unmarshal([]byte(argStr), &parsed); err == nil && parsed != nil {
								inputObj = parsed
							}
						} else if argMap, ok := fn["arguments"].(map[string]interface{}); ok && argMap != nil {
							inputObj = argMap
						}
						blocks = append(blocks, map[string]interface{}{
							"type":  "tool_use",
							"id":    id,
							"name":  name,
							"input": inputObj,
						})
					}
				}
				appendMessage("assistant", blocks)

			default: // "user" or fallback
				blocks := convertContentToAnthropicBlocks(msg["content"])
				appendMessage("user", blocks)
			}
		}
	} else if inputStr, ok := src["input"].(string); ok && strings.TrimSpace(inputStr) != "" {
		appendMessage("user", []map[string]interface{}{{"type": "text", "text": inputStr}})
	}

	if len(systemParts) > 0 {
		out["system"] = strings.Join(systemParts, "\n\n")
	}

	// Simplify single text block messages to plain string for compactness where appropriate,
	// while keeping block arrays for multimodal / tool turns.
	finalMessages := make([]map[string]interface{}, 0, len(anthropicMessages))
	for _, m := range anthropicMessages {
		blocks, _ := m["content"].([]map[string]interface{})
		if len(blocks) == 1 && blocks[0]["type"] == "text" {
			finalMessages = append(finalMessages, map[string]interface{}{
				"role":    m["role"],
				"content": blocks[0]["text"],
			})
		} else {
			finalMessages = append(finalMessages, m)
		}
	}
	out["messages"] = finalMessages

	// Convert tools
	omitTools := false
	if tc, ok := src["tool_choice"].(string); ok && strings.EqualFold(strings.TrimSpace(tc), "none") {
		omitTools = true
	}
	if !omitTools {
		if rawTools, ok := src["tools"].([]interface{}); ok && len(rawTools) > 0 {
			anthropicTools := make([]map[string]interface{}, 0, len(rawTools))
			for _, tRaw := range rawTools {
				tMap, ok := tRaw.(map[string]interface{})
				if !ok {
					continue
				}
				var name, desc string
				var schema interface{}
				if fn, ok := tMap["function"].(map[string]interface{}); ok {
					name, _ = fn["name"].(string)
					desc, _ = fn["description"].(string)
					schema = fn["parameters"]
				} else {
					name, _ = tMap["name"].(string)
					desc, _ = tMap["description"].(string)
					schema = tMap["input_schema"]
				}
				if strings.TrimSpace(name) == "" {
					continue
				}
				if schema == nil {
					schema = map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
				}
				toolDef := map[string]interface{}{
					"name":         strings.TrimSpace(name),
					"input_schema": schema,
				}
				if strings.TrimSpace(desc) != "" {
					toolDef["description"] = desc
				}
				anthropicTools = append(anthropicTools, toolDef)
			}
			if len(anthropicTools) > 0 {
				out["tools"] = anthropicTools
				if mappedChoice := convertOpenAIToolChoice(src["tool_choice"]); mappedChoice != nil {
					out["tool_choice"] = mappedChoice
				}
			}
		}
	}

	// Extended thinking mapping from reasoning_effort / reasoning
	thinkingEnabled := false
	if budget := anthropicThinkingBudget(src); budget > 0 {
		thinkingEnabled = true
		if maxTokens <= budget {
			maxTokens = budget + 2048
		}
		out["thinking"] = map[string]interface{}{
			"type":          "enabled",
			"budget_tokens": budget,
		}
	}
	out["max_tokens"] = maxTokens

	// Temperature / top_p (Anthropic disallows custom temperature when thinking is enabled)
	if !thinkingEnabled {
		if temp, ok := src["temperature"]; ok && temp != nil {
			out["temperature"] = temp
		}
		if topP, ok := src["top_p"]; ok && topP != nil {
			out["top_p"] = topP
		}
	}

	// Stop sequences
	if stopRaw, ok := src["stop"]; ok && stopRaw != nil {
		switch s := stopRaw.(type) {
		case string:
			if s != "" {
				out["stop_sequences"] = []string{s}
			}
		case []interface{}:
			seqs := make([]string, 0, len(s))
			for _, item := range s {
				if str, ok := item.(string); ok && str != "" {
					seqs = append(seqs, str)
				}
			}
			if len(seqs) > 0 {
				out["stop_sequences"] = seqs
			}
		}
	}

	return out, nil
}

func anthropicThinkingBudget(src map[string]interface{}) int {
	raw, _ := src["reasoning_effort"].(string)
	if strings.TrimSpace(raw) == "" {
		raw, _ = src["reasoning"].(string)
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "low":
		return 2048
	case "medium", "on":
		return 4096
	case "high":
		return 8192
	default:
		return 0
	}
}

func convertOpenAIToolChoice(raw interface{}) map[string]interface{} {
	switch v := raw.(type) {
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "auto":
			return map[string]interface{}{"type": "auto"}
		case "required":
			return map[string]interface{}{"type": "any"}
		}
	case map[string]interface{}:
		if fn, ok := v["function"].(map[string]interface{}); ok {
			if name, ok := fn["name"].(string); ok && strings.TrimSpace(name) != "" {
				return map[string]interface{}{"type": "tool", "name": strings.TrimSpace(name)}
			}
		}
	}
	return nil
}

func extractPositiveInt(val interface{}) int {
	switch v := val.(type) {
	case int:
		if v > 0 {
			return v
		}
	case int64:
		if v > 0 {
			return int(v)
		}
	case float64:
		if v > 0 {
			return int(v)
		}
	case json.Number:
		if n, err := v.Int64(); err == nil && n > 0 {
			return int(n)
		}
	}
	return 0
}

func extractTextFromContent(content interface{}) string {
	switch v := content.(type) {
	case string:
		return v
	case []interface{}:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			if t, _ := m["type"].(string); t == "text" || t == "input_text" {
				if text, ok := m["text"].(string); ok && text != "" {
					parts = append(parts, text)
				} else if text, ok := m["content"].(string); ok && text != "" {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func convertContentToAnthropicBlocks(content interface{}) []map[string]interface{} {
	switch v := content.(type) {
	case string:
		if v == "" {
			return nil
		}
		return []map[string]interface{}{{"type": "text", "text": v}}
	case []interface{}:
		blocks := make([]map[string]interface{}, 0, len(v))
		for _, item := range v {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			t, _ := m["type"].(string)
			switch t {
			case "text", "input_text":
				text, _ := m["text"].(string)
				if text == "" {
					text, _ = m["content"].(string)
				}
				if text != "" {
					blocks = append(blocks, map[string]interface{}{"type": "text", "text": text})
				}
			case "image_url":
				var imgURL string
				if iu, ok := m["image_url"].(map[string]interface{}); ok {
					imgURL, _ = iu["url"].(string)
				} else if iu, ok := m["image_url"].(string); ok {
					imgURL = iu
				}
				if imgBlock := parseImageURLToAnthropicBlock(imgURL); imgBlock != nil {
					blocks = append(blocks, imgBlock)
				}
			case "image":
				blocks = append(blocks, m)
			}
		}
		return blocks
	}
	return nil
}

func parseImageURLToAnthropicBlock(rawURL string) map[string]interface{} {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil
	}
	if strings.HasPrefix(rawURL, "data:") {
		// Format: data:<media_type>;base64,<data>
		rest := strings.TrimPrefix(rawURL, "data:")
		commaIdx := strings.IndexByte(rest, ',')
		if commaIdx <= 0 {
			return nil
		}
		meta := rest[:commaIdx]
		data := rest[commaIdx+1:]
		if !strings.Contains(strings.ToLower(meta), ";base64") {
			return nil
		}
		mediaType := strings.TrimSpace(strings.Split(meta, ";")[0])
		if mediaType == "" {
			mediaType = "image/png"
		}
		return map[string]interface{}{
			"type": "image",
			"source": map[string]interface{}{
				"type":       "base64",
				"media_type": mediaType,
				"data":       data,
			},
		}
	}
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		return map[string]interface{}{
			"type": "image",
			"source": map[string]interface{}{
				"type": "url",
				"url":  rawURL,
			},
		}
	}
	return nil
}

// AnthropicStreamTranslator converts Anthropic Messages API SSE events into
// OpenAI Chat Completions SSE JSON chunks so the existing streaming pipeline
// (tool call accumulation, reasoning timer, TTS, checkpoints) works unchanged.
type AnthropicStreamTranslator struct {
	blockTypes     map[int]string
	blockToToolIdx map[int]int
	nextToolIdx    int
	inputTokens    int
	outputTokens   int
}

func NewAnthropicStreamTranslator() *AnthropicStreamTranslator {
	return &AnthropicStreamTranslator{
		blockTypes:     make(map[int]string),
		blockToToolIdx: make(map[int]int),
	}
}

// TranslateEvent processes one Anthropic SSE event and returns 0 or more
// OpenAI-compatible JSON payload strings (without "data: " prefix), plus a done flag.
func (t *AnthropicStreamTranslator) TranslateEvent(eventType, dataStr string) ([]string, bool, error) {
	dataStr = strings.TrimSpace(dataStr)
	if dataStr == "" {
		return nil, false, nil
	}
	var evt map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &evt); err != nil {
		return nil, false, nil
	}
	if typ, ok := evt["type"].(string); ok && typ != "" {
		eventType = typ
	}

	switch eventType {
	case "message_start":
		if msg, ok := evt["message"].(map[string]interface{}); ok {
			if usage, ok := msg["usage"].(map[string]interface{}); ok {
				t.inputTokens = extractPositiveInt(usage["input_tokens"])
			}
		}
		return nil, false, nil

	case "content_block_start":
		idx := extractNonNegInt(evt["index"])
		cb, _ := evt["content_block"].(map[string]interface{})
		cbType, _ := cb["type"].(string)
		t.blockTypes[idx] = cbType
		if cbType == "tool_use" {
			toolIdx := t.nextToolIdx
			t.nextToolIdx++
			t.blockToToolIdx[idx] = toolIdx
			id, _ := cb["id"].(string)
			name, _ := cb["name"].(string)
			chunk := map[string]interface{}{
				"choices": []interface{}{
					map[string]interface{}{
						"index": 0,
						"delta": map[string]interface{}{
							"tool_calls": []interface{}{
								map[string]interface{}{
									"index": toolIdx,
									"id":    id,
									"type":  "function",
									"function": map[string]interface{}{
										"name":      name,
										"arguments": "",
									},
								},
							},
						},
					},
				},
			}
			b, _ := json.Marshal(chunk)
			return []string{string(b)}, false, nil
		}
		return nil, false, nil

	case "content_block_delta":
		idx := extractNonNegInt(evt["index"])
		delta, _ := evt["delta"].(map[string]interface{})
		if delta == nil {
			return nil, false, nil
		}
		deltaType, _ := delta["type"].(string)
		switch deltaType {
		case "text_delta":
			text, _ := delta["text"].(string)
			if text == "" {
				return nil, false, nil
			}
			chunk := map[string]interface{}{
				"choices": []interface{}{
					map[string]interface{}{
						"index": 0,
						"delta": map[string]interface{}{"content": text},
					},
				},
			}
			b, _ := json.Marshal(chunk)
			return []string{string(b)}, false, nil

		case "thinking_delta":
			thinking, _ := delta["thinking"].(string)
			if thinking == "" {
				return nil, false, nil
			}
			chunk := map[string]interface{}{
				"choices": []interface{}{
					map[string]interface{}{
						"index": 0,
						"delta": map[string]interface{}{"reasoning_content": thinking},
					},
				},
			}
			b, _ := json.Marshal(chunk)
			return []string{string(b)}, false, nil

		case "input_json_delta":
			partial, _ := delta["partial_json"].(string)
			if partial == "" {
				return nil, false, nil
			}
			toolIdx, ok := t.blockToToolIdx[idx]
			if !ok {
				return nil, false, nil
			}
			chunk := map[string]interface{}{
				"choices": []interface{}{
					map[string]interface{}{
						"index": 0,
						"delta": map[string]interface{}{
							"tool_calls": []interface{}{
								map[string]interface{}{
									"index": toolIdx,
									"function": map[string]interface{}{
										"arguments": partial,
									},
								},
							},
						},
					},
				},
			}
			b, _ := json.Marshal(chunk)
			return []string{string(b)}, false, nil
		}
		return nil, false, nil

	case "message_delta":
		if usage, ok := evt["usage"].(map[string]interface{}); ok {
			if outTok := extractPositiveInt(usage["output_tokens"]); outTok > 0 {
				t.outputTokens = outTok
			}
		}
		if t.inputTokens > 0 || t.outputTokens > 0 {
			chunk := map[string]interface{}{
				"choices": []interface{}{},
				"usage": map[string]interface{}{
					"prompt_tokens":     t.inputTokens,
					"completion_tokens": t.outputTokens,
					"total_tokens":      t.inputTokens + t.outputTokens,
				},
			}
			b, _ := json.Marshal(chunk)
			return []string{string(b)}, false, nil
		}
		return nil, false, nil

	case "message_stop":
		return nil, true, nil

	case "error":
		msg := "Anthropic stream error"
		if errObj, ok := evt["error"].(map[string]interface{}); ok {
			if m, ok := errObj["message"].(string); ok && strings.TrimSpace(m) != "" {
				msg = m
			}
		}
		return nil, false, fmt.Errorf("%s", msg)
	}

	return nil, false, nil
}

func extractNonNegInt(val interface{}) int {
	switch v := val.(type) {
	case int:
		if v >= 0 {
			return v
		}
	case float64:
		if v >= 0 {
			return int(v)
		}
	}
	return 0
}

// ParseAnthropicMessageResponse extracts assistant text and optional thinking
// content from a non-streaming Anthropic /v1/messages JSON response.
func ParseAnthropicMessageResponse(raw []byte) (string, string, error) {
	var parsed struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Thinking string `json:"thinking"`
		} `json:"content"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", "", err
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return "", "", fmt.Errorf("anthropic error: %s", parsed.Error.Message)
	}
	var textParts, thinkingParts []string
	for _, block := range parsed.Content {
		switch block.Type {
		case "text":
			if block.Text != "" {
				textParts = append(textParts, block.Text)
			}
		case "thinking":
			if block.Thinking != "" {
				thinkingParts = append(thinkingParts, block.Thinking)
			}
		}
	}
	return strings.Join(textParts, ""), strings.Join(thinkingParts, ""), nil
}

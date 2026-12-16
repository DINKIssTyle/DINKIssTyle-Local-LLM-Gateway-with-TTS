package promptkit

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Token estimates are deliberately conservative for CJK and approximate for
// images. Only evict complete historical turns, never the active task, a
// system/developer instruction, or part of a tool call/result exchange.
func textTokens(s string) int {
	n := utf8.RuneCountInString(s)
	return (n+3)/4 + (len(s)-n)/2
}

func estimateMessage(m map[string]any) int {
	cost := 6
	switch v := m["content"].(type) {
	case string:
		cost += textTokens(v)
	case []any:
		for _, p := range v {
			part, _ := p.(map[string]any)
			switch part["type"] {
			case "image_url", "image", "input_image":
				cost += 1024
			default:
				for _, key := range []string{"text", "content"} {
					if v, ok := part[key].(string); ok {
						cost += textTokens(v)
					}
				}
			}
		}
	}
	if calls := m["tool_calls"]; calls != nil {
		raw, _ := json.Marshal(calls)
		cost += textTokens(string(raw))
	}
	if r, ok := m["reasoning_content"].(string); ok {
		cost += textTokens(r)
	}
	return cost
}

func FitHistory(req map[string]any, limit int) {
	messages, _ := req["messages"].([]any)
	if len(messages) < 2 {
		return
	}
	if limit <= 0 {
		limit = 30000
	}
	reserve := 4096
	for _, key := range []string{"max_completion_tokens", "max_tokens"} {
		switch v := req[key].(type) {
		case int:
			reserve = v
		case float64:
			reserve = int(v)
		}
	}
	remaining := limit - max(0, reserve)
	if req["tools"] != nil {
		raw, _ := json.Marshal(req["tools"])
		remaining -= textTokens(string(raw))
	}
	var starts, costs []int
	for i, raw := range messages {
		m, _ := raw.(map[string]any)
		cost := estimateMessage(m)
		if m["role"] == "system" || m["role"] == "developer" {
			remaining -= cost
			continue
		}
		if m["role"] == "user" {
			text, _ := m["content"].(string)
			parts, _ := m["content"].([]any)
			if len(parts) > 0 {
				part, _ := parts[0].(map[string]any)
				text, _ = part["text"].(string)
			}
			if !strings.HasPrefix(text, "[APP ") {
				starts = append(starts, i)
				costs = append(costs, 0)
			}
		}
		if len(costs) > 0 {
			costs[len(costs)-1] += cost
		}
	}
	if len(starts) == 0 {
		return
	}
	keep := len(starts) - 1
	remaining -= costs[keep]
	// Preserve the question and tool protocol. Compact older evidence first,
	// leaving the newest result at full fidelity whenever possible.
	if remaining < 0 {
		for _, raw := range messages[starts[keep]:] {
			m, _ := raw.(map[string]any)
			if m["role"] != "tool" {
				continue
			}
			content, _ := m["content"].(string)
			cost := textTokens(content)
			if cost <= 256 {
				continue
			}
			shortened := excerptEvidence(content, max(256, cost+remaining))
			m["content"] = shortened
			remaining += cost - textTokens(shortened)
			if remaining >= 0 {
				break
			}
		}
	}
	for keep > 0 && costs[keep-1] <= remaining {
		keep--
		remaining -= costs[keep]
	}
	if keep == 0 {
		return
	}
	out := make([]any, 0, len(messages))
	for i, raw := range messages {
		m, _ := raw.(map[string]any)
		if i >= starts[keep] || m["role"] == "system" || m["role"] == "developer" {
			out = append(out, raw)
		}
	}
	req["messages"] = out
}

// Keep the evidence label and closing instructions. The marker makes omissions
// explicit to the model, and slicing by rune preserves UTF-8.
func excerptEvidence(s string, target int) string {
	const marker = "\n[… tool evidence shortened for context …]\n"
	runes := []rune(s)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		tail := mid / 3
		if textTokens(string(runes[:mid-tail]))+textTokens(string(runes[len(runes)-tail:]))+textTokens(marker) <= target {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	tail := lo / 3
	return string(runes[:lo-tail]) + marker + string(runes[len(runes)-tail:])
}

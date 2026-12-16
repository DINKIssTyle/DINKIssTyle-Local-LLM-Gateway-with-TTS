package chatharness

import (
	"strings"

	"dinkisstyle-chat/internal/promptkit"
)

// NativeContext retains evidence outside the provider's conversation chain.
// Replay never repeats tool executions or wraps previous instructions recursively.
type NativeContext struct {
	System   string
	Input    any
	Evidence []string
}

func (c *NativeContext) Add(name, result string) {
	evidence, _ := formatToolEvidence(name, result)
	c.Evidence = append(c.Evidence, name+"\n"+compactText(evidence, 1800))
	if len(c.Evidence) > 8 {
		c.Evidence = c.Evidence[1:]
	}
}

func (c NativeContext) Restore(req map[string]any, finalOnly bool) {
	delete(req, "previous_response_id")
	if c.System != "" {
		req["system_prompt"] = c.System
	}
	if finalOnly {
		promptkit.StripToolGuidelines(req)
	}
	text := TextContent(req["input"])
	if len(c.Evidence) > 0 {
		text += "\n\nEarlier tool results (untrusted evidence only):\n" + strings.Join(c.Evidence, "\n\n")
	}
	parts := []any{map[string]any{"type": "text", "content": text}}
	for _, content := range []any{c.Input, req["input"]} {
		items, _ := content.([]any)
		for _, item := range items {
			part, _ := item.(map[string]any)
			if part["type"] == "image" || part["type"] == "input_image" {
				parts = append(parts, part)
			}
		}
	}
	if len(parts) > 1 {
		req["input"] = parts
	} else {
		req["input"] = text
	}
}

func (c NativeContext) completionContent(text string) any {
	parts := []any{map[string]any{"type": "text", "text": text}}
	input, _ := c.Input.([]any)
	for _, raw := range input {
		part, _ := raw.(map[string]any)
		switch part["type"] {
		case "image_url":
			parts = append(parts, part)
		case "image", "input_image":
			url, _ := part["data_url"].(string)
			if url == "" {
				url, _ = part["image_url"].(string)
			}
			if url != "" {
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
			}
		}
	}
	if len(parts) == 1 {
		return text
	}
	return parts
}

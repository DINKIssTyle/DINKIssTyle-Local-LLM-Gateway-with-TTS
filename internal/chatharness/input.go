package chatharness

import "strings"

// TextContent reads the text parts of a single message without ever using
// an image URL or another turn as the user's question.
func TextContent(content any) string {
	if text, ok := content.(string); ok {
		return strings.TrimSpace(text)
	}
	parts, _ := content.([]any)
	var lines []string
	for _, raw := range parts {
		p, _ := raw.(map[string]any)
		if p["type"] != "text" && p["type"] != "input_text" {
			continue
		}
		text, _ := p["text"].(string)
		if text == "" {
			text, _ = p["content"].(string)
		}
		if text = strings.TrimSpace(text); text != "" {
			lines = append(lines, text)
		}
	}
	return strings.Join(lines, "\n")
}

func CurrentInput(body map[string]any) any {
	if messages, ok := body["messages"].([]any); ok {
		for i := len(messages) - 1; i >= 0; i-- {
			m, _ := messages[i].(map[string]any)
			if m["role"] == "user" {
				return m["content"]
			}
		}
		return nil
	}
	return body["input"]
}

func HasImage(content any) bool {
	parts, _ := content.([]any)
	for _, raw := range parts {
		p, _ := raw.(map[string]any)
		switch p["type"] {
		case "image", "input_image", "image_url":
			return true
		}
	}
	return false
}

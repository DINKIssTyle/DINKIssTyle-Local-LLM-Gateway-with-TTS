package toolruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"dinkisstyle-chat/internal/mcp"
)

var sessionTurnThinkingStrip = regexp.MustCompile(`(?is)<think>.*?(?:</think>|$)|<\|channel>\s*thought\b.*?(?:<channel\|>|$)`)

const maxSessionTurnReadRunes = 12000

func registerSessionTurnTools(registry *Registry) {
	_ = registry.Register(Definition{
		Name:        "read_session_turn",
		Description: "Read the full verbatim user and assistant text of an earlier turn in the current chat session by turn_id when an excerpted ACTIVE CONTEXT is truncated.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"turn_id":{"type":"string","description":"The turn_id shown in ACTIVE CONTEXT."}},"required":["turn_id"]}`),
		Metadata: Metadata{
			Category:     "context",
			ReadOnly:     true,
			ParallelSafe: true,
		},
	}, handleReadSessionTurn)
}

func handleReadSessionTurn(_ context.Context, execCtx ExecutionContext, arguments json.RawMessage) (Result, error) {
	var args struct {
		TurnID string `json:"turn_id"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return Result{IsError: true, Content: "Invalid JSON arguments for read_session_turn."}, err
	}
	turnID := strings.TrimSpace(args.TurnID)
	if turnID == "" {
		return Result{IsError: true, Content: "turn_id is required."}, fmt.Errorf("turn_id is required")
	}
	userID := strings.TrimSpace(execCtx.UserID)
	if userID == "" {
		return Result{IsError: true, Content: "No active user session is available."}, fmt.Errorf("empty user id")
	}

	var (
		session mcp.ChatSessionEntry
		err     error
	)
	if execCtx.SessionID > 0 {
		session, err = mcp.GetChatSessionByID(userID, execCtx.SessionID)
	} else {
		session, err = mcp.GetCurrentChatSession(userID)
	}
	if err != nil {
		return Result{IsError: true, Content: "Could not load the current chat session."}, err
	}

	var snapshot struct {
		Turns []struct {
			TurnID           string `json:"turn_id"`
			UserContent      string `json:"user_content"`
			AssistantContent string `json:"assistant_content"`
		} `json:"turns"`
	}
	if err := json.Unmarshal([]byte(session.UIStateJSON), &snapshot); err != nil {
		return Result{IsError: true, Content: "Could not parse the saved chat session turns."}, err
	}

	for _, turn := range snapshot.Turns {
		if strings.TrimSpace(turn.TurnID) != turnID {
			continue
		}
		userText := strings.TrimSpace(turn.UserContent)
		assistantText := strings.TrimSpace(sessionTurnThinkingStrip.ReplaceAllString(turn.AssistantContent, ""))
		content := fmt.Sprintf("Session turn_id=%q (verbatim)\n\nUser:\n%s\n\nAssistant:\n%s", turnID, userText, assistantText)
		if utf8.RuneCountInString(content) > maxSessionTurnReadRunes {
			runes := []rune(content)
			content = string(runes[:maxSessionTurnReadRunes]) + "\n... (truncated at 12000 chars)"
		}
		return Result{Content: content}, nil
	}

	return Result{IsError: true, Content: fmt.Sprintf("No turn with turn_id=%q was found in the current chat session.", turnID)}, fmt.Errorf("turn not found: %s", turnID)
}

package core

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"dinkisstyle-chat/internal/chatharness"
	"dinkisstyle-chat/internal/mcp"
)

var (
	comparisonCue              = regexp.MustCompile(`(?i)비교|차이|대조|둘 다|\b(?:compare|versus|vs|difference|both)\b`)
	olderTurnQueryTokenPattern = regexp.MustCompile(`[가-힣]{2,}|[A-Za-z0-9][A-Za-z0-9_.-]{1,}`)
	markdownTableSepPattern    = regexp.MustCompile(`(?m)^\s*\|?\s*:?-{3,}:?\s*\|`)
)

func wantsDetailedOlderTurn(question string) bool {
	q := strings.ToLower(strings.TrimSpace(question))
	if q == "" {
		return false
	}
	for _, cue := range []string{
		"전문", "통째", "비교표", "표", "전체", "원문", "자세히", "자세한", "다시", "코드", "목록", "리스트", "스펙", "항목",
		"full", "table", "exact", "verbatim", "entire", "all ", "detail", "code", "spec", "list",
	} {
		if strings.Contains(q, cue) {
			return true
		}
	}
	return false
}

func hasStructuredMarkdownContent(text string) bool {
	if strings.Contains(text, "```") {
		return true
	}
	if markdownTableSepPattern.MatchString(text) {
		return true
	}
	pipeLines := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.Count(line, "|") >= 2 {
			pipeLines++
			if pipeLines >= 3 {
				return true
			}
		}
	}
	return false
}

// adaptiveOlderTurnBudgets scales the automatic older-turn excerpt budget
// based on the user's request intent and whether the matched answer contains
// structured data (Markdown tables or code blocks) that breaks if cut short.
func adaptiveOlderTurnBudgets(question, assistantContent string) (userLimit, assistantLimit int) {
	userLimit = 350
	assistantLimit = 600
	if hasStructuredMarkdownContent(assistantContent) {
		assistantLimit = 1800
	}
	if wantsDetailedOlderTurn(question) {
		userLimit = 500
		assistantLimit = 2400
	}
	return userLimit, assistantLimit
}

func extractOlderTurnQueryTerms(question string) []string {
	raw := olderTurnQueryTokenPattern.FindAllString(strings.ToLower(question), -1)
	if len(raw) == 0 {
		return nil
	}
	stop := map[string]bool{
		"다시": true, "알려": true, "알려줘": true, "보여": true, "보여줘": true, "그거": true, "그것": true,
		"아까": true, "이전": true, "전체": true, "전문": true, "통째": true, "자세히": true, "관련": true,
		"about": true, "again": true, "show": true, "tell": true, "more": true, "that": true, "this": true, "from": true,
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, tok := range raw {
		if stop[tok] || seen[tok] {
			continue
		}
		seen[tok] = true
		out = append(out, tok)
	}
	return out
}

// compactOlderTurnForQuestion returns the full cleaned text when it fits within
// limit, or a query-focused excerpt preserving relevant lines (and Markdown
// table headers) when it exceeds limit. The boolean indicates whether text was truncated.
func compactOlderTurnForQuestion(question, text string, limit int) (string, bool) {
	cleaned := cleanRecentContextText(text)
	if cleaned == "" || limit <= 0 {
		return "", false
	}
	if utf8.RuneCountInString(cleaned) <= limit {
		return cleaned, false
	}

	terms := extractOlderTurnQueryTerms(question)
	if len(terms) == 0 {
		return compactRecentTurnContent(cleaned, limit), true
	}

	lines := strings.Split(cleaned, "\n")
	type scoredLine struct {
		idx   int
		score int
	}
	var hits []scoredLine
	for i, line := range lines {
		lower := strings.ToLower(line)
		score := 0
		for _, term := range terms {
			if strings.Contains(lower, term) {
				score++
			}
		}
		if score > 0 {
			hits = append(hits, scoredLine{idx: i, score: score})
		}
	}
	if len(hits) == 0 {
		return compactRecentTurnContent(cleaned, limit), true
	}
	best := hits[0]
	for _, hit := range hits[1:] {
		if hit.score > best.score {
			best = hit
		}
	}

	selected := make([]bool, len(lines))
	// Keep the first 2 lines for context, plus any Markdown table header row directly preceding a hit.
	for i := 0; i < len(lines) && i < 2; i++ {
		selected[i] = true
	}
	for _, h := range hits {
		for k := max(0, h.idx-1); k <= min(len(lines)-1, h.idx+1); k++ {
			selected[k] = true
		}
		if strings.Count(lines[h.idx], "|") >= 2 {
			// Walk up to include the Markdown table header and separator line.
			for k := h.idx - 1; k >= 0; k-- {
				if strings.Count(lines[k], "|") < 2 {
					break
				}
				if markdownTableSepPattern.MatchString(lines[k]) {
					selected[k] = true
					if k-1 >= 0 {
						selected[k-1] = true
					}
					break
				}
			}
		}
	}

	var b strings.Builder
	used := 0
	prevIncluded := -1
	for i, line := range lines {
		if !selected[i] {
			continue
		}
		prefix := ""
		if prevIncluded >= 0 {
			if i > prevIncluded+1 {
				prefix = "\n... (omitted)\n"
			} else {
				prefix = "\n"
			}
		}
		addition := prefix + line
		addRunes := utf8.RuneCountInString(addition)
		if used+addRunes > limit-24 {
			break
		}
		b.WriteString(addition)
		used += addRunes
		prevIncluded = i
	}
	excerpt := strings.TrimSpace(b.String())
	if prevIncluded < best.idx {
		// A long introductory paragraph or repeated generic match can fill
		// the entire excerpt before the strongest match.
		line := lines[best.idx]
		lower := strings.ToLower(line)
		center := 0
		for _, term := range terms {
			if i := strings.Index(lower, term); i >= 0 {
				center = utf8.RuneCountInString(lower[:i])
				break
			}
		}
		runes := []rune(line)
		size := max(1, limit-16)
		start := max(0, min(center-size/3, len(runes)-size))
		return "… " + string(runes[start:min(len(runes), start+size)]) + " …", true
	}
	if prevIncluded < len(lines)-1 {
		excerpt += "\n... (middle omitted)"
	}
	return excerpt, true
}

// assembleChatContextForSession scopes retrieval context to a specific user session.
func assembleChatContextForSession(userID string, session mcp.ChatSessionEntry, question, currentTurnID string, messages map[string]any, useVectors bool, allowOlderTurnMatch bool) (recent, active string, count int) {
	snapshot := chatharness.ParseUISnapshot(session.UIStateJSON)
	if len(snapshot.Turns) == 0 {
		return "", "", 0
	}
	scope := strings.TrimSpace(userID) + "\x00" + strings.TrimSpace(session.SessionKey)
	return assembleChatContext(scope, question, currentTurnID, messages, snapshot, useVectors, allowOlderTurnMatch)
}

func isImmediateRecencyQuestion(question string) bool {
	q := strings.ToLower(strings.TrimSpace(question))
	if q == "" {
		return false
	}
	for _, marker := range []string{"방금", "직전", "바로 앞", "just said", "just asked", "just answered", "what did you say", "what did i say"} {
		if strings.Contains(q, marker) {
			return true
		}
	}
	return false
}

// Include up to two different earlier turns for comparisons, one otherwise.
func assembleChatContext(scope, question, currentTurnID string, messages map[string]any, snapshot chatharness.SessionUISnapshot, useVectors bool, allowOlderTurnMatch bool) (recent, active string, count int) {
	const recentWindow = 2
	const searchWindow = 24
	incoming := extractRecentPriorTurns(messages, chatharness.SessionUISnapshot{}, searchWindow)
	turns := snapshot.Turns
	var missing []recentContextTurn
	searchOlder := allowOlderTurnMatch && !isImmediateRecencyQuestion(question)
	var candidates []string
	var candidateTurns []chatharness.SessionTurnSnapshot
	completed := 0
	for i := len(turns) - 1; i >= 0 && completed < searchWindow; i-- {
		turn := turns[i]
		if (currentTurnID != "" && turn.TurnID == currentTurnID) || (turn.Status != "" && turn.Status != "completed") ||
			strings.TrimSpace(turn.UserContent) == "" || strings.TrimSpace(turn.AssistantContent) == "" {
			continue
		}
		completed++
		user := strings.TrimSpace(turn.UserContent)
		answer := strings.TrimSpace(followupThinkingStrip.ReplaceAllString(turn.AssistantContent, ""))
		alreadySent := false
		for _, sent := range incoming {
			if (sent.User == user && sent.Assistant == answer) ||
				(sent.User == compactText(user, 800) && sent.Assistant == compactText(answer, 1200)) {
				alreadySent = true
				break
			}
		}
		if alreadySent {
			continue
		}
		if completed <= recentWindow {
			missing = append(missing, recentContextTurn{User: user, Assistant: answer})
			continue
		}
		if !searchOlder {
			continue
		}
		// Lexical ranking sees the full text. The vector cache remains keyed
		// by bounded, query-independent excerpts.
		candidates = append(candidates, user+"\n"+answer)
		candidateTurns = append(candidateTurns, turn)
	}
	slices.Reverse(missing)
	recent, count = formatRecentContextTurns(missing, recentWindow, 1500)
	if searchOlder {
		limit := 1
		if comparisonCue.MatchString(question) {
			limit = 2
		}
		var excerpts []string
		for len(candidates) > 0 && len(excerpts) < limit {
			hit := mcp.MatchChatTurn(scope, question, candidates, useVectors)
			if hit < 0 {
				break
			}
			turn := candidateTurns[hit]
			cleanAssistant := strings.TrimSpace(followupThinkingStrip.ReplaceAllString(turn.AssistantContent, ""))
			userLimit, assistantLimit := adaptiveOlderTurnBudgets(question, cleanAssistant)
			userPart, userCut := compactOlderTurnForQuestion(question, turn.UserContent, userLimit)
			assistantPart, assistantCut := compactOlderTurnForQuestion(question, cleanAssistant, assistantLimit)
			header := fmt.Sprintf("Earlier turn (historical evidence, turn_id=%q). Prefer newer statements if they conflict.", turn.TurnID)
			if userCut || assistantCut {
				header = fmt.Sprintf("Earlier turn (historical evidence, turn_id=%q, excerpted; call read_session_turn with {\"turn_id\":%q} if you need the full verbatim text). Prefer newer statements if they conflict.", turn.TurnID, turn.TurnID)
			}
			excerpts = append(excerpts, fmt.Sprintf("%s\nUser: %s\nAssistant: %s", header, userPart, assistantPart))
			candidateTurns = slices.Delete(candidateTurns, hit, hit+1)
			candidates = slices.Delete(candidates, hit, hit+1)
		}
		active = strings.Join(excerpts, "\n\n")
	}
	return recent, active, count
}

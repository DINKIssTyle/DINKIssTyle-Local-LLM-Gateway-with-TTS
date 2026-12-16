package core

import (
	"strings"
	"testing"

	"dinkisstyle-chat/internal/chatharness"
)

func TestAssembleChatContextUsesMissingRecentAndRelevantOldTurn(t *testing.T) {
	turn := func(id, user, reply string) chatharness.SessionTurnSnapshot {
		return chatharness.SessionTurnSnapshot{TurnID: id, Status: "completed", UserContent: user, AssistantContent: reply}
	}
	snapshot := chatharness.SessionUISnapshot{Turns: []chatharness.SessionTurnSnapshot{
		turn("source", "배포 대상은 동백서버입니다", "확인했습니다. 배포 시점은 금요일입니다."),
		turn("unrelated", "사진 분류", strings.Repeat("이미지 설명 ", 160)),
		turn("old", "다른 채팅 주제", strings.Repeat("관련 없는 내용 ", 160)),
		turn("recent", "문서 초안", "작성했습니다."),
		turn("correction", "배포는 토요일로 정정합니다", "토요일로 확인했습니다."),
		turn("current", "동백서버 배포 일정은?", "재시도 이전 답변"),
	}}
	messages := map[string]any{"messages": []any{
		map[string]any{"role": "user", "content": "배포는 토요일로 정정합니다"},
		map[string]any{"role": "assistant", "content": "토요일로 확인했습니다."},
		map[string]any{"role": "user", "content": "동백서버 배포 일정은?"},
	}}
	recent, active, count := assembleChatContext("test/session", "동백서버 배포 일정은?", "current", messages, snapshot, false, true)
	if count != 1 || !strings.Contains(recent, "문서 초안") || strings.Contains(recent, "토요일") {
		t.Fatalf("unexpected recent context (%d): %s", count, recent)
	}
	if !strings.Contains(active, `turn_id="source"`) || !strings.Contains(active, "동백서버") ||
		strings.Contains(recent+active, "관련 없는 내용") || strings.Contains(recent+active, "재시도 이전 답변") {
		t.Fatalf("unexpected active context: %s", active)
	}
	legacy, _ := formatRecentContextTurns([]recentContextTurn{
		{User: snapshot.Turns[2].UserContent, Assistant: snapshot.Turns[2].AssistantContent},
		{User: snapshot.Turns[3].UserContent, Assistant: snapshot.Turns[3].AssistantContent},
		{User: snapshot.Turns[4].UserContent, Assistant: snapshot.Turns[4].AssistantContent},
	}, 4, 2200)
	if len(recent)+len(active) >= len(legacy) {
		t.Fatalf("expected fewer history bytes, got %d versus %d", len(recent)+len(active), len(legacy))
	}
	t.Logf("history bytes: %d -> %d", len(legacy), len(recent)+len(active))
}

func TestAdaptiveOlderTurnBudgetsAndQueryFocusedExcerpt(t *testing.T) {
	tableAnswer := "비교표입니다.\n| 항목 | G1 | G2 |\n|---|---|---|\n" +
		strings.Repeat("| 일반 항목 | 값A | 값B |\n", 40) +
		"| 배터리 수명 | 12시간 | 18시간 |\n" +
		strings.Repeat("| 기타 항목 | 값C | 값D |\n", 40)

	// 1. Table content expands budget from 600 to 1800, and detailed request expands to 2400.
	_, tableLimit := adaptiveOlderTurnBudgets("배터리 알려줘", tableAnswer)
	if tableLimit != 1800 {
		t.Fatalf("expected structured table limit 1800, got %d", tableLimit)
	}
	_, detailedLimit := adaptiveOlderTurnBudgets("아까 비교표 전문 다시 보여줘", tableAnswer)
	if detailedLimit != 2400 {
		t.Fatalf("expected detailed request limit 2400, got %d", detailedLimit)
	}

	// 2. Query-focused excerpt preserves table header and matching middle row even when truncated.
	excerpt, truncated := compactOlderTurnForQuestion("G2 배터리 수명 알려줘", tableAnswer, 500)
	if !truncated {
		t.Fatalf("expected long table to be marked truncated")
	}
	if !strings.Contains(excerpt, "| 항목 | G1 | G2 |") || !strings.Contains(excerpt, "배터리 수명") || !strings.Contains(excerpt, "18시간") {
		t.Fatalf("query-focused excerpt lost table header or matching row:\n%s", excerpt)
	}

	// 3. Truncated older turn in assembleChatContext hints read_session_turn.
	turn := func(id, user, reply string) chatharness.SessionTurnSnapshot {
		return chatharness.SessionTurnSnapshot{TurnID: id, Status: "completed", UserContent: user, AssistantContent: reply}
	}
	hugeAnswer := tableAnswer + strings.Repeat("\n추가 설명 문단입니다.", 200)
	snapshot := chatharness.SessionUISnapshot{Turns: []chatharness.SessionTurnSnapshot{
		turn("turn_table", "G1 G2 비교표 정리해줘", hugeAnswer),
		turn("t1", "다른 질문 1", "답변 1"),
		turn("t2", "다른 질문 2", "답변 2"),
		turn("t3", "다른 질문 3", "답변 3"),
	}}
	_, active, _ := assembleChatContext("test/adaptive", "G1 G2 비교표 배터리 수명 다시 알려줘", "current", nil, snapshot, false, true)
	if !strings.Contains(active, `read_session_turn`) || !strings.Contains(active, `"turn_table"`) {
		t.Fatalf("expected excerpted active context to hint read_session_turn, got:\n%s", active)
	}
	if !strings.Contains(active, "18시간") {
		t.Fatalf("expected query-matched battery row preserved in active context, got:\n%s", active)
	}
}

func TestCompareEarlierTurnsFindsTermsAfterLongIntroductions(t *testing.T) {
	long := strings.Repeat("과거 기록 ", 420)
	turns := []chatharness.SessionTurnSnapshot{
		{TurnID: "alpha", UserContent: "첫 번째", AssistantContent: long + " ALPHA77 18시간"},
		{TurnID: "beta", UserContent: "두 번째", AssistantContent: long + "\nBETA77 20시간"},
		{TurnID: "failed", Status: "partial", UserContent: "미완료", AssistantContent: "ALPHA77 BETA77"},
		{TurnID: "recent1", UserContent: "인사", AssistantContent: "반갑습니다"},
		{TurnID: "recent2", UserContent: "인사2", AssistantContent: "감사합니다"},
	}
	_, active, _ := assembleChatContext("test", "ALPHA77 BETA77 비교", "cur", nil, chatharness.SessionUISnapshot{Turns: turns}, false, true)
	if !strings.Contains(active, "18시간") || !strings.Contains(active, "20시간") || strings.Contains(active, "failed") {
		t.Fatalf("lost comparison evidence %s", active)
	}
}

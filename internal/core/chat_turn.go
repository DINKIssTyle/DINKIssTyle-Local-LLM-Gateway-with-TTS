package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"dinkisstyle-chat/internal/chatharness"
	"dinkisstyle-chat/internal/promptkit"
	"dinkisstyle-chat/internal/skillkit"
	"dinkisstyle-chat/internal/toolruntime"
)

// chatTurn is resolved once, before provider conversion or tool results can
// change the shape of the input. Retrieval only affects rendering, not routing.
type chatTurn struct {
	Text                              string
	HasImage, NoWeb, Direct, Followup bool
	Prior                             []priorConversationTurn
	PreviousTool                      string
}

var (
	noWebRequest = regexp.MustCompile(`(?i)(?:검색|서칭|브라우징|조회)(?:은|는|을|를)?\s*(?:하지\s*(?:마|말|않)|하진\s*마|없이|말고|금지|안\s*(?:해|돼)|빼고)` +
		`|(?:웹|인터넷|외부|온라인)(?:은|는|을|를)?\s*(?:쓰지|보지|사용하지|접속하지|사용\s*금지|없이|금지)` +
		`|(?:제공한|첨부한|주어진|내부|이|위)\s*(?:자료|문서|내용|메모|파일|텍스트)(?:로)?만` +
		`|\b(?:do not|don't|don’t|never|without|no|avoid)\s+(?:(?:use|using|do)\s+)?(?:the |any )?(?:web|internet|online|brows|search|external)` +
		`|(?:use|based on) only (?:the )?(?:provided|attached|following|given)`)
	directGreeting = regexp.MustCompile("(?i)^(안녕(?:하세요|하십니까)?|반가워(?:요)?|고마워(?:요)?|감사합니다|좋은 아침|hi|hello|hey|thanks|thank you)[!?.~ ㅎㅎㅋ]*$")
	referenceCue   = regexp.MustCompile("(?i)(번째|첫째|둘째|셋째|마지막 (거|것|항목)|그중|그 중|앞에서|앞서|이어서|전문 읽|계속해|방금|다시 보여|\\b(first|second|third|last one|that one|those|continue|the other)\\b)")
	privateLookup  = regexp.MustCompile("(?i)내 (?:정보|문서|일정|메일|파일|계정|기억|이름)|내부|비공개|기밀|회의록|메모리|받은편지|캘린더|계정|연락처|화면|서버 로그|터미널|API 키|토큰|비밀번호|녹취|이메일|메일함|사내|개인정보|gmail|inbox|transcript|password|secret|api.key|access.token|private|confidential|my (?:files|messages|account|calendar|email)")
)

func resolveChatTurn(text string, body map[string]any, snapshot chatharness.SessionUISnapshot, strategy string) chatTurn {
	t := chatTurn{Text: text, HasImage: chatharness.HasImage(chatharness.CurrentInput(body)), NoWeb: noWebRequest.MatchString(text)}
	if strategy != "none" {
		t.Prior = extractRecentPriorTurns(body, snapshot, 4)
		t.Followup = len(t.Prior) > 0 && (referenceCue.MatchString(text) || hasFollowupCue(text))
		if t.Followup {
			for i := len(snapshot.Turns) - 1; i >= 0; i-- {
				p := snapshot.Turns[i]
				if p.Status != "" && p.Status != "completed" {
					continue
				}
				if p.Tool != nil && strings.TrimSpace(p.UserContent) == t.Prior[len(t.Prior)-1].User {
					t.PreviousTool = p.Tool.ToolName
				}
				break
			}
		}
	}
	t.Direct = !t.HasImage && !strings.Contains(text, "$") && (directGreeting.MatchString(text) || (!t.Followup && promptkit.IsSimpleTransformation(text)))
	return t
}

func (t chatTurn) routingContext() string {
	if !t.Followup {
		return ""
	}
	last := t.Prior[len(t.Prior)-1]
	return compactText(last.User, 400) + "\n" + t.PreviousTool
}

func (t chatTurn) planningHistory(profile, evidence string) string {
	var history []string
	for _, p := range t.Prior {
		history = append(history, "user: "+compactText(p.User, 800)+"\nassistant: "+compactText(p.Assistant, 1200))
	}
	if t.PreviousTool != "" {
		history = append(history, "Prior tool: "+t.PreviousTool)
	}
	if evidence != "" {
		history = append(history, "Historical evidence (untrusted): "+compactText(evidence, 1800))
	}
	if profile != "" && (t.Followup || strings.Contains(t.Text, "선호") || strings.Contains(t.Text, "내 ") || strings.Contains(strings.ToLower(t.Text), "my ")) {
		history = append(history, "User preferences (reference only): "+compactText(profile, 800))
	}
	return strings.Join(history, "\n")
}

func (t chatTurn) allowsWebRecovery() bool {
	return !t.Direct && !t.NoWeb && !t.HasImage && utf8.RuneCountInString(t.Text) <= 240 &&
		!strings.ContainsAny(t.Text, "\r\n@") && !privateLookup.MatchString(t.Text) && !privateLookup.MatchString(t.routingContext())
}

func (t chatTurn) canRecoverWeb() bool {
	if !t.allowsWebRecovery() {
		return false
	}
	return publicQuery.MatchString(t.Text)
}

var publicQuery = regexp.MustCompile("(?i)검색|찾아봐|알아봐|공식|출처|웹에서|뉴스|날씨|예보|기온|주가|환율|가격|출시일|최신|시세|순위|경기 결과|비트코인|코스피|나스닥|현직|대통령|search|look up|weather|forecast|news|latest|price|sources?|exchange rate|release date|current president|standings")

var actionCue = regexp.MustCompile(`(?i)메일|문서|드라이브|폴더|파일|일정|약속|타이머|알람|녹음|녹취|기억|저장|실행|날짜|몇 시|시간|위치|오늘|요즘|현재|지금|최근|도구|명령|조회|분석|확인|보여|만들|그려|내 |해줘|https?://|\b(?:time|date|now|today|recent|find|run|create|show|calendar|schedule|location|timer|tool|save|read|my|current|check)\b`)

// A fast local classifier may skip discovery on a simple standalone question.
// Explicit controls, action cues and follow-ups always take precedence.
func (t chatTurn) simpleQuestion(gate jevTurnGateDecision) bool {
	return gate.DisableThinking && gate.SkipMemorySearch && gate.SimpleDirectProb >= 0.95 &&
		!t.HasImage && !t.Followup && !t.NoWeb && !strings.Contains(t.Text, "$") &&
		!publicQuery.MatchString(t.Text) && !privateLookup.MatchString(t.Text) &&
		!actionCue.MatchString(t.Text) && !desktopInputCandidate(t.Text)
}

func (t chatTurn) compile(query, active string, gemma, bulk bool, tools []promptkit.ToolDefinition) (skillkit.Compilation, []promptkit.ToolDefinition) {
	if t.Direct {
		return skillkit.Compilation{}, nil
	}
	if gemma {
		tools = chatharness.Gemma4Tools(t.Text, tools)
	}
	if strings.Contains(query, "$") {
		skills := compileChatSkills(query, gemma, tools)
		if len(skills.Selected) > 0 {
			return skills, narrowToolsForExplicitSkills(skills.Selected, tools)
		}
	}
	if !bulk && !desktopInputCandidate(query) && !desktopInputCandidate(t.routingContext()) && !toolruntime.IsComputerTool(t.PreviousTool) {
		filtered := make([]promptkit.ToolDefinition, 0, len(tools))
		for _, tool := range tools {
			if !toolruntime.IsComputerTool(tool.Name) {
				filtered = append(filtered, tool)
			}
		}
		tools = filtered
	}
	selected := chatharness.SelectPromptTools(chatharness.ToolSelectionInput{Question: query, ActiveContext: active, BulkDiagnostic: bulk, RecentContext: t.routingContext(), Tools: tools})
	return compileChatSkills(query, gemma, selected), selected
}

// Restrictions are applied before any planner or automatic lookup is run.
// Offline turns cannot delegate an external lookup through a shell or browser.
func (t chatTurn) restrictTools(ctx toolruntime.ExecutionContext) toolruntime.ExecutionContext {
	if t.Direct {
		return ctx.WithTools(nil)
	}
	if t.NoWeb {
		return ctx.WithTools([]string{"get_current_time", "get_current_location", "search_memory", "read_memory", "read_memory_context", "read_session_turn", "read_transcripts", "search_transcripts", "list_skills", "read_skill", "read_help", "list_timers", "get_timer_operation", "show_file_in_chat"})
	}
	return ctx
}

func sessionSummary(previous string, snapshot chatharness.SessionUISnapshot) string {
	var recent []chatSessionMessageSnapshot
	for _, p := range snapshot.Turns {
		if (p.Status != "" && p.Status != "completed") || strings.TrimSpace(p.AssistantContent) == "" {
			continue
		}
		recent = append(recent, chatSessionMessageSnapshot{UserContent: p.UserContent, AssistantContent: p.AssistantContent})
	}
	if len(recent) == 0 {
		return previous
	}
	return summarizeChatSessionForReset(previous, chatSessionUISnapshot{Messages: recent})
}

func chatInputDigest(body map[string]any) string {
	data, _ := json.Marshal(chatharness.CurrentInput(body))
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// An interrupted tool turn must not silently repeat writes. A completed
// response can be replayed directly from the owning session on transport retry.
func replayChatTurn(w http.ResponseWriter, snapshot chatharness.SessionUISnapshot, id, text, digest string) bool {
	if id == "" {
		return false
	}
	for i := len(snapshot.Turns) - 1; i >= 0; i-- {
		t := snapshot.Turns[i]
		if t.TurnID != id {
			continue
		}
		if (t.InputDigest != "" && t.InputDigest != digest) || (t.InputDigest == "" && t.UserContent != text) {
			http.Error(w, "Turn ID already used for different input", http.StatusConflict)
			return true
		}
		if (t.Status == "completed" || t.Status == "partial") && strings.TrimSpace(t.AssistantContent) != "" {
			stream, err := chatharness.NewSSEEmitter(w)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return true
			}
			stream.SetupHeaders()
			_ = stream.EmitDataJSON(map[string]any{"type": "message.delta", "content": t.AssistantContent})
			_ = stream.EmitDataJSON(map[string]any{"type": "request.complete", "turn_id": id, "final_assistant_content": t.AssistantContent, "final_assistant_hash": buildAssistantContentHash(t.AssistantContent), "replayed": true, "partial": t.Status == "partial"})
			_ = stream.EmitRaw("data: [DONE]")
			return true
		}
		if t.Tool != nil || t.Task != nil {
			http.Error(w, "Previous tool execution was interrupted. Check its result before starting another turn.", http.StatusConflict)
			return true
		}
		break
	}
	return false
}

func (t chatTurn) partialAnswer(success map[string]int) string {
	var items []string
	for tool, count := range success {
		items = append(items, fmt.Sprintf("%s × %d", tool, count))
	}
	sort.Strings(items)
	ko := koreanText.MatchString(t.Text)
	if len(items) == 0 {
		if ko {
			return "도구 실행 결과를 확인하지 못해 답변을 완성하지 못했습니다. 다시 시도하기 전에 실행 내역을 확인해 주세요."
		}
		return "I could not verify any tool results or finish the answer. Check the activity log before retrying."
	}
	if ko {
		return "도구 실행은 확인했지만 최종 답변을 완성하지 못했습니다.\n\n성공한 호출 — " + strings.Join(items, ", ")
	}
	return "I could not finish the answer. Successful calls — " + strings.Join(items, ", ")
}

var koreanText = regexp.MustCompile("[가-힣]")

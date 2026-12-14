package chatharness

import (
	"strings"

	"dinkisstyle-chat/internal/promptkit"
	"dinkisstyle-chat/internal/skillkit"
)

type ToolSelectionInput struct {
	Question       string
	RecentContext  string
	ActiveContext  string
	Tools          []promptkit.ToolDefinition
	SelectedSkills []skillkit.Skill
	BulkDiagnostic bool
}

var coreAlwaysOnTools = map[string]bool{
	"search_web":           true,
	"read_web_page":        true,
	"read_buffered_source": true,
	"get_current_time":     true,
	"search_memory":        true,
	"read_skill":           true,
	"list_skills":          true,
	"read_help":            true,
	"attach_image":         true,
	"show_file_in_chat":    true,
}

var knownManagedDomainTools = map[string]string{
	"google_calendar_list":   "calendar",
	"google_calendar_search": "calendar",
	"google_calendar_read":   "calendar",
	"gmail_search":           "gmail",
	"gmail_read":             "gmail",
	"google_drive_search":    "drive",
	"google_drive_read":      "drive",
	"naver_search":           "korean_search",
	"namu_wiki":              "korean_search",
	"search_web_multi":       "korean_search",
	"get_current_location":   "location",
	"read_memory":            "memory_mgmt",
	"read_memory_context":    "memory_mgmt",
	"delete_memory":          "memory_mgmt",
	"save_user_fact":         "memory_mgmt",
	"delete_user_fact":       "memory_mgmt",
	"execute_command":        "terminal",
	"send_keys":              "terminal",
	"read_terminal_tail":     "terminal",
	"create_user_skill":      "skill_authoring",
	"read_session_turn":      "session_turn",
}

var domainCues = map[string][]string{
	"calendar": {
		"일정", "캘린더", "약속", "스케줄", "달력", "회의", "예약", "빈 시간",
		"calendar", "schedule", "event", "meeting", "appointment",
	},
	"gmail": {
		"이메일", "메일", "지메일", "받은편지", "받은 편지", "편지함",
		"email", "gmail", "inbox", "mail",
	},
	"drive": {
		"드라이브", "구글 문서", "스프레드시트", "구글드라이브",
		"google drive", "gdrive", "drive", "spreadsheet", "docs",
	},
	"korean_search": {
		"검색", "찾아", "뉴스", "가격", "주가", "환율", "위키", "나무위키", "네이버",
		"날씨", "기온", "예보", "개봉", "출시", "순위",
		"search", "news", "price", "stock", "weather", "wiki", "naver", "lookup",
	},
	"location": {
		"날씨", "기온", "비", "눈", "미세먼지", "예보", "주변", "근처", "위치", "현재 위치",
		"weather", "forecast", "rain", "location", "nearby",
	},
	"memory_mgmt": {
		"기억", "메모리", "프로필", "저장", "잊어", "삭제", "내 정보", "내 이름", "좋아하", "싫어하", "선호", "호칭",
		"memory", "remember", "forget", "profile", "fact", "preference",
	},
	"terminal": {
		"터미널", "명령", "쉘", "파이썬", "계산", "핑", "ping", "ram", "cpu", "디스크", "용량",
		"파일", "폴더", "디렉토리", "코드", "실행", "findmy", "아이폰", "에어팟", "맥북",
		"그려", "그림", "이미지", "차트", "그래프", "다이어그램", "플롯", "시각화",
		"command", "shell", "python", "script", "terminal", "disk", "calculate",
		"draw", "image", "chart", "graph", "plot", "diagram",
	},
	"transcript": {
		"녹취", "녹음", "회의록", "전사",
		"transcript", "recording",
	},
	"skill_authoring": {
		"스킬", "skill", "워크플로", "workflow",
	},
	"help": {
		"설정", "인증서", "엔드포인트", "도움말", "사용법", "lm studio", "omlx", "anthropic", "claude",
		"help", "setup", "certificate", "endpoint",
	},
}

func toolDomainForName(name string) string {
	if domain, ok := knownManagedDomainTools[name]; ok {
		return domain
	}
	if strings.Contains(name, "transcript") {
		return "transcript"
	}
	return ""
}

// SelectPromptTools narrows the full tool catalog to a deterministic core set
// plus any on-demand domains relevant to the current question, recent context,
// or selected skills. Preserves original tool ordering for KV cache stability.
func SelectPromptTools(input ToolSelectionInput) []promptkit.ToolDefinition {
	if len(input.Tools) == 0 || input.BulkDiagnostic {
		return input.Tools
	}

	requiredBySkill := make(map[string]bool)
	for _, skill := range input.SelectedSkills {
		for _, tool := range skill.RequiresTools {
			if trimmed := strings.TrimSpace(tool); trimmed != "" {
				requiredBySkill[trimmed] = true
			}
		}
	}

	haystack := strings.ToLower(strings.TrimSpace(input.Question))
	if recent := strings.ToLower(strings.TrimSpace(input.RecentContext)); recent != "" {
		// Only inspect the tail of recent context to preserve follow-up continuity
		// without pulling stale domains from far-away turns.
		if len(recent) > 600 {
			recent = recent[len(recent)-600:]
		}
		haystack = haystack + "\n" + recent
	}

	activeDomains := make(map[string]bool)
	if strings.Contains(input.ActiveContext, "read_session_turn") {
		activeDomains["session_turn"] = true
	}
	for domain, cues := range domainCues {
		for _, cue := range cues {
			if strings.Contains(haystack, cue) {
				activeDomains[domain] = true
				break
			}
		}
	}

	selected := make([]promptkit.ToolDefinition, 0, len(input.Tools))
	for _, tool := range input.Tools {
		if coreAlwaysOnTools[tool.Name] || requiredBySkill[tool.Name] {
			selected = append(selected, tool)
			continue
		}
		domain := toolDomainForName(tool.Name)
		if domain == "" {
			// Unknown/custom tools are preserved so user-configured tools are never silently dropped.
			selected = append(selected, tool)
			continue
		}
		if activeDomains[domain] {
			selected = append(selected, tool)
		}
	}

	if len(selected) == 0 {
		return input.Tools
	}
	return selected
}

package core

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"dinkisstyle-chat/internal/chatharness"
	"dinkisstyle-chat/internal/skillkit"
)

// A short answer can contain both a preamble and a real answer. Only
// retry when the entire body consists of lookup announcements.
func lookupAnnouncement(answer string) bool {
	body := chatharness.StripTrailingSourcesSection(answer)
	if !chatharness.IsUnfulfilledLookupPromise(body) {
		return false
	}
	for _, sentence := range strings.FieldsFunc(body, func(r rune) bool {
		return strings.ContainsRune(".!。！\n", r)
	}) {
		if strings.TrimSpace(sentence) != "" && !chatharness.IsUnfulfilledLookupPromise(sentence) {
			return false
		}
	}
	return true
}

var dictionaryWord = regexp.MustCompile(`^[a-zA-Z]+(['’-][a-zA-Z]+)*$`)

// Only expand the known public dictionary template for an explicit single
// word. Never derive a destination from model output or send chat history.
func dictionaryLookupArgs(question string, skills []skillkit.Skill) string {
	const base = "https://www.oed.com/search/dictionary/?scope=Entries&q="
	if len(skills) != 1 || skills[0].Name != "english-dictionary-lookup" ||
		len(skills[0].RequiresTools) != 1 || skills[0].RequiresTools[0] != "read_web_page" ||
		!strings.Contains(skills[0].Instructions, base+"<사용자_단어>") {
		return ""
	}
	fields := strings.Fields(question)
	if len(fields) != 2 || fields[0] != "$"+skills[0].Namespace || len(fields[1]) > 100 || !dictionaryWord.MatchString(fields[1]) {
		return ""
	}
	args, _ := json.Marshal(map[string]string{"url": base + url.QueryEscape(fields[1])})
	return string(args)
}

package promptkit

import (
	"regexp"
	"strings"
)

const (
	compactTaskMarker    = "### COMPACT TASK OUTPUT ###"
	compactTaskEndMarker = "### END COMPACT TASK OUTPUT ###"
)

// BuildCompactTaskInstructions returns a small output-policy block only for
// simple transformations that commonly attract unnecessary explanations.
// The user's explicit requested format and quantity always take precedence.
func BuildCompactTaskInstructions(userText string) string {
	normalized := strings.ToLower(strings.TrimSpace(userText))
	if normalized == "" || !IsSimpleTransformation(normalized) {
		return ""
	}
	return "\n\n" + compactTaskMarker + "\n" +
		"This is a simple translation or rewrite. Return only the requested result, in the exact format and quantity requested. Do not add headings, explanations, alternatives, quotation marks, preambles, or follow-up offers unless the user explicitly asks for them.\n" +
		compactTaskEndMarker
}

var transformRequest = regexp.MustCompile(`(?i)^(?:please\s+)?(?:translate|rewrite|rephrase|proofread|polish|edit)\s+|(?:번역|교정|윤문|다듬어|고쳐\s*써)(?:해|해\s*줘|해\s*주세요|해\s*줘요|해\s*주실래요|해\s*주십시오|[ ]*줘|[ ]*주세요|해줘|하기)?(?:[.!?\s]*$|\s*[:：])|^(?:번역|교정|윤문|rewrite|translate)\s*[:：]`)
var compoundRequest = regexp.MustCompile(`(?i)검색|찾아|조회|접속|최신|확인해|불러와|비교|분석|설명|읽어|https?://|파일|문서|웹에서|일정|메일|저장|기억|search|look up|fetch|download|file|browse|analy[sz]e|explain|and then`)

func IsSimpleTransformation(text string) bool {
	text = strings.TrimSpace(text)
	return transformRequest.MatchString(text) && !compoundRequest.MatchString(text)
}

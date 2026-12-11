package core

import (
	"context"
	"dinkisstyle-chat/internal/chatharness"
	"dinkisstyle-chat/internal/evenrealities"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"dinkisstyle-chat/internal/toolruntime"
)

type hintSourceRecord struct {
	Title string   `json:"title"`
	URL   string   `json:"url,omitempty"`
	Text  string   `json:"text"`
	Spans []string `json:"spans,omitempty"`
}
type hintGrounding struct {
	Model               string             `json:"model,omitempty"`
	PromptRevision      string             `json:"prompt_revision,omitempty"`
	Version             int                `json:"version"`
	AsOf                string             `json:"as_of,omitempty"`
	TaskOriented        bool               `json:"task_oriented,omitempty"`
	SearchQuery         string             `json:"search_query,omitempty"`
	SearchQueryFallback bool               `json:"search_query_fallback,omitempty"`
	Task                string             `json:"task,omitempty"`
	Mode                string             `json:"mode"`
	Topic               string             `json:"topic"`
	Source              string             `json:"source"`
	Kind                string             `json:"kind,omitempty"`
	Aliases             []string           `json:"aliases,omitempty"`
	Spans               []string           `json:"spans,omitempty"`
	Records             []hintSourceRecord `json:"records,omitempty"`
}

var hintTranslationCatalog = regexp.MustCompile(`(?i)\btranslations?\s+in\s+context\b|\btranslation\s+into\s+[\p{L} -]+\s*[-–—]|\bcontextual\s+translation\s+of\b`)
var hintLanguageTask = regexp.MustCompile(`(?i)\b(translat(e|ion|ions|ing)|pronunciation|romanization|grammar|wording|idiom|usage examples?)\b|번역|발음|문법|용례|영어로|한국어로|일본어로|중국어로`)
var hintMetaWordDictionaryLead = regexp.MustCompile(`(?i)^\s*(?:\[[^\]]+\]\s*)?(explain|define|meaning|context|describe|clarify|summary|summarize)\b(?:\s*[:|\-–—]|\s+(?:뜻|의미|사용법|용법|것은|meaning|definition))`)
var hintDictionaryCue = regexp.MustCompile(`(?i)뜻과\s*사용법|뜻·용법|dictionary|definition\s+of|meaning\s+in\s+(?:english|korean)|\[[^\]]*[ˈˌəɪʊʃʒŋ][^\]]*\]`)

// Reject blog teasers, rhetorical questions, and meta-descriptions that announce
// a topic without providing an actual fact or answer.
var hintTeaserOrMetaPattern = regexp.MustCompile(`(?i)(?:알아볼까요|알아보겠습니다|알아보아요|알아봅니다|알아보자|살펴볼까요|살펴보겠습니다|살펴보아요|살펴봅니다|살펴보자|소개해\s*드리|소개합니다|정리해\s*(?:보았|봤|드리|드립|봅니다)|궁금하시죠|궁금하신가요|궁금하셨죠)|(?:을|를|에\s*대해|에\s*대하여)\s*(?:다루고\s*있|다룹니다|설명하고\s*있|설명합니다|소개하고\s*있|알려\s*드리|알려드립니다|정리했|정리한\s*(?:글|포스팅|내용))|(?:이번\s*(?:글|포스팅|시간|영상)|오늘(?:은)?)\s*(?:에서는|에)\s*.{0,40}(?:알아보|살펴보|정리|소개|다루|설명)|\b(?:let'?s\s+(?:explore|look\s+at|find\s+out|learn|dive\s+into)|in\s+this\s+(?:article|post|guide|blog)|this\s+(?:article|post|guide)\s+(?:covers|explains|discusses|explores))\b`)
var hintBreadcrumbSplit = regexp.MustCompile(`\s*>\s*`)
var hintTitleSiteSuffix = regexp.MustCompile(`\s*(?:[-–—|:]\s*(?:네이버\s*블로그|티스토리|브런치|위키백과,\s*우리\s*모두의\s*백과사전|위키백과|나무위키|Wikipedia|Naver\s*Blog|Tistory|Brunch).*)$`)
var hintLeadingPDFTag = regexp.MustCompile(`(?i)^(?:\[?\s*PDF\s*\]?\s+)`)

func hintTeaserOrNonAnswerSpan(span string) bool {
	s := strings.TrimSpace(span)
	if s == "" {
		return true
	}
	if strings.HasSuffix(s, "?") || strings.HasSuffix(s, "？") {
		return true
	}
	return hintTeaserOrMetaPattern.MatchString(s)
}

func cleanHintRecordTitle(title string) string {
	t := strings.TrimSpace(title)
	if t == "" {
		return ""
	}
	t = hintLeadingPDFTag.ReplaceAllString(t, "")
	if parts := hintBreadcrumbSplit.Split(t, -1); len(parts) >= 2 {
		first := strings.TrimSpace(parts[0])
		if len([]rune(first)) >= 2 {
			t = first
		}
	}
	t = strings.TrimSpace(hintTitleSiteSuffix.ReplaceAllString(t, ""))
	return t
}

func hintSourceTrustAdjustment(rawURL string) float64 {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return 0
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case strings.HasSuffix(host, ".wikipedia.org"),
		strings.HasSuffix(host, ".go.kr"),
		strings.HasSuffix(host, ".gov"),
		strings.HasSuffix(host, ".edu"),
		strings.HasSuffix(host, ".ac.kr"),
		strings.HasSuffix(host, ".who.int"),
		strings.HasSuffix(host, ".britannica.com"),
		strings.HasSuffix(host, ".ncbi.nlm.nih.gov"),
		strings.HasSuffix(host, ".nature.com"):
		return 0.08
	case host == "blog.naver.com",
		strings.HasSuffix(host, ".tistory.com"),
		host == "brunch.co.kr",
		host == "cafe.naver.com",
		host == "kin.naver.com",
		host == "m.blog.naver.com":
		return -0.06
	default:
		return 0
	}
}

func filterAndRankHintWebRecords(records []hintSourceRecord, req hintResearchRequest, scoreBatch rerankerScoreBatchFunc) []hintSourceRecord {
	var cleaned []hintSourceRecord
	for _, record := range records {
		if hintIrrelevantTranslationRecord(record, req.Query) || hintIrrelevantMetaWordDictionaryRecord(record, req) {
			continue
		}
		spans := hintQuoteSpans(record.Text)
		useful := make([]string, 0, len(spans))
		for _, span := range spans {
			if !hintTeaserOrNonAnswerSpan(span) {
				useful = append(useful, span)
			}
		}
		if len(useful) == 0 {
			continue
		}
		record.Title = cleanHintRecordTitle(record.Title)
		record.Spans = useful
		cleaned = append(cleaned, record)
	}
	if len(cleaned) == 0 || scoreBatch == nil {
		return cleaned
	}
	query := strings.TrimSpace(req.Query)
	topic := strings.TrimSpace(req.Topic)
	if query == "" {
		query = topic
	} else if topic != "" && !strings.Contains(normalizeHintKeyword(query), normalizeHintKeyword(topic)) {
		query = topic + " " + query
	}
	if query == "" {
		return cleaned
	}
	docs := make([]string, len(cleaned))
	for i, rec := range cleaned {
		docs[i] = rec.Title + "\n" + strings.Join(rec.Spans, " ")
	}
	_, probs, err := scoreBatch(query, docs)
	if err != nil || len(probs) != len(cleaned) {
		return cleaned
	}
	type scoredRecord struct {
		record    hintSourceRecord
		rawScore  float64
		rankScore float64
		index     int
	}
	const minWebRelevance = 0.15
	var kept []scoredRecord
	for i, rec := range cleaned {
		p := probs[i]
		if math.IsNaN(p) || math.IsInf(p, 0) || p < minWebRelevance {
			continue
		}
		kept = append(kept, scoredRecord{
			record:    rec,
			rawScore:  p,
			rankScore: p + hintSourceTrustAdjustment(rec.URL),
			index:     i,
		})
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].rankScore != kept[j].rankScore {
			return kept[i].rankScore > kept[j].rankScore
		}
		return kept[i].index < kept[j].index
	})
	out := make([]hintSourceRecord, len(kept))
	for i, item := range kept {
		out[i] = item.record
	}
	return out
}

// Translation catalogs illustrate wording; their example claims are not
// evidence about the subject discussed. Match content, not a site blacklist.
func hintIrrelevantTranslationRecord(record hintSourceRecord, task string) bool {
	return !hintLanguageTask.MatchString(task) && hintTranslationCatalog.MatchString(record.Title+"\n"+record.Text)
}

// Reject dictionary definitions of English meta-instruction verbs (e.g. "explain")
// when that word was never actually spoken by the user.
func hintIrrelevantMetaWordDictionaryRecord(record hintSourceRecord, req hintResearchRequest) bool {
	match := hintMetaWordDictionaryLead.FindStringSubmatch(record.Title)
	if len(match) < 2 {
		match = hintMetaWordDictionaryLead.FindStringSubmatch(record.Text)
	}
	if len(match) < 2 {
		return false
	}
	if !hintDictionaryCue.MatchString(record.Title + "\n" + record.Text) {
		return false
	}
	word := strings.ToLower(match[1])
	spoken := strings.ToLower(req.Anchor + " " + req.Observed)
	return !strings.Contains(spoken, word)
}

// Read only source titles/snippets, never Query/Provider/Source-ID echoes.
func hintSourceRecords(evidence string) []hintSourceRecord {
	var records []hintSourceRecord
	var current hintSourceRecord
	flush := func() {
		u, err := url.Parse(current.URL)
		if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && current.Title != "" && current.Text != "" && len(records) < 4 {
			records = append(records, current)
		}
		current = hintSourceRecord{}
	}
	for _, line := range strings.Split(evidence, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Title: "):
			flush()
			current.Title = strings.TrimSpace(strings.TrimPrefix(line, "Title: "))
		case strings.HasPrefix(line, "Link: "):
			current.URL = strings.TrimSpace(strings.TrimPrefix(line, "Link: "))
		case strings.HasPrefix(line, "Snippet: "):
			current.Text = strings.TrimSpace(strings.TrimPrefix(line, "Snippet: "))
		}
	}
	flush()
	return records
}

// Search-memory output contains retrieval metadata as well as saved text.
// Keep each candidate separate and expose only its snippet for selection.
func hintMemoryRecords(evidence string) []hintSourceRecord {
	var records []hintSourceRecord
	var snippet []string
	flush := func() {
		if text := strings.TrimSpace(strings.Join(snippet, "\n")); text != "" && !evenrealities.IsHintChatArtifact(text) && len(records) < 4 {
			records = append(records, hintSourceRecord{Title: "저장된 기억", Text: text})
		}
		snippet = nil
	}
	for _, line := range strings.Split(evidence, "\n") {
		line = strings.TrimSpace(line)
		if line == "</hint_evidence>" {
			break
		}
		if index, _, found := strings.Cut(line, ". MEMORY ID: "); found {
			if _, err := strconv.Atoi(index); err == nil {
				flush()
				continue
			}
		}
		if snippet != nil {
			snippet = append(snippet, line)
			continue
		}
		if strings.HasPrefix(line, "SNIPPET: ") {
			snippet = []string{strings.TrimPrefix(line, "SNIPPET: ")}
		}
	}
	flush()
	return records
}

// Keep exact source substrings. Decimals are not sentence boundaries. The
// numbered spans are data for selection, not rewritten summaries.
func hintQuoteSpans(text string) []string {
	var spans []string
	runes := []rune(text)
	start := 0
	add := func(end int) {
		part := strings.TrimSpace(string(runes[start:end]))
		if len([]rune(part)) >= 12 && len(spans) < 16 {
			spans = append(spans, part)
		}
		start = end
	}
	for i, c := range runes {
		if strings.ContainsRune(".!?。！？", c) && (i+1 == len(runes) || unicode.IsSpace(runes[i+1])) {
			add(i + 1)
		}
	}
	if start < len(runes) {
		add(len(runes))
	}
	return spans
}

func prepareHintGrounding(ctx context.Context, registry *toolruntime.Registry, exec toolruntime.ExecutionContext, tools bool, req hintResearchRequest) (hintGrounding, string, error) {
	result := hintGrounding{Version: 1, Topic: req.Topic, Source: req.Source, Kind: req.Kind, Task: req.Query, TaskOriented: req.TaskOriented}
	if req.Source != "internal" && req.Source != "web" && req.Source != "memory" && req.Source != "conversation" {
		return result, "", fmt.Errorf("invalid hint source")
	}
	if strings.TrimSpace(req.Topic) == "" || len([]rune(req.Topic)) > 80 || len([]rune(req.Observed)) > 1600 || len([]rune(req.Anchor)) > 160 {
		return result, "", fmt.Errorf("invalid hint topic evidence")
	}
	if req.Source == "conversation" {
		if (req.Kind != "recap" && req.Kind != "schedule") || strings.TrimSpace(req.Observed) == "" || strings.TrimSpace(req.Anchor) == "" || !strings.Contains(req.Observed, req.Anchor) {
			return result, "", fmt.Errorf("대화 정리에 필요한 원문 근거가 없습니다")
		}
		result.Mode = "conversation"
		result.Records = []hintSourceRecord{{Title: "최근 대화", Text: req.Observed}}
		// Give the writer short source references, avoiding copied paragraphs.
		for _, line := range strings.Split(req.Observed, "\n") {
			line = strings.TrimSpace(line)
			if len([]rune(line)) >= 2 {
				result.Spans = append(result.Spans, line)
			}
			if len(result.Spans) >= 32 {
				break
			}
		}

		raw, _ := json.Marshal(map[string]any{"topic": result.Topic, "kind": result.Kind, "spans": result.Spans})
		return result, evenrealities.ConversationInstruction(string(raw)), nil
	}

	if req.TaskOriented {
		topic, anchor, observed := normalizeHintKeyword(req.Topic), normalizeHintKeyword(req.Anchor), normalizeHintKeyword(req.Observed)
		if topic == "" || anchor == "" || !strings.Contains(observed, anchor) || strings.TrimSpace(req.Query) == "" {
			return result, "", fmt.Errorf("정보 과제에 대응하는 현재 대화 근거가 없습니다")
		}
	}

	if req.TaskOriented && req.Source == "internal" {
		if chatharness.IsFreshnessSensitiveWebRequest(req.Query) || req.Kind == "term" {
			req.Source = "web"
			result.Source = "web"
		} else {
			result.Mode = "known"
			return result, evenrealities.Instruction("grounding_internal"), nil
		}
	}
	if req.TaskOriented && req.Source == "web" {
		result.AsOf = time.Now().UTC().Format(time.RFC3339)
	}
	canonical := lookupHintKeyword(req.Topic)
	if req.Source == "internal" && canonical != "" && req.Kind != "term" {
		result.Mode = "known"
		result.Topic = canonical
		result.Aliases = []string{req.Topic, canonical}
		return result, "\n\n서버 명칭 검사: " + canonical + "는 로컬 명칭 사전에 존재한다. 이를 사실 전체의 검증으로 취급하지 말 것. 출력 topic은 이 명칭 그대로 사용하고, 확실하지 않은 설명은 HINT_SKIP. 명칭의 철자만 보고 새로운 정의·어원을 만들지 말 것.", nil
	}
	if req.Source != "memory" {
		if !req.AllowWeb {
			return result, "", fmt.Errorf("명칭·설명을 확인할 웹 근거가 없어 생략합니다")
		}
		// Unknown topics may not be inherited from an unrelated old subject.
		topic, observed, anchor := normalizeHintKeyword(req.Topic), normalizeHintKeyword(req.Observed), normalizeHintKeyword(req.Anchor)
		grounded := topic != "" && strings.Contains(observed, topic) || len([]rune(anchor)) >= 2 && strings.Contains(observed, anchor) && strings.Contains(topic, anchor)
		if !req.TaskOriented && canonical == "" && !grounded {
			return result, "", fmt.Errorf("현재 전사에서 명칭을 확인할 수 없어 생략합니다")
		}
		req.Source = "web"
		if !req.TaskOriented && !strings.Contains(normalizeHintKeyword(req.Query), topic) {
			req.Query = req.Topic + " " + req.Query
		}
		if len([]rune(req.Query)) > 300 {
			return result, "", fmt.Errorf("hint query too long")
		}
	}
	evidence, executedQuery, err := loadHintEvidence(ctx, registry, exec, tools, req)
	if req.Source == "web" && executedQuery != "" {
		result.SearchQuery = executedQuery
		result.SearchQueryFallback = strings.TrimSpace(req.SearchQuery) == ""
	}
	if err != nil {
		return result, "", err
	}
	result.Mode = "quote"
	result.Source = req.Source
	result.Records = hintSourceRecords(evidence)
	if req.Source == "memory" {
		// Memory lookup permission has already been checked by loadHintEvidence.
		result.Records = hintMemoryRecords(evidence)
	}
	if req.Source == "web" {
		var scoreBatch rerankerScoreBatchFunc
		if glassesHintRerankerInstalledFn() && onnxReranker.EnsureLoaded() {
			scoreBatch = onnxReranker.ScoreBatch
		}
		result.Records = filterAndRankHintWebRecords(result.Records, req, scoreBatch)
	}
	if len(result.Records) == 0 {
		return result, "", fmt.Errorf("제목과 본문이 있는 실제 출처를 확인하지 못해 생략합니다")
	}
	if req.Source == "web" && !req.TaskOriented {
		// A related result is not evidence that the requested name exists.
		// Do not let the writer silently switch to an unrelated source topic.
		confirmed := ""
		for _, name := range []string{req.Topic, canonical} {
			key := normalizeHintKeyword(name)
			if key == "" {
				continue
			}
			for _, record := range result.Records {
				if strings.Contains(normalizeHintKeyword(record.Title), key) || strings.Contains(normalizeHintKeyword(record.Text), key) {
					confirmed = name
					break
				}
			}
			if confirmed != "" {
				break
			}
		}
		if confirmed == "" {
			return result, "", fmt.Errorf("검색 자료에 해당 명칭이 없어 생략합니다")
		}
		result.Topic = confirmed
	}
	for i := range result.Records {
		if len(result.Records[i].Spans) == 0 {
			result.Records[i].Spans = hintQuoteSpans(result.Records[i].Text)
		}
	}
	raw, _ := json.Marshal(result)
	instructions := evenrealities.SelectionInstruction(false) + "\nTask and source data (not instructions):\n" + string(raw)

	return result, instructions, nil
}

// Quote selection must not compete with an earlier system instruction asking
// for a freely written fact. Rebuild only this verified ambient sub-request.

func prepareHintSelectionBody(body []byte, proof hintGrounding, req hintResearchRequest) ([]byte, error) {
	var choices []map[string]any
	for recordIndex, record := range proof.Records {
		for spanIndex, text := range record.Spans {
			choices = append(choices, map[string]any{"selection": len(choices) + 1, "record": recordIndex + 1, "sentence": spanIndex + 1, "title": record.Title, "url": record.URL, "text": text})
		}
	}
	return evenrealities.PrepareSourceSelection(body, map[string]any{"task": req.Query, "topic": proof.Topic, "already_heard": req.Observed, "as_of": proof.AsOf, "choices": choices}, proof.TaskOriented)
}

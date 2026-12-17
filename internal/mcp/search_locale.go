package mcp

import (
	"context"
	"net/http"
	"strings"
	"unicode"
)

// Language hints come from the current turn, never from the server's location.
// Two translations of the same name can have different regional sources.
type searchLocale struct {
	market, duck, news string
}

var searchLocales = map[string]searchLocale{
	"en":    {"en-US", "us-en", "en-US"},
	"ko":    {"ko-KR", "kr-kr", "ko"},
	"ja":    {"ja-JP", "jp-jp", "ja"},
	"zh":    {"zh-CN", "cn-zh", "zh-CN"},
	"zh-tw": {"zh-TW", "tw-tzh", "zh-TW"},
	"de":    {"de-DE", "de-de", "de"},
	"fr":    {"fr-FR", "fr-fr", "fr"},
	"es":    {"es-ES", "es-es", "es"},
	"it":    {"it-IT", "it-it", "it"},
	"pt":    {"pt-BR", "br-pt", "pt-BR"},
	"ru":    {"ru-RU", "ru-ru", "ru"},
	"nl":    {"nl-NL", "nl-nl", "nl"},
	"pl":    {"pl-PL", "pl-pl", "pl"},
	"tr":    {"tr-TR", "tr-tr", "tr"},
	"ar":    {"ar-SA", "xa-ar", "ar"},
	"vi":    {"vi-VN", "vn-vi", "vi"},
	"th":    {"th-TH", "th-th", "th"},
	"hi":    {"hi-IN", "in-en", "hi"},
}

func SearchLanguage(query string) string {
	for _, script := range []struct {
		table *unicode.RangeTable
		code  string
	}{
		{unicode.Hangul, "ko"}, {unicode.Hiragana, "ja"}, {unicode.Katakana, "ja"}, {unicode.Han, "zh"},
		{unicode.Cyrillic, "ru"}, {unicode.Arabic, "ar"}, {unicode.Thai, "th"}, {unicode.Devanagari, "hi"},
	} {
		if strings.IndexFunc(query, func(r rune) bool { return unicode.Is(script.table, r) }) >= 0 {
			return script.code
		}
	}
	return "en"
}

func (tc ToolContext) searchLanguageHint(query string) string {
	if len(tc.SearchLanguages) == 0 {
		return ""
	}
	if hint, ok := tc.SearchLanguages[query]; ok && strings.TrimSpace(hint) != "" {
		return hint
	}
	normKey := func(s string) string {
		return strings.ToLower(strings.Join(strings.Fields(normalizeToolSearchQuery(s)), " "))
	}
	target := normKey(query)
	if target == "" {
		return ""
	}
	for k, v := range tc.SearchLanguages {
		if normKey(k) == target && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func localeForSearch(query, hint string) searchLocale {
	lang := strings.ToLower(strings.TrimSpace(hint))
	if locale, ok := searchLocales[lang]; ok {
		return locale
	}
	if locale, ok := searchLocales[strings.Split(lang, "-")[0]]; ok {
		return locale
	}
	return searchLocales[SearchLanguage(query)]
}

type localizedSearch struct {
	ctx    context.Context
	client *http.Client
	locale searchLocale
}

func (s localizedSearch) fetch(target string) (string, error) {
	return fetchLocalizedPage(s.ctx, s.client, target, s.locale.market)
}

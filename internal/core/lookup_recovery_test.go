package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dinkisstyle-chat/internal/toolruntime"
)

func TestGemmaLookupRecovery(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := filepath.Join(getWritableSkillsDir(), "english-dictionary-lookup")
	if err := os.MkdirAll(filepath.Dir(dir), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	skill := `---
name: english-dictionary-lookup
description: "영어 사전 검색"
requires-tools: ["read_web_page"]
---
https://www.oed.com/search/dictionary/?scope=Entries&q=<사용자_단어> 형식으로 조회합니다.`
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(skill), 0600); err != nil {
		t.Fatal(err)
	}
	const weather = "내일 오전 대전의 날씨 정보를 조회하겠습니다."
	const dictionary = "effort의 정의와 관련 정보를 Oxford English Dictionary(OED)에서 조회하겠습니다."
	for _, tc := range []struct{ name, tool, question, first, second, third, want string }{
		{"dictionary", "read_web_page", "$user:english-dictionary-lookup effort", dictionary, dictionary, "effort는 노력입니다.", "노력입니다"},
		{"failed_read", "read_web_page", "$user:english-dictionary-lookup effort", dictionary, "", "", "조회 결과를 확보하지 못해"},
		{"weather", "search_web", "내일 대전 날씨는?", weather, weather, "대전은 내일 6도입니다.", "6도입니다"},
		{"bounded", "search_web", "내일 대전 날씨는?", weather, weather, weather, "답변을 작성하지 못했습니다"},
		{"answered", "search_web", "내일 대전 날씨는?", weather, "조회하겠습니다. 대전은 6도입니다.", "", "6도입니다"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := toolruntime.Default
			toolruntime.Default = toolruntime.NewRegistry()
			t.Cleanup(func() { toolruntime.Default = old })
			key := "query"
			if tc.tool == "read_web_page" {
				key = "url"
			}
			reads := 0
			err := toolruntime.Default.Register(toolruntime.Definition{Name: tc.tool, Description: "Web lookup", Metadata: toolruntime.Metadata{ReadOnly: true}, InputSchema: json.RawMessage(fmt.Sprintf(`{"type":"object","properties":{"%s":{"type":"string"}},"required":["%s"]}`, key, key))}, func(_ context.Context, _ toolruntime.ExecutionContext, args json.RawMessage) (toolruntime.Result, error) {
				reads++
				if key == "url" {
					var input map[string]string
					if json.Unmarshal(args, &input) != nil || input["url"] != "https://www.oed.com/search/dictionary/?scope=Entries&q=effort" {
						t.Errorf("unexpected page %s", args)
					}
					if tc.name == "failed_read" {
						return toolruntime.Result{}, fmt.Errorf("page unavailable")
					}
					return toolruntime.Result{Content: "effort means 노력. EVIDENCE"}, nil
				}
				return toolruntime.Result{Content: "Title: 대전 예보\nLink: https://example.com/weather\nSnippet: EVIDENCE 내일 6도"}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var b map[string]any
				if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
					t.Error(err)
					return
				}
				calls++
				if calls > 3 {
					t.Error("excess retries")
					return
				}
				if calls == 3 {
					messages, _ := b["messages"].([]any)
					if len(messages) == 0 {
						t.Error("missing final prompt")
						return
					}
					raw, _ := json.Marshal(messages[len(messages)-1])
					if b["tools"] != nil || !strings.Contains(string(raw), "EVIDENCE") {
						t.Error("expected evidence without tools")
					}
				}
				msg, _ := json.Marshal([]string{tc.first, tc.second, tc.third}[calls-1])
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", msg)
			}))
			defer upstream.Close()
			rec := httptest.NewRecorder()
			body := fmt.Sprintf(`{"model":"gemma-4-E2B-it_coreai_4k_32k","stream":true,"messages":[{"role":"user","content":%q}]}`, tc.question)
			handleChat(rec, httptest.NewRequest("POST", "/api/chat", strings.NewReader(body)), &App{llmEndpoint: upstream.URL, llmMode: "standard", enableTools: true}, &AuthManager{users: map[string]*User{}})
			wantCalls := 3
			if tc.third == "" {
				wantCalls = 2
			}
			if tc.second == "" {
				wantCalls = 1
			}
			if reads != 1 || calls != wantCalls || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("reads %d requests %d stream %s", reads, calls, rec.Body.String())
			}
		})
	}
}

func TestLookupAnnouncement(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"대전 날씨를 조회하겠습니다.\n\n검색 출처:\n- [기상청](https://example.com/)", true},
		{"대전 날씨를 조회하겠습니다. 내일은 6도입니다.", false},
		{"어떤 단어를 확인할까요?", false},
		{"내일은 6도입니다. 추가 정보도 확인해 드리겠습니다.", false},
	} {
		if got := lookupAnnouncement(tc.body); got != tc.want {
			t.Errorf("lookupAnnouncement(%q) = %t", tc.body, got)
		}
	}
}

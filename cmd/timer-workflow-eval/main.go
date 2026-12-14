// timer-workflow-eval compares the actual core workflow using private, stopped
// schedulers. It never schedules notifications in the user's scheduler database.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"dinkisstyle-chat/internal/core"
	"dinkisstyle-chat/internal/evalharness"
	"dinkisstyle-chat/internal/scheduler"
)

type sample struct {
	Scenario string                             `json:"scenario"`
	Repeat   int                                `json:"repeat"`
	Passed   bool                               `json:"passed"`
	Failure  string                             `json:"failure,omitempty"`
	Report   core.TimerWorkflowEvaluationReport `json:"report"`
}

type summary struct {
	Samples        int      `json:"samples"`
	Successes      int      `json:"successes"`
	SuccessRate    float64  `json:"success_rate"`
	MeanDurationMS float64  `json:"mean_duration_ms"`
	MeanCalls      float64  `json:"mean_calls"`
	MeanTokens     *float64 `json:"mean_tokens"`
}

func summarize(samples []sample) map[string]summary {
	groups := map[string][]sample{}
	for _, s := range samples {
		key := fmt.Sprintf("%s/graph=%t", s.Scenario, s.Report.GraphEnabled)
		groups[key] = append(groups[key], s)
	}
	result := map[string]summary{}
	for key, group := range groups {
		s := summary{Samples: len(group)}
		tokens := 0
		complete := true
		for _, sample := range group {
			if sample.Passed {
				s.Successes++
			}
			s.MeanDurationMS += float64(sample.Report.DurationMS)
			s.MeanCalls += float64(len(sample.Report.Calls))
			complete = complete && sample.Report.TokensComplete
			tokens += sample.Report.TotalTokens
		}
		n := float64(s.Samples)
		s.SuccessRate = float64(s.Successes) / n
		s.MeanDurationMS /= n
		s.MeanCalls /= n
		if complete {
			mean := float64(tokens) / n
			s.MeanTokens = &mean
		}
		result[key] = s
	}
	return result
}

func main() {
	env := flag.String("env-file", ".env.eval.local", "model endpoint credentials file")
	repeats := flag.Int("repeats", 5, "repetitions per scenario and variant")
	out := flag.String("report", ".eval-results/timer-workflow-comparison.json", "JSON report path")
	flag.Parse()
	if *repeats < 1 {
		fmt.Fprintln(os.Stderr, "repeats must be positive")
		os.Exit(2)
	}
	if err := run(*env, *out, *repeats); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(env, out string, repeats int) error {
	config, err := evalharness.LoadConfig(env)
	if err != nil {
		return err
	}
	loc := time.FixedZone("Asia/Seoul", 9*60*60)
	now := time.Date(2030, 1, 1, 12, 0, 0, 0, loc)
	seed := func(title string, hour int) scheduler.CreateRequest {
		return scheduler.CreateRequest{Title: title, Prompt: title + " 알림", RunAt: fmt.Sprintf("2030-01-02T%02d:00:00+09:00", hour), Timezone: "Asia/Seoul"}
	}
	cases := []struct {
		name, prompt string
		initial      []scheduler.CreateRequest
		expected     map[string]int
	}{
		{"create", "2030년 1월 2일 한국시간 오전 9시, 10시, 11시에 제목을 각각 '물', '운동', '독서'로 하여 타이머를 하나씩 등록해줘. 알림 내용은 각각 '물 알림', '운동 알림', '독서 알림'이야.", nil, map[string]int{"물": 9, "운동": 10, "독서": 11}},
		{"update", "목록에서 제목이 '물'과 '운동'인 타이머를 찾아서 각각 2030년 1월 2일 한국시간 오후 3시와 4시로 변경해줘. 다른 타이머는 유지해줘.", []scheduler.CreateRequest{seed("물", 9), seed("운동", 10), seed("보존", 11)}, map[string]int{"물": 15, "운동": 16, "보존": 11}},
		{"delete", "목록을 확인해서 제목이 '물'인 타이머와 '운동'인 타이머를 각각 삭제해줘. '보존' 타이머는 유지해줘.", []scheduler.CreateRequest{seed("물", 9), seed("운동", 10), seed("보존", 11)}, map[string]int{"보존": 11}},
	}
	samples := []sample{}
	save := func() error {
		if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
			return err
		}
		b, err := json.MarshalIndent(map[string]any{"model": config.Model, "fixed_now": now, "repeats": repeats, "samples": samples, "summary": summarize(samples)}, "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(out, append(b, '\n'), 0644)
	}
	for repeat := 1; repeat <= repeats; repeat++ {
		for _, c := range cases {
			// Alternate order to avoid systematically warming only one variant.
			variants := []bool{false, true}
			if repeat%2 == 0 {
				variants = []bool{true, false}
			}
			for _, enabled := range variants {
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
				r, runErr := core.EvaluateTimerWorkflow(ctx, core.TimerWorkflowEvaluationOptions{Endpoint: config.Endpoint, Token: config.APIKey, Model: config.Model, Prompt: c.prompt, Now: now, EnableTimerGraph: enabled, InitialTimers: c.initial})
				cancel()
				s := sample{Scenario: c.name, Repeat: repeat, Passed: runErr == nil && r.Handled && r.TaskStatus == "completed" && matches(r.Timers, c.expected, loc), Report: r}
				if runErr != nil {
					s.Failure = runErr.Error()
				} else if !s.Passed {
					s.Failure = "workflow not handled or final timer state differs from requested state"
				}
				samples = append(samples, s)
				if err := save(); err != nil {
					return err
				}
				fmt.Printf("scenario=%s repeat=%d graph=%t passed=%t calls=%d tokens_complete=%t tokens=%d reused=%d duration_ms=%d\n", c.name, repeat, enabled, s.Passed, len(r.Calls), r.TokensComplete, r.TotalTokens, r.ReusedDecisions, r.DurationMS)
				for _, call := range r.Calls {
					if call.HTTPStatus == 0 && call.Error != "" {
						return fmt.Errorf("model endpoint unavailable; partial report saved to %s", out)
					}
				}
			}
		}
	}
	return nil
}

func matches(timers []scheduler.Timer, expected map[string]int, loc *time.Location) bool {
	if len(timers) != len(expected) {
		return false
	}
	seen := map[string]bool{}
	for _, timer := range timers {
		hour, ok := expected[timer.Title]
		if !ok || seen[timer.Title] {
			return false
		}
		seen[timer.Title] = true
		t, err := time.Parse(time.RFC3339, timer.RunAt)
		if err != nil {
			return false
		}
		t = t.In(loc)
		if t.Year() != 2030 || t.Month() != 1 || t.Day() != 2 || t.Hour() != hour || t.Minute() != 0 {
			return false
		}
	}
	return true
}

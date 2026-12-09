/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"dinkisstyle-chat/internal/mcp"
	"dinkisstyle-chat/internal/scheduler"
	"dinkisstyle-chat/internal/webpush"
)

var (
	timerThinkingStrip  = regexp.MustCompile(`(?is)<think>.*?(?:</think>|$)|<\|channel>\s*thought\b.*?(?:<channel\|>|$)`)
	userLastRoutedModel sync.Map // map[userID]string
)

func rememberUserRoutedModel(userID, modelID string) {
	uid := strings.TrimSpace(userID)
	mid := strings.TrimSpace(modelID)
	if uid == "" || mid == "" {
		return
	}
	userLastRoutedModel.Store(uid, mid)
}

func getRememberedUserRoutedModel(userID string) string {
	v, ok := userLastRoutedModel.Load(strings.TrimSpace(userID))
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// PushStatusInfo summarizes push notification readiness for a user account.
type PushStatusInfo struct {
	SubscriptionCount int    `json:"subscription_count"`
	VAPIDPublicKey    string `json:"vapid_public_key"`
}

func (a *App) schedulerManager() *scheduler.Manager {
	a.schedulerOnce.Do(func() {
		dbPath := joinAppDataPath("scheduler", "timers.db")
		mgr, err := scheduler.NewManager(dbPath)
		if err != nil {
			log.Printf("[Scheduler] Failed to initialize scheduler DB at %s: %v", dbPath, err)
			return
		}
		mgr.SetHooks(a.executeTimerTrigger, a.notifyTimerWebPush)
		a.scheduler = mgr
	})
	return a.scheduler
}

func (a *App) webPushManager() *webpush.Manager {
	a.webPushOnce.Do(func() {
		keyPath := joinAppDataPath("webpush", "vapid.json")
		mgr, err := webpush.NewManager(keyPath)
		if err != nil {
			log.Printf("[WebPush] Failed to initialize VAPID keys at %s: %v", keyPath, err)
			return
		}
		a.webPush = mgr
	})
	return a.webPush
}

// --- Wails Bindings for Server Desktop UI (Account Modal) ---

func (a *App) GetUserTimers(userID string) ([]scheduler.Timer, error) {
	if _, err := a.authMgr.GetUserDetail(userID); err != nil {
		return nil, err
	}
	mgr := a.schedulerManager()
	if mgr == nil {
		return nil, fmt.Errorf("scheduler not initialized")
	}
	return mgr.List(userID, true)
}

func (a *App) CreateUserTimer(userID string, req scheduler.CreateRequest) (scheduler.Timer, error) {
	if _, err := a.authMgr.GetUserDetail(userID); err != nil {
		return scheduler.Timer{}, err
	}
	mgr := a.schedulerManager()
	if mgr == nil {
		return scheduler.Timer{}, fmt.Errorf("scheduler not initialized")
	}
	req.CreatedBy = "ui"
	return mgr.Create(userID, req)
}

func (a *App) UpdateUserTimer(userID, timerID string, req scheduler.UpdateRequest) (scheduler.Timer, error) {
	if _, err := a.authMgr.GetUserDetail(userID); err != nil {
		return scheduler.Timer{}, err
	}
	mgr := a.schedulerManager()
	if mgr == nil {
		return scheduler.Timer{}, fmt.Errorf("scheduler not initialized")
	}
	return mgr.Update(userID, timerID, req)
}

func (a *App) DeleteUserTimer(userID, timerID string) error {
	if _, err := a.authMgr.GetUserDetail(userID); err != nil {
		return err
	}
	mgr := a.schedulerManager()
	if mgr == nil {
		return fmt.Errorf("scheduler not initialized")
	}
	return mgr.Delete(userID, timerID)
}

func (a *App) TriggerUserTimerNow(userID, timerID string) (string, error) {
	if _, err := a.authMgr.GetUserDetail(userID); err != nil {
		return "", err
	}
	mgr := a.schedulerManager()
	if mgr == nil {
		return "", fmt.Errorf("scheduler not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	res, err := mgr.TriggerNow(ctx, userID, timerID)
	if err != nil {
		return "", err
	}
	return res.ResponseText, nil
}

func (a *App) GetUserPushStatus(userID string) (PushStatusInfo, error) {
	if _, err := a.authMgr.GetUserDetail(userID); err != nil {
		return PushStatusInfo{}, err
	}
	info := PushStatusInfo{}
	if wp := a.webPushManager(); wp != nil {
		info.VAPIDPublicKey = wp.PublicKey()
	}
	if mgr := a.schedulerManager(); mgr != nil {
		if subs, err := mgr.ListPushSubscriptions(userID); err == nil {
			info.SubscriptionCount = len(subs)
		}
	}
	return info, nil
}

// --- Headless Timer Execution & Web Push Delivery ---

func (a *App) executeTimerTrigger(ctx context.Context, timer scheduler.Timer) (scheduler.ExecutionResult, error) {
	userID := strings.TrimSpace(timer.UserID)
	if userID == "" {
		return scheduler.ExecutionResult{}, fmt.Errorf("empty user_id on timer %s", timer.ID)
	}

	if timer.Mode == scheduler.ModeDirectMessage {
		return a.appendDirectTimerMessage(userID, timer)
	}
	return a.runHeadlessTimerChat(ctx, userID, timer)
}

func (a *App) appendDirectTimerMessage(userID string, timer scheduler.Timer) (scheduler.ExecutionResult, error) {
	session, err := mcp.GetCurrentChatSession(userID)
	if err != nil {
		session, err = mcp.CreateChatSession(userID, timer.Title, "", a.llmMode)
		if err != nil {
			return scheduler.ExecutionResult{}, fmt.Errorf("create chat session for timer: %w", err)
		}
	}

	turnID := fmt.Sprintf("timer-%s-%d", timer.ID, time.Now().UnixNano())
	userLine := fmt.Sprintf("⏰ [타이머: %s]", timer.Title)
	assistantLine := strings.TrimSpace(timer.Prompt)

	snapshot := parseChatSessionUISnapshot(session.UIStateJSON)
	updateChatSessionMessageSnapshot(&snapshot, turnID, "user", "message.created", map[string]interface{}{
		"content": userLine,
	})
	updateChatSessionMessageSnapshot(&snapshot, turnID, "assistant", "chat.end", map[string]interface{}{
		"content": assistantLine,
	})
	session.UIStateJSON = encodeChatSessionUISnapshot(snapshot)
	session.Status = "idle"
	updated, err := mcp.UpsertChatSession(session)
	if err != nil {
		return scheduler.ExecutionResult{}, err
	}

	userPayload, _ := json.Marshal(map[string]interface{}{"content": userLine, "timer_id": timer.ID})
	endPayload, _ := json.Marshal(map[string]interface{}{"content": assistantLine, "timer_id": timer.ID})
	_, _ = mcp.AppendChatEvent(userID, updated.ID, "user", "message.created", "", turnID, string(userPayload))
	_, _ = mcp.AppendChatEvent(userID, updated.ID, "assistant", "chat.end", "", turnID, string(endPayload))
	globalSessionBroker.Publish(userID, updated.ID, "chat.end")

	return scheduler.ExecutionResult{
		ResponseText: assistantLine,
		SessionID:    updated.ID,
	}, nil
}

func (a *App) matchRoutedModel(rawModel, preferredMode string) string {
	rawModel = strings.TrimSpace(rawModel)
	if rawModel == "" {
		return ""
	}
	if strings.HasPrefix(rawModel, llmRoutePrefix) {
		return rawModel
	}

	// 1. Check cached /api/models payload for an exact routed entry matching rawModel.
	a.modelCacheMux.RLock()
	cached := append([]byte(nil), a.modelCache...)
	a.modelCacheMux.RUnlock()
	if len(cached) > 0 {
		var parsed struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(cached, &parsed); err == nil {
			var fallback string
			for _, item := range parsed.Data {
				connID, inner, err := splitRoutedModel(strings.TrimSpace(item.ID))
				if err != nil || inner != rawModel {
					continue
				}
				if connID == "" {
					if fallback == "" {
						fallback = item.ID
					}
					continue
				}
				if preferredMode != "" {
					a.serverMux.Lock()
					var modeMatch bool
					for _, c := range a.llmConnections {
						if c.ID == connID && strings.EqualFold(c.Mode, preferredMode) {
							modeMatch = true
							break
						}
					}
					a.serverMux.Unlock()
					if modeMatch {
						return item.ID
					}
				}
				if fallback == "" {
					fallback = item.ID
				}
			}
			if fallback != "" {
				return fallback
			}
		}
	}

	// 2. If session used a non-default LLM mode (e.g. omlx, anthropic), match against configured additional connections.
	pref := strings.TrimSpace(preferredMode)
	if pref != "" && !strings.EqualFold(pref, strings.TrimSpace(a.llmMode)) {
		a.serverMux.Lock()
		conns := append([]LLMConnection(nil), a.llmConnections...)
		a.serverMux.Unlock()
		for _, c := range conns {
			if strings.EqualFold(c.Mode, pref) {
				return routedModel(c.ID, rawModel)
			}
		}
	}
	return rawModel
}

func (a *App) resolveTimerModelID(userID string, timer scheduler.Timer) string {
	if m := strings.TrimSpace(timer.ModelID); m != "" {
		return a.matchRoutedModel(m, "")
	}
	if remembered := getRememberedUserRoutedModel(userID); remembered != "" {
		return remembered
	}
	if session, err := mcp.GetCurrentChatSession(userID); err == nil {
		if m := strings.TrimSpace(session.ModelID); m != "" {
			return a.matchRoutedModel(m, session.LLMMode)
		}
	}
	// Fallback: inspect cached model list if available.
	a.modelCacheMux.RLock()
	cached := append([]byte(nil), a.modelCache...)
	a.modelCacheMux.RUnlock()
	if len(cached) > 0 {
		var parsed struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(cached, &parsed); err == nil && len(parsed.Data) > 0 {
			if id := strings.TrimSpace(parsed.Data[0].ID); id != "" {
				return id
			}
		}
	}
	return ""
}

func (a *App) runHeadlessTimerChat(ctx context.Context, userID string, timer scheduler.Timer) (scheduler.ExecutionResult, error) {
	modelID := a.resolveTimerModelID(userID, timer)
	turnID := fmt.Sprintf("timer-%s-%d", timer.ID, time.Now().UnixNano())

	promptText := fmt.Sprintf(
		"⏰ [예약된 타이머: %s]\n%s\n\n(지금은 예약된 타이머가 발동한 시각입니다. 필요한 경우 도구를 사용해 최신 정보를 확인하고, 사용자에게 먼저 말을 거는 자연스러운 메시지로 간결하게 응답하세요.)",
		timer.Title,
		timer.Prompt,
	)

	reqPayload := map[string]interface{}{
		"stream": true,
		"messages": []map[string]interface{}{
			{
				"role":    "user",
				"content": promptText,
			},
		},
	}
	if modelID != "" {
		reqPayload["model"] = modelID
	}

	rawBody, err := json.Marshal(reqPayload)
	if err != nil {
		return scheduler.ExecutionResult{}, err
	}

	req := httptest.NewRequest(http.MethodPost, "/api/chat", bytes.NewReader(rawBody)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User-ID", userID)
	req.Header.Set("X-Client-Turn-Id", turnID)
	req.Header.Set("X-Timer-Execution", "true")

	log.Printf("[Scheduler] Running headless LLM timer %s (%s) for user=%s model=%q", timer.ID, timer.Title, userID, modelID)
	rec := httptest.NewRecorder()
	handleChat(rec, req, a, a.authMgr)

	if rec.Code >= 400 {
		return scheduler.ExecutionResult{}, fmt.Errorf("headless timer chat failed (HTTP %d): %s", rec.Code, strings.TrimSpace(rec.Body.String()))
	}

	// Read the persisted assistant response from the user's current chat session.
	var sessionID int64
	var replyText string
	if session, err := mcp.GetCurrentChatSession(userID); err == nil {
		sessionID = session.ID
		snap := parseChatSessionUISnapshot(session.UIStateJSON)
		for i := len(snap.Messages) - 1; i >= 0; i-- {
			if snap.Messages[i].TurnID == turnID {
				replyText = strings.TrimSpace(snap.Messages[i].AssistantContent)
				break
			}
		}
	}
	if replyText == "" {
		replyText = extractAssistantTextFromSSE(rec.Body.String())
	}
	replyText = cleanTimerReplyForPush(replyText)
	if replyText == "" {
		if sseErr := extractErrorFromSSE(rec.Body.String()); sseErr != "" {
			return scheduler.ExecutionResult{}, fmt.Errorf("headless timer LLM error: %s", sseErr)
		}
		return scheduler.ExecutionResult{}, fmt.Errorf("headless timer produced empty LLM response (model=%q)", modelID)
	}

	return scheduler.ExecutionResult{
		ResponseText: replyText,
		SessionID:    sessionID,
	}, nil
}

func extractErrorFromSSE(sseBody string) string {
	for _, line := range strings.Split(sseBody, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var evt map[string]interface{}
		if err := json.Unmarshal([]byte(data), &evt); err != nil {
			continue
		}
		if errObj, ok := evt["error"]; ok {
			switch v := errObj.(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			case map[string]interface{}:
				if msg, ok := v["message"].(string); ok && strings.TrimSpace(msg) != "" {
					return strings.TrimSpace(msg)
				}
			}
		}
	}
	return ""
}

func extractAssistantTextFromSSE(sseBody string) string {
	var buf strings.Builder
	for _, line := range strings.Split(sseBody, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var evt map[string]interface{}
		if err := json.Unmarshal([]byte(data), &evt); err != nil {
			continue
		}
		if choices, ok := evt["choices"].([]interface{}); ok && len(choices) > 0 {
			if ch, ok := choices[0].(map[string]interface{}); ok {
				if delta, ok := ch["delta"].(map[string]interface{}); ok {
					if c, ok := delta["content"].(string); ok {
						buf.WriteString(c)
					}
				}
			}
		} else if c, ok := evt["content"].(string); ok && c != "" {
			buf.WriteString(c)
		}
	}
	return strings.TrimSpace(buf.String())
}

func cleanTimerReplyForPush(raw string) string {
	cleaned := strings.TrimSpace(timerThinkingStrip.ReplaceAllString(raw, ""))
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if utf8.RuneCountInString(cleaned) > 220 {
		runes := []rune(cleaned)
		cleaned = string(runes[:217]) + "..."
	}
	return cleaned
}

func (a *App) notifyTimerWebPush(ctx context.Context, timer scheduler.Timer, res scheduler.ExecutionResult) error {
	wp := a.webPushManager()
	mgr := a.schedulerManager()
	if wp == nil || mgr == nil {
		return nil
	}
	subs, err := mgr.ListPushSubscriptions(timer.UserID)
	if err != nil || len(subs) == 0 {
		return err
	}

	bodyText := cleanTimerReplyForPush(res.ResponseText)
	if bodyText == "" {
		bodyText = timer.Prompt
	}
	title := strings.TrimSpace(timer.Title)
	if title == "" {
		title = "DKST LLM Chat"
	}

	payloadObj := map[string]any{
		"notification": map[string]any{
			"title": title,
			"body":  bodyText,
			"icon":  "/public/icon-512.png",
			"badge": "/public/favicon-32.png",
			"tag":   "dkst-timer-" + timer.ID,
			"data": map[string]any{
				"timer_id":   timer.ID,
				"session_id": res.SessionID,
				"url":        "/web.html",
			},
		},
	}
	payloadBytes, _ := json.Marshal(payloadObj)

	client := &http.Client{Timeout: 15 * time.Second}
	var lastErr error
	for _, sub := range subs {
		err := wp.Send(ctx, client, webpush.Subscription{
			Endpoint: sub.Endpoint,
			P256DH:   sub.P256DH,
			Auth:     sub.Auth,
		}, payloadBytes)
		if err != nil {
			if errors.Is(err, webpush.ErrSubscriptionExpired) {
				log.Printf("[WebPush] Removing expired subscription for user %s", timer.UserID)
				_ = mgr.DeletePushSubscription(timer.UserID, sub.Endpoint)
				continue
			}
			log.Printf("[WebPush] Delivery failed for user %s: %v", timer.UserID, err)
			lastErr = err
			continue
		}
		_ = mgr.MarkPushSubscriptionSuccess(sub.Endpoint)
	}
	return lastErr
}

// --- HTTP API Handlers for PWA Web Push & Timers ---

func handlePushVAPIDPublicKey(app *App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		wp := app.webPushManager()
		if wp == nil {
			http.Error(w, "Web Push is not available", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"public_key": wp.PublicKey(),
		})
	}
}

func handlePushSubscribe(app *App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Endpoint string `json:"endpoint"`
			Keys     struct {
				P256DH string `json:"p256dh"`
				Auth   string `json:"auth"`
			} `json:"keys"`
			P256DH string `json:"p256dh"`
			Auth   string `json:"auth"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		p256dh := strings.TrimSpace(req.Keys.P256DH)
		if p256dh == "" {
			p256dh = strings.TrimSpace(req.P256DH)
		}
		auth := strings.TrimSpace(req.Keys.Auth)
		if auth == "" {
			auth = strings.TrimSpace(req.Auth)
		}

		mgr := app.schedulerManager()
		if mgr == nil {
			http.Error(w, "Scheduler unavailable", http.StatusServiceUnavailable)
			return
		}
		err := mgr.SavePushSubscription(scheduler.PushSubscription{
			UserID:    userID,
			Endpoint:  req.Endpoint,
			P256DH:    p256dh,
			Auth:      auth,
			UserAgent: r.UserAgent(),
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}
}

func handlePushUnsubscribe(app *App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		var req struct {
			Endpoint string `json:"endpoint"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Endpoint) == "" {
			http.Error(w, "endpoint is required", http.StatusBadRequest)
			return
		}
		if mgr := app.schedulerManager(); mgr != nil {
			_ = mgr.DeletePushSubscription(userID, req.Endpoint)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}
}

func handlePushStatus(app *App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		count := 0
		if mgr := app.schedulerManager(); mgr != nil {
			if subs, err := mgr.ListPushSubscriptions(userID); err == nil {
				count = len(subs)
			}
		}
		pubKey := ""
		if wp := app.webPushManager(); wp != nil {
			pubKey = wp.PublicKey()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"subscription_count": count,
			"vapid_public_key":   pubKey,
		})
	}
}

func handlePushTest(app *App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		testTimer := scheduler.Timer{
			ID:     "test",
			UserID: userID,
			Title:  "DKST LLM Chat",
			Prompt: "웹 푸시 알림이 정상적으로 연결되었습니다.",
		}
		if err := app.notifyTimerWebPush(r.Context(), testTimer, scheduler.ExecutionResult{
			ResponseText: "웹 푸시 알림이 정상적으로 연결되었습니다.",
		}); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}
}

func handleTimersCollection(app *App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		mgr := app.schedulerManager()
		if mgr == nil {
			http.Error(w, "Scheduler unavailable", http.StatusServiceUnavailable)
			return
		}
		switch r.Method {
		case http.MethodGet:
			timers, err := mgr.List(userID, true)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"timers": timers})
		case http.MethodPost:
			var req scheduler.CreateRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
				return
			}
			created, err := mgr.Create(userID, req)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(created)
		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

func handleTimerItem(app *App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		timerID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/timers/"), "/")
		if timerID == "" {
			http.Error(w, "timer id is required", http.StatusBadRequest)
			return
		}
		mgr := app.schedulerManager()
		if mgr == nil {
			http.Error(w, "Scheduler unavailable", http.StatusServiceUnavailable)
			return
		}
		switch r.Method {
		case http.MethodPut, http.MethodPatch:
			var req scheduler.UpdateRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
				return
			}
			updated, err := mgr.Update(userID, timerID, req)
			if err != nil {
				status := http.StatusBadRequest
				if errors.Is(err, scheduler.ErrNotFound) {
					status = http.StatusNotFound
				}
				http.Error(w, err.Error(), status)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(updated)
		case http.MethodDelete:
			if err := mgr.Delete(userID, timerID); err != nil {
				status := http.StatusInternalServerError
				if errors.Is(err, scheduler.ErrNotFound) {
					status = http.StatusNotFound
				}
				http.Error(w, err.Error(), status)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

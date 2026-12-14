/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

package scheduler

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

const defaultMissedGraceWindow = 15 * time.Minute

// ExecutionResult holds the output of a triggered timer run.
type ExecutionResult struct {
	ResponseText string
	SessionID    int64
}

// Executor runs a due timer (e.g. invokes LLM or formats direct message).
type Executor func(ctx context.Context, timer Timer) (ExecutionResult, error)

// Notifier delivers the triggered timer result (e.g. via Web Push).
type Notifier func(ctx context.Context, timer Timer, res ExecutionResult) error

// Manager coordinates timer persistence, background scheduling, and push subscriptions.
type Manager struct {
	mu                sync.Mutex
	store             *store
	executor          Executor
	notifier          Notifier
	nowFunc           func() time.Time
	missedGraceWindow time.Duration

	running  bool
	cancel   context.CancelFunc
	doneCh   chan struct{}
	notifyCh chan struct{}
	inFlight map[string]bool
}

// NewManager opens (or creates) the scheduler SQLite database at dbPath.
func NewManager(dbPath string) (*Manager, error) {
	return NewManagerWithClock(dbPath, time.Now)
}

// NewManagerWithClock allows isolated deterministic workflow evaluation.
func NewManagerWithClock(dbPath string, clock func() time.Time) (*Manager, error) {
	st, err := openStore(dbPath)
	if err != nil {
		return nil, err
	}
	return &Manager{
		store:             st,
		nowFunc:           clock,
		missedGraceWindow: defaultMissedGraceWindow,
		notifyCh:          make(chan struct{}, 1),
		inFlight:          make(map[string]bool),
	}, nil
}

// SetHooks sets the execution and notification callbacks.
func (m *Manager) SetHooks(exec Executor, notify Notifier) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.executor = exec
	m.notifier = notify
}

// Close stops the scheduler loop and closes the SQLite database.
func (m *Manager) Close() error {
	m.Stop()
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.store.close()
}

// Start begins the background scheduling loop.
func (m *Manager) Start(parentCtx context.Context) {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(parentCtx)
	doneCh := make(chan struct{})
	m.running = true
	m.cancel = cancel
	m.doneCh = doneCh
	m.mu.Unlock()

	go m.loop(ctx, doneCh)
}

// Stop halts the background scheduling loop and waits for it to exit.
func (m *Manager) Stop() {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return
	}
	cancel := m.cancel
	doneCh := m.doneCh
	m.running = false
	m.cancel = nil
	m.doneCh = nil
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if doneCh != nil {
		<-doneCh
	}
}

func (m *Manager) wake() {
	select {
	case m.notifyCh <- struct{}{}:
	default:
	}
}

func (m *Manager) now() time.Time {
	m.mu.Lock()
	fn := m.nowFunc
	m.mu.Unlock()
	if fn == nil {
		return time.Now()
	}
	return fn()
}

func normalizeMode(mode string) (string, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		return ModeLLMPrompt, nil
	}
	switch mode {
	case ModeLLMPrompt, ModeDirectMessage:
		return mode, nil
	default:
		return "", fmt.Errorf("%w: unsupported mode %q (use %q or %q)", ErrInvalid, mode, ModeLLMPrompt, ModeDirectMessage)
	}
}

func normalizeRepeatType(rt string) (string, error) {
	rt = strings.ToLower(strings.TrimSpace(rt))
	if rt == "" || rt == "once" {
		return RepeatNone, nil
	}
	switch rt {
	case RepeatNone, RepeatDaily, RepeatWeekly, RepeatMonthly, RepeatInterval:
		return rt, nil
	default:
		return "", fmt.Errorf("%w: unsupported repeat_type %q (use none, daily, weekly, monthly, interval)", ErrInvalid, rt)
	}
}

// Create validates and inserts a new timer for userID.
func (m *Manager) Create(userID string, req CreateRequest) (Timer, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return Timer{}, fmt.Errorf("%w: user_id is required", ErrInvalid)
	}
	title := strings.TrimSpace(req.Title)
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" && title != "" {
		prompt = title
	}
	if title == "" && prompt != "" {
		runes := []rune(prompt)
		if len(runes) > 40 {
			title = string(runes[:40]) + "..."
		} else {
			title = prompt
		}
	}
	if title == "" || prompt == "" {
		return Timer{}, fmt.Errorf("%w: title or prompt is required", ErrInvalid)
	}

	mode, err := normalizeMode(req.Mode)
	if err != nil {
		return Timer{}, err
	}
	repeatType, err := normalizeRepeatType(req.RepeatType)
	if err != nil {
		return Timer{}, err
	}
	startDate, err := ValidateDateString(req.StartDate)
	if err != nil {
		return Timer{}, err
	}
	endDate, err := ValidateDateString(req.EndDate)
	if err != nil {
		return Timer{}, err
	}
	if startDate != "" && endDate != "" && startDate > endDate {
		return Timer{}, fmt.Errorf("%w: start_date cannot be after end_date", ErrInvalid)
	}

	tz := strings.TrimSpace(req.Timezone)
	loc := ResolveLocation(tz)
	now := m.now().In(loc)

	var runAt time.Time
	switch {
	case req.DelaySeconds != nil && *req.DelaySeconds > 0:
		runAt = now.Add(time.Duration(*req.DelaySeconds) * time.Second)
	case req.DelayMinutes != nil && *req.DelayMinutes > 0:
		runAt = now.Add(time.Duration(*req.DelayMinutes) * time.Minute)
	case strings.TrimSpace(req.RunAt) != "":
		parsed, err := ParseRunAt(req.RunAt, loc)
		if err != nil {
			return Timer{}, err
		}
		runAt = parsed
	default:
		return Timer{}, fmt.Errorf("%w: either run_at or delay_minutes/delay_seconds is required", ErrInvalid)
	}

	repeatInterval := req.RepeatInterval
	if repeatInterval < 1 {
		repeatInterval = 1
	}
	if repeatType == RepeatInterval && repeatInterval < 1 {
		return Timer{}, fmt.Errorf("%w: repeat_interval must be >= 1 minute", ErrInvalid)
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	createdBy := strings.TrimSpace(req.CreatedBy)
	if createdBy == "" {
		createdBy = "user"
	}

	nowStr := now.UTC().Format(time.RFC3339)
	t := Timer{
		ID:             newTimerID(),
		UserID:         userID,
		Title:          title,
		Prompt:         prompt,
		Mode:           mode,
		ModelID:        strings.TrimSpace(req.ModelID),
		Enabled:        enabled,
		Timezone:       tz,
		RunAt:          runAt.Format(time.RFC3339),
		RepeatType:     repeatType,
		RepeatInterval: repeatInterval,
		RepeatWeekdays: normalizeWeekdays(req.RepeatWeekdays),
		StartDate:      startDate,
		EndDate:        endDate,
		CreatedBy:      createdBy,
		CreatedAt:      nowStr,
		UpdatedAt:      nowStr,
	}

	if repeatType == RepeatNone && runAt.Before(now.Add(-5*time.Second)) {
		return Timer{}, fmt.Errorf("%w: run_at must be in the future for one-shot timers", ErrInvalid)
	}

	nextRun, ok := ComputeInitialNextRun(t, now)
	if !ok {
		return Timer{}, fmt.Errorf("%w: no valid upcoming run time within the configured date range", ErrInvalid)
	}
	t.NextRunAt = nextRun.UTC().Format(time.RFC3339)

	m.mu.Lock()
	err = m.store.insertTimer(t)
	m.mu.Unlock()
	if err != nil {
		return Timer{}, err
	}
	m.wake()
	return t, nil
}

// Update modifies an existing timer and recalculates its next run time.
func (m *Manager) Update(userID, id string, req UpdateRequest) (Timer, error) {
	userID = strings.TrimSpace(userID)
	id = strings.TrimSpace(id)
	if userID == "" || id == "" {
		return Timer{}, fmt.Errorf("%w: user_id and id are required", ErrInvalid)
	}

	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, err := m.store.getTimer(userID, id)
	if err != nil {
		return Timer{}, err
	}

	if req.Title != nil {
		v := strings.TrimSpace(*req.Title)
		if v == "" {
			return Timer{}, fmt.Errorf("%w: title cannot be empty", ErrInvalid)
		}
		existing.Title = v
	}
	if req.Prompt != nil {
		v := strings.TrimSpace(*req.Prompt)
		if v == "" {
			return Timer{}, fmt.Errorf("%w: prompt cannot be empty", ErrInvalid)
		}
		existing.Prompt = v
	}
	if req.Mode != nil {
		mode, err := normalizeMode(*req.Mode)
		if err != nil {
			return Timer{}, err
		}
		existing.Mode = mode
	}
	if req.ModelID != nil {
		existing.ModelID = strings.TrimSpace(*req.ModelID)
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.Timezone != nil {
		existing.Timezone = strings.TrimSpace(*req.Timezone)
	}
	if req.RepeatType != nil {
		rt, err := normalizeRepeatType(*req.RepeatType)
		if err != nil {
			return Timer{}, err
		}
		existing.RepeatType = rt
	}
	if req.RepeatInterval != nil {
		if *req.RepeatInterval < 1 {
			return Timer{}, fmt.Errorf("%w: repeat_interval must be >= 1", ErrInvalid)
		}
		existing.RepeatInterval = *req.RepeatInterval
	}
	if req.RepeatWeekdays != nil {
		existing.RepeatWeekdays = normalizeWeekdays(*req.RepeatWeekdays)
	}
	if req.StartDate != nil {
		sd, err := ValidateDateString(*req.StartDate)
		if err != nil {
			return Timer{}, err
		}
		existing.StartDate = sd
	}
	if req.EndDate != nil {
		ed, err := ValidateDateString(*req.EndDate)
		if err != nil {
			return Timer{}, err
		}
		existing.EndDate = ed
	}
	if existing.StartDate != "" && existing.EndDate != "" && existing.StartDate > existing.EndDate {
		return Timer{}, fmt.Errorf("%w: start_date cannot be after end_date", ErrInvalid)
	}

	loc := ResolveLocation(existing.Timezone)
	now = now.In(loc)

	if req.DelaySeconds != nil && *req.DelaySeconds > 0 {
		existing.RunAt = now.Add(time.Duration(*req.DelaySeconds) * time.Second).Format(time.RFC3339)
	} else if req.DelayMinutes != nil && *req.DelayMinutes > 0 {
		existing.RunAt = now.Add(time.Duration(*req.DelayMinutes) * time.Minute).Format(time.RFC3339)
	} else if req.RunAt != nil && strings.TrimSpace(*req.RunAt) != "" {
		parsed, err := ParseRunAt(*req.RunAt, loc)
		if err != nil {
			return Timer{}, err
		}
		existing.RunAt = parsed.Format(time.RFC3339)
	}

	nextRun, ok := ComputeInitialNextRun(existing, now)
	if !ok {
		return Timer{}, fmt.Errorf("%w: no valid upcoming run time within the configured date range", ErrInvalid)
	}
	existing.NextRunAt = nextRun.UTC().Format(time.RFC3339)
	existing.UpdatedAt = now.UTC().Format(time.RFC3339)

	err = m.store.updateTimer(existing)
	if err != nil {
		return Timer{}, err
	}
	m.wake()
	return existing, nil
}

// Delete removes a timer by ID for userID.
func (m *Manager) Delete(userID, id string) error {
	m.mu.Lock()
	err := m.store.deleteTimer(strings.TrimSpace(userID), strings.TrimSpace(id))
	m.mu.Unlock()
	if err == nil {
		m.wake()
	}
	return err
}

// deleteUnchanged prevents a due/expired snapshot from deleting a timer that
// the user rescheduled while the scheduler was processing that snapshot.
func (m *Manager) deleteUnchanged(snapshot Timer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, err := m.store.getTimer(snapshot.UserID, snapshot.ID)
	if err != nil {
		return err
	}
	if TimerVersion(current) != TimerVersion(snapshot) {
		return ErrOperationConflict
	}
	return m.store.deleteTimer(snapshot.UserID, snapshot.ID)
}

// Get returns a single timer.
func (m *Manager) Get(userID, id string) (Timer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.store.getTimer(strings.TrimSpace(userID), strings.TrimSpace(id))
}

// List returns all timers for userID ordered by next_run_at.
func (m *Manager) List(userID string, includeDisabled bool) ([]Timer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.store.listTimersByUser(strings.TrimSpace(userID), includeDisabled)
}

// TriggerNow executes a timer immediately (used for manual testing) without removing it.
func (m *Manager) TriggerNow(ctx context.Context, userID, id string) (ExecutionResult, error) {
	t, err := m.Get(userID, id)
	if err != nil {
		return ExecutionResult{}, err
	}
	m.mu.Lock()
	exec := m.executor
	notify := m.notifier
	m.mu.Unlock()

	if exec == nil {
		return ExecutionResult{}, fmt.Errorf("scheduler executor is not configured")
	}
	res, runErr := exec(ctx, t)
	nowStr := m.now().UTC().Format(time.RFC3339)
	t.LastRunAt = nowStr
	t.UpdatedAt = nowStr
	if runErr != nil {
		t.LastStatus = "error"
		t.LastError = runErr.Error()
	} else {
		t.LastStatus = "ok"
		t.LastError = ""
		if notify != nil {
			if notifyErr := notify(ctx, t, res); notifyErr != nil {
				log.Printf("[Scheduler] TriggerNow notify error for timer %s: %v", t.ID, notifyErr)
			}
		}
	}
	m.mu.Lock()
	// Preserve configuration changed while the executor or notifier was running.
	if latest, err := m.store.getTimer(t.UserID, t.ID); err == nil {
		latest.LastRunAt, latest.UpdatedAt = t.LastRunAt, t.UpdatedAt
		latest.LastStatus, latest.LastError = t.LastStatus, t.LastError
		_ = m.store.updateTimer(latest)
	}
	m.mu.Unlock()
	return res, runErr
}

// Push subscription management methods.

func (m *Manager) SavePushSubscription(sub PushSubscription) error {
	sub.UserID = strings.TrimSpace(sub.UserID)
	sub.Endpoint = strings.TrimSpace(sub.Endpoint)
	sub.P256DH = strings.TrimSpace(sub.P256DH)
	sub.Auth = strings.TrimSpace(sub.Auth)
	if sub.UserID == "" || sub.Endpoint == "" || sub.P256DH == "" || sub.Auth == "" {
		return fmt.Errorf("%w: user_id, endpoint, p256dh, and auth are required", ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.store.upsertPushSubscription(sub)
}

func (m *Manager) DeletePushSubscription(userID, endpoint string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.store.deletePushSubscription(strings.TrimSpace(userID), strings.TrimSpace(endpoint))
}

func (m *Manager) ListPushSubscriptions(userID string) ([]PushSubscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.store.listPushSubscriptions(strings.TrimSpace(userID))
}

func (m *Manager) MarkPushSubscriptionSuccess(endpoint string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.store.markPushSubscriptionSuccess(strings.TrimSpace(endpoint))
}

// Background loop.

func (m *Manager) loop(ctx context.Context, doneCh chan struct{}) {
	defer close(doneCh)
	for {
		wait := m.processDue(ctx)
		if wait <= 0 {
			wait = 15 * time.Second
		}
		if wait > 15*time.Second {
			wait = 15 * time.Second
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-m.notifyCh:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// processDue checks all enabled timers, dispatches any due ones, cleans up expired ones,
// and returns the duration until the next upcoming timer.
func (m *Manager) processDue(ctx context.Context) time.Duration {
	m.mu.Lock()
	timers, err := m.store.listEnabledTimers()
	grace := m.missedGraceWindow
	m.mu.Unlock()
	if err != nil {
		log.Printf("[Scheduler] Failed to list enabled timers: %v", err)
		return 15 * time.Second
	}

	now := m.now()
	var nextWait time.Duration = 15 * time.Second

	for _, t := range timers {
		due, err := time.Parse(time.RFC3339, t.NextRunAt)
		if err != nil {
			// Invalid next_run_at: try recomputing or remove if one-shot.
			if t.RepeatType == RepeatNone {
				_ = m.deleteUnchanged(t)
			}
			continue
		}

		if due.After(now) {
			d := due.Sub(now)
			if d < nextWait {
				nextWait = d
			}
			continue
		}

		// Timer is due (due <= now).
		overdue := now.Sub(due)
		if overdue > grace {
			// Missed beyond grace window.
			if t.RepeatType == RepeatNone {
				log.Printf("[Scheduler] Auto-removing expired one-shot timer %s (%s), missed by %s", t.ID, t.Title, overdue.Round(time.Second))
				_ = m.deleteUnchanged(t)
				continue
			}
			nextRun, ok := ComputeNextRun(t, now)
			if !ok {
				log.Printf("[Scheduler] Auto-removing completed recurring timer %s (%s) past end_date", t.ID, t.Title)
				_ = m.deleteUnchanged(t)
				continue
			}
			snapshot := t
			t.NextRunAt = nextRun.UTC().Format(time.RFC3339)
			t.UpdatedAt = now.UTC().Format(time.RFC3339)
			m.mu.Lock()
			current, readErr := m.store.getTimer(t.UserID, t.ID)
			if readErr == nil && TimerVersion(current) == TimerVersion(snapshot) {
				_ = m.store.updateTimer(t)
			}
			m.mu.Unlock()
			if d := nextRun.Sub(now); d > 0 && d < nextWait {
				nextWait = d
			}
			continue
		}

		// Dispatch in a goroutine with in-flight deduplication.
		m.mu.Lock()
		current, readErr := m.store.getTimer(t.UserID, t.ID)
		if readErr != nil || TimerVersion(current) != TimerVersion(t) {
			m.mu.Unlock()
			continue
		}
		if m.inFlight[t.ID] {
			m.mu.Unlock()
			continue
		}
		m.inFlight[t.ID] = true
		m.mu.Unlock()

		go m.runDueTimer(ctx, t)
	}

	return nextWait
}

func (m *Manager) runDueTimer(ctx context.Context, t Timer) {
	defer func() {
		m.mu.Lock()
		delete(m.inFlight, t.ID)
		m.mu.Unlock()
		m.wake()
	}()

	m.mu.Lock()
	exec := m.executor
	notify := m.notifier
	m.mu.Unlock()

	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	var (
		res    ExecutionResult
		runErr error
	)
	if exec != nil {
		res, runErr = exec(runCtx, t)
	}
	if runErr != nil {
		log.Printf("[Scheduler] Timer %s (%s) execution failed: %v", t.ID, t.Title, runErr)
	} else if notify != nil {
		if notifyErr := notify(runCtx, t, res); notifyErr != nil {
			log.Printf("[Scheduler] Timer %s (%s) notification failed: %v", t.ID, t.Title, notifyErr)
		}
	}

	now := m.now()
	if t.RepeatType == "" || t.RepeatType == RepeatNone {
		// One-shot timer: remove automatically after execution.
		_ = m.deleteUnchanged(t)
		return
	}

	// Recurring timer: compute next occurrence. If none (past end_date), remove automatically.
	nextRun, ok := ComputeNextRun(t, now)
	if !ok {
		log.Printf("[Scheduler] Recurring timer %s (%s) reached end_date; removing", t.ID, t.Title)
		_ = m.deleteUnchanged(t)
		return
	}

	// Reload latest timer in case user updated it while executing.
	m.mu.Lock()
	latest, err := m.store.getTimer(t.UserID, t.ID)
	if err != nil {
		m.mu.Unlock()
		return
	}
	latest.LastRunAt = now.UTC().Format(time.RFC3339)
	latest.UpdatedAt = now.UTC().Format(time.RFC3339)
	if runErr != nil {
		latest.LastStatus = "error"
		latest.LastError = runErr.Error()
	} else {
		latest.LastStatus = "ok"
		latest.LastError = ""
	}
	// Only overwrite NextRunAt if user hasn't already rescheduled it further ahead.
	if prevNext, err := time.Parse(time.RFC3339, latest.NextRunAt); err != nil || !prevNext.After(now) {
		latest.NextRunAt = nextRun.UTC().Format(time.RFC3339)
	}
	_ = m.store.updateTimer(latest)
	m.mu.Unlock()
}

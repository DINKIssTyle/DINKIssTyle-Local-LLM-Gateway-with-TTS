/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

package scheduler

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	ModeLLMPrompt     = "llm_prompt"
	ModeDirectMessage = "direct_message"

	RepeatNone     = "none"
	RepeatDaily    = "daily"
	RepeatWeekly   = "weekly"
	RepeatMonthly  = "monthly"
	RepeatInterval = "interval"
)

var (
	ErrNotFound = errors.New("timer not found")
	ErrInvalid  = errors.New("invalid timer parameters")
)

// Timer represents a scheduled gateway task for a user.
type Timer struct {
	ID             string `json:"id"`
	UserID         string `json:"user_id"`
	Title          string `json:"title"`
	Prompt         string `json:"prompt"`
	Mode           string `json:"mode"`
	ModelID        string `json:"model_id,omitempty"`
	Enabled        bool   `json:"enabled"`
	Timezone       string `json:"timezone,omitempty"`
	RunAt          string `json:"run_at"`
	NextRunAt      string `json:"next_run_at"`
	RepeatType     string `json:"repeat_type"`
	RepeatInterval int    `json:"repeat_interval"`
	RepeatWeekdays []int  `json:"repeat_weekdays,omitempty"`
	StartDate      string `json:"start_date,omitempty"`
	EndDate        string `json:"end_date,omitempty"`
	LastRunAt      string `json:"last_run_at,omitempty"`
	LastStatus     string `json:"last_status,omitempty"`
	LastError      string `json:"last_error,omitempty"`
	CreatedBy      string `json:"created_by,omitempty"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

// CreateRequest defines parameters for creating a timer.
type CreateRequest struct {
	Title          string `json:"title"`
	Prompt         string `json:"prompt"`
	Mode           string `json:"mode,omitempty"`
	ModelID        string `json:"model_id,omitempty"`
	Enabled        *bool  `json:"enabled,omitempty"`
	Timezone       string `json:"timezone,omitempty"`
	RunAt          string `json:"run_at,omitempty"`
	DelayMinutes   *int   `json:"delay_minutes,omitempty"`
	DelaySeconds   *int   `json:"delay_seconds,omitempty"`
	RepeatType     string `json:"repeat_type,omitempty"`
	RepeatInterval int    `json:"repeat_interval,omitempty"`
	RepeatWeekdays []int  `json:"repeat_weekdays,omitempty"`
	StartDate      string `json:"start_date,omitempty"`
	EndDate        string `json:"end_date,omitempty"`
	CreatedBy      string `json:"created_by,omitempty"`
}

// UpdateRequest defines fields that can be updated on an existing timer.
type UpdateRequest struct {
	Title          *string `json:"title,omitempty"`
	Prompt         *string `json:"prompt,omitempty"`
	Mode           *string `json:"mode,omitempty"`
	ModelID        *string `json:"model_id,omitempty"`
	Enabled        *bool   `json:"enabled,omitempty"`
	Timezone       *string `json:"timezone,omitempty"`
	RunAt          *string `json:"run_at,omitempty"`
	DelayMinutes   *int    `json:"delay_minutes,omitempty"`
	DelaySeconds   *int    `json:"delay_seconds,omitempty"`
	RepeatType     *string `json:"repeat_type,omitempty"`
	RepeatInterval *int    `json:"repeat_interval,omitempty"`
	RepeatWeekdays *[]int  `json:"repeat_weekdays,omitempty"`
	StartDate      *string `json:"start_date,omitempty"`
	EndDate        *string `json:"end_date,omitempty"`
}

// PushSubscription represents a browser/PWA Web Push subscription bound to a user.
type PushSubscription struct {
	ID            int64  `json:"id"`
	UserID        string `json:"user_id"`
	Endpoint      string `json:"endpoint"`
	P256DH        string `json:"p256dh"`
	Auth          string `json:"auth"`
	UserAgent     string `json:"user_agent,omitempty"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
	LastSuccessAt string `json:"last_success_at,omitempty"`
}

type sqlRunner interface {
	Exec(string, ...any) (sql.Result, error)
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

type store struct {
	db *sql.DB
	tx *sql.Tx
}

func (s *store) conn() sqlRunner {
	if s.tx != nil {
		return s.tx
	}
	return s.db
}

func openStore(dbPath string) (*store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return nil, fmt.Errorf("create scheduler directory: %w", err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open scheduler db: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode = WAL`); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := initSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &store{db: db}, nil
}

func initSchema(db *sql.DB) error {
	schema := `
CREATE TABLE IF NOT EXISTS timers (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	title TEXT NOT NULL,
	prompt TEXT NOT NULL,
	mode TEXT NOT NULL DEFAULT 'llm_prompt',
	model_id TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	timezone TEXT NOT NULL DEFAULT '',
	run_at TEXT NOT NULL,
	next_run_at TEXT NOT NULL,
	repeat_type TEXT NOT NULL DEFAULT 'none',
	repeat_interval INTEGER NOT NULL DEFAULT 1,
	repeat_weekdays TEXT NOT NULL DEFAULT '[]',
	start_date TEXT NOT NULL DEFAULT '',
	end_date TEXT NOT NULL DEFAULT '',
	last_run_at TEXT NOT NULL DEFAULT '',
	last_status TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT 'user',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_timers_user_next ON timers(user_id, next_run_at);
CREATE INDEX IF NOT EXISTS idx_timers_enabled_next ON timers(enabled, next_run_at);

CREATE TABLE IF NOT EXISTS timer_operations (
 user_id TEXT NOT NULL,
 operation_id TEXT NOT NULL,
 tool TEXT NOT NULL,
 arguments TEXT NOT NULL,
 result TEXT NOT NULL,
 created_at TEXT NOT NULL,
 PRIMARY KEY (user_id, operation_id)
);

CREATE TABLE IF NOT EXISTS push_subscriptions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id TEXT NOT NULL,
	endpoint TEXT NOT NULL UNIQUE,
	p256dh TEXT NOT NULL,
	auth TEXT NOT NULL,
	user_agent TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	last_success_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_push_subscriptions_user ON push_subscriptions(user_id);
`
	_, err := db.Exec(schema)
	return err
}

func (s *store) close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func newTimerID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("tmr-%d", time.Now().UnixNano())
	}
	return "tmr-" + hex.EncodeToString(b[:])
}

func normalizeWeekdays(days []int) []int {
	if len(days) == 0 {
		return nil
	}
	seen := make(map[int]bool, len(days))
	out := make([]int, 0, len(days))
	for _, d := range days {
		if d < 0 || d > 6 || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	sort.Ints(out)
	return out
}

func encodeWeekdays(days []int) string {
	norm := normalizeWeekdays(days)
	if len(norm) == 0 {
		return "[]"
	}
	b, err := json.Marshal(norm)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeWeekdays(raw string) []int {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var days []int
	if err := json.Unmarshal([]byte(raw), &days); err != nil {
		return nil
	}
	return normalizeWeekdays(days)
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func scanTimer(scanner interface {
	Scan(dest ...any) error
}) (Timer, error) {
	var t Timer
	var enabledInt int
	var weekdaysRaw string
	err := scanner.Scan(
		&t.ID, &t.UserID, &t.Title, &t.Prompt, &t.Mode, &t.ModelID,
		&enabledInt, &t.Timezone, &t.RunAt, &t.NextRunAt,
		&t.RepeatType, &t.RepeatInterval, &weekdaysRaw,
		&t.StartDate, &t.EndDate,
		&t.LastRunAt, &t.LastStatus, &t.LastError,
		&t.CreatedBy, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return Timer{}, err
	}
	t.Enabled = enabledInt != 0
	t.RepeatWeekdays = decodeWeekdays(weekdaysRaw)
	return t, nil
}

const timerSelectCols = `id, user_id, title, prompt, mode, model_id, enabled, timezone, run_at, next_run_at, repeat_type, repeat_interval, repeat_weekdays, start_date, end_date, last_run_at, last_status, last_error, created_by, created_at, updated_at`

func (s *store) insertTimer(t Timer) error {
	_, err := s.conn().Exec(
		`INSERT INTO timers (`+timerSelectCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.UserID, t.Title, t.Prompt, t.Mode, t.ModelID, boolToInt(t.Enabled),
		t.Timezone, t.RunAt, t.NextRunAt, t.RepeatType, t.RepeatInterval,
		encodeWeekdays(t.RepeatWeekdays), t.StartDate, t.EndDate,
		t.LastRunAt, t.LastStatus, t.LastError, t.CreatedBy, t.CreatedAt, t.UpdatedAt,
	)
	return err
}

func (s *store) updateTimer(t Timer) error {
	res, err := s.conn().Exec(
		`UPDATE timers SET title=?, prompt=?, mode=?, model_id=?, enabled=?, timezone=?, run_at=?, next_run_at=?, repeat_type=?, repeat_interval=?, repeat_weekdays=?, start_date=?, end_date=?, last_run_at=?, last_status=?, last_error=?, updated_at=? WHERE id=? AND user_id=?`,
		t.Title, t.Prompt, t.Mode, t.ModelID, boolToInt(t.Enabled),
		t.Timezone, t.RunAt, t.NextRunAt, t.RepeatType, t.RepeatInterval,
		encodeWeekdays(t.RepeatWeekdays), t.StartDate, t.EndDate,
		t.LastRunAt, t.LastStatus, t.LastError, t.UpdatedAt, t.ID, t.UserID,
	)
	if err != nil {
		return err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *store) deleteTimer(userID, id string) error {
	var (
		res sql.Result
		err error
	)
	if strings.TrimSpace(userID) == "" {
		res, err = s.conn().Exec(`DELETE FROM timers WHERE id=?`, id)
	} else {
		res, err = s.conn().Exec(`DELETE FROM timers WHERE id=? AND user_id=?`, id, userID)
	}
	if err != nil {
		return err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *store) getTimer(userID, id string) (Timer, error) {
	var row *sql.Row
	if strings.TrimSpace(userID) == "" {
		row = s.conn().QueryRow(`SELECT `+timerSelectCols+` FROM timers WHERE id=?`, id)
	} else {
		row = s.conn().QueryRow(`SELECT `+timerSelectCols+` FROM timers WHERE id=? AND user_id=?`, id, userID)
	}
	t, err := scanTimer(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Timer{}, ErrNotFound
	}
	return t, err
}

func (s *store) listTimersByUser(userID string, includeDisabled bool) ([]Timer, error) {
	query := `SELECT ` + timerSelectCols + ` FROM timers WHERE user_id=?`
	if !includeDisabled {
		query += ` AND enabled=1`
	}
	query += ` ORDER BY next_run_at ASC, created_at ASC`
	rows, err := s.conn().Query(query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Timer, 0)
	for rows.Next() {
		t, err := scanTimer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *store) listEnabledTimers() ([]Timer, error) {
	rows, err := s.conn().Query(`SELECT ` + timerSelectCols + ` FROM timers WHERE enabled=1 ORDER BY next_run_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Timer, 0)
	for rows.Next() {
		t, err := scanTimer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *store) upsertPushSubscription(sub PushSubscription) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.conn().Exec(
		`INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, user_agent, created_at, updated_at, last_success_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, '')
		 ON CONFLICT(endpoint) DO UPDATE SET
		   user_id=excluded.user_id,
		   p256dh=excluded.p256dh,
		   auth=excluded.auth,
		   user_agent=excluded.user_agent,
		   updated_at=excluded.updated_at`,
		sub.UserID, sub.Endpoint, sub.P256DH, sub.Auth, sub.UserAgent, now, now,
	)
	return err
}

func (s *store) deletePushSubscription(userID, endpoint string) error {
	if strings.TrimSpace(userID) == "" {
		_, err := s.conn().Exec(`DELETE FROM push_subscriptions WHERE endpoint=?`, endpoint)
		return err
	}
	_, err := s.conn().Exec(`DELETE FROM push_subscriptions WHERE user_id=? AND endpoint=?`, userID, endpoint)
	return err
}

func (s *store) markPushSubscriptionSuccess(endpoint string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.conn().Exec(`UPDATE push_subscriptions SET last_success_at=?, updated_at=? WHERE endpoint=?`, now, now, endpoint)
	return err
}

func (s *store) listPushSubscriptions(userID string) ([]PushSubscription, error) {
	rows, err := s.conn().Query(
		`SELECT id, user_id, endpoint, p256dh, auth, user_agent, created_at, updated_at, last_success_at
		 FROM push_subscriptions WHERE user_id=? ORDER BY updated_at DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PushSubscription, 0)
	for rows.Next() {
		var sub PushSubscription
		if err := rows.Scan(&sub.ID, &sub.UserID, &sub.Endpoint, &sub.P256DH, &sub.Auth, &sub.UserAgent, &sub.CreatedAt, &sub.UpdatedAt, &sub.LastSuccessAt); err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

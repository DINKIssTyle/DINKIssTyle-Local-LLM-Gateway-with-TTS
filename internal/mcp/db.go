// Created by DINKIssTyle on 2026. Copyright (C) 2026 DINKI'ssTyle. All rights reserved.

package mcp

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var (
	// db holds the global database connection pool.
	db                           *sql.DB
	memoryRetentionSchemaMu      sync.Mutex
	memoryRetentionSchemaChecked bool
	memoryRetentionConfigMu      sync.RWMutex
	memoryRetentionConfig        = DefaultMemoryRetentionConfig()
	userMemoryRetentionProvider  func(userID string) (MemoryRetentionConfig, bool)
)

const (
	memoryChunkSize    = 800
	memoryChunkOverlap = 120
)

const (
	memoryTierEphemeral = "ephemeral"
	memoryTierWorking   = "working"
	memoryTierCore      = "core"
)

const (
	retentionChatEventsLongDays      = 14
	retentionChatEventsShortHours    = 1
	retentionBackgroundJobsDays      = 7
	retentionSoftDeletedSessionsDays = 30
)

var ErrChatSessionVersionConflict = errors.New("chat session version conflict")

const (
	sqliteBusyTimeout = 5000
)

type MemoryRetentionConfig struct {
	CoreDays      int `json:"coreDays"`
	WorkingDays   int `json:"workingDays"`
	EphemeralDays int `json:"ephemeralDays"`
}

func DefaultMemoryRetentionConfig() MemoryRetentionConfig {
	return MemoryRetentionConfig{
		CoreDays:      0,
		WorkingDays:   0,
		EphemeralDays: 14,
	}
}

func normalizeMemoryRetentionConfig(cfg MemoryRetentionConfig) MemoryRetentionConfig {
	defaults := DefaultMemoryRetentionConfig()
	if cfg.CoreDays < 0 {
		cfg.CoreDays = defaults.CoreDays
	}
	if cfg.WorkingDays < 0 {
		cfg.WorkingDays = defaults.WorkingDays
	}
	if cfg.EphemeralDays < 0 {
		cfg.EphemeralDays = defaults.EphemeralDays
	}
	return cfg
}

func SetMemoryRetentionConfig(cfg MemoryRetentionConfig) {
	memoryRetentionConfigMu.Lock()
	defer memoryRetentionConfigMu.Unlock()
	memoryRetentionConfig = normalizeMemoryRetentionConfig(cfg)
}

func GetMemoryRetentionConfig() MemoryRetentionConfig {
	memoryRetentionConfigMu.RLock()
	defer memoryRetentionConfigMu.RUnlock()
	return memoryRetentionConfig
}

func SetUserMemoryRetentionProvider(provider func(userID string) (MemoryRetentionConfig, bool)) {
	memoryRetentionConfigMu.Lock()
	defer memoryRetentionConfigMu.Unlock()
	userMemoryRetentionProvider = provider
}

func getMemoryRetentionConfigForUser(userID string) MemoryRetentionConfig {
	memoryRetentionConfigMu.RLock()
	provider := userMemoryRetentionProvider
	fallback := memoryRetentionConfig
	memoryRetentionConfigMu.RUnlock()

	if provider != nil {
		if cfg, ok := provider(strings.TrimSpace(userID)); ok {
			return normalizeMemoryRetentionConfig(cfg)
		}
	}
	return fallback
}

// InitDB initializes the SQLite database connection and creates necessary tables.
func InitDB(dbPath string) error {
	var err error

	// Ensure the directory exists
	if err = os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return fmt.Errorf("failed to create db directory: %w", err)
	}

	log.Printf("[DB] Connecting to SQLite database at: %s", dbPath)
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}

	// Set connection pool settings
	db.SetMaxOpenConns(1) // Keep it single connection to avoid SQLite busy locks
	db.SetMaxIdleConns(1)

	// Test connection
	if err = db.Ping(); err != nil {
		return fmt.Errorf("database unreachable: %w", err)
	}
	if err = configureSQLiteConnection(db); err != nil {
		return err
	}
	databasePath = dbPath
	if err = backupBeforeSchemaMigration(); err != nil {
		CloseDB()
		return fmt.Errorf("migration cancelled: %w", err)
	}
	memoryRetentionSchemaMu.Lock()
	memoryRetentionSchemaChecked = false
	memoryRetentionSchemaMu.Unlock()

	// Initialize schema
	if err := createSchema(); err != nil {
		CloseDB()
		return err
	}
	return nil
}

func configureSQLiteConnection(db *sql.DB) error {
	if _, err := db.Exec(`PRAGMA journal_mode = WAL`); err != nil {
		return fmt.Errorf("failed to enable WAL mode: %w", err)
	}
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA busy_timeout = %d`, sqliteBusyTimeout)); err != nil {
		return fmt.Errorf("failed to set busy timeout: %w", err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("failed to enable foreign keys: %w", err)
	}
	return nil
}

// CloseDB closes the database connection.
func CloseDB() {
	resetVectorCache()
	if db != nil {
		log.Println("[DB] Closing SQLite database.")
		_ = db.Close()
		db = nil
	}
	memoryRetentionSchemaMu.Lock()
	memoryRetentionSchemaChecked = false
	memoryRetentionSchemaMu.Unlock()
}

// createSchema creates the memories table if it doesn't exist.
func createSchema() error {
	query := `
	CREATE TABLE IF NOT EXISTS memories (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id TEXT NOT NULL,
		full_text TEXT NOT NULL,
		hit_count INTEGER DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		memory_type TEXT DEFAULT 'raw_interaction'
	);
	
	CREATE INDEX IF NOT EXISTS idx_memories_user_id ON memories(user_id);
	CREATE INDEX IF NOT EXISTS idx_memories_user_type ON memories(user_id, memory_type);

	CREATE TABLE IF NOT EXISTS memory_chunks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		memory_id INTEGER NOT NULL,
		user_id TEXT NOT NULL,
		chunk_index INTEGER NOT NULL,
		chunk_text TEXT NOT NULL,
		hit_count INTEGER NOT NULL DEFAULT 0,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(memory_id) REFERENCES memories(id)
	);

	CREATE INDEX IF NOT EXISTS idx_memory_chunks_memory_id ON memory_chunks(memory_id, chunk_index);
	CREATE INDEX IF NOT EXISTS idx_memory_chunks_user_id ON memory_chunks(user_id, created_at DESC);

	CREATE VIRTUAL TABLE IF NOT EXISTS memory_chunks_fts
	USING fts5(
		chunk_text,
		memory_id UNINDEXED,
		user_id UNINDEXED,
		chunk_index UNINDEXED,
		tokenize = 'unicode61'
	);

	CREATE TABLE IF NOT EXISTS memory_chunk_embeddings (
		chunk_id INTEGER PRIMARY KEY,
		embedding_model TEXT NOT NULL DEFAULT '',
		embedding_dim INTEGER NOT NULL DEFAULT 0,
		embedding_blob BLOB,
		embedding_json TEXT NOT NULL DEFAULT '',
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(chunk_id) REFERENCES memory_chunks(id)
	);

	CREATE TABLE IF NOT EXISTS web_sources (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		source_id TEXT NOT NULL UNIQUE,
		user_id TEXT NOT NULL,
		tool_name TEXT NOT NULL DEFAULT '',
		query_text TEXT NOT NULL DEFAULT '',
		url TEXT NOT NULL DEFAULT '',
		title TEXT NOT NULL DEFAULT '',
		summary TEXT NOT NULL DEFAULT '',
		content TEXT NOT NULL DEFAULT '',
		fetched_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		last_used_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_web_sources_user_recent
	ON web_sources(user_id, last_used_at DESC, fetched_at DESC, id DESC);

	CREATE INDEX IF NOT EXISTS idx_web_sources_user_source
	ON web_sources(user_id, source_id);

	CREATE TABLE IF NOT EXISTS web_source_chunks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		source_id TEXT NOT NULL,
		user_id TEXT NOT NULL,
		chunk_index INTEGER NOT NULL,
		chunk_text TEXT NOT NULL,
		token_count INTEGER NOT NULL DEFAULT 0,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(source_id) REFERENCES web_sources(source_id)
	);

	CREATE UNIQUE INDEX IF NOT EXISTS idx_web_source_chunks_source_chunk
	ON web_source_chunks(source_id, chunk_index);

	CREATE INDEX IF NOT EXISTS idx_web_source_chunks_user_source
	ON web_source_chunks(user_id, source_id, chunk_index);

	CREATE VIRTUAL TABLE IF NOT EXISTS web_source_chunks_fts
	USING fts5(
		chunk_text,
		source_id UNINDEXED,
		user_id UNINDEXED,
		chunk_index UNINDEXED,
		tokenize = 'unicode61'
	);

	CREATE TABLE IF NOT EXISTS web_chunk_embeddings (
		chunk_id INTEGER PRIMARY KEY,
		embedding_model TEXT NOT NULL DEFAULT '',
		embedding_dim INTEGER NOT NULL DEFAULT 0,
		embedding_blob BLOB,
		embedding_json TEXT NOT NULL DEFAULT '',
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(chunk_id) REFERENCES web_source_chunks(id)
	);

	CREATE TABLE IF NOT EXISTS accounts (
		id TEXT PRIMARY KEY,
		password_hash TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'user',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_accounts_role ON accounts(role);

	CREATE TABLE IF NOT EXISTS user_settings (
		account_id TEXT PRIMARY KEY,
		settings_json TEXT NOT NULL DEFAULT '{}',
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(account_id) REFERENCES accounts(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS auth_sessions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id TEXT NOT NULL,
		token_hash TEXT NOT NULL UNIQUE,
		remember_me INTEGER NOT NULL DEFAULT 0,
		user_agent TEXT NOT NULL DEFAULT '',
		client_addr TEXT NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		last_used_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		expires_at DATETIME NOT NULL
	);

	CREATE INDEX IF NOT EXISTS idx_auth_sessions_user_id ON auth_sessions(user_id);
	CREATE INDEX IF NOT EXISTS idx_auth_sessions_expires_at ON auth_sessions(expires_at);

	CREATE TABLE IF NOT EXISTS chat_sessions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id TEXT NOT NULL,
		session_key TEXT NOT NULL DEFAULT 'default',
		title TEXT NOT NULL DEFAULT '',
		title_source TEXT NOT NULL DEFAULT 'auto_pending',
		auto_title_failures INTEGER NOT NULL DEFAULT 0,
		pinned INTEGER NOT NULL DEFAULT 0,
		pinned_at DATETIME,
		archived INTEGER NOT NULL DEFAULT 0,
		deleted_at DATETIME,
		version INTEGER NOT NULL DEFAULT 1,
		last_message_preview TEXT NOT NULL DEFAULT '',
		last_message_at DATETIME,
		message_count INTEGER NOT NULL DEFAULT 0,
		status TEXT NOT NULL DEFAULT 'idle',
		llm_mode TEXT NOT NULL DEFAULT 'standard',
		model_id TEXT NOT NULL DEFAULT '',
		current_job_id INTEGER,
		last_response_id TEXT NOT NULL DEFAULT '',
		summary_text TEXT NOT NULL DEFAULT '',
		turn_count INTEGER NOT NULL DEFAULT 0,
		estimated_chars INTEGER NOT NULL DEFAULT 0,
		last_input_tokens INTEGER NOT NULL DEFAULT 0,
		last_output_tokens INTEGER NOT NULL DEFAULT 0,
		peak_input_tokens INTEGER NOT NULL DEFAULT 0,
		token_budget INTEGER NOT NULL DEFAULT 0,
		risk_score REAL NOT NULL DEFAULT 0,
		risk_level TEXT NOT NULL DEFAULT 'low',
		last_reset_reason TEXT NOT NULL DEFAULT '',
		ui_state_json TEXT NOT NULL DEFAULT '{}',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		cleared_at DATETIME
	);

	CREATE UNIQUE INDEX IF NOT EXISTS idx_chat_sessions_user_key
	ON chat_sessions(user_id, session_key);

	CREATE INDEX IF NOT EXISTS idx_chat_sessions_user_updated
	ON chat_sessions(user_id, updated_at DESC);

	CREATE INDEX IF NOT EXISTS idx_chat_sessions_current_job
	ON chat_sessions(current_job_id);

	CREATE VIRTUAL TABLE IF NOT EXISTS chat_sessions_fts
	USING fts5(
		title,
		body_text,
		session_id UNINDEXED,
		user_id UNINDEXED,
		tokenize = 'unicode61'
	);

	CREATE TABLE IF NOT EXISTS chat_attachments (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		session_id INTEGER NOT NULL,
		turn_id TEXT NOT NULL DEFAULT '',
		mime_type TEXT NOT NULL DEFAULT 'application/octet-stream',
		file_name TEXT NOT NULL DEFAULT '',
		byte_size INTEGER NOT NULL DEFAULT 0,
		width INTEGER NOT NULL DEFAULT 0,
		height INTEGER NOT NULL DEFAULT 0,
		rel_path TEXT NOT NULL,
		sha256 TEXT NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(session_id) REFERENCES chat_sessions(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_chat_attachments_user_session
	ON chat_attachments(user_id, session_id, created_at ASC);

	CREATE INDEX IF NOT EXISTS idx_chat_attachments_sha256
	ON chat_attachments(user_id, sha256);

	CREATE TABLE IF NOT EXISTS chat_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id INTEGER NOT NULL,
		user_id TEXT NOT NULL,
		event_seq INTEGER NOT NULL,
		role TEXT NOT NULL DEFAULT '',
		event_type TEXT NOT NULL,
		message_id TEXT NOT NULL DEFAULT '',
		turn_id TEXT NOT NULL DEFAULT '',
		payload_json TEXT NOT NULL DEFAULT '{}',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(session_id) REFERENCES chat_sessions(id)
	);

	CREATE UNIQUE INDEX IF NOT EXISTS idx_chat_events_session_seq
	ON chat_events(session_id, event_seq);

	CREATE INDEX IF NOT EXISTS idx_chat_events_user_created
	ON chat_events(user_id, created_at DESC);

	CREATE INDEX IF NOT EXISTS idx_chat_events_session_created
	ON chat_events(session_id, created_at ASC);

	CREATE TABLE IF NOT EXISTS saved_turns (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id TEXT NOT NULL,
		title TEXT NOT NULL,
		title_source TEXT NOT NULL DEFAULT 'fallback',
		auto_title_failures INTEGER NOT NULL DEFAULT 0,
		prompt_text TEXT NOT NULL,
		response_text TEXT NOT NULL,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_saved_turns_user_created
	ON saved_turns(user_id, created_at DESC);

	CREATE INDEX IF NOT EXISTS idx_saved_turns_user_title_source
	ON saved_turns(user_id, title_source, created_at DESC);

	CREATE TABLE IF NOT EXISTS saved_turn_chunks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		saved_turn_id INTEGER NOT NULL,
		user_id TEXT NOT NULL,
		chunk_index INTEGER NOT NULL,
		chunk_text TEXT NOT NULL,
		hit_count INTEGER NOT NULL DEFAULT 0,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(saved_turn_id) REFERENCES saved_turns(id)
	);

	CREATE INDEX IF NOT EXISTS idx_saved_turn_chunks_turn_id
	ON saved_turn_chunks(saved_turn_id, chunk_index);

	CREATE INDEX IF NOT EXISTS idx_saved_turn_chunks_user_id
	ON saved_turn_chunks(user_id, created_at DESC);

	CREATE VIRTUAL TABLE IF NOT EXISTS saved_turn_chunks_fts
	USING fts5(
		chunk_text,
		saved_turn_id UNINDEXED,
		user_id UNINDEXED,
		chunk_index UNINDEXED,
		tokenize = 'unicode61'
	);

	CREATE TABLE IF NOT EXISTS saved_turn_chunk_embeddings (
		chunk_id INTEGER PRIMARY KEY,
		embedding_model TEXT NOT NULL DEFAULT '',
		embedding_dim INTEGER NOT NULL DEFAULT 0,
		embedding_blob BLOB,
		embedding_json TEXT NOT NULL DEFAULT '',
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(chunk_id) REFERENCES saved_turn_chunks(id)
	);

	CREATE TABLE IF NOT EXISTS background_chat_jobs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id TEXT NOT NULL,
		job_type TEXT NOT NULL DEFAULT 'chat',
		status TEXT NOT NULL DEFAULT 'queued',
		llm_mode TEXT NOT NULL DEFAULT 'standard',
		model_id TEXT NOT NULL DEFAULT '',
		request_payload_json TEXT NOT NULL DEFAULT '{}',
		stream_state_json TEXT NOT NULL DEFAULT '{}',
		partial_text TEXT NOT NULL DEFAULT '',
		final_text TEXT NOT NULL DEFAULT '',
		error_text TEXT NOT NULL DEFAULT '',
		timeout_seconds INTEGER NOT NULL DEFAULT 300,
		started_at DATETIME,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		completed_at DATETIME
	);

	CREATE INDEX IF NOT EXISTS idx_background_chat_jobs_user_status
	ON background_chat_jobs(user_id, status, updated_at DESC);

	CREATE INDEX IF NOT EXISTS idx_background_chat_jobs_status_updated
	ON background_chat_jobs(status, updated_at DESC);

	CREATE TABLE IF NOT EXISTS user_profile_facts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id TEXT NOT NULL,
		fact_key TEXT NOT NULL,
		fact_value TEXT NOT NULL,
		category TEXT NOT NULL DEFAULT 'general',
		source TEXT NOT NULL DEFAULT 'llm',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE UNIQUE INDEX IF NOT EXISTS idx_user_profile_facts_user_key
	ON user_profile_facts(user_id, fact_key);

	CREATE INDEX IF NOT EXISTS idx_user_profile_facts_user_category
	ON user_profile_facts(user_id, category);

	CREATE TABLE IF NOT EXISTS app_meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS llm_incidents (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		model_id TEXT NOT NULL DEFAULT '',
		model_family TEXT NOT NULL DEFAULT 'other',
		llm_mode TEXT NOT NULL DEFAULT 'standard',
		scope TEXT NOT NULL,
		failure_kind TEXT NOT NULL,
		recovery_strategy TEXT NOT NULL DEFAULT 'none',
		recovered INTEGER NOT NULL DEFAULT 0,
		http_status INTEGER NOT NULL DEFAULT 0,
		error_detail TEXT NOT NULL DEFAULT '',
		raw_snippet TEXT NOT NULL DEFAULT '',
		elapsed_ms INTEGER NOT NULL DEFAULT 0,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_llm_incidents_model_created
	ON llm_incidents(model_id, created_at DESC);

	CREATE INDEX IF NOT EXISTS idx_llm_incidents_family_kind
	ON llm_incidents(model_family, scope, failure_kind);
	CREATE TABLE IF NOT EXISTS stt_transcripts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id TEXT NOT NULL,
		session_id TEXT NOT NULL DEFAULT '',
		segment_id TEXT NOT NULL DEFAULT '',
		started_at TEXT NOT NULL,
		ended_at TEXT NOT NULL,
		text TEXT NOT NULL,
		trigger_word TEXT NOT NULL DEFAULT '',
		triggered INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX IF NOT EXISTS stt_transcripts_user_time ON stt_transcripts(user_id,started_at);
	CREATE UNIQUE INDEX IF NOT EXISTS stt_transcripts_segment ON stt_transcripts(user_id,segment_id) WHERE segment_id != '';
	`
	_, err := db.Exec(query)
	if err == nil {
		_, err = db.Exec(hintEventSchema)
	}
	if err != nil {
		return fmt.Errorf("failed to create schema: %w", err)
	}

	if err := migrateMemoriesSchema(); err != nil {
		return err
	}
	if err := migrateMemoryRetentionSchema(); err != nil {
		return err
	}
	if err := dropDeprecatedLastSessionsTable(); err != nil {
		return err
	}
	if err := dropDeprecatedProceduralMemoryTables(); err != nil {
		return err
	}
	if err := migrateChatSessionsSchema(); err != nil {
		return err
	}
	if err := migrateSavedTurnsSchema(); err != nil {
		return err
	}
	if err := ensureFTSIndexVersion(); err != nil {
		return err
	}
	if err := migrateRetrievalStorage(); err != nil {
		return err
	}
	if err := runRetentionMaintenance(time.Now().UTC()); err != nil {
		log.Printf("[DB] retention maintenance warning: %v", err)
	}

	log.Println("[DB] Schema initialized successfully.")
	return nil
}

func ensureFTSIndexVersion() error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	var version string
	err := db.QueryRow(`SELECT value FROM app_meta WHERE key = 'fts_index_version'`).Scan(&version)
	switch {
	case err == nil && version == ftsIndexVersion:
		return nil
	case err != nil && err != sql.ErrNoRows:
		return fmt.Errorf("failed to inspect fts index version: %w", err)
	}

	if err := rebuildAllFTSIndexes(); err != nil {
		return err
	}
	if _, err := db.Exec(`
		INSERT INTO app_meta(key, value)
		VALUES('fts_index_version', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, ftsIndexVersion); err != nil {
		return fmt.Errorf("failed to persist fts index version: %w", err)
	}
	return nil
}

func rebuildAllFTSIndexes() error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin fts rebuild: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	if err = rebuildMemoryChunkFTS(tx); err != nil {
		return err
	}
	if err = rebuildSavedTurnChunkFTS(tx); err != nil {
		return err
	}
	if err = rebuildWebSourceChunkFTS(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit fts rebuild: %w", err)
	}

	log.Printf("[DB] Rebuilt FTS indexes with version %s", ftsIndexVersion)
	return nil
}

func rebuildMemoryChunkFTS(tx *sql.Tx) error {
	rows, err := tx.Query(`
		SELECT id, chunk_text, memory_id, user_id, chunk_index
		FROM memory_chunks
		ORDER BY id ASC
	`)
	if err != nil {
		return fmt.Errorf("failed to query memory chunks for fts rebuild: %w", err)
	}
	defer rows.Close()

	type row struct {
		id         int64
		chunkText  string
		memoryID   int64
		userID     string
		chunkIndex int
	}

	var items []row
	for rows.Next() {
		var item row
		if err := rows.Scan(&item.id, &item.chunkText, &item.memoryID, &item.userID, &item.chunkIndex); err != nil {
			return fmt.Errorf("failed to scan memory chunk for fts rebuild: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to iterate memory chunks for fts rebuild: %w", err)
	}

	if _, err := tx.Exec(`DELETE FROM memory_chunks_fts`); err != nil {
		return fmt.Errorf("failed to clear memory chunk fts rows: %w", err)
	}
	stmt, err := tx.Prepare(`
		INSERT INTO memory_chunks_fts(rowid, chunk_text, memory_id, user_id, chunk_index)
		VALUES (?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("failed to prepare memory chunk fts rebuild insert: %w", err)
	}
	defer stmt.Close()

	for _, item := range items {
		if _, err := stmt.Exec(item.id, buildFTSIndexedText(item.chunkText), item.memoryID, item.userID, item.chunkIndex); err != nil {
			return fmt.Errorf("failed to rebuild memory chunk fts row %d: %w", item.id, err)
		}
	}
	return nil
}

func rebuildSavedTurnChunkFTS(tx *sql.Tx) error {
	rows, err := tx.Query(`
		SELECT id, chunk_text, saved_turn_id, user_id, chunk_index
		FROM saved_turn_chunks
		ORDER BY id ASC
	`)
	if err != nil {
		return fmt.Errorf("failed to query saved turn chunks for fts rebuild: %w", err)
	}
	defer rows.Close()

	type row struct {
		id          int64
		chunkText   string
		savedTurnID int64
		userID      string
		chunkIndex  int
	}

	var items []row
	for rows.Next() {
		var item row
		if err := rows.Scan(&item.id, &item.chunkText, &item.savedTurnID, &item.userID, &item.chunkIndex); err != nil {
			return fmt.Errorf("failed to scan saved turn chunk for fts rebuild: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to iterate saved turn chunks for fts rebuild: %w", err)
	}

	if _, err := tx.Exec(`DELETE FROM saved_turn_chunks_fts`); err != nil {
		return fmt.Errorf("failed to clear saved turn chunk fts rows: %w", err)
	}
	stmt, err := tx.Prepare(`
		INSERT INTO saved_turn_chunks_fts(rowid, chunk_text, saved_turn_id, user_id, chunk_index)
		VALUES (?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("failed to prepare saved turn chunk fts rebuild insert: %w", err)
	}
	defer stmt.Close()

	for _, item := range items {
		if _, err := stmt.Exec(item.id, buildFTSIndexedText(item.chunkText), item.savedTurnID, item.userID, item.chunkIndex); err != nil {
			return fmt.Errorf("failed to rebuild saved turn chunk fts row %d: %w", item.id, err)
		}
	}
	return nil
}

func rebuildWebSourceChunkFTS(tx *sql.Tx) error {
	rows, err := tx.Query(`
		SELECT id, chunk_text, source_id, user_id, chunk_index
		FROM web_source_chunks
		ORDER BY id ASC
	`)
	if err != nil {
		return fmt.Errorf("failed to query web source chunks for fts rebuild: %w", err)
	}
	defer rows.Close()

	type row struct {
		id         int64
		chunkText  string
		sourceID   string
		userID     string
		chunkIndex int
	}

	var items []row
	for rows.Next() {
		var item row
		if err := rows.Scan(&item.id, &item.chunkText, &item.sourceID, &item.userID, &item.chunkIndex); err != nil {
			return fmt.Errorf("failed to scan web source chunk for fts rebuild: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to iterate web source chunks for fts rebuild: %w", err)
	}

	if _, err := tx.Exec(`DELETE FROM web_source_chunks_fts`); err != nil {
		return fmt.Errorf("failed to clear web source chunk fts rows: %w", err)
	}
	stmt, err := tx.Prepare(`
		INSERT INTO web_source_chunks_fts(rowid, chunk_text, source_id, user_id, chunk_index)
		VALUES (?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("failed to prepare web source chunk fts rebuild insert: %w", err)
	}
	defer stmt.Close()

	for _, item := range items {
		if _, err := stmt.Exec(item.id, buildFTSIndexedText(item.chunkText), item.sourceID, item.userID, item.chunkIndex); err != nil {
			return fmt.Errorf("failed to rebuild web source chunk fts row %d: %w", item.id, err)
		}
	}
	return nil
}

func migrateSavedTurnsSchema() error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	rows, err := db.Query(`PRAGMA table_info(saved_turns)`)
	if err != nil {
		return fmt.Errorf("failed to inspect saved_turns schema: %w", err)
	}
	defer rows.Close()

	hasAutoTitleFailures := false
	for rows.Next() {
		var cid int
		var name string
		var colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return fmt.Errorf("failed to scan saved_turns schema: %w", err)
		}
		if name == "auto_title_failures" {
			hasAutoTitleFailures = true
		}
	}

	if hasAutoTitleFailures {
		return nil
	}

	if _, err := db.Exec(`ALTER TABLE saved_turns ADD COLUMN auto_title_failures INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("failed to add auto_title_failures to saved_turns: %w", err)
	}
	if _, err := db.Exec(`UPDATE saved_turns SET auto_title_failures = 0 WHERE auto_title_failures IS NULL`); err != nil {
		return fmt.Errorf("failed to backfill auto_title_failures: %w", err)
	}
	return nil
}

func migrateChatSessionsSchema() error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	rows, err := db.Query(`PRAGMA table_info(chat_sessions)`)
	if err != nil {
		return fmt.Errorf("failed to inspect chat_sessions schema: %w", err)
	}

	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name string
		var colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return fmt.Errorf("failed to scan chat_sessions schema: %w", err)
		}
		cols[name] = true
	}
	rows.Close()

	additions := []struct {
		name string
		ddl  string
	}{
		{"ui_state_json", `ALTER TABLE chat_sessions ADD COLUMN ui_state_json TEXT NOT NULL DEFAULT '{}'`},
		{"title", `ALTER TABLE chat_sessions ADD COLUMN title TEXT NOT NULL DEFAULT ''`},
		{"title_source", `ALTER TABLE chat_sessions ADD COLUMN title_source TEXT NOT NULL DEFAULT 'auto_pending'`},
		{"auto_title_failures", `ALTER TABLE chat_sessions ADD COLUMN auto_title_failures INTEGER NOT NULL DEFAULT 0`},
		{"pinned", `ALTER TABLE chat_sessions ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0`},
		{"pinned_at", `ALTER TABLE chat_sessions ADD COLUMN pinned_at DATETIME`},
		{"archived", `ALTER TABLE chat_sessions ADD COLUMN archived INTEGER NOT NULL DEFAULT 0`},
		{"deleted_at", `ALTER TABLE chat_sessions ADD COLUMN deleted_at DATETIME`},
		{"version", `ALTER TABLE chat_sessions ADD COLUMN version INTEGER NOT NULL DEFAULT 1`},
		{"last_message_preview", `ALTER TABLE chat_sessions ADD COLUMN last_message_preview TEXT NOT NULL DEFAULT ''`},
		{"last_message_at", `ALTER TABLE chat_sessions ADD COLUMN last_message_at DATETIME`},
		{"message_count", `ALTER TABLE chat_sessions ADD COLUMN message_count INTEGER NOT NULL DEFAULT 0`},
	}

	for _, col := range additions {
		if cols[col.name] {
			continue
		}
		if _, err := db.Exec(col.ddl); err != nil {
			return fmt.Errorf("failed to add %s to chat_sessions: %w", col.name, err)
		}
	}

	if _, err := db.Exec(`UPDATE chat_sessions SET ui_state_json = '{}' WHERE TRIM(COALESCE(ui_state_json, '')) = ''`); err != nil {
		return fmt.Errorf("failed to backfill ui_state_json: %w", err)
	}
	if _, err := db.Exec(`UPDATE chat_sessions SET version = 1 WHERE version IS NULL OR version < 1`); err != nil {
		return fmt.Errorf("failed to backfill chat_sessions version: %w", err)
	}

	if _, err := db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_chat_sessions_sidebar
		ON chat_sessions(user_id, deleted_at, archived, pinned DESC, COALESCE(last_message_at, updated_at) DESC)
	`); err != nil {
		return fmt.Errorf("failed to create idx_chat_sessions_sidebar: %w", err)
	}

	// Lossless backfill for existing sessions (e.g. legacy session_key='default')
	// so titles, previews, message counts, and FTS index are populated.
	return backfillChatSessionsMetadataAndFTS()
}

type chatSessionSnapshotMeta struct {
	FirstUserText string
	LastPreview   string
	MessageCount  int
	BodyText      string
}

func extractChatSessionSnapshotMeta(uiStateJSON string) chatSessionSnapshotMeta {
	raw := strings.TrimSpace(uiStateJSON)
	if raw == "" || raw == "{}" {
		return chatSessionSnapshotMeta{}
	}
	var parsed struct {
		Turns []struct {
			UserContent      string `json:"user_content"`
			AssistantContent string `json:"assistant_content"`
		} `json:"turns"`
		Messages []struct {
			UserContent      string `json:"user_content"`
			AssistantContent string `json:"assistant_content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return chatSessionSnapshotMeta{}
	}
	var meta chatSessionSnapshotMeta
	var bodyParts []string
	appendTurn := func(userText, assistantText string) {
		u := strings.TrimSpace(userText)
		a := strings.TrimSpace(assistantText)
		if u == "" && a == "" {
			return
		}
		if u != "" {
			if meta.FirstUserText == "" {
				meta.FirstUserText = u
			}
			meta.MessageCount++
			meta.LastPreview = compactSessionPreview(u, 160)
			bodyParts = append(bodyParts, u)
		}
		if a != "" {
			meta.MessageCount++
			meta.LastPreview = compactSessionPreview(a, 160)
			bodyParts = append(bodyParts, a)
		}
	}
	if len(parsed.Turns) > 0 {
		for _, t := range parsed.Turns {
			appendTurn(t.UserContent, t.AssistantContent)
		}
	} else if len(parsed.Messages) > 0 {
		for _, m := range parsed.Messages {
			appendTurn(m.UserContent, m.AssistantContent)
		}
	}
	meta.BodyText = strings.Join(bodyParts, "\n")
	return meta
}

func compactSessionPreview(text string, maxRunes int) string {
	normalized := strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
	if maxRunes <= 0 {
		return normalized
	}
	runes := []rune(normalized)
	if len(runes) <= maxRunes {
		return normalized
	}
	return strings.TrimSpace(string(runes[:maxRunes])) + "…"
}

func buildChatSessionFallbackTitle(firstUserText string) string {
	normalized := strings.Join(strings.Fields(strings.TrimSpace(firstUserText)), " ")
	if normalized == "" {
		return ""
	}
	runes := []rune(normalized)
	if len(runes) <= 42 {
		return normalized
	}
	return strings.TrimSpace(string(runes[:42])) + "…"
}

func upsertChatSessionFTSTx(tx *sql.Tx, sessionID int64, userID, title, bodyText string) error {
	if _, err := tx.Exec(`DELETE FROM chat_sessions_fts WHERE session_id = ?`, sessionID); err != nil {
		return fmt.Errorf("failed to delete old chat_sessions_fts row: %w", err)
	}
	if strings.TrimSpace(title) == "" && strings.TrimSpace(bodyText) == "" {
		return nil
	}
	if _, err := tx.Exec(`
		INSERT INTO chat_sessions_fts(title, body_text, session_id, user_id)
		VALUES (?, ?, ?, ?)
	`, buildFTSIndexedText(title), buildFTSIndexedText(bodyText), sessionID, strings.TrimSpace(userID)); err != nil {
		return fmt.Errorf("failed to insert chat_sessions_fts row: %w", err)
	}
	return nil
}

func backfillChatSessionsMetadataAndFTS() error {
	rows, err := db.Query(`
		SELECT id, user_id, title, title_source, ui_state_json, last_message_preview, message_count, updated_at, last_message_at, deleted_at
		FROM chat_sessions
	`)
	if err != nil {
		return fmt.Errorf("failed to query chat_sessions for backfill: %w", err)
	}

	type item struct {
		id            int64
		userID        string
		title         string
		titleSource   string
		uiStateJSON   string
		preview       string
		messageCount  int
		updatedAt     time.Time
		lastMessageAt sql.NullTime
		deletedAt     sql.NullTime
	}
	var list []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.userID, &it.title, &it.titleSource, &it.uiStateJSON, &it.preview, &it.messageCount, &it.updatedAt, &it.lastMessageAt, &it.deletedAt); err != nil {
			rows.Close()
			return fmt.Errorf("failed to scan chat_sessions backfill row: %w", err)
		}
		list = append(list, it)
	}
	rows.Close()
	if len(list) == 0 {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin chat_sessions backfill tx: %w", err)
	}
	defer tx.Rollback()

	for _, it := range list {
		meta := extractChatSessionSnapshotMeta(it.uiStateJSON)
		title := strings.TrimSpace(it.title)
		titleSource := strings.TrimSpace(it.titleSource)
		if titleSource == "" {
			titleSource = "auto_pending"
		}
		needsUpdate := false
		if title == "" && meta.FirstUserText != "" {
			title = buildChatSessionFallbackTitle(meta.FirstUserText)
			if titleSource == "auto_pending" {
				titleSource = "fallback"
			}
			needsUpdate = true
		}
		preview := it.preview
		if strings.TrimSpace(preview) == "" && meta.LastPreview != "" {
			preview = meta.LastPreview
			needsUpdate = true
		}
		msgCount := it.messageCount
		if msgCount == 0 && meta.MessageCount > 0 {
			msgCount = meta.MessageCount
			needsUpdate = true
		}
		lastMsgAt := it.lastMessageAt
		if !lastMsgAt.Valid && msgCount > 0 && !it.updatedAt.IsZero() {
			lastMsgAt = sql.NullTime{Time: it.updatedAt.UTC(), Valid: true}
			needsUpdate = true
		}
		if needsUpdate {
			if _, err := tx.Exec(`
				UPDATE chat_sessions
				SET title = ?, title_source = ?, last_message_preview = ?, message_count = ?, last_message_at = ?
				WHERE id = ?
			`, title, titleSource, preview, msgCount, nullTimeValue(lastMsgAt), it.id); err != nil {
				return fmt.Errorf("failed to backfill chat_session %d: %w", it.id, err)
			}
		}
		var ftsCount int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM chat_sessions_fts WHERE session_id = ?`, it.id).Scan(&ftsCount)
		if ftsCount == 0 && !it.deletedAt.Valid && (title != "" || meta.BodyText != "") {
			if err := upsertChatSessionFTSTx(tx, it.id, it.userID, title, meta.BodyText); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit chat_sessions backfill: %w", err)
	}
	return nil
}

func migrateMemoriesSchema() error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	rows, err := db.Query(`PRAGMA table_info(memories)`)
	if err != nil {
		return fmt.Errorf("failed to inspect memories schema: %w", err)
	}
	defer rows.Close()

	hasSummary := false
	hasKeywords := false
	hasMemoryType := false

	for rows.Next() {
		var cid int
		var name string
		var colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return fmt.Errorf("failed to scan memories schema: %w", err)
		}
		switch name {
		case "summary":
			hasSummary = true
		case "keywords":
			hasKeywords = true
		case "memory_type":
			hasMemoryType = true
		}
	}

	if !hasSummary && !hasKeywords && hasMemoryType {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to start memories migration: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	if _, err = tx.Exec(`
		CREATE TABLE IF NOT EXISTS memories_new (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id TEXT NOT NULL,
			full_text TEXT NOT NULL,
			hit_count INTEGER DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			memory_type TEXT DEFAULT 'raw_interaction'
		)`); err != nil {
		return fmt.Errorf("failed to create migrated memories table: %w", err)
	}

	if hasMemoryType {
		_, err = tx.Exec(`
			INSERT INTO memories_new (id, user_id, full_text, hit_count, created_at, memory_type)
			SELECT id, user_id, full_text, COALESCE(hit_count, 0), created_at, COALESCE(memory_type, 'raw_interaction')
			FROM memories`)
	} else {
		_, err = tx.Exec(`
			INSERT INTO memories_new (id, user_id, full_text, hit_count, created_at, memory_type)
			SELECT id, user_id, full_text, COALESCE(hit_count, 0), created_at, 'raw_interaction'
			FROM memories`)
	}
	if err != nil {
		return fmt.Errorf("failed to copy memories into migrated table: %w", err)
	}

	if _, err = tx.Exec(`DROP TABLE memories`); err != nil {
		return fmt.Errorf("failed to drop old memories table: %w", err)
	}
	if _, err = tx.Exec(`ALTER TABLE memories_new RENAME TO memories`); err != nil {
		return fmt.Errorf("failed to rename migrated memories table: %w", err)
	}
	if _, err = tx.Exec(`CREATE INDEX IF NOT EXISTS idx_memories_user_id ON memories(user_id)`); err != nil {
		return fmt.Errorf("failed to recreate idx_memories_user_id: %w", err)
	}
	if _, err = tx.Exec(`CREATE INDEX IF NOT EXISTS idx_memories_user_type ON memories(user_id, memory_type)`); err != nil {
		return fmt.Errorf("failed to recreate idx_memories_user_type: %w", err)
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit memories migration: %w", err)
	}
	return nil
}

func migrateMemoryRetentionSchema() error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	rows, err := db.Query(`PRAGMA table_info(memories)`)
	if err != nil {
		return fmt.Errorf("failed to inspect memories retention schema: %w", err)
	}
	defer rows.Close()

	hasLastAccessed := false
	hasImportance := false
	hasPinned := false
	hasTier := false

	for rows.Next() {
		var cid int
		var name string
		var colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return fmt.Errorf("failed to scan memories retention schema: %w", err)
		}
		switch name {
		case "last_accessed_at":
			hasLastAccessed = true
		case "importance_score":
			hasImportance = true
		case "pinned":
			hasPinned = true
		case "memory_tier":
			hasTier = true
		}
	}

	if !hasLastAccessed {
		if _, err := db.Exec(`ALTER TABLE memories ADD COLUMN last_accessed_at DATETIME`); err != nil {
			return fmt.Errorf("failed to add last_accessed_at to memories: %w", err)
		}
	}
	if !hasImportance {
		if _, err := db.Exec(`ALTER TABLE memories ADD COLUMN importance_score REAL`); err != nil {
			return fmt.Errorf("failed to add importance_score to memories: %w", err)
		}
	}
	if !hasPinned {
		if _, err := db.Exec(`ALTER TABLE memories ADD COLUMN pinned INTEGER`); err != nil {
			return fmt.Errorf("failed to add pinned to memories: %w", err)
		}
	}
	if !hasTier {
		if _, err := db.Exec(`ALTER TABLE memories ADD COLUMN memory_tier TEXT`); err != nil {
			return fmt.Errorf("failed to add memory_tier to memories: %w", err)
		}
	}

	rows, err = db.Query(`
		SELECT id, full_text, memory_type, created_at
		FROM memories`)
	if err != nil {
		return fmt.Errorf("failed to list memories for retention backfill: %w", err)
	}
	defer rows.Close()

	type backfillRow struct {
		ID         int64
		FullText   string
		MemoryType string
		CreatedAt  time.Time
	}
	var items []backfillRow
	for rows.Next() {
		var item backfillRow
		if err := rows.Scan(&item.ID, &item.FullText, &item.MemoryType, &item.CreatedAt); err != nil {
			return fmt.Errorf("failed to scan memory retention backfill row: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, item := range items {
		tier, importance, pinned := classifyMemoryRetention(item.FullText, item.MemoryType)
		if _, err := db.Exec(`
			UPDATE memories
			SET last_accessed_at = COALESCE(last_accessed_at, created_at, ?),
			    importance_score = ?,
			    pinned = CASE WHEN pinned != 0 THEN pinned ELSE ? END,
			    memory_tier = ?
			WHERE id = ?`,
			item.CreatedAt.UTC(), importance, boolToInt(pinned), tier, item.ID,
		); err != nil {
			return fmt.Errorf("failed to backfill memory retention fields: %w", err)
		}
	}

	return nil
}

func ensureMemoryRetentionSchema() error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	memoryRetentionSchemaMu.Lock()
	defer memoryRetentionSchemaMu.Unlock()

	if memoryRetentionSchemaChecked {
		return nil
	}
	if err := migrateMemoryRetentionSchema(); err != nil {
		return err
	}
	memoryRetentionSchemaChecked = true
	return nil
}

func classifyMemoryRetention(fullText, memoryType string) (tier string, importance float64, pinned bool) {
	text := strings.ToLower(strings.TrimSpace(fullText))
	memType := strings.ToLower(strings.TrimSpace(memoryType))
	if strings.Contains(text, "내 이름") || strings.Contains(text, "제 이름") || strings.Contains(text, "my name") || strings.Contains(text, "call me") {
		return memoryTierCore, 0.95, false
	}
	if strings.Contains(text, "prefer") || strings.Contains(text, "preference") || strings.Contains(text, "선호") || strings.Contains(text, "좋아") || strings.Contains(text, "싫어") {
		return memoryTierCore, 0.85, false
	}
	if strings.Contains(text, "project") || strings.Contains(text, "repository") || strings.Contains(text, "repo") || strings.Contains(text, "프로젝트") || strings.Contains(text, "github") {
		return memoryTierWorking, 0.65, false
	}
	if memType == "raw_interaction" {
		return memoryTierEphemeral, 0.25, false
	}
	return memoryTierWorking, 0.45, false
}

func runRetentionMaintenance(now time.Time) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	if err := pruneExpiredAuthSessions(now); err != nil {
		return err
	}
	if err := pruneOldBackgroundJobs(now); err != nil {
		return err
	}
	if err := pruneOldChatEvents(now); err != nil {
		return err
	}
	if err := PruneSoftDeletedChatSessions(now); err != nil {
		return err
	}
	if err := pruneAgedMemories(now); err != nil {
		return err
	}
	return nil
}

// RunRetentionMaintenance executes the SQLite retention cleanup pass using the current UTC time.
func RunRetentionMaintenance() error {
	return runRetentionMaintenance(time.Now().UTC())
}

func dropDeprecatedProceduralMemoryTables() error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	statements := []string{
		`DROP TABLE IF EXISTS procedure_recipes`,
		`DROP TABLE IF EXISTS request_intent_stats`,
		`DROP TABLE IF EXISTS request_executions`,
		`DROP TABLE IF EXISTS request_patterns`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return fmt.Errorf("failed to remove deprecated procedural memory tables: %w", err)
		}
	}
	return nil
}

func dropDeprecatedLastSessionsTable() error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	if _, err := db.Exec(`DROP TABLE IF EXISTS last_sessions`); err != nil {
		return fmt.Errorf("failed to remove deprecated last_sessions table: %w", err)
	}
	return nil
}

func pruneExpiredAuthSessions(now time.Time) error {
	_, err := db.Exec(`DELETE FROM auth_sessions WHERE expires_at <= ?`, now.UTC())
	if err != nil {
		return fmt.Errorf("failed to prune expired auth sessions: %w", err)
	}
	return nil
}

func pruneOldBackgroundJobs(now time.Time) error {
	cutoff := now.AddDate(0, 0, -retentionBackgroundJobsDays).UTC()
	_, err := db.Exec(`
		DELETE FROM background_chat_jobs
		WHERE status IN ('completed', 'failed', 'cancelled')
		  AND updated_at < ?`, cutoff)
	if err != nil {
		return fmt.Errorf("failed to prune old background jobs: %w", err)
	}
	return nil
}

func pruneOldChatEvents(now time.Time) error {
	shortCutoff := now.Add(-time.Duration(retentionChatEventsShortHours) * time.Hour).UTC()
	longCutoff := now.AddDate(0, 0, -retentionChatEventsLongDays).UTC()
	_, err := db.Exec(`
		DELETE FROM chat_events
		WHERE (event_type IN ('message.delta', 'reasoning.start', 'reasoning.delta', 'reasoning.end', 'message.end') AND created_at < ?)
		   OR (event_type NOT IN ('message.delta', 'reasoning.start', 'reasoning.delta', 'reasoning.end', 'message.end') AND created_at < ?)
	`, shortCutoff, longCutoff)
	if err != nil {
		return fmt.Errorf("failed to prune old chat events: %w", err)
	}
	return nil
}

func pruneAgedMemories(now time.Time) error {
	rows, err := db.Query(`
		SELECT id, user_id, full_text, hit_count, created_at, memory_type,
		       COALESCE(last_accessed_at, created_at),
		       COALESCE(importance_score, 0.25),
		       COALESCE(pinned, 0),
		       COALESCE(memory_tier, 'ephemeral')
		FROM memories`)
	if err != nil {
		return fmt.Errorf("failed to query memories for retention pruning: %w", err)
	}
	defer rows.Close()

	var deleteIDs []struct {
		ID     int64
		UserID string
	}
	for rows.Next() {
		var memory MemoryEntry
		var pinned int
		var lastAccessedRaw string
		if err := rows.Scan(
			&memory.ID,
			&memory.UserID,
			&memory.FullText,
			&memory.HitCount,
			&memory.CreatedAt,
			&memory.MemoryType,
			&lastAccessedRaw,
			&memory.ImportanceScore,
			&pinned,
			&memory.MemoryTier,
		); err != nil {
			return fmt.Errorf("failed to scan memory pruning row: %w", err)
		}
		memory.LastAccessedAt = parseSQLiteTime(lastAccessedRaw, memory.CreatedAt)
		memory.Pinned = pinned != 0
		if shouldForgetMemory(memory, now) {
			deleteIDs = append(deleteIDs, struct {
				ID     int64
				UserID string
			}{ID: memory.ID, UserID: memory.UserID})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, item := range deleteIDs {
		if err := DeleteMemory(item.UserID, item.ID); err != nil {
			return err
		}
	}
	return nil
}

func shouldForgetMemory(memory MemoryEntry, now time.Time) bool {
	if memory.Pinned {
		return false
	}

	lastTouched := memory.LastAccessedAt
	if lastTouched.IsZero() {
		lastTouched = memory.CreatedAt
	}
	ageDays := now.Sub(lastTouched).Hours() / 24
	retentionScore := memory.ImportanceScore + math.Min(float64(memory.HitCount), 8)*0.08
	retentionCfg := getMemoryRetentionConfigForUser(memory.UserID)

	switch memory.MemoryTier {
	case memoryTierCore:
		if retentionCfg.CoreDays <= 0 {
			return false
		}
		return ageDays > float64(retentionCfg.CoreDays) && retentionScore < 0.75
	case memoryTierWorking:
		if retentionCfg.WorkingDays <= 0 {
			return false
		}
		return ageDays > float64(retentionCfg.WorkingDays) && retentionScore < 0.65
	default:
		if retentionCfg.EphemeralDays <= 0 {
			return false
		}
		return ageDays > float64(retentionCfg.EphemeralDays) && retentionScore < 0.55
	}
}

func parseSQLiteTime(raw string, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	layouts := []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed
		}
	}
	return fallback
}

type AuthSessionEntry struct {
	ID         int64
	UserID     string
	TokenHash  string
	RememberMe bool
	UserAgent  string
	ClientAddr string
	CreatedAt  time.Time
	LastUsedAt time.Time
	ExpiresAt  time.Time
}

type ChatSessionEntry struct {
	ID                 int64
	UserID             string
	SessionKey         string
	Title              string
	TitleSource        string
	AutoTitleFailures  int
	Pinned             bool
	PinnedAt           sql.NullTime
	Archived           bool
	DeletedAt          sql.NullTime
	Version            int
	LastMessagePreview string
	LastMessageAt      sql.NullTime
	MessageCount       int
	Status             string
	LLMMode            string
	ModelID            string
	CurrentJobID       sql.NullInt64
	LastResponseID     string
	SummaryText        string
	TurnCount          int
	EstimatedChars     int
	LastInputTokens    int
	LastOutputTokens   int
	PeakInputTokens    int
	TokenBudget        int
	RiskScore          float64
	RiskLevel          string
	LastResetReason    string
	UIStateJSON        string
	CreatedAt          time.Time
	UpdatedAt          time.Time
	ClearedAt          sql.NullTime
}

type ChatSessionSummary struct {
	ID                 int64      `json:"id"`
	SessionKey         string     `json:"session_key"`
	Title              string     `json:"title"`
	TitleSource        string     `json:"title_source"`
	AutoTitleFailures  int        `json:"auto_title_failures"`
	Pinned             bool       `json:"pinned"`
	PinnedAt           *time.Time `json:"pinned_at,omitempty"`
	Archived           bool       `json:"archived"`
	DeletedAt          *time.Time `json:"deleted_at,omitempty"`
	Status             string     `json:"status"`
	LLMMode            string     `json:"llm_mode"`
	ModelID            string     `json:"model_id"`
	Version            int        `json:"version"`
	LastMessagePreview string     `json:"last_message_preview"`
	LastMessageAt      *time.Time `json:"last_message_at,omitempty"`
	MessageCount       int        `json:"message_count"`
	Snippet            string     `json:"snippet,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

func (e ChatSessionEntry) ToSummary() ChatSessionSummary {
	s := ChatSessionSummary{
		ID:                 e.ID,
		SessionKey:         e.SessionKey,
		Title:              e.Title,
		TitleSource:        e.TitleSource,
		AutoTitleFailures:  e.AutoTitleFailures,
		Pinned:             e.Pinned,
		Archived:           e.Archived,
		Status:             e.Status,
		LLMMode:            e.LLMMode,
		ModelID:            e.ModelID,
		Version:            e.Version,
		LastMessagePreview: e.LastMessagePreview,
		MessageCount:       e.MessageCount,
		CreatedAt:          e.CreatedAt.UTC(),
		UpdatedAt:          e.UpdatedAt.UTC(),
	}
	if e.PinnedAt.Valid {
		t := e.PinnedAt.Time.UTC()
		s.PinnedAt = &t
	}
	if e.DeletedAt.Valid {
		t := e.DeletedAt.Time.UTC()
		s.DeletedAt = &t
	}
	if e.LastMessageAt.Valid {
		t := e.LastMessageAt.Time.UTC()
		s.LastMessageAt = &t
	}
	return s
}

type ListChatSessionsOptions struct {
	Query    string
	Archived bool
	Limit    int
	Offset   int
}

type ChatSessionPatch struct {
	Title           *string
	TitleSource     *string
	Pinned          *bool
	Archived        *bool
	ExpectedVersion int
}

type ChatAttachmentEntry struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	SessionID int64     `json:"session_id"`
	TurnID    string    `json:"turn_id"`
	MimeType  string    `json:"mime_type"`
	FileName  string    `json:"file_name"`
	ByteSize  int64     `json:"byte_size"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	RelPath   string    `json:"rel_path"`
	SHA256    string    `json:"sha256"`
	CreatedAt time.Time `json:"created_at"`
}

type ChatEventEntry struct {
	ID          int64
	SessionID   int64
	UserID      string
	EventSeq    int
	Role        string
	EventType   string
	MessageID   string
	TurnID      string
	PayloadJSON string
	CreatedAt   time.Time
}

type SavedTurnEntry struct {
	ID                int64     `json:"id"`
	UserID            string    `json:"user_id"`
	Title             string    `json:"title"`
	TitleSource       string    `json:"title_source"`
	AutoTitleFailures int       `json:"auto_title_failures"`
	Processing        bool      `json:"processing,omitempty"`
	PromptText        string    `json:"prompt_text"`
	ResponseText      string    `json:"response_text"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

func InsertAuthSession(userID, tokenHash string, rememberMe bool, userAgent, clientAddr string, expiresAt time.Time) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	query := `
	INSERT INTO auth_sessions (user_id, token_hash, remember_me, user_agent, client_addr, expires_at)
	VALUES (?, ?, ?, ?, ?, ?)`

	_, err := db.Exec(query, userID, tokenHash, boolToInt(rememberMe), userAgent, clientAddr, expiresAt.UTC())
	if err != nil {
		return fmt.Errorf("failed to insert auth session: %w", err)
	}
	return nil
}

func GetAuthSessionByTokenHash(tokenHash string) (AuthSessionEntry, error) {
	var s AuthSessionEntry
	if db == nil {
		return s, fmt.Errorf("database not initialized")
	}

	query := `
	SELECT id, user_id, token_hash, remember_me, user_agent, client_addr, created_at, last_used_at, expires_at
	FROM auth_sessions
	WHERE token_hash = ?`

	var rememberInt int
	err := db.QueryRow(query, tokenHash).Scan(
		&s.ID,
		&s.UserID,
		&s.TokenHash,
		&rememberInt,
		&s.UserAgent,
		&s.ClientAddr,
		&s.CreatedAt,
		&s.LastUsedAt,
		&s.ExpiresAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return s, err
		}
		return s, fmt.Errorf("failed to fetch auth session: %w", err)
	}

	s.RememberMe = rememberInt != 0
	return s, nil
}

func TouchAuthSession(tokenHash string, usedAt time.Time) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	_, err := db.Exec(`UPDATE auth_sessions SET last_used_at = ? WHERE token_hash = ?`, usedAt.UTC(), tokenHash)
	if err != nil {
		return fmt.Errorf("failed to update auth session: %w", err)
	}
	return nil
}

func DeleteAuthSession(tokenHash string) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	_, err := db.Exec(`DELETE FROM auth_sessions WHERE token_hash = ?`, tokenHash)
	if err != nil {
		return fmt.Errorf("failed to delete auth session: %w", err)
	}
	return nil
}

func DeleteAuthSessionsByUser(userID string) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	_, err := db.Exec(`DELETE FROM auth_sessions WHERE user_id = ?`, userID)
	if err != nil {
		return fmt.Errorf("failed to delete user auth sessions: %w", err)
	}
	return nil
}

func DeleteAllAuthSessions() error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	_, err := db.Exec(`DELETE FROM auth_sessions`)
	if err != nil {
		return fmt.Errorf("failed to delete all auth sessions: %w", err)
	}
	return nil
}

func PurgeExpiredAuthSessions(now time.Time) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	_, err := db.Exec(`DELETE FROM auth_sessions WHERE expires_at <= ?`, now.UTC())
	if err != nil {
		return fmt.Errorf("failed to purge expired auth sessions: %w", err)
	}
	return nil
}

const chatSessionSelectColumns = `
	id, user_id, session_key, title, title_source, auto_title_failures,
	pinned, pinned_at, archived, deleted_at, version,
	last_message_preview, last_message_at, message_count,
	status, llm_mode, model_id, current_job_id,
	last_response_id, summary_text, turn_count, estimated_chars,
	last_input_tokens, last_output_tokens, peak_input_tokens, token_budget,
	risk_score, risk_level, last_reset_reason, ui_state_json, created_at, updated_at, cleared_at`

func scanChatSessionRow(scanner interface{ Scan(dest ...interface{}) error }) (ChatSessionEntry, error) {
	var entry ChatSessionEntry
	var pinnedInt int
	var archivedInt int
	err := scanner.Scan(
		&entry.ID,
		&entry.UserID,
		&entry.SessionKey,
		&entry.Title,
		&entry.TitleSource,
		&entry.AutoTitleFailures,
		&pinnedInt,
		&entry.PinnedAt,
		&archivedInt,
		&entry.DeletedAt,
		&entry.Version,
		&entry.LastMessagePreview,
		&entry.LastMessageAt,
		&entry.MessageCount,
		&entry.Status,
		&entry.LLMMode,
		&entry.ModelID,
		&entry.CurrentJobID,
		&entry.LastResponseID,
		&entry.SummaryText,
		&entry.TurnCount,
		&entry.EstimatedChars,
		&entry.LastInputTokens,
		&entry.LastOutputTokens,
		&entry.PeakInputTokens,
		&entry.TokenBudget,
		&entry.RiskScore,
		&entry.RiskLevel,
		&entry.LastResetReason,
		&entry.UIStateJSON,
		&entry.CreatedAt,
		&entry.UpdatedAt,
		&entry.ClearedAt,
	)
	entry.Pinned = pinnedInt != 0
	entry.Archived = archivedInt != 0
	return entry, err
}

func generateChatSessionKey() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("chat_%d", time.Now().UTC().UnixNano())
	}
	return "chat_" + hex.EncodeToString(buf)
}

func UpsertChatSession(entry ChatSessionEntry) (ChatSessionEntry, error) {
	var saved ChatSessionEntry
	if db == nil {
		return saved, fmt.Errorf("database not initialized")
	}

	entry.UserID = strings.TrimSpace(entry.UserID)
	entry.SessionKey = strings.TrimSpace(entry.SessionKey)
	entry.Status = strings.TrimSpace(entry.Status)
	entry.LLMMode = strings.TrimSpace(entry.LLMMode)
	entry.ModelID = strings.TrimSpace(entry.ModelID)
	entry.LastResponseID = strings.TrimSpace(entry.LastResponseID)
	entry.RiskLevel = strings.TrimSpace(entry.RiskLevel)
	entry.LastResetReason = strings.TrimSpace(entry.LastResetReason)
	entry.UIStateJSON = strings.TrimSpace(entry.UIStateJSON)
	if entry.UserID == "" {
		return saved, fmt.Errorf("user id is required")
	}
	if entry.SessionKey == "" {
		entry.SessionKey = "default"
	}
	if entry.Status == "" {
		entry.Status = "idle"
	}
	if entry.LLMMode == "" {
		entry.LLMMode = "standard"
	}
	if entry.RiskLevel == "" {
		entry.RiskLevel = "low"
	}
	if entry.UIStateJSON == "" {
		entry.UIStateJSON = "{}"
	}

	meta := extractChatSessionSnapshotMeta(entry.UIStateJSON)
	now := time.Now().UTC()

	tx, err := db.Begin()
	if err != nil {
		return saved, fmt.Errorf("failed to begin upsert chat session tx: %w", err)
	}
	defer tx.Rollback()

	// Check existing row to preserve user-controlled metadata (title/pin/archive/deleted)
	// when SessionTracker persists runtime streaming updates.
	existing, existingErr := scanChatSessionRow(tx.QueryRow(`SELECT `+chatSessionSelectColumns+` FROM chat_sessions WHERE user_id = ? AND session_key = ?`, entry.UserID, entry.SessionKey))
	hasExisting := existingErr == nil
	if existingErr != nil && !errors.Is(existingErr, sql.ErrNoRows) {
		return saved, fmt.Errorf("failed to inspect existing chat session: %w", existingErr)
	}

	title := strings.TrimSpace(entry.Title)
	titleSource := strings.TrimSpace(entry.TitleSource)
	autoTitleFailures := entry.AutoTitleFailures
	pinned := entry.Pinned
	pinnedAt := entry.PinnedAt
	archived := entry.Archived
	deletedAt := entry.DeletedAt

	if hasExisting {
		if title == "" {
			title = existing.Title
		}
		if titleSource == "" {
			titleSource = existing.TitleSource
		}
		if autoTitleFailures == 0 {
			autoTitleFailures = existing.AutoTitleFailures
		}
		if !entry.Pinned && existing.Pinned {
			pinned = existing.Pinned
			pinnedAt = existing.PinnedAt
		}
		if !entry.Archived && existing.Archived {
			archived = existing.Archived
		}
		if !entry.DeletedAt.Valid && existing.DeletedAt.Valid {
			deletedAt = existing.DeletedAt
		}
	}
	if titleSource == "" {
		titleSource = "auto_pending"
	}
	if title == "" && meta.FirstUserText != "" {
		title = buildChatSessionFallbackTitle(meta.FirstUserText)
		if titleSource == "auto_pending" {
			titleSource = "fallback"
		}
	}

	preview := strings.TrimSpace(entry.LastMessagePreview)
	if meta.LastPreview != "" {
		preview = meta.LastPreview
	} else if hasExisting && preview == "" && entry.UIStateJSON != "{}" {
		preview = existing.LastMessagePreview
	}
	msgCount := meta.MessageCount
	if msgCount == 0 && entry.MessageCount > 0 {
		msgCount = entry.MessageCount
	}
	lastMsgAt := entry.LastMessageAt
	if msgCount > 0 {
		if !hasExisting || msgCount != existing.MessageCount || preview != existing.LastMessagePreview || !existing.LastMessageAt.Valid {
			lastMsgAt = sql.NullTime{Time: now, Valid: true}
		} else {
			lastMsgAt = existing.LastMessageAt
		}
	}

	query := `
	INSERT INTO chat_sessions (
		user_id, session_key, title, title_source, auto_title_failures,
		pinned, pinned_at, archived, deleted_at, version,
		last_message_preview, last_message_at, message_count,
		status, llm_mode, model_id, current_job_id,
		last_response_id, summary_text, turn_count, estimated_chars,
		last_input_tokens, last_output_tokens, peak_input_tokens, token_budget,
		risk_score, risk_level, last_reset_reason, ui_state_json, updated_at, cleared_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(user_id, session_key) DO UPDATE SET
		title = excluded.title,
		title_source = excluded.title_source,
		auto_title_failures = excluded.auto_title_failures,
		pinned = excluded.pinned,
		pinned_at = excluded.pinned_at,
		archived = excluded.archived,
		deleted_at = excluded.deleted_at,
		version = chat_sessions.version + 1,
		last_message_preview = excluded.last_message_preview,
		last_message_at = excluded.last_message_at,
		message_count = excluded.message_count,
		status = excluded.status,
		llm_mode = excluded.llm_mode,
		model_id = excluded.model_id,
		current_job_id = excluded.current_job_id,
		last_response_id = excluded.last_response_id,
		summary_text = excluded.summary_text,
		turn_count = excluded.turn_count,
		estimated_chars = excluded.estimated_chars,
		last_input_tokens = excluded.last_input_tokens,
		last_output_tokens = excluded.last_output_tokens,
		peak_input_tokens = excluded.peak_input_tokens,
		token_budget = excluded.token_budget,
		risk_score = excluded.risk_score,
		risk_level = excluded.risk_level,
		last_reset_reason = excluded.last_reset_reason,
		ui_state_json = excluded.ui_state_json,
		updated_at = excluded.updated_at,
		cleared_at = excluded.cleared_at`

	if _, err := tx.Exec(
		query,
		entry.UserID,
		entry.SessionKey,
		title,
		titleSource,
		autoTitleFailures,
		boolToInt(pinned),
		nullTimeValue(pinnedAt),
		boolToInt(archived),
		nullTimeValue(deletedAt),
		preview,
		nullTimeValue(lastMsgAt),
		msgCount,
		entry.Status,
		entry.LLMMode,
		entry.ModelID,
		nullInt64Value(entry.CurrentJobID),
		entry.LastResponseID,
		entry.SummaryText,
		entry.TurnCount,
		entry.EstimatedChars,
		entry.LastInputTokens,
		entry.LastOutputTokens,
		entry.PeakInputTokens,
		entry.TokenBudget,
		entry.RiskScore,
		entry.RiskLevel,
		entry.LastResetReason,
		entry.UIStateJSON,
		now,
		nullTimeValue(entry.ClearedAt),
	); err != nil {
		return saved, fmt.Errorf("failed to upsert chat session: %w", err)
	}

	saved, err = scanChatSessionRow(tx.QueryRow(`SELECT `+chatSessionSelectColumns+` FROM chat_sessions WHERE user_id = ? AND session_key = ?`, entry.UserID, entry.SessionKey))
	if err != nil {
		return saved, fmt.Errorf("failed to reload upserted chat session: %w", err)
	}

	if !saved.DeletedAt.Valid {
		if err := upsertChatSessionFTSTx(tx, saved.ID, saved.UserID, saved.Title, meta.BodyText); err != nil {
			return saved, err
		}
	}

	if err := tx.Commit(); err != nil {
		return saved, fmt.Errorf("failed to commit upsert chat session: %w", err)
	}
	return saved, nil
}

func GetChatSession(userID, sessionKey string) (ChatSessionEntry, error) {
	var entry ChatSessionEntry
	if db == nil {
		return entry, fmt.Errorf("database not initialized")
	}

	userID = strings.TrimSpace(userID)
	sessionKey = strings.TrimSpace(sessionKey)
	if sessionKey == "" {
		sessionKey = "default"
	}

	entry, err := scanChatSessionRow(db.QueryRow(`SELECT `+chatSessionSelectColumns+` FROM chat_sessions WHERE user_id = ? AND session_key = ?`, userID, sessionKey))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return entry, err
		}
		return entry, fmt.Errorf("failed to fetch chat session: %w", err)
	}
	return entry, nil
}

func GetChatSessionByID(userID string, sessionID int64) (ChatSessionEntry, error) {
	var entry ChatSessionEntry
	if db == nil {
		return entry, fmt.Errorf("database not initialized")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" || sessionID <= 0 {
		return entry, sql.ErrNoRows
	}
	entry, err := scanChatSessionRow(db.QueryRow(`SELECT `+chatSessionSelectColumns+` FROM chat_sessions WHERE user_id = ? AND id = ?`, userID, sessionID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return entry, err
		}
		return entry, fmt.Errorf("failed to fetch chat session by id: %w", err)
	}
	return entry, nil
}

// GetCurrentChatSession returns the user's most recently updated non-deleted, non-archived
// session, preserving backward compatibility with legacy single-session callers.
func GetCurrentChatSession(userID string) (ChatSessionEntry, error) {
	var entry ChatSessionEntry
	if db == nil {
		return entry, fmt.Errorf("database not initialized")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return entry, sql.ErrNoRows
	}
	entry, err := scanChatSessionRow(db.QueryRow(`
		SELECT `+chatSessionSelectColumns+`
		FROM chat_sessions
		WHERE user_id = ? AND deleted_at IS NULL AND archived = 0
		ORDER BY COALESCE(last_message_at, updated_at) DESC, id DESC
		LIMIT 1`, userID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return entry, err
		}
		return entry, fmt.Errorf("failed to fetch current chat session: %w", err)
	}
	return entry, nil
}

func CreateChatSession(userID, title, modelID, llmMode string) (ChatSessionEntry, error) {
	var saved ChatSessionEntry
	if db == nil {
		return saved, fmt.Errorf("database not initialized")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return saved, fmt.Errorf("user id is required")
	}
	title = strings.TrimSpace(title)
	titleSource := "auto_pending"
	if title != "" {
		titleSource = "manual"
	}
	llmMode = strings.TrimSpace(llmMode)
	if llmMode == "" {
		llmMode = "standard"
	}
	sessionKey := generateChatSessionKey()
	now := time.Now().UTC()

	tx, err := db.Begin()
	if err != nil {
		return saved, fmt.Errorf("failed to begin create chat session tx: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.Exec(`
		INSERT INTO chat_sessions (
			user_id, session_key, title, title_source, status, llm_mode, model_id,
			version, ui_state_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, 'idle', ?, ?, 1, '{}', ?, ?)
	`, userID, sessionKey, title, titleSource, llmMode, strings.TrimSpace(modelID), now, now)
	if err != nil {
		return saved, fmt.Errorf("failed to insert chat session: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return saved, fmt.Errorf("failed to get created chat session id: %w", err)
	}
	if title != "" {
		if err := upsertChatSessionFTSTx(tx, id, userID, title, ""); err != nil {
			return saved, err
		}
	}
	saved, err = scanChatSessionRow(tx.QueryRow(`SELECT `+chatSessionSelectColumns+` FROM chat_sessions WHERE id = ?`, id))
	if err != nil {
		return saved, fmt.Errorf("failed to load created chat session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return saved, fmt.Errorf("failed to commit create chat session: %w", err)
	}
	return saved, nil
}

func ListChatSessions(userID string, opts ListChatSessionsOptions) ([]ChatSessionSummary, int, error) {
	if db == nil {
		return nil, 0, fmt.Errorf("database not initialized")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, 0, fmt.Errorf("user id is required")
	}
	if opts.Limit <= 0 || opts.Limit > 200 {
		opts.Limit = 50
	}
	if opts.Offset < 0 {
		opts.Offset = 0
	}
	if strings.TrimSpace(opts.Query) != "" {
		return SearchChatSessionsFTS(userID, opts.Query, opts.Archived, opts.Limit, opts.Offset)
	}

	archivedInt := boolToInt(opts.Archived)
	var total int
	if err := db.QueryRow(`
		SELECT COUNT(*)
		FROM chat_sessions
		WHERE user_id = ? AND deleted_at IS NULL AND archived = ?`,
		userID, archivedInt,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count chat sessions: %w", err)
	}

	rows, err := db.Query(`
		SELECT `+chatSessionSelectColumns+`
		FROM chat_sessions
		WHERE user_id = ? AND deleted_at IS NULL AND archived = ?
		ORDER BY pinned DESC, COALESCE(last_message_at, updated_at) DESC, id DESC
		LIMIT ? OFFSET ?`,
		userID, archivedInt, opts.Limit, opts.Offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list chat sessions: %w", err)
	}
	defer rows.Close()

	items := make([]ChatSessionSummary, 0)
	for rows.Next() {
		entry, err := scanChatSessionRow(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to scan chat session: %w", err)
		}
		items = append(items, entry.ToSummary())
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("failed to iterate chat sessions: %w", err)
	}
	return items, total, nil
}

func buildChatSessionFTSQuery(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fields))
	for _, token := range fields {
		cleaned := strings.ReplaceAll(token, `"`, `""`)
		if cleaned == "" {
			continue
		}
		parts = append(parts, `"`+cleaned+`"*`)
	}
	return strings.Join(parts, " AND ")
}

func SearchChatSessionsFTS(userID, query string, archived bool, limit, offset int) ([]ChatSessionSummary, int, error) {
	if db == nil {
		return nil, 0, fmt.Errorf("database not initialized")
	}
	userID = strings.TrimSpace(userID)
	query = strings.TrimSpace(query)
	if userID == "" {
		return nil, 0, fmt.Errorf("user id is required")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	archivedInt := boolToInt(archived)
	ftsQuery := buildChatSessionFTSQuery(query)

	if ftsQuery != "" {
		var total int
		countErr := db.QueryRow(`
			SELECT COUNT(*)
			FROM chat_sessions_fts f
			INNER JOIN chat_sessions s ON s.id = f.session_id
			WHERE f.user_id = ? AND s.user_id = ? AND s.deleted_at IS NULL AND s.archived = ?
			  AND chat_sessions_fts MATCH ?`,
			userID, userID, archivedInt, ftsQuery,
		).Scan(&total)
		if countErr == nil && total > 0 {
			rows, err := db.Query(`
				SELECT `+prefixColumns("s", chatSessionSelectColumns)+`,
				       snippet(chat_sessions_fts, 1, '<mark>', '</mark>', '…', 18)
				FROM chat_sessions_fts f
				INNER JOIN chat_sessions s ON s.id = f.session_id
				WHERE f.user_id = ? AND s.user_id = ? AND s.deleted_at IS NULL AND s.archived = ?
				  AND chat_sessions_fts MATCH ?
				ORDER BY s.pinned DESC, bm25(chat_sessions_fts), COALESCE(s.last_message_at, s.updated_at) DESC
				LIMIT ? OFFSET ?`,
				userID, userID, archivedInt, ftsQuery, limit, offset,
			)
			if err == nil {
				defer rows.Close()
				items := make([]ChatSessionSummary, 0)
				for rows.Next() {
					entry, snippet, scanErr := scanChatSessionRowWithSnippet(rows)
					if scanErr != nil {
						return nil, 0, fmt.Errorf("failed to scan fts chat session: %w", scanErr)
					}
					summary := entry.ToSummary()
					summary.Snippet = strings.TrimSpace(snippet)
					items = append(items, summary)
				}
				if err := rows.Err(); err != nil {
					return nil, 0, fmt.Errorf("failed to iterate fts chat sessions: %w", err)
				}
				return items, total, nil
			}
		}
	}

	// Substring LIKE fallback for punctuation/short CJK queries that FTS5 unicode61 misses.
	likePattern := "%" + strings.ToLower(query) + "%"
	var total int
	if err := db.QueryRow(`
		SELECT COUNT(*)
		FROM chat_sessions
		WHERE user_id = ? AND deleted_at IS NULL AND archived = ?
		  AND (LOWER(title) LIKE ? OR LOWER(last_message_preview) LIKE ? OR LOWER(ui_state_json) LIKE ?)`,
		userID, archivedInt, likePattern, likePattern, likePattern,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count fallback chat session search: %w", err)
	}
	rows, err := db.Query(`
		SELECT `+chatSessionSelectColumns+`
		FROM chat_sessions
		WHERE user_id = ? AND deleted_at IS NULL AND archived = ?
		  AND (LOWER(title) LIKE ? OR LOWER(last_message_preview) LIKE ? OR LOWER(ui_state_json) LIKE ?)
		ORDER BY pinned DESC, COALESCE(last_message_at, updated_at) DESC, id DESC
		LIMIT ? OFFSET ?`,
		userID, archivedInt, likePattern, likePattern, likePattern, limit, offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to search chat sessions fallback: %w", err)
	}
	defer rows.Close()
	items := make([]ChatSessionSummary, 0)
	for rows.Next() {
		entry, err := scanChatSessionRow(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to scan fallback search chat session: %w", err)
		}
		items = append(items, entry.ToSummary())
	}
	return items, total, nil
}

func prefixColumns(alias, cols string) string {
	parts := strings.Split(cols, ",")
	for i, part := range parts {
		parts[i] = alias + "." + strings.TrimSpace(part)
	}
	return strings.Join(parts, ", ")
}

func scanChatSessionRowWithSnippet(scanner interface{ Scan(dest ...interface{}) error }) (ChatSessionEntry, string, error) {
	var entry ChatSessionEntry
	var pinnedInt int
	var archivedInt int
	var snippet sql.NullString
	err := scanner.Scan(
		&entry.ID,
		&entry.UserID,
		&entry.SessionKey,
		&entry.Title,
		&entry.TitleSource,
		&entry.AutoTitleFailures,
		&pinnedInt,
		&entry.PinnedAt,
		&archivedInt,
		&entry.DeletedAt,
		&entry.Version,
		&entry.LastMessagePreview,
		&entry.LastMessageAt,
		&entry.MessageCount,
		&entry.Status,
		&entry.LLMMode,
		&entry.ModelID,
		&entry.CurrentJobID,
		&entry.LastResponseID,
		&entry.SummaryText,
		&entry.TurnCount,
		&entry.EstimatedChars,
		&entry.LastInputTokens,
		&entry.LastOutputTokens,
		&entry.PeakInputTokens,
		&entry.TokenBudget,
		&entry.RiskScore,
		&entry.RiskLevel,
		&entry.LastResetReason,
		&entry.UIStateJSON,
		&entry.CreatedAt,
		&entry.UpdatedAt,
		&entry.ClearedAt,
		&snippet,
	)
	entry.Pinned = pinnedInt != 0
	entry.Archived = archivedInt != 0
	return entry, snippet.String, err
}

func PatchChatSession(userID string, sessionID int64, patch ChatSessionPatch) (ChatSessionEntry, error) {
	var updated ChatSessionEntry
	if db == nil {
		return updated, fmt.Errorf("database not initialized")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" || sessionID <= 0 {
		return updated, sql.ErrNoRows
	}

	tx, err := db.Begin()
	if err != nil {
		return updated, fmt.Errorf("failed to begin patch chat session tx: %w", err)
	}
	defer tx.Rollback()

	current, err := scanChatSessionRow(tx.QueryRow(`SELECT `+chatSessionSelectColumns+` FROM chat_sessions WHERE user_id = ? AND id = ? AND deleted_at IS NULL`, userID, sessionID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return updated, err
		}
		return updated, fmt.Errorf("failed to load chat session for patch: %w", err)
	}
	if patch.ExpectedVersion > 0 && current.Version != patch.ExpectedVersion {
		return current, ErrChatSessionVersionConflict
	}

	now := time.Now().UTC()
	title := current.Title
	titleSource := current.TitleSource
	pinned := current.Pinned
	pinnedAt := current.PinnedAt
	archived := current.Archived

	if patch.Title != nil {
		title = strings.TrimSpace(*patch.Title)
		if patch.TitleSource != nil && strings.TrimSpace(*patch.TitleSource) != "" {
			titleSource = strings.TrimSpace(*patch.TitleSource)
		} else {
			titleSource = "manual"
		}
	} else if patch.TitleSource != nil && strings.TrimSpace(*patch.TitleSource) != "" {
		titleSource = strings.TrimSpace(*patch.TitleSource)
	}
	if patch.Pinned != nil {
		pinned = *patch.Pinned
		if pinned {
			pinnedAt = sql.NullTime{Time: now, Valid: true}
		} else {
			pinnedAt = sql.NullTime{}
		}
	}
	if patch.Archived != nil {
		archived = *patch.Archived
	}

	if _, err := tx.Exec(`
		UPDATE chat_sessions
		SET title = ?, title_source = ?, pinned = ?, pinned_at = ?, archived = ?,
		    version = version + 1, updated_at = ?
		WHERE id = ? AND user_id = ?`,
		title, titleSource, boolToInt(pinned), nullTimeValue(pinnedAt), boolToInt(archived),
		now, sessionID, userID,
	); err != nil {
		return updated, fmt.Errorf("failed to update chat session: %w", err)
	}

	updated, err = scanChatSessionRow(tx.QueryRow(`SELECT `+chatSessionSelectColumns+` FROM chat_sessions WHERE id = ? AND user_id = ?`, sessionID, userID))
	if err != nil {
		return updated, fmt.Errorf("failed to reload patched chat session: %w", err)
	}

	meta := extractChatSessionSnapshotMeta(updated.UIStateJSON)
	if err := upsertChatSessionFTSTx(tx, updated.ID, updated.UserID, updated.Title, meta.BodyText); err != nil {
		return updated, err
	}

	if err := tx.Commit(); err != nil {
		return updated, fmt.Errorf("failed to commit patch chat session: %w", err)
	}
	return updated, nil
}

func UpdateChatSessionTitle(userID string, sessionID int64, title, titleSource string) (ChatSessionEntry, error) {
	t := strings.TrimSpace(title)
	ts := strings.TrimSpace(titleSource)
	return PatchChatSession(userID, sessionID, ChatSessionPatch{
		Title:       &t,
		TitleSource: &ts,
	})
}

func IncrementChatSessionAutoTitleFailure(userID string, sessionID int64) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	_, err := db.Exec(`UPDATE chat_sessions SET auto_title_failures = auto_title_failures + 1 WHERE user_id = ? AND id = ?`, strings.TrimSpace(userID), sessionID)
	return err
}

func SoftDeleteChatSession(userID string, sessionID int64) (ChatSessionEntry, error) {
	var deleted ChatSessionEntry
	if db == nil {
		return deleted, fmt.Errorf("database not initialized")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" || sessionID <= 0 {
		return deleted, sql.ErrNoRows
	}

	tx, err := db.Begin()
	if err != nil {
		return deleted, fmt.Errorf("failed to begin soft delete chat session tx: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC()
	res, err := tx.Exec(`
		UPDATE chat_sessions
		SET deleted_at = ?, pinned = 0, pinned_at = NULL, version = version + 1, updated_at = ?
		WHERE user_id = ? AND id = ? AND deleted_at IS NULL`,
		now, now, userID, sessionID,
	)
	if err != nil {
		return deleted, fmt.Errorf("failed to soft delete chat session: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return deleted, sql.ErrNoRows
	}
	if _, err := tx.Exec(`DELETE FROM chat_sessions_fts WHERE session_id = ?`, sessionID); err != nil {
		return deleted, fmt.Errorf("failed to remove soft-deleted session from fts: %w", err)
	}
	deleted, err = scanChatSessionRow(tx.QueryRow(`SELECT `+chatSessionSelectColumns+` FROM chat_sessions WHERE user_id = ? AND id = ?`, userID, sessionID))
	if err != nil {
		return deleted, fmt.Errorf("failed to reload soft-deleted chat session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return deleted, fmt.Errorf("failed to commit soft delete chat session: %w", err)
	}
	return deleted, nil
}

func RestoreChatSession(userID string, sessionID int64) (ChatSessionEntry, error) {
	var restored ChatSessionEntry
	if db == nil {
		return restored, fmt.Errorf("database not initialized")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" || sessionID <= 0 {
		return restored, sql.ErrNoRows
	}

	tx, err := db.Begin()
	if err != nil {
		return restored, fmt.Errorf("failed to begin restore chat session tx: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC()
	res, err := tx.Exec(`
		UPDATE chat_sessions
		SET deleted_at = NULL, version = version + 1, updated_at = ?
		WHERE user_id = ? AND id = ? AND deleted_at IS NOT NULL`,
		now, userID, sessionID,
	)
	if err != nil {
		return restored, fmt.Errorf("failed to restore chat session: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return restored, sql.ErrNoRows
	}
	restored, err = scanChatSessionRow(tx.QueryRow(`SELECT `+chatSessionSelectColumns+` FROM chat_sessions WHERE user_id = ? AND id = ?`, userID, sessionID))
	if err != nil {
		return restored, fmt.Errorf("failed to reload restored chat session: %w", err)
	}
	meta := extractChatSessionSnapshotMeta(restored.UIStateJSON)
	if err := upsertChatSessionFTSTx(tx, restored.ID, restored.UserID, restored.Title, meta.BodyText); err != nil {
		return restored, err
	}
	if err := tx.Commit(); err != nil {
		return restored, fmt.Errorf("failed to commit restore chat session: %w", err)
	}
	return restored, nil
}

func HardDeleteChatSession(userID string, sessionID int64) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" || sessionID <= 0 {
		return sql.ErrNoRows
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin hard delete chat session tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM chat_events WHERE user_id = ? AND session_id = ?`, userID, sessionID); err != nil {
		return fmt.Errorf("failed to delete chat events: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM chat_attachments WHERE user_id = ? AND session_id = ?`, userID, sessionID); err != nil {
		return fmt.Errorf("failed to delete chat attachments: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM chat_sessions_fts WHERE session_id = ?`, sessionID); err != nil {
		return fmt.Errorf("failed to delete chat session fts: %w", err)
	}
	res, err := tx.Exec(`DELETE FROM chat_sessions WHERE user_id = ? AND id = ?`, userID, sessionID)
	if err != nil {
		return fmt.Errorf("failed to delete chat session: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

func PruneSoftDeletedChatSessions(now time.Time) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	cutoff := now.AddDate(0, 0, -retentionSoftDeletedSessionsDays).UTC()
	rows, err := db.Query(`SELECT id, user_id FROM chat_sessions WHERE deleted_at IS NOT NULL AND deleted_at < ?`, cutoff)
	if err != nil {
		return fmt.Errorf("failed to query expired soft-deleted chat sessions: %w", err)
	}
	type target struct {
		id     int64
		userID string
	}
	var targets []target
	for rows.Next() {
		var t target
		if err := rows.Scan(&t.id, &t.userID); err != nil {
			rows.Close()
			return fmt.Errorf("failed to scan expired soft-deleted chat session: %w", err)
		}
		targets = append(targets, t)
	}
	rows.Close()
	for _, t := range targets {
		if err := HardDeleteChatSession(t.userID, t.id); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return nil
}

func CreateChatAttachment(entry ChatAttachmentEntry) (ChatAttachmentEntry, error) {
	if db == nil {
		return entry, fmt.Errorf("database not initialized")
	}
	entry.UserID = strings.TrimSpace(entry.UserID)
	entry.ID = strings.TrimSpace(entry.ID)
	if entry.UserID == "" || entry.SessionID <= 0 || strings.TrimSpace(entry.RelPath) == "" {
		return entry, fmt.Errorf("user_id, session_id, and rel_path are required")
	}
	if entry.ID == "" {
		buf := make([]byte, 12)
		if _, err := rand.Read(buf); err == nil {
			entry.ID = "att_" + hex.EncodeToString(buf)
		} else {
			entry.ID = fmt.Sprintf("att_%d", time.Now().UTC().UnixNano())
		}
	}
	if strings.TrimSpace(entry.MimeType) == "" {
		entry.MimeType = "application/octet-stream"
	}
	now := time.Now().UTC()
	if _, err := db.Exec(`
		INSERT INTO chat_attachments (id, user_id, session_id, turn_id, mime_type, file_name, byte_size, width, height, rel_path, sha256, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID, entry.UserID, entry.SessionID, strings.TrimSpace(entry.TurnID),
		entry.MimeType, strings.TrimSpace(entry.FileName), entry.ByteSize,
		entry.Width, entry.Height, entry.RelPath, strings.TrimSpace(entry.SHA256), now,
	); err != nil {
		return entry, fmt.Errorf("failed to insert chat attachment: %w", err)
	}
	entry.CreatedAt = now
	return entry, nil
}

func GetChatAttachment(userID, attachmentID string) (ChatAttachmentEntry, error) {
	var entry ChatAttachmentEntry
	if db == nil {
		return entry, fmt.Errorf("database not initialized")
	}
	err := db.QueryRow(`
		SELECT id, user_id, session_id, turn_id, mime_type, file_name, byte_size, width, height, rel_path, sha256, created_at
		FROM chat_attachments
		WHERE user_id = ? AND id = ?`,
		strings.TrimSpace(userID), strings.TrimSpace(attachmentID),
	).Scan(
		&entry.ID, &entry.UserID, &entry.SessionID, &entry.TurnID,
		&entry.MimeType, &entry.FileName, &entry.ByteSize,
		&entry.Width, &entry.Height, &entry.RelPath, &entry.SHA256, &entry.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return entry, err
		}
		return entry, fmt.Errorf("failed to fetch chat attachment: %w", err)
	}
	return entry, nil
}

func HasRunningChatSession() (bool, error) {
	if db == nil {
		return false, fmt.Errorf("database not initialized")
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM chat_sessions WHERE status = 'running'`).Scan(&count); err != nil {
		return false, fmt.Errorf("failed to inspect running chat sessions: %w", err)
	}
	return count > 0, nil
}

func ClearChatSessionEvents(userID string, sessionID int64) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return fmt.Errorf("user id is required")
	}
	if sessionID <= 0 {
		return fmt.Errorf("session id is required")
	}

	if _, err := db.Exec(`DELETE FROM chat_events WHERE user_id = ? AND session_id = ?`, userID, sessionID); err != nil {
		return fmt.Errorf("failed to clear chat session events: %w", err)
	}
	return nil
}

func AppendChatEvent(userID string, sessionID int64, role, eventType, messageID, turnID, payloadJSON string) (ChatEventEntry, error) {
	var entry ChatEventEntry
	if db == nil {
		return entry, fmt.Errorf("database not initialized")
	}
	userID = strings.TrimSpace(userID)
	eventType = strings.TrimSpace(eventType)
	if userID == "" {
		return entry, fmt.Errorf("user id is required")
	}
	if sessionID <= 0 {
		return entry, fmt.Errorf("session id is required")
	}
	if eventType == "" {
		return entry, fmt.Errorf("event type is required")
	}

	tx, err := db.Begin()
	if err != nil {
		return entry, fmt.Errorf("failed to begin chat event transaction: %w", err)
	}
	defer tx.Rollback()

	var nextSeq int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(event_seq), 0) + 1 FROM chat_events WHERE session_id = ?`, sessionID).Scan(&nextSeq); err != nil {
		return entry, fmt.Errorf("failed to compute chat event sequence: %w", err)
	}

	res, err := tx.Exec(`
		INSERT INTO chat_events (session_id, user_id, event_seq, role, event_type, message_id, turn_id, payload_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		sessionID,
		userID,
		nextSeq,
		strings.TrimSpace(role),
		eventType,
		strings.TrimSpace(messageID),
		strings.TrimSpace(turnID),
		defaultJSONValue(payloadJSON),
	)
	if err != nil {
		return entry, fmt.Errorf("failed to insert chat event: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return entry, fmt.Errorf("failed to fetch chat event id: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return entry, fmt.Errorf("failed to commit chat event transaction: %w", err)
	}

	return GetChatEvent(userID, id)
}

func GetChatEvent(userID string, eventID int64) (ChatEventEntry, error) {
	var entry ChatEventEntry
	if db == nil {
		return entry, fmt.Errorf("database not initialized")
	}

	err := db.QueryRow(`
		SELECT id, session_id, user_id, event_seq, role, event_type, message_id, turn_id, payload_json, created_at
		FROM chat_events
		WHERE user_id = ? AND id = ?`,
		strings.TrimSpace(userID),
		eventID,
	).Scan(
		&entry.ID,
		&entry.SessionID,
		&entry.UserID,
		&entry.EventSeq,
		&entry.Role,
		&entry.EventType,
		&entry.MessageID,
		&entry.TurnID,
		&entry.PayloadJSON,
		&entry.CreatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return entry, err
		}
		return entry, fmt.Errorf("failed to fetch chat event: %w", err)
	}
	return entry, nil
}

func ListChatEvents(userID string, sessionID int64, afterSeq, limit int) ([]ChatEventEntry, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if limit <= 0 {
		limit = 200
	}
	if afterSeq < 0 {
		afterSeq = 0
	}

	rows, err := db.Query(`
		SELECT id, session_id, user_id, event_seq, role, event_type, message_id, turn_id, payload_json, created_at
		FROM chat_events
		WHERE user_id = ? AND session_id = ? AND event_seq > ?
		  AND created_at >= COALESCE((SELECT cleared_at FROM chat_sessions WHERE id = ?), '0001-01-01 00:00:00')
		ORDER BY event_seq ASC
		LIMIT ?`,
		strings.TrimSpace(userID),
		sessionID,
		afterSeq,
		sessionID,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to list chat events: %w", err)
	}
	defer rows.Close()

	var entries []ChatEventEntry
	for rows.Next() {
		var entry ChatEventEntry
		if err := rows.Scan(
			&entry.ID,
			&entry.SessionID,
			&entry.UserID,
			&entry.EventSeq,
			&entry.Role,
			&entry.EventType,
			&entry.MessageID,
			&entry.TurnID,
			&entry.PayloadJSON,
			&entry.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan chat event: %w", err)
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate chat events: %w", err)
	}
	return entries, nil
}

func CountChatEvents(userID string, sessionID int64) (int, error) {
	if db == nil {
		return 0, fmt.Errorf("database not initialized")
	}

	var count int
	err := db.QueryRow(`
		SELECT COUNT(*)
		FROM chat_events
		WHERE user_id = ? AND session_id = ?
		  AND created_at >= COALESCE((SELECT cleared_at FROM chat_sessions WHERE id = ?), '0001-01-01 00:00:00')`,
		strings.TrimSpace(userID),
		sessionID,
		sessionID,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count chat events: %w", err)
	}
	return count, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func nullTimeValue(value sql.NullTime) interface{} {
	if value.Valid {
		return value.Time.UTC()
	}
	return nil
}

func nullInt64Value(value sql.NullInt64) interface{} {
	if value.Valid {
		return value.Int64
	}
	return nil
}

func defaultJSONValue(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "{}"
	}
	return trimmed
}

func buildSavedTurnFallbackTitle(responseText string) string {
	text := strings.TrimSpace(responseText)
	if text == "" {
		return "Saved response"
	}

	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= 42 {
		return text
	}
	return strings.TrimSpace(string(runes[:42])) + "..."
}

func buildSavedTurnSearchDocument(title, promptText, responseText string) string {
	var parts []string
	if strings.TrimSpace(title) != "" {
		parts = append(parts, "Title: "+strings.TrimSpace(title))
	}
	if strings.TrimSpace(promptText) != "" {
		parts = append(parts, "User: "+strings.TrimSpace(promptText))
	}
	if strings.TrimSpace(responseText) != "" {
		parts = append(parts, "Assistant: "+strings.TrimSpace(responseText))
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func SaveSavedTurn(userID, promptText, responseText string) (SavedTurnEntry, error) {
	var entry SavedTurnEntry
	if db == nil {
		return entry, fmt.Errorf("database not initialized")
	}

	userID = strings.TrimSpace(userID)
	promptText = strings.TrimSpace(promptText)
	responseText = strings.TrimSpace(responseText)
	if userID == "" {
		return entry, fmt.Errorf("user id is required")
	}
	if promptText == "" || responseText == "" {
		return entry, fmt.Errorf("prompt and response are required")
	}

	title := buildSavedTurnFallbackTitle(responseText)
	now := time.Now().UTC()
	query := `
	INSERT INTO saved_turns (
		user_id, title, title_source, auto_title_failures, prompt_text, response_text, created_at, updated_at
	) VALUES (?, ?, 'fallback', 0, ?, ?, ?, ?)`

	tx, err := db.Begin()
	if err != nil {
		return entry, fmt.Errorf("failed to start saved turn insert: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	result, err := tx.Exec(query, userID, title, promptText, responseText, now, now)
	if err != nil {
		return entry, fmt.Errorf("failed to save turn: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return entry, fmt.Errorf("failed to fetch saved turn id: %w", err)
	}
	if err = rebuildSavedTurnChunksTx(tx, id, userID, title, promptText, responseText, now); err != nil {
		return entry, err
	}
	if err = tx.Commit(); err != nil {
		return entry, fmt.Errorf("failed to commit saved turn insert: %w", err)
	}

	return GetSavedTurn(userID, id)
}

func ListSavedTurns(userID string, limit int) ([]SavedTurnEntry, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if limit <= 0 {
		limit = 100
	}

	rows, err := db.Query(`
		SELECT id, user_id, title, title_source, auto_title_failures, prompt_text, response_text, created_at, updated_at
		FROM saved_turns
		WHERE user_id = ?
		ORDER BY created_at DESC
		LIMIT ?`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list saved turns: %w", err)
	}
	defer rows.Close()

	var entries []SavedTurnEntry
	for rows.Next() {
		var entry SavedTurnEntry
		if err := rows.Scan(
			&entry.ID,
			&entry.UserID,
			&entry.Title,
			&entry.TitleSource,
			&entry.AutoTitleFailures,
			&entry.PromptText,
			&entry.ResponseText,
			&entry.CreatedAt,
			&entry.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan saved turn: %w", err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func SearchSavedTurns(userID, queryStr string, limit int) ([]SavedTurnEntry, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if limit <= 0 {
		limit = 20
	}

	queryStr = strings.TrimSpace(queryStr)
	if queryStr == "" {
		return ListSavedTurns(userID, limit)
	}

	pattern := "%" + queryStr + "%"
	rows, err := db.Query(`
		SELECT id, user_id, title, title_source, auto_title_failures, prompt_text, response_text, created_at, updated_at
		FROM saved_turns
		WHERE user_id = ?
		  AND (title LIKE ? OR prompt_text LIKE ? OR response_text LIKE ?)
		ORDER BY created_at DESC
		LIMIT ?`, userID, pattern, pattern, pattern, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to search saved turns: %w", err)
	}
	defer rows.Close()

	var entries []SavedTurnEntry
	for rows.Next() {
		var entry SavedTurnEntry
		if err := rows.Scan(
			&entry.ID,
			&entry.UserID,
			&entry.Title,
			&entry.TitleSource,
			&entry.AutoTitleFailures,
			&entry.PromptText,
			&entry.ResponseText,
			&entry.CreatedAt,
			&entry.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan saved turn: %w", err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func SearchSavedTurnChunkMatches(userID, queryStr string, limit int) ([]SavedTurnChunkMatch, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	trimmed := strings.TrimSpace(queryStr)
	if trimmed == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	results, err := hybridSearchSavedTurnChunkMatches(userID, trimmed, limit)
	if err != nil {
		return nil, err
	}
	if len(results) > 0 {
		return results, nil
	}
	return searchSavedTurnChunkMatchesLike(userID, trimmed, limit)
}

func searchSavedTurnChunkMatchesLike(userID, queryStr string, limit int) ([]SavedTurnChunkMatch, error) {
	searchPattern := "%" + queryStr + "%"
	rows, err := db.Query(`
		SELECT
			st.id, st.user_id, st.title, st.title_source, st.auto_title_failures, st.prompt_text, st.response_text, st.created_at, st.updated_at,
			stc.id, stc.chunk_index, stc.chunk_text
		FROM saved_turn_chunks stc
		INNER JOIN saved_turns st ON st.id = stc.saved_turn_id
		WHERE stc.user_id = ? AND stc.chunk_text LIKE ?
		ORDER BY st.created_at DESC, stc.chunk_index ASC
		LIMIT ?`, userID, searchPattern, limit)
	if err != nil {
		return nil, fmt.Errorf("saved turn chunk like search failed: %w", err)
	}
	defer rows.Close()

	var results []SavedTurnChunkMatch
	for rows.Next() {
		var match SavedTurnChunkMatch
		if err := rows.Scan(
			&match.ID,
			&match.UserID,
			&match.Title,
			&match.TitleSource,
			&match.AutoTitleFailures,
			&match.PromptText,
			&match.ResponseText,
			&match.CreatedAt,
			&match.UpdatedAt,
			&match.ChunkID,
			&match.ChunkIndex,
			&match.ChunkText,
		); err != nil {
			return nil, fmt.Errorf("failed to scan saved turn chunk like match: %w", err)
		}
		results = append(results, match)
	}
	return results, rows.Err()
}

func searchSavedTurnChunkMatchesFTS(userID, queryStr string, limit int) ([]SavedTurnChunkMatch, error) {
	ftsQuery := buildBufferedFTSQuery(queryStr)
	if strings.TrimSpace(ftsQuery) == "" {
		return nil, nil
	}
	rows, err := db.Query(`
		SELECT
			st.id, st.user_id, st.title, st.title_source, st.auto_title_failures, st.prompt_text, st.response_text, st.created_at, st.updated_at,
			stc.id, stc.chunk_index, stc.chunk_text, bm25(saved_turn_chunks_fts)
		FROM saved_turn_chunks_fts
		JOIN saved_turn_chunks stc ON stc.id = saved_turn_chunks_fts.rowid
		JOIN saved_turns st ON st.id = stc.saved_turn_id
		WHERE saved_turn_chunks_fts MATCH ?
		  AND stc.user_id = ?
		ORDER BY bm25(saved_turn_chunks_fts), st.created_at DESC, stc.chunk_index ASC
		LIMIT ?
	`, ftsQuery, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("saved turn chunk fts search failed: %w", err)
	}
	defer rows.Close()

	var results []SavedTurnChunkMatch
	for rows.Next() {
		var match SavedTurnChunkMatch
		var bm25 float64
		if err := rows.Scan(
			&match.ID,
			&match.UserID,
			&match.Title,
			&match.TitleSource,
			&match.AutoTitleFailures,
			&match.PromptText,
			&match.ResponseText,
			&match.CreatedAt,
			&match.UpdatedAt,
			&match.ChunkID,
			&match.ChunkIndex,
			&match.ChunkText,
			&bm25,
		); err != nil {
			return nil, fmt.Errorf("failed to scan saved turn fts match: %w", err)
		}
		match.FTSScore = normalizeFTSScore(bm25)
		results = append(results, match)
	}
	return results, rows.Err()
}

func searchSavedTurnChunkMatchesVector(userID, queryStr string, limit int) ([]SavedTurnChunkMatch, error) {
	hits, err := rankCachedVectors(userID, queryStr, limit, true)
	if err != nil {
		return nil, err
	}
	results := make([]SavedTurnChunkMatch, 0, len(hits))
	for _, hit := range hits {
		var match SavedTurnChunkMatch
		err := db.QueryRow(`SELECT st.id,st.user_id,st.title,st.title_source,st.auto_title_failures,st.prompt_text,st.response_text,st.created_at,st.updated_at,stc.id,stc.chunk_index,stc.chunk_text FROM saved_turn_chunks stc JOIN saved_turns st ON st.id=stc.saved_turn_id WHERE stc.id=? AND stc.user_id=? AND st.user_id=?`, hit.chunkID, userID, userID).Scan(&match.ID, &match.UserID, &match.Title, &match.TitleSource, &match.AutoTitleFailures, &match.PromptText, &match.ResponseText, &match.CreatedAt, &match.UpdatedAt, &match.ChunkID, &match.ChunkIndex, &match.ChunkText)
		if err == sql.ErrNoRows {
			continue
		} // Deleted after the immutable snapshot was taken.
		if err != nil {
			return nil, err
		}
		match.VectorScore = hit.score
		results = append(results, match)
	}
	return results, nil
}

func hybridSearchSavedTurnChunkMatches(userID, queryStr string, limit int) ([]SavedTurnChunkMatch, error) {
	ftsLimit := max(limit*3, limit)
	ftsMatches, err := searchSavedTurnChunkMatchesFTS(userID, queryStr, ftsLimit)
	if err != nil {
		ftsMatches = nil
	}
	vectorMatches, err := searchSavedTurnChunkMatchesVector(userID, queryStr, ftsLimit)
	if err != nil {
		vectorMatches = nil
	}
	if len(ftsMatches) == 0 && len(vectorMatches) == 0 {
		return nil, nil
	}

	merged := make(map[string]SavedTurnChunkMatch, len(ftsMatches)+len(vectorMatches))
	for _, match := range ftsMatches {
		match.HybridScore = match.FTSScore
		key := fmt.Sprintf("%d:%d", match.ID, match.ChunkIndex)
		merged[key] = match
	}
	for _, match := range vectorMatches {
		key := fmt.Sprintf("%d:%d", match.ID, match.ChunkIndex)
		existing, ok := merged[key]
		if ok {
			existing.VectorScore = match.VectorScore
			existing.HybridScore = (existing.FTSScore * 0.65) + (match.VectorScore * 0.35)
			merged[key] = existing
			continue
		}
		match.HybridScore = match.VectorScore * 0.35
		merged[key] = match
	}

	ranked := make([]SavedTurnChunkMatch, 0, len(merged))
	for _, match := range merged {
		ranked = append(ranked, match)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if math.Abs(ranked[i].HybridScore-ranked[j].HybridScore) < 1e-9 {
			if ranked[i].CreatedAt.Equal(ranked[j].CreatedAt) {
				return ranked[i].ChunkIndex < ranked[j].ChunkIndex
			}
			return ranked[i].CreatedAt.After(ranked[j].CreatedAt)
		}
		return ranked[i].HybridScore > ranked[j].HybridScore
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	return ranked, nil
}

func GetSavedTurn(userID string, turnID int64) (SavedTurnEntry, error) {
	var entry SavedTurnEntry
	if db == nil {
		return entry, fmt.Errorf("database not initialized")
	}

	err := db.QueryRow(`
		SELECT id, user_id, title, title_source, auto_title_failures, prompt_text, response_text, created_at, updated_at
		FROM saved_turns
		WHERE id = ? AND user_id = ?`, turnID, userID).Scan(
		&entry.ID,
		&entry.UserID,
		&entry.Title,
		&entry.TitleSource,
		&entry.AutoTitleFailures,
		&entry.PromptText,
		&entry.ResponseText,
		&entry.CreatedAt,
		&entry.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return entry, fmt.Errorf("saved turn not found")
		}
		return entry, fmt.Errorf("failed to get saved turn: %w", err)
	}
	return entry, nil
}

func DeleteSavedTurn(userID string, turnID int64) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to start saved turn delete: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	if err = deleteSavedTurnChunksTx(tx, turnID, userID); err != nil {
		return err
	}

	res, err := tx.Exec(`DELETE FROM saved_turns WHERE id = ? AND user_id = ?`, turnID, userID)
	if err != nil {
		return fmt.Errorf("failed to delete saved turn: %w", err)
	}
	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to verify deletion: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("saved turn not found or not owned by user")
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit saved turn delete: %w", err)
	}
	return nil
}

func GetNextSavedTurnPendingTitle(userID string) (SavedTurnEntry, error) {
	var entry SavedTurnEntry
	if db == nil {
		return entry, fmt.Errorf("database not initialized")
	}

	err := db.QueryRow(`
		SELECT id, user_id, title, title_source, auto_title_failures, prompt_text, response_text, created_at, updated_at
		FROM saved_turns
		WHERE user_id = ? AND title_source = 'fallback' AND auto_title_failures < 3
		ORDER BY created_at ASC
		LIMIT 1`, userID).Scan(
		&entry.ID,
		&entry.UserID,
		&entry.Title,
		&entry.TitleSource,
		&entry.AutoTitleFailures,
		&entry.PromptText,
		&entry.ResponseText,
		&entry.CreatedAt,
		&entry.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return entry, err
		}
		return entry, fmt.Errorf("failed to load pending saved turn title: %w", err)
	}
	return entry, nil
}

func UpdateSavedTurnTitle(userID string, turnID int64, title string, titleSource string) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	title = strings.TrimSpace(title)
	titleSource = strings.TrimSpace(titleSource)
	if title == "" {
		return fmt.Errorf("title is required")
	}
	if titleSource == "" {
		titleSource = "generated"
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to start saved turn title update: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	now := time.Now().UTC()
	res, err := tx.Exec(`
		UPDATE saved_turns
		SET title = ?, title_source = ?, auto_title_failures = 0, updated_at = ?
		WHERE id = ? AND user_id = ?`, title, titleSource, now, turnID, userID)
	if err != nil {
		return fmt.Errorf("failed to update saved turn title: %w", err)
	}
	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to verify title update: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("saved turn not found or not owned by user")
	}
	var promptText, responseText string
	if err = tx.QueryRow(`SELECT prompt_text, response_text FROM saved_turns WHERE id = ? AND user_id = ?`, turnID, userID).Scan(&promptText, &responseText); err != nil {
		return fmt.Errorf("failed to load saved turn after title update: %w", err)
	}
	if err = rebuildSavedTurnChunksTx(tx, turnID, userID, title, promptText, responseText, now); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit saved turn title update: %w", err)
	}
	return nil
}

func IncrementSavedTurnAutoTitleFailures(userID string, turnID int64) (int, error) {
	if db == nil {
		return 0, fmt.Errorf("database not initialized")
	}

	now := time.Now().UTC()
	res, err := db.Exec(`
		UPDATE saved_turns
		SET auto_title_failures = auto_title_failures + 1, updated_at = ?
		WHERE id = ? AND user_id = ?`, now, turnID, userID)
	if err != nil {
		return 0, fmt.Errorf("failed to increment saved turn auto title failures: %w", err)
	}
	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("failed to verify auto title failure increment: %w", err)
	}
	if rowsAffected == 0 {
		return 0, fmt.Errorf("saved turn not found or not owned by user")
	}

	var failures int
	if err := db.QueryRow(`
		SELECT auto_title_failures
		FROM saved_turns
		WHERE id = ? AND user_id = ?`, turnID, userID).Scan(&failures); err != nil {
		return 0, fmt.Errorf("failed to read saved turn auto title failures: %w", err)
	}
	return failures, nil
}

// InsertMemory saves a new memory entry into the database.
func InsertMemory(userID, fullText string) (int64, error) {
	if db == nil {
		return 0, fmt.Errorf("database not initialized")
	}
	if err := ensureMemoryRetentionSchema(); err != nil {
		return 0, err
	}

	tx, err := db.Begin()
	if err != nil {
		return 0, fmt.Errorf("failed to start memory insert: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	tier, importance, pinned := classifyMemoryRetention(fullText, "raw_interaction")
	now := time.Now().UTC()
	result, err := tx.Exec(`
		INSERT INTO memories (user_id, full_text, hit_count, memory_type, last_accessed_at, importance_score, pinned, memory_tier)
		VALUES (?, ?, 0, 'raw_interaction', ?, ?, ?, ?)`, userID, fullText, now, importance, boolToInt(pinned), tier)
	if err != nil {
		return 0, fmt.Errorf("failed to insert memory: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to get inserted memory id: %w", err)
	}

	if err = insertMemoryChunksTx(tx, id, userID, fullText, now); err != nil {
		return 0, err
	}

	if err = tx.Commit(); err != nil {
		return 0, fmt.Errorf("failed to commit memory insert: %w", err)
	}

	return id, nil
}

func rebuildSavedTurnChunksTx(tx *sql.Tx, savedTurnID int64, userID, title, promptText, responseText string, createdAt time.Time) error {
	if err := deleteSavedTurnChunksTx(tx, savedTurnID, userID); err != nil {
		return err
	}

	fullText := buildSavedTurnSearchDocument(title, promptText, responseText)
	chunks := chunkBufferedContent(fullText, memoryChunkSize, memoryChunkOverlap)
	if len(chunks) == 0 {
		return nil
	}

	stmt, err := tx.Prepare(`
		INSERT INTO saved_turn_chunks (saved_turn_id, user_id, chunk_index, chunk_text, hit_count, created_at)
		VALUES (?, ?, ?, ?, 0, ?)`)
	if err != nil {
		return fmt.Errorf("failed to prepare saved turn chunk insert: %w", err)
	}
	defer stmt.Close()

	for _, chunk := range chunks {
		result, err := stmt.Exec(savedTurnID, userID, chunk.Index, chunk.Text, createdAt)
		if err != nil {
			return fmt.Errorf("failed to insert saved turn chunk %d: %w", chunk.Index, err)
		}
		chunkID, err := result.LastInsertId()
		if err != nil {
			return fmt.Errorf("failed to read saved turn chunk id: %w", err)
		}
		if _, err := tx.Exec(`
			INSERT INTO saved_turn_chunks_fts(rowid, chunk_text, saved_turn_id, user_id, chunk_index)
			VALUES (?, ?, ?, ?, ?)
		`, chunkID, buildFTSIndexedText(chunk.Text), savedTurnID, userID, chunk.Index); err != nil {
			return fmt.Errorf("failed to index saved turn chunk: %w", err)
		}
		if err := upsertSavedTurnChunkEmbeddingTx(tx, chunkID, chunk.Text); err != nil {
			return err
		}
	}

	return nil
}

func deleteSavedTurnChunksTx(tx *sql.Tx, savedTurnID int64, userID string) error {
	rows, err := tx.Query(`SELECT id FROM saved_turn_chunks WHERE saved_turn_id = ? AND user_id = ?`, savedTurnID, userID)
	if err != nil {
		return fmt.Errorf("failed to query saved turn chunks for delete: %w", err)
	}
	var chunkIDs []int64
	for rows.Next() {
		var chunkID int64
		if scanErr := rows.Scan(&chunkID); scanErr != nil {
			rows.Close()
			return fmt.Errorf("failed to scan saved turn chunk id for delete: %w", scanErr)
		}
		chunkIDs = append(chunkIDs, chunkID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("failed to iterate saved turn chunk ids for delete: %w", err)
	}
	rows.Close()

	for _, chunkID := range chunkIDs {
		if _, err := tx.Exec(`DELETE FROM saved_turn_chunk_embeddings WHERE chunk_id = ?`, chunkID); err != nil {
			return fmt.Errorf("failed to delete saved turn chunk embedding: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM saved_turn_chunks_fts WHERE rowid = ?`, chunkID); err != nil {
			return fmt.Errorf("failed to delete saved turn chunk fts row: %w", err)
		}
	}
	if _, err := tx.Exec(`DELETE FROM saved_turn_chunks WHERE saved_turn_id = ? AND user_id = ?`, savedTurnID, userID); err != nil {
		return fmt.Errorf("failed to delete saved turn chunks: %w", err)
	}
	return nil
}

func insertMemoryChunksTx(tx *sql.Tx, memoryID int64, userID, fullText string, createdAt time.Time) error {
	chunks := chunkBufferedContent(fullText, memoryChunkSize, memoryChunkOverlap)
	if len(chunks) == 0 {
		return nil
	}

	stmt, err := tx.Prepare(`
		INSERT INTO memory_chunks (memory_id, user_id, chunk_index, chunk_text, hit_count, created_at)
		VALUES (?, ?, ?, ?, 0, ?)`)
	if err != nil {
		return fmt.Errorf("failed to prepare memory chunk insert: %w", err)
	}
	defer stmt.Close()

	for _, chunk := range chunks {
		result, err := stmt.Exec(memoryID, userID, chunk.Index, chunk.Text, createdAt)
		if err != nil {
			return fmt.Errorf("failed to insert memory chunk %d: %w", chunk.Index, err)
		}
		chunkID, err := result.LastInsertId()
		if err != nil {
			return fmt.Errorf("failed to read memory chunk id: %w", err)
		}
		if _, err := tx.Exec(`
			INSERT INTO memory_chunks_fts(rowid, chunk_text, memory_id, user_id, chunk_index)
			VALUES (?, ?, ?, ?, ?)
		`, chunkID, buildFTSIndexedText(chunk.Text), memoryID, userID, chunk.Index); err != nil {
			return fmt.Errorf("failed to index memory chunk: %w", err)
		}
		if err := upsertMemoryChunkEmbeddingTx(tx, chunkID, chunk.Text); err != nil {
			return err
		}
	}

	return nil
}

func upsertMemoryChunkEmbeddingTx(tx *sql.Tx, chunkID int64, text string) error {
	vector, modelName := buildBufferedEmbedding(text, BufferedEmbeddingUsageDocument)
	if len(vector) == 0 {
		return nil
	}
	if strings.TrimSpace(modelName) == "" {
		modelName = webEmbeddingModel
	}
	embeddingJSON, err := json.Marshal(vector)
	if err != nil {
		return fmt.Errorf("failed to marshal memory embedding: %w", err)
	}
	if _, err := tx.Exec(`
		INSERT INTO memory_chunk_embeddings (
			chunk_id, embedding_model, embedding_dim, embedding_json, embedding_blob, updated_at
		) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(chunk_id) DO UPDATE SET
			embedding_model = excluded.embedding_model,
			embedding_dim = excluded.embedding_dim,
			embedding_json = excluded.embedding_json,
			embedding_blob = excluded.embedding_blob,
			updated_at = excluded.updated_at
	`, chunkID, modelName, len(vector), string(embeddingJSON), encodeEmbeddingBlob(vector), time.Now().UTC()); err != nil {
		return fmt.Errorf("failed to store memory chunk embedding: %w", err)
	}
	return nil
}

func upsertSavedTurnChunkEmbeddingTx(tx *sql.Tx, chunkID int64, text string) error {
	vector, modelName := buildBufferedEmbedding(text, BufferedEmbeddingUsageDocument)
	if len(vector) == 0 {
		return nil
	}
	if strings.TrimSpace(modelName) == "" {
		modelName = webEmbeddingModel
	}
	embeddingJSON, err := json.Marshal(vector)
	if err != nil {
		return fmt.Errorf("failed to marshal saved turn embedding: %w", err)
	}
	if _, err := tx.Exec(`
		INSERT INTO saved_turn_chunk_embeddings (
			chunk_id, embedding_model, embedding_dim, embedding_json, embedding_blob, updated_at
		) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(chunk_id) DO UPDATE SET
			embedding_model = excluded.embedding_model,
			embedding_dim = excluded.embedding_dim,
			embedding_json = excluded.embedding_json,
			embedding_blob = excluded.embedding_blob,
			updated_at = excluded.updated_at
	`, chunkID, modelName, len(vector), string(embeddingJSON), encodeEmbeddingBlob(vector), time.Now().UTC()); err != nil {
		return fmt.Errorf("failed to store saved turn chunk embedding: %w", err)
	}
	return nil
}

// IncrementHitCount increases the hit counter for a specific memory entry.
func IncrementHitCount(memoryID int64) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	if err := ensureMemoryRetentionSchema(); err != nil {
		return err
	}
	query := "UPDATE memories SET hit_count = hit_count + 1, last_accessed_at = ? WHERE id = ?"
	_, err := db.Exec(query, time.Now().UTC(), memoryID)
	return err
}

func IncrementMemoryChunkHitCount(chunkID int64) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	query := "UPDATE memory_chunks SET hit_count = hit_count + 1 WHERE id = ?"
	_, err := db.Exec(query, chunkID)
	return err
}

// MemoryEntry represents a single memory record.
type MemoryEntry struct {
	ID              int64     `json:"id"`
	UserID          string    `json:"user_id"`
	FullText        string    `json:"full_text"`
	HitCount        int       `json:"hit_count"`
	CreatedAt       time.Time `json:"created_at"`
	MemoryType      string    `json:"memory_type"`
	LastAccessedAt  time.Time `json:"last_accessed_at,omitempty"`
	ImportanceScore float64   `json:"importance_score,omitempty"`
	Pinned          bool      `json:"pinned,omitempty"`
	MemoryTier      string    `json:"memory_tier,omitempty"`
}

type MemoryChunkMatch struct {
	MemoryEntry
	ChunkID     int64   `json:"chunk_id"`
	ChunkIndex  int     `json:"chunk_index"`
	ChunkText   string  `json:"chunk_text"`
	FTSScore    float64 `json:"fts_score,omitempty"`
	VectorScore float64 `json:"vector_score,omitempty"`
	HybridScore float64 `json:"hybrid_score,omitempty"`
}

type SavedTurnChunkMatch struct {
	SavedTurnEntry
	ChunkID     int64   `json:"chunk_id"`
	ChunkIndex  int     `json:"chunk_index"`
	ChunkText   string  `json:"chunk_text"`
	FTSScore    float64 `json:"fts_score,omitempty"`
	VectorScore float64 `json:"vector_score,omitempty"`
	HybridScore float64 `json:"hybrid_score,omitempty"`
}

// SearchMemories searches full_text memories belonging to the user.
func SearchMemories(userID, queryStr string) ([]MemoryEntry, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if err := ensureMemoryRetentionSchema(); err != nil {
		return nil, err
	}

	searchPattern := "%" + queryStr + "%"

	query := `
	SELECT id, user_id, full_text, hit_count, created_at, memory_type,
	       COALESCE(last_accessed_at, created_at), COALESCE(importance_score, 0.25), COALESCE(pinned, 0), COALESCE(memory_tier, 'ephemeral')
	FROM memories
	WHERE user_id = ? AND full_text LIKE ?
	ORDER BY created_at DESC
	LIMIT 10`

	rows, err := db.Query(query, userID, searchPattern)
	if err != nil {
		return nil, fmt.Errorf("search failed: %w", err)
	}
	defer rows.Close()

	var results []MemoryEntry
	for rows.Next() {
		var m MemoryEntry
		var pinned int
		var lastAccessedRaw string
		if err := rows.Scan(&m.ID, &m.UserID, &m.FullText, &m.HitCount, &m.CreatedAt, &m.MemoryType, &lastAccessedRaw, &m.ImportanceScore, &pinned, &m.MemoryTier); err != nil {
			return nil, err
		}
		m.LastAccessedAt = parseSQLiteTime(lastAccessedRaw, m.CreatedAt)
		m.Pinned = pinned != 0
		results = append(results, m)
	}

	return results, nil
}

// SearchMemoriesMultiQuery searches with multiple candidate queries and merges results.
func SearchMemoriesMultiQuery(userID string, queryStrs []string) ([]MemoryEntry, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	seen := make(map[int64]bool)
	var merged []MemoryEntry

	for _, queryStr := range queryStrs {
		trimmed := strings.TrimSpace(queryStr)
		if trimmed == "" {
			continue
		}

		results, err := SearchMemories(userID, trimmed)
		if err != nil {
			return nil, err
		}

		for _, result := range results {
			if seen[result.ID] {
				continue
			}
			seen[result.ID] = true
			merged = append(merged, result)
			if len(merged) >= 10 {
				return merged, nil
			}
		}
	}

	return merged, nil
}

func SearchMemoryChunkMatches(userID, queryStr string, limit int) ([]MemoryChunkMatch, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	trimmed := strings.TrimSpace(queryStr)
	if trimmed == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	results, err := hybridSearchMemoryChunkMatches(userID, trimmed, limit)
	if err != nil {
		return nil, err
	}
	if len(results) > 0 {
		return results, nil
	}
	return searchMemoryChunkMatchesLike(userID, trimmed, limit)
}

func searchMemoryChunkMatchesLike(userID, queryStr string, limit int) ([]MemoryChunkMatch, error) {
	searchPattern := "%" + queryStr + "%"
	rows, err := db.Query(`
		SELECT
			m.id, m.user_id, m.full_text, m.hit_count, m.created_at, m.memory_type,
			mc.id, mc.chunk_index, mc.chunk_text
		FROM memory_chunks mc
		INNER JOIN memories m ON m.id = mc.memory_id
		WHERE mc.user_id = ? AND mc.chunk_text LIKE ?
		ORDER BY m.created_at DESC, mc.chunk_index ASC
		LIMIT ?`, userID, searchPattern, limit)
	if err != nil {
		return nil, fmt.Errorf("memory chunk like search failed: %w", err)
	}
	defer rows.Close()

	var results []MemoryChunkMatch
	for rows.Next() {
		var match MemoryChunkMatch
		if err := rows.Scan(
			&match.ID,
			&match.UserID,
			&match.FullText,
			&match.HitCount,
			&match.CreatedAt,
			&match.MemoryType,
			&match.ChunkID,
			&match.ChunkIndex,
			&match.ChunkText,
		); err != nil {
			return nil, fmt.Errorf("failed to scan memory chunk like match: %w", err)
		}
		results = append(results, match)
	}
	return results, rows.Err()
}

func searchMemoryChunkMatchesFTS(userID, queryStr string, limit int) ([]MemoryChunkMatch, error) {
	ftsQuery := buildBufferedFTSQuery(queryStr)
	if strings.TrimSpace(ftsQuery) == "" {
		return nil, nil
	}
	rows, err := db.Query(`
		SELECT
			m.id, m.user_id, m.full_text, m.hit_count, m.created_at, m.memory_type,
			mc.id, mc.chunk_index, mc.chunk_text, bm25(memory_chunks_fts)
		FROM memory_chunks_fts
		JOIN memory_chunks mc ON mc.id = memory_chunks_fts.rowid
		JOIN memories m ON m.id = mc.memory_id
		WHERE memory_chunks_fts MATCH ?
		  AND mc.user_id = ?
		ORDER BY bm25(memory_chunks_fts), m.created_at DESC, mc.chunk_index ASC
		LIMIT ?
	`, ftsQuery, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("memory chunk fts search failed: %w", err)
	}
	defer rows.Close()

	var results []MemoryChunkMatch
	for rows.Next() {
		var match MemoryChunkMatch
		var bm25 float64
		if err := rows.Scan(
			&match.ID,
			&match.UserID,
			&match.FullText,
			&match.HitCount,
			&match.CreatedAt,
			&match.MemoryType,
			&match.ChunkID,
			&match.ChunkIndex,
			&match.ChunkText,
			&bm25,
		); err != nil {
			return nil, fmt.Errorf("failed to scan memory fts match: %w", err)
		}
		match.FTSScore = normalizeFTSScore(bm25)
		results = append(results, match)
	}
	return results, rows.Err()
}

func searchMemoryChunkMatchesVector(userID, queryStr string, limit int) ([]MemoryChunkMatch, error) {
	hits, err := rankCachedVectors(userID, queryStr, limit, false)
	if err != nil {
		return nil, err
	}
	results := make([]MemoryChunkMatch, 0, len(hits))
	for _, hit := range hits {
		var match MemoryChunkMatch
		err := db.QueryRow(`SELECT m.id,m.user_id,m.full_text,m.hit_count,m.created_at,m.memory_type,mc.id,mc.chunk_index,mc.chunk_text FROM memory_chunks mc JOIN memories m ON m.id=mc.memory_id WHERE mc.id=? AND mc.user_id=? AND m.user_id=?`, hit.chunkID, userID, userID).Scan(&match.ID, &match.UserID, &match.FullText, &match.HitCount, &match.CreatedAt, &match.MemoryType, &match.ChunkID, &match.ChunkIndex, &match.ChunkText)
		if err == sql.ErrNoRows {
			continue
		} // Deleted after the immutable snapshot was taken.
		if err != nil {
			return nil, err
		}
		match.VectorScore = hit.score
		results = append(results, match)
	}
	return results, nil
}

func hybridSearchMemoryChunkMatches(userID, queryStr string, limit int) ([]MemoryChunkMatch, error) {
	ftsLimit := max(limit*3, limit)
	ftsMatches, err := searchMemoryChunkMatchesFTS(userID, queryStr, ftsLimit)
	if err != nil {
		ftsMatches = nil
	}
	vectorMatches, err := searchMemoryChunkMatchesVector(userID, queryStr, ftsLimit)
	if err != nil {
		vectorMatches = nil
	}
	if len(ftsMatches) == 0 && len(vectorMatches) == 0 {
		return nil, nil
	}

	merged := make(map[string]MemoryChunkMatch, len(ftsMatches)+len(vectorMatches))
	for _, match := range ftsMatches {
		match.HybridScore = match.FTSScore
		key := fmt.Sprintf("%d:%d", match.ID, match.ChunkIndex)
		merged[key] = match
	}
	for _, match := range vectorMatches {
		key := fmt.Sprintf("%d:%d", match.ID, match.ChunkIndex)
		existing, ok := merged[key]
		if ok {
			existing.VectorScore = match.VectorScore
			existing.HybridScore = (existing.FTSScore * 0.65) + (match.VectorScore * 0.35)
			merged[key] = existing
			continue
		}
		match.HybridScore = match.VectorScore * 0.35
		merged[key] = match
	}

	ranked := make([]MemoryChunkMatch, 0, len(merged))
	for _, match := range merged {
		ranked = append(ranked, match)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if math.Abs(ranked[i].HybridScore-ranked[j].HybridScore) < 1e-9 {
			if ranked[i].CreatedAt.Equal(ranked[j].CreatedAt) {
				return ranked[i].ChunkIndex < ranked[j].ChunkIndex
			}
			return ranked[i].CreatedAt.After(ranked[j].CreatedAt)
		}
		return ranked[i].HybridScore > ranked[j].HybridScore
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	return ranked, nil
}

func SearchMemoryChunkMatchesMultiQuery(userID string, queryStrs []string, limit int) ([]MemoryChunkMatch, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if limit <= 0 {
		limit = 10
	}

	seen := make(map[string]bool)
	var merged []MemoryChunkMatch

	for _, queryStr := range queryStrs {
		trimmed := strings.TrimSpace(queryStr)
		if trimmed == "" {
			continue
		}

		results, err := SearchMemoryChunkMatches(userID, trimmed, limit)
		if err != nil {
			return nil, err
		}

		for _, result := range results {
			key := fmt.Sprintf("%d:%d", result.ID, result.ChunkIndex)
			if seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, result)
			if len(merged) >= limit {
				return merged, nil
			}
		}
	}

	return merged, nil
}

// SearchMemoriesByRecent gets the most recent N memories for a user.
func SearchMemoriesByRecent(userID string, limit int) ([]MemoryEntry, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if err := ensureMemoryRetentionSchema(); err != nil {
		return nil, err
	}

	query := `
	SELECT id, user_id, full_text, hit_count, created_at, memory_type,
	       COALESCE(last_accessed_at, created_at), COALESCE(importance_score, 0.25), COALESCE(pinned, 0), COALESCE(memory_tier, 'ephemeral')
	FROM memories
	WHERE user_id = ?
	ORDER BY pinned DESC, importance_score DESC, last_accessed_at DESC, created_at DESC
	LIMIT ?`

	rows, err := db.Query(query, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("recent memories failed: %w", err)
	}
	defer rows.Close()

	var results []MemoryEntry
	for rows.Next() {
		var m MemoryEntry
		var pinned int
		var lastAccessedRaw string
		if err := rows.Scan(&m.ID, &m.UserID, &m.FullText, &m.HitCount, &m.CreatedAt, &m.MemoryType, &lastAccessedRaw, &m.ImportanceScore, &pinned, &m.MemoryTier); err != nil {
			return nil, err
		}
		m.LastAccessedAt = parseSQLiteTime(lastAccessedRaw, m.CreatedAt)
		m.Pinned = pinned != 0
		results = append(results, m)
	}

	return results, nil
}

// ReadMemory fetches the full_text of a specific memory by ID.
func ReadMemory(userID string, memoryID int64) (MemoryEntry, error) {
	var m MemoryEntry
	if db == nil {
		return m, fmt.Errorf("database not initialized")
	}
	if err := ensureMemoryRetentionSchema(); err != nil {
		return m, err
	}

	query := `
	SELECT id, user_id, full_text, hit_count, created_at, memory_type,
	       COALESCE(last_accessed_at, created_at), COALESCE(importance_score, 0.25), COALESCE(pinned, 0), COALESCE(memory_tier, 'ephemeral')
	FROM memories
	WHERE id = ? AND user_id = ?`

	var pinned int
	var lastAccessedRaw string
	err := db.QueryRow(query, memoryID, userID).Scan(&m.ID, &m.UserID, &m.FullText, &m.HitCount, &m.CreatedAt, &m.MemoryType, &lastAccessedRaw, &m.ImportanceScore, &pinned, &m.MemoryTier)
	if err != nil {
		if err == sql.ErrNoRows {
			return m, fmt.Errorf("memory not found")
		}
		return m, fmt.Errorf("failed to read memory: %w", err)
	}
	m.LastAccessedAt = parseSQLiteTime(lastAccessedRaw, m.CreatedAt)
	m.Pinned = pinned != 0

	return m, nil
}

// DeleteMemory removes an existing memory entry.
func DeleteMemory(userID string, memoryID int64) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to start memory delete: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	rows, err := tx.Query(`SELECT id FROM memory_chunks WHERE memory_id = ? AND user_id = ?`, memoryID, userID)
	if err != nil {
		return fmt.Errorf("failed to query memory chunks for delete: %w", err)
	}
	var chunkIDs []int64
	for rows.Next() {
		var chunkID int64
		if scanErr := rows.Scan(&chunkID); scanErr != nil {
			rows.Close()
			return fmt.Errorf("failed to scan memory chunk id for delete: %w", scanErr)
		}
		chunkIDs = append(chunkIDs, chunkID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("failed to iterate memory chunk ids for delete: %w", err)
	}
	rows.Close()

	for _, chunkID := range chunkIDs {
		if _, err := tx.Exec(`DELETE FROM memory_chunk_embeddings WHERE chunk_id = ?`, chunkID); err != nil {
			return fmt.Errorf("failed to delete memory chunk embedding: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM memory_chunks_fts WHERE rowid = ?`, chunkID); err != nil {
			return fmt.Errorf("failed to delete memory chunk fts row: %w", err)
		}
	}
	if _, err := tx.Exec(`DELETE FROM memory_chunks WHERE memory_id = ? AND user_id = ?`, memoryID, userID); err != nil {
		return fmt.Errorf("failed to delete memory chunks: %w", err)
	}

	res, err := tx.Exec(`
		DELETE FROM memories
		WHERE id = ? AND user_id = ?`, memoryID, userID)
	if err != nil {
		return fmt.Errorf("failed to delete memory: %w", err)
	}

	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("memory not found or not owned by user")
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit memory delete: %w", err)
	}

	return nil
}

// --- User Profile Facts ---

// UserProfileFact represents a structured key-value fact about the user.
type UserProfileFact struct {
	ID        int64     `json:"id"`
	UserID    string    `json:"user_id"`
	FactKey   string    `json:"fact_key"`
	FactValue string    `json:"fact_value"`
	Category  string    `json:"category"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// UpsertUserProfileFact inserts or updates a structured fact about the user.
// If a fact with the same user_id and fact_key already exists, its value is updated.
func UpsertUserProfileFact(userID, factKey, factValue, category, source string) (int64, error) {
	if db == nil {
		return 0, fmt.Errorf("database not initialized")
	}
	factKey = strings.TrimSpace(factKey)
	factValue = strings.TrimSpace(factValue)
	if factKey == "" || factValue == "" {
		return 0, fmt.Errorf("fact_key and fact_value must not be empty")
	}
	if category == "" {
		category = "general"
	}
	if source == "" {
		source = "llm"
	}

	now := time.Now().UTC()
	result, err := db.Exec(`
		INSERT INTO user_profile_facts (user_id, fact_key, fact_value, category, source, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, fact_key) DO UPDATE SET
			fact_value = excluded.fact_value,
			category = excluded.category,
			source = excluded.source,
			updated_at = excluded.updated_at
	`, userID, factKey, factValue, category, source, now, now)
	if err != nil {
		return 0, fmt.Errorf("failed to upsert user profile fact: %w", err)
	}
	return result.LastInsertId()
}

// GetUserProfileFacts returns all profile facts for a user, ordered by category then key.
func GetUserProfileFacts(userID string) ([]UserProfileFact, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	rows, err := db.Query(`
		SELECT id, user_id, fact_key, fact_value, category, source, created_at, updated_at
		FROM user_profile_facts
		WHERE user_id = ?
		ORDER BY category ASC, fact_key ASC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to query user profile facts: %w", err)
	}
	defer rows.Close()

	var facts []UserProfileFact
	for rows.Next() {
		var f UserProfileFact
		if err := rows.Scan(&f.ID, &f.UserID, &f.FactKey, &f.FactValue, &f.Category, &f.Source, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan user profile fact: %w", err)
		}
		facts = append(facts, f)
	}
	return facts, rows.Err()
}

// DeleteUserProfileFact removes a specific profile fact by user_id and fact_key.
func DeleteUserProfileFact(userID, factKey string) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	factKey = strings.TrimSpace(factKey)
	if factKey == "" {
		return fmt.Errorf("fact_key must not be empty")
	}

	result, err := db.Exec(`
		DELETE FROM user_profile_facts
		WHERE user_id = ? AND fact_key = ?
	`, userID, factKey)
	if err != nil {
		return fmt.Errorf("failed to delete user profile fact: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to check deleted rows: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("profile fact '%s' not found for user", factKey)
	}
	return nil
}

// DeleteUserProfileFactByID removes a specific profile fact by its numeric ID.
func DeleteUserProfileFactByID(userID string, factID int64) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	result, err := db.Exec(`
		DELETE FROM user_profile_facts
		WHERE id = ? AND user_id = ?
	`, factID, userID)
	if err != nil {
		return fmt.Errorf("failed to delete user profile fact by ID: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to check deleted rows: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("profile fact ID %d not found for user", factID)
	}
	return nil
}

// FormatUserProfileForPrompt builds a formatted string of all profile facts for system prompt injection.
func FormatUserProfileForPrompt(userID string) string {
	facts, err := GetUserProfileFacts(userID)
	if err != nil {
		log.Printf("[ToolRuntime] Failed to load user profile facts: %v", err)
		return ""
	}
	if len(facts) == 0 {
		return ""
	}

	categoryMap := make(map[string][]UserProfileFact)
	var categoryOrder []string
	for _, f := range facts {
		if _, exists := categoryMap[f.Category]; !exists {
			categoryOrder = append(categoryOrder, f.Category)
		}
		categoryMap[f.Category] = append(categoryMap[f.Category], f)
	}

	var sb strings.Builder
	for _, cat := range categoryOrder {
		sb.WriteString(fmt.Sprintf("[%s]\n", cat))
		for _, f := range categoryMap[cat] {
			sb.WriteString(fmt.Sprintf("- %s: %s\n", f.FactKey, f.FactValue))
		}
	}
	return strings.TrimSpace(sb.String())
}

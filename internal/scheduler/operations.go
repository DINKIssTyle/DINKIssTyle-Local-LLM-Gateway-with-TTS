package scheduler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrOperationConflict = errors.New("timer operation conflicts with recorded arguments or selected timer state")
	ErrOutcomeUnknown    = errors.New("timer commit outcome is unknown; reconcile the same operation before retrying")
)

// TimerOperation is server-authored execution context, never a model tool argument.
type TimerOperation struct {
	ID              string
	Tool            string
	Arguments       json.RawMessage
	ExpectedVersion string
}

type OperationResult struct {
	OperationID string `json:"operation_id"`
	Status      string `json:"status"`
	ID          string `json:"id"`
	Timer       *Timer `json:"timer,omitempty"`
}

// TimerVersion compares the entire observed state, not a second-resolution timestamp.
func TimerVersion(t Timer) string {
	b, _ := json.Marshal(t)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func canonicalOperationArguments(raw json.RawMessage) (string, error) {
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil || v == nil {
		return "", ErrInvalid
	}
	b, err := json.Marshal(v)
	return string(b), err
}

func (m *Manager) GetOperation(userID, id string) (OperationResult, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(id) == "" {
		return OperationResult{}, ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var raw string
	err := m.store.conn().QueryRow(`SELECT result FROM timer_operations WHERE user_id=? AND operation_id=?`, userID, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return OperationResult{}, ErrNotFound
	}
	var result OperationResult
	if err == nil {
		err = json.Unmarshal([]byte(raw), &result)
	}
	return result, err
}

// ApplyOperation commits the timer and its durable receipt together. Replaying a
// committed operation returns its historical receipt, even after the timer fires.
func (m *Manager) ApplyOperation(ctx context.Context, userID string, op TimerOperation) (OperationResult, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(op.ID) == "" {
		return OperationResult{}, ErrInvalid
	}
	args, err := canonicalOperationArguments(op.Arguments)
	if err != nil {
		return OperationResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return OperationResult{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	tx, err := m.store.db.BeginTx(ctx, nil)
	if err != nil {
		return OperationResult{}, err
	}
	defer tx.Rollback()
	var oldTool, oldArgs, raw string
	err = tx.QueryRow(`SELECT tool, arguments, result FROM timer_operations WHERE user_id=? AND operation_id=?`, userID, op.ID).Scan(&oldTool, &oldArgs, &raw)
	if err == nil {
		if oldTool != op.Tool || oldArgs != args {
			return OperationResult{}, ErrOperationConflict
		}
		var result OperationResult
		err = json.Unmarshal([]byte(raw), &result)
		return result, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return OperationResult{}, err
	}
	// The clone uses the same transaction and a separate mutex. Its wake channel is
	// nil; the real scheduler is woken only after the transaction commits.
	worker := &Manager{store: &store{db: m.store.db, tx: tx}, nowFunc: m.nowFunc}
	result := OperationResult{OperationID: op.ID}
	var target struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(op.Arguments, &target); err != nil {
		return result, err
	}
	if op.Tool == "update_timer" || op.Tool == "delete_timer" {
		if m.inFlight[target.ID] {
			return result, ErrOperationConflict
		}
		current, err := worker.Get(userID, target.ID)
		if err != nil {
			return result, err
		}
		if op.ExpectedVersion == "" || TimerVersion(current) != op.ExpectedVersion {
			return result, ErrOperationConflict
		}
	}
	switch op.Tool {
	case "create_timer":
		var req CreateRequest
		if err := json.Unmarshal(op.Arguments, &req); err != nil {
			return result, err
		}
		req.CreatedBy = "llm"
		timer, err := worker.Create(userID, req)
		if err != nil {
			return result, err
		}
		result.Status, result.ID, result.Timer = "created", timer.ID, &timer
	case "update_timer":
		var req UpdateRequest
		if err := json.Unmarshal(op.Arguments, &req); err != nil {
			return result, err
		}
		timer, err := worker.Update(userID, target.ID, req)
		if err != nil {
			return result, err
		}
		result.Status, result.ID, result.Timer = "updated", timer.ID, &timer
	case "delete_timer":
		if err := worker.Delete(userID, target.ID); err != nil {
			return result, err
		}
		result.Status, result.ID = "deleted", target.ID
	default:
		return result, fmt.Errorf("%w: unsupported timer operation", ErrInvalid)
	}
	rawResult, err := json.Marshal(result)
	if err != nil {
		return result, err
	}
	_, err = tx.Exec(`INSERT INTO timer_operations(user_id,operation_id,tool,arguments,result,created_at) VALUES(?,?,?,?,?,?)`, userID, op.ID, op.Tool, args, string(rawResult), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return OperationResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return OperationResult{}, fmt.Errorf("%w: %v", ErrOutcomeUnknown, err)
	}
	m.wake()
	return result, nil
}

package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestTimerOperationsReplayAfterRestartAndDeletion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "timers.db")
	m, err := NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	m.nowFunc = func() time.Time { return now }
	op := TimerOperation{ID: "request:node", Tool: "create_timer", Arguments: json.RawMessage(`{"title":"water","prompt":"drink","delay_minutes":30}`)}
	first, err := m.ApplyOperation(context.Background(), "u", op)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a lost response followed by a one-shot timer being removed.
	if err := m.Delete("u", first.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m, err = NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	replay, err := m.ApplyOperation(context.Background(), "u", op)
	if err != nil || replay.ID != first.ID || replay.Timer.RunAt != first.Timer.RunAt {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	rows, _ := m.List("u", true)
	if len(rows) != 0 {
		t.Fatal("replayed creation after timer disappeared")
	}
	if _, err := m.GetOperation("other", op.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account receipt: %v", err)
	}
	op.Arguments = json.RawMessage(`{"title":"other","prompt":"different","delay_minutes":30}`)
	if _, err := m.ApplyOperation(context.Background(), "u", op); !errors.Is(err, ErrOperationConflict) {
		t.Fatalf("argument collision: %v", err)
	}
}

func TestTimerOperationsConcurrentAndRelativeUpdate(t *testing.T) {
	m, err := NewManager(filepath.Join(t.TempDir(), "timers.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	m.nowFunc = func() time.Time { return now }
	op := TimerOperation{ID: "create", Tool: "create_timer", Arguments: json.RawMessage(`{"title":"water","prompt":"drink","delay_minutes":30}`)}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.ApplyOperation(context.Background(), "u", op); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	rows, err := m.List("u", true)
	if err != nil || len(rows) != 1 {
		t.Fatalf("duplicate timers: %d %v", len(rows), err)
	}
	args, _ := json.Marshal(map[string]any{"id": rows[0].ID, "delay_minutes": 60})
	update := TimerOperation{ID: "update", Tool: "update_timer", Arguments: args, ExpectedVersion: TimerVersion(rows[0])}
	first, err := m.ApplyOperation(context.Background(), "u", update)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(10 * time.Minute)
	replay, err := m.ApplyOperation(context.Background(), "u", update)
	if err != nil || replay.Timer.RunAt != first.Timer.RunAt {
		t.Fatalf("relative time shifted: %+v %v", replay, err)
	}
	update.ID = "stale-update"
	if _, err := m.ApplyOperation(context.Background(), "u", update); !errors.Is(err, ErrOperationConflict) {
		t.Fatalf("stale overwrite: %v", err)
	}
	delArgs, _ := json.Marshal(map[string]string{"id": first.ID})
	del := TimerOperation{ID: "delete", Tool: "delete_timer", Arguments: delArgs, ExpectedVersion: TimerVersion(*first.Timer)}
	if _, err := m.ApplyOperation(context.Background(), "u", del); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ApplyOperation(context.Background(), "u", del); err != nil {
		t.Fatal("delete replay", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	op.ID = "cancelled"
	if _, err := m.ApplyOperation(ctx, "u", op); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := m.GetOperation("u", "cancelled"); !errors.Is(err, ErrNotFound) {
		t.Fatal("cancelled operation persisted", err)
	}
}

func TestTimerOperationMigrationRollbackAndInFlightConflict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "timers.db")
	m, err := NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	delay := 60
	timer, err := m.Create("u", CreateRequest{Title: "existing", Prompt: "keep", DelayMinutes: &delay})
	if err != nil {
		t.Fatal(err)
	}
	// Emulate a database created before the additive operation-table migration.
	if _, err := m.store.db.Exec(`DROP TABLE timer_operations`); err != nil {
		t.Fatal(err)
	}
	m.Close()
	m, err = NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	rows, _ := m.List("u", true)
	if len(rows) != 1 || rows[0].ID != timer.ID {
		t.Fatal("migration changed existing timers")
	}
	args, _ := json.Marshal(map[string]any{"id": timer.ID, "title": "changed"})
	op := TimerOperation{ID: "update", Tool: "update_timer", Arguments: args, ExpectedVersion: TimerVersion(timer)}
	m.inFlight[timer.ID] = true
	if _, err := m.ApplyOperation(context.Background(), "u", op); !errors.Is(err, ErrOperationConflict) {
		t.Fatal("running timer mutated", err)
	}
	delete(m.inFlight, timer.ID)
	// A receipt-write failure must roll back the actual timer update too.
	if _, err := m.store.db.Exec(`CREATE TRIGGER reject_receipt BEFORE INSERT ON timer_operations BEGIN SELECT RAISE(ABORT, 'injected receipt failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ApplyOperation(context.Background(), "u", op); err == nil {
		t.Fatal("injected failure ignored")
	}
	current, err := m.Get("u", timer.ID)
	if err != nil || current.Title != "existing" {
		t.Fatal("non-atomic change", current, err)
	}
	if _, err := m.GetOperation("u", op.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("failed operation recorded", err)
	}
}

func TestDueTimerDoesNotDeleteRescheduledTimer(t *testing.T) {
	m, err := NewManager(filepath.Join(t.TempDir(), "timers.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	delay := 60
	timer, err := m.Create("u", CreateRequest{Title: "reschedule", Prompt: "keep", DelayMinutes: &delay})
	if err != nil {
		t.Fatal(err)
	}
	m.SetHooks(func(ctx context.Context, old Timer) (ExecutionResult, error) {
		later := 120
		_, err := m.Update("u", old.ID, UpdateRequest{DelayMinutes: &later})
		return ExecutionResult{}, err
	}, nil)
	m.runDueTimer(context.Background(), timer)
	current, err := m.Get("u", timer.ID)
	if err != nil || current.RunAt == timer.RunAt {
		t.Fatal("due snapshot removed rescheduled timer", current, err)
	}
}

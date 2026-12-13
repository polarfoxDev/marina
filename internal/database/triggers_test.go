package database

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/polarfoxDev/marina/internal/model"
)

func TestBackupTriggers(t *testing.T) {
	ctx := context.Background()
	db, err := InitDB(filepath.Join(t.TempDir(), "triggers.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	if err := db.AddOrUpdateSchedules(ctx, map[model.InstanceID]model.InstanceBackupSchedule{
		"a": {InstanceID: "a", ScheduleCron: "0 2 * * *"},
		"b": {InstanceID: "b", ScheduleCron: "0 3 * * *"},
	}); err != nil {
		t.Fatalf("AddOrUpdateSchedules: %v", err)
	}

	if _, err := db.RequestBackupTrigger(ctx, "missing"); !errors.Is(err, ErrUnknownInstance) {
		t.Fatalf("expected ErrUnknownInstance, got %v", err)
	}

	queued, err := db.RequestBackupTrigger(ctx, "a")
	if err != nil || !queued {
		t.Fatalf("first request: queued=%v err=%v", queued, err)
	}
	queued, err = db.RequestBackupTrigger(ctx, "a")
	if err != nil || queued {
		t.Fatalf("duplicate request should not queue: queued=%v err=%v", queued, err)
	}
	if _, err := db.RequestBackupTrigger(ctx, "b"); err != nil {
		t.Fatalf("request b: %v", err)
	}

	ids, err := db.ClaimBackupTriggers(ctx)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if len(ids) != 2 {
		t.Fatalf("expected 2 claimed triggers, got %v", ids)
	}

	ids, err = db.ClaimBackupTriggers(ctx)
	if err != nil || len(ids) != 0 {
		t.Fatalf("second claim should be empty: ids=%v err=%v", ids, err)
	}

	// After claiming, a new request can be queued again
	if queued, err := db.RequestBackupTrigger(ctx, "a"); err != nil || !queued {
		t.Fatalf("re-request: queued=%v err=%v", queued, err)
	}
	n, err := db.ClearBackupTriggers(ctx)
	if err != nil || n != 1 {
		t.Fatalf("clear: n=%d err=%v", n, err)
	}
}

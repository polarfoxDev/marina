package runner

import (
	"context"
	"testing"
	"time"
)

// Stop must cancel running backups (via baseCtx) and wait for them to finish
// their cleanup before returning.
func TestStopCancelsAndWaitsForRunningBackups(t *testing.T) {
	r := New(nil, nil, nil, nil, "", "")

	cleanedUp := make(chan struct{})
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		<-r.baseCtx.Done()                // backup notices cancellation...
		time.Sleep(50 * time.Millisecond) // ...and runs its cleanup
		close(cleanedUp)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := r.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	select {
	case <-cleanedUp:
	default:
		t.Fatal("Stop returned before the running backup finished its cleanup")
	}
	if !r.stopping {
		t.Fatal("runner not marked as stopping")
	}
}

func TestStopTimesOutWhenBackupDoesNotFinish(t *testing.T) {
	r := New(nil, nil, nil, nil, "", "")
	r.wg.Add(1) // a backup that never finishes
	defer r.wg.Done()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := r.Stop(ctx); err == nil {
		t.Fatal("Stop returned nil although a backup was still running")
	}
}

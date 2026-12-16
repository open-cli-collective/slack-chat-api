package filelock

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestTryLockAndLockWithin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := TryLock(path); !errors.Is(err, ErrBusy) {
		t.Fatalf("TryLock on a held lock: %v, want ErrBusy", err)
	}
	start := time.Now()
	if _, err := LockWithin(path, 60*time.Millisecond); !errors.Is(err, ErrBusy) {
		t.Fatalf("LockWithin on a held lock: %v, want ErrBusy", err)
	}
	if waited := time.Since(start); waited < 60*time.Millisecond {
		t.Fatalf("LockWithin gave up after %v, before its wait", waited)
	}

	go func() { time.Sleep(40 * time.Millisecond); unlock() }()
	again, err := LockWithin(path, 5*time.Second)
	if err != nil {
		t.Fatalf("LockWithin after the holder let go: %v", err)
	}
	again()
	free, err := TryLock(path)
	if err != nil {
		t.Fatalf("TryLock on a free lock: %v", err)
	}
	free()
}

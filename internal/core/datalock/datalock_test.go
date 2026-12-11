package datalock

import (
	"errors"
	"os"
	"testing"
)

func TestAcquireAndContention(t *testing.T) {
	dir := t.TempDir()

	lock1, info1, err := Acquire(dir, KindDesktop)
	if err != nil {
		t.Fatalf("first Acquire failed: %v", err)
	}
	defer lock1.Close()

	if info1.Kind != KindDesktop || info1.PID != os.Getpid() {
		t.Fatalf("unexpected lock1 info: %+v", info1)
	}

	if err := lock1.SetRemoteAddr("127.0.0.1:45678"); err != nil {
		t.Fatalf("SetRemoteAddr failed: %v", err)
	}

	// Second acquire must fail with ErrLocked and return the holder's metadata.
	lock2, holder, err := Acquire(dir, KindTUI)
	if !errors.Is(err, ErrLocked) {
		if lock2 != nil {
			lock2.Close()
		}
		t.Fatalf("expected ErrLocked, got err=%v", err)
	}
	if holder.Kind != KindDesktop || holder.PID != os.Getpid() || holder.RemoteAddr != "127.0.0.1:45678" {
		t.Fatalf("unexpected holder info: %+v", holder)
	}

	// Releasing lock1 allows subsequent acquisition.
	if err := lock1.Close(); err != nil {
		t.Fatalf("lock1.Close failed: %v", err)
	}
	lock3, info3, err := Acquire(dir, KindTUI)
	if err != nil {
		t.Fatalf("Acquire after Close failed: %v", err)
	}
	defer lock3.Close()
	if info3.Kind != KindTUI {
		t.Fatalf("expected KindTUI, got %q", info3.Kind)
	}
}

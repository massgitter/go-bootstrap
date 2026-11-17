package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

type mockLocker struct {
	acquired bool
	released bool
	err      error
}

func (m *mockLocker) AcquireLock(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return m.acquired, m.err
}

func (m *mockLocker) ReleaseLock(ctx context.Context, key string) error {
	m.released = true
	return nil
}

func TestScheduler_Lifecycle(t *testing.T) {
	s := New(nil)

	var runCount int32
	_, err := s.AddFunc("@every 1s", func() {
		atomic.AddInt32(&runCount, 1)
	})
	if err != nil {
		t.Fatalf("add func failed: %v", err)
	}

	s.Start()
	time.Sleep(100 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := s.Stop(ctx); err != nil {
		t.Fatalf("stop scheduler failed: %v", err)
	}
}

func TestWithDistributedLock_Acquired(t *testing.T) {
	locker := &mockLocker{acquired: true}

	var executed bool
	fn := WithDistributedLock(locker, "test-lock-key", 5*time.Second, nil, func(ctx context.Context) {
		executed = true
	})

	fn()

	if !executed {
		t.Fatal("expected job to execute when lock was acquired")
	}
	if !locker.released {
		t.Fatal("expected lock to be released after execution")
	}
}

func TestWithDistributedLock_SkippedWhenHeld(t *testing.T) {
	locker := &mockLocker{acquired: false}

	var executed bool
	fn := WithDistributedLock(locker, "test-lock-key", 5*time.Second, nil, func(ctx context.Context) {
		executed = true
	})

	fn()

	if executed {
		t.Fatal("expected job to be skipped when lock was not acquired")
	}
}

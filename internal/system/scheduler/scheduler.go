// Package scheduler provides background job scheduling with cron expressions,
// graceful shutdown lifecycle integration, and distributed locking via Redis
// to guarantee single-execution across horizontal microservice pods.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

type DistributedLocker interface {
	AcquireLock(ctx context.Context, key string, ttl time.Duration) (bool, error)
	ReleaseLock(ctx context.Context, key string) error
}

type Scheduler struct {
	cron    *cron.Cron
	logger  *slog.Logger
	mu      sync.Mutex
	running bool
}

func New(logger *slog.Logger) *Scheduler {
	if logger == nil {
		logger = slog.Default()
	}

	c := cron.New(cron.WithSeconds(), cron.WithChain(
		cron.Recover(cron.DefaultLogger),
	))

	return &Scheduler{
		cron:   c,
		logger: logger,
	}
}

// AddFunc registers a function to be executed according to the cron spec.
// Spec supports 6 fields: seconds, minutes, hours, day of month, month, day of week.
// e.g. "0 0 * * * *" runs at the top of every hour.
func (s *Scheduler) AddFunc(spec string, cmd func()) (cron.EntryID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id, err := s.cron.AddFunc(spec, cmd)
	if err != nil {
		return 0, fmt.Errorf("register cron job %q: %w", spec, err)
	}
	return id, nil
}

// Start begins scheduling in a background goroutine.
func (s *Scheduler) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.running {
		return
	}
	s.cron.Start()
	s.running = true
	s.logger.Info("Background task scheduler started")
}

// Stop halts the scheduler and waits for in-flight jobs to complete within the given context.
func (s *Scheduler) Stop(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.running {
		return nil
	}

	stopCtx := s.cron.Stop()
	s.running = false
	s.logger.Info("Stopping background task scheduler, waiting for in-flight jobs...")

	select {
	case <-stopCtx.Done():
		s.logger.Info("Background task scheduler stopped gracefully")
		return nil
	case <-ctx.Done():
		return errors.New("scheduler shutdown timeout exceeded while waiting for jobs to complete")
	}
}

// WithDistributedLock wraps a job with a distributed lock so that only one pod executes it at any time.
func WithDistributedLock(
	locker DistributedLocker,
	lockKey string,
	ttl time.Duration,
	logger *slog.Logger,
	job func(ctx context.Context),
) func() {
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), ttl)
		defer cancel()

		acquired, err := locker.AcquireLock(ctx, lockKey, ttl)
		if err != nil {
			if logger != nil {
				logger.Error("Failed to acquire distributed lock for scheduled job", "key", lockKey, "error", err)
			}
			return
		}
		if !acquired {
			if logger != nil {
				logger.Debug("Scheduled job skipped: lock already held by another pod", "key", lockKey)
			}
			return
		}

		defer func() {
			relCtx, relCancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer relCancel()
			_ = locker.ReleaseLock(relCtx, lockKey)
		}()

		job(ctx)
	}
}

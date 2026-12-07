package splits

import (
	"context"
	"log/slog"
	"time"
)

// Scheduler periodically runs the recovery pass, re-sending any transfers left
// pending by a crash between the database commit and the provider call (ADR-005).
type Scheduler struct {
	svc    *Service
	log    *slog.Logger
	ticker *time.Ticker
	done   chan struct{}
}

// NewScheduler builds a scheduler.
func NewScheduler(svc *Service, log *slog.Logger, interval time.Duration) *Scheduler {
	return &Scheduler{svc: svc, log: log, ticker: time.NewTicker(interval), done: make(chan struct{})}
}

// Start runs the recovery loop until Stop is called.
func (s *Scheduler) Start(ctx context.Context) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.done:
				return
			case <-s.ticker.C:
				if err := s.svc.RunRecovery(ctx); err != nil {
					s.log.Error("recovery pass failed", "error", err)
				}
			}
		}
	}()
}

// Stop halts the scheduler.
func (s *Scheduler) Stop() {
	s.ticker.Stop()
	close(s.done)
}

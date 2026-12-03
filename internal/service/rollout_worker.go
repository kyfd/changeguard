package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/kyfd/changeguard/internal/integration"
	"github.com/kyfd/changeguard/internal/model"
	"github.com/kyfd/changeguard/internal/store"
)

const rolloutPullConcurrency = 4

// RunRolloutObservation polls at startup and periodically until the service
// stops. A round finishes before the next page, so slow upstreams do not
// accumulate goroutines and a failed pull never holds back the cursor.
func (s *Service) RunRolloutObservation(ctx context.Context, org string, observer RolloutObserver, interval time.Duration, report func(error)) {
	if org == "" || observer == nil || interval <= 0 {
		return
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	var cursor int64
	for ctx.Err() == nil {
		due, next, err := s.store.DueRolloutObservations(ctx, org, cursor)
		if err != nil {
			if report != nil && ctx.Err() == nil {
				report(err)
			}
		} else {
			cursor = next
			work := make(chan store.RolloutDue, len(due))
			for _, window := range due {
				if observer.Allows(org, window.Metric) {
					work <- window
				}
			}
			close(work)
			var group sync.WaitGroup
			for range min(len(work), rolloutPullConcurrency) {
				group.Go(func() {
					for window := range work {
						if ctx.Err() != nil {
							return
						}
						if err := s.pullRolloutObservation(ctx, org, window, observer); err != nil && report != nil && ctx.Err() == nil &&
							!errors.Is(err, store.ErrRolloutState) && !errors.Is(err, store.ErrNotFound) {
							report(err)
						}
					}
				})
			}
			group.Wait()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) pullRolloutObservation(ctx context.Context, org string, due store.RolloutDue, observer RolloutObserver) error {
	query, err := s.store.PrepareAutomaticRollout(ctx, org, due)
	if err != nil {
		return err
	}
	// The prepare lock/transaction is already closed. The trusted client
	// enforces the exact timestamps, series labels and sample layout.
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	result, err := observer.Observe(readCtx, query)
	cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	switch {
	case err == nil:
		return s.store.RecordAutomaticRollout(ctx, org, due, &result, "")
	case errors.Is(err, integration.ErrPrometheusWaiting):
		return s.store.RecordAutomaticRollout(ctx, org, due, nil, model.RolloutPullWaiting)
	default:
		return s.store.RecordAutomaticRollout(ctx, org, due, nil, model.RolloutPullUnavailable)
	}
}

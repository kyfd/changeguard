package store

import (
	"context"
	"strconv"
	"time"

	"github.com/kyfd/changeguard/internal/model"
)

const (
	rolloutScanLimit  = 128
	rolloutBatchLimit = 16
)

// RolloutDue is a discovery hint, not permission to pull or persist evidence.
// The transaction rechecks the state and pins on both sides of the network read.
type RolloutDue struct {
	ID, Metric string
	Revision   uint64
}

func (w RolloutDue) action() model.RolloutActionInput {
	return model.RolloutActionInput{Action: model.RolloutRefresh, Revision: w.Revision}
}

// DueRolloutObservations scans one bounded page in insertion order. Always
// advance past examined rows, including failures; zero wraps at the tail.
// A restarted worker can rediscover windows without durable claims or leases.
func (s *Store) DueRolloutObservations(ctx context.Context, org string, after int64) ([]RolloutDue, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, after, err
	}
	if backend, ok := s.backend.(*postgresBackend); ok {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return backend.dueRolloutObservations(ctx, org, after, s.clock().UTC())
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, after, err
	}
	if after < 0 || after >= int64(len(s.data.JointReleases)) {
		return nil, 0, nil
	}
	now := s.clock().UTC()
	var due []RolloutDue
	end := min(int64(len(s.data.JointReleases)), after+rolloutScanLimit)
	for pos := after; pos < end; pos++ {
		plan := s.data.JointReleases[pos]
		if plan.OrganizationID != org || !approvedRollout(plan) {
			continue
		}
		_, obs := currentObservation(plan)
		if obs == nil || obs.Status != model.RolloutPending || obs.Recovery != nil ||
			now.Before(obs.End.Add(model.RolloutIngestionLag)) || !now.Before(obs.End.Add(model.RolloutWindowTTL)) {
			continue
		}
		due = append(due, RolloutDue{ID: plan.ID, Metric: plan.Progressive.Policy.Metric, Revision: plan.Progressive.Revision})
		if len(due) == rolloutBatchLimit {
			return due, pos + 1, nil
		}
	}
	if end == int64(len(s.data.JointReleases)) {
		return due, 0, nil
	}
	return due, end, nil
}

func (b *postgresBackend) dueRolloutObservations(ctx context.Context, org string, after int64, now time.Time) ([]RolloutDue, int64, error) {
	// Scan the authoritative release table, never the generic state snapshot.
	// Bound examined rows before evaluating JSON and return only narrow hints.
	rows, err := b.pool.Query(ctx, `WITH page AS MATERIALIZED (
		SELECT seq, id, payload FROM changeguard_joint_releases
		WHERE organization_id=$1 AND seq>$2 ORDER BY seq LIMIT $3
	)
	SELECT seq, id, COALESCE(payload#>>'{progressive,policy,metric}', ''), COALESCE(payload#>>'{progressive,revision}', ''),
		COALESCE(payload#>>'{progressive,approved_by}' <> '', false) AND EXISTS (
			SELECT 1 FROM jsonb_array_elements(payload->'steps') step
			CROSS JOIN LATERAL (SELECT step->'observations'->-1 AS obs) w
			WHERE obs->>'status'=$4 AND obs->>'recovery' IS NULL
			  AND (obs->>'window_end')::timestamptz > $5 AND (obs->>'window_end')::timestamptz <= $6
		) AS due
	FROM page ORDER BY seq`, org, after, rolloutScanLimit, model.RolloutPending,
		now.Add(-model.RolloutWindowTTL), now.Add(-model.RolloutIngestionLag))
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()
	var due []RolloutDue
	var cursor int64
	var scanned int
	for rows.Next() {
		var item RolloutDue
		var revision string
		var ready bool
		if err := rows.Scan(&cursor, &item.ID, &item.Metric, &revision, &ready); err != nil {
			return nil, after, err
		}
		scanned++
		if !ready {
			continue
		}
		item.Revision, err = strconv.ParseUint(revision, 10, 64)
		if err != nil {
			continue // a malformed hint cannot authorize a pull or stall the cursor
		}
		due = append(due, item)
		if len(due) == rolloutBatchLimit {
			break
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, after, err
	}
	if len(due) < rolloutBatchLimit && scanned < rolloutScanLimit {
		cursor = 0
	}
	return due, cursor, nil
}

func (s *Store) PrepareAutomaticRollout(ctx context.Context, org string, due RolloutDue) (model.RolloutObservationQuery, error) {
	_, query, err := s.rolloutTransition(ctx, model.RolloutSystemActor, org, due.ID, rolloutMutation{input: due.action(), automatic: true})
	return query, err
}

// RecordAutomaticRollout cannot perform any user action. Failure metadata and
// evidence both use the same revision/window validation as a manual refresh.
func (s *Store) RecordAutomaticRollout(ctx context.Context, org string, due RolloutDue, samples *model.RolloutSampleSummary, issue string) error {
	if samples == nil && issue != model.RolloutPullWaiting && issue != model.RolloutPullUnavailable || samples != nil && issue != "" {
		return ErrRolloutPolicy
	}
	_, _, err := s.rolloutTransition(ctx, model.RolloutSystemActor, org, due.ID,
		rolloutMutation{input: due.action(), samples: samples, automatic: true, pullIssue: issue})
	return err
}

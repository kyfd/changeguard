package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kyfd/changeguard/internal/model"
)

func makeRolloutFixture(t *testing.T, s *Store) jointReleaseFixture {
	t.Helper()
	f := seedJointRelease(t, s, "progressive", 3)
	threshold := .02
	f.input.Progressive = &model.RolloutPolicy{ApplicationID: "app_order", Version: "v5.1.0", Percentages: []int{5, 50, 100},
		Metric: "cg_error_ratio", MaxValue: &threshold, MinSamples: 3, ObservationSeconds: 30}
	for i, name := range []string{"deploy_05", "deploy_50", "deploy_100"} {
		f.input.Steps[i].JobName = name
	}
	return f
}

func TestProgressivePolicyAndPinsRejectInvalidPlans(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*model.JointReleaseInput)
	}{
		{"missing_threshold", func(x *model.JointReleaseInput) { x.Progressive.MaxValue = nil }},
		{"non_allowlist_expression", func(x *model.JointReleaseInput) { x.Progressive.Metric = "sum(up)" }},
		{"blank_version", func(x *model.JointReleaseInput) { x.Progressive.Version = " " }},
		{"zero_duration", func(x *model.JointReleaseInput) { x.Progressive.ObservationSeconds = 0 }},
		{"too_many_samples", func(x *model.JointReleaseInput) { x.Progressive.MinSamples = model.RolloutMaxSamples + 1 }},
		{"invalid_percentages", func(x *model.JointReleaseInput) { x.Progressive.Percentages = []int{5, 100, 50} }},
		{"skipped_wave", func(x *model.JointReleaseInput) { x.Steps = x.Steps[:2] }},
		{"duplicate_job", func(x *model.JointReleaseInput) { x.Steps[1].JobName = x.Steps[0].JobName }},
		{"wrong_target", func(x *model.JointReleaseInput) { x.Progressive.ApplicationID = "app_not_target" }},
		{"replacement", func(x *model.JointReleaseInput) { x.Steps[0].ReplacesChangeID = x.Steps[1].ChangeID }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewMemory()
			f := makeRolloutFixture(t, s)
			tc.change(&f.input)
			if _, err := s.CreateJointRelease(releaseTestOwner, releaseTestOrg, f.input, f.source); !errors.Is(err, ErrReleaseInput) {
				t.Fatalf("invalid rollout accepted: %v", err)
			}
		})
	}
}

func TestProgressiveReleaseMemoryAndFileRestart(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		s := NewMemory()
		exerciseProgressiveStore(t, s, s, func() *Store { return s })
	})
	t.Run("file", func(t *testing.T) {
		t.Setenv("CHANGEGUARD_ENABLE_DEMO_DATA", "true")
		path := filepath.Join(t.TempDir(), "state.json")
		open := func() *Store {
			s, err := New(path)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		s := open()
		exerciseProgressiveStore(t, s, s, func() *Store { return open() })
	})
}

func TestProgressiveReleaseApprovalSaveFailureStaysBlocked(t *testing.T) {
	s := NewMemory()
	f := makeRolloutFixture(t, s)
	plan := releaseMustCreate(t, s, f)
	payload, err := json.Marshal(s.data)
	if err != nil {
		t.Fatal(err)
	}
	saveErr := errors.New("injected persistence failure")
	s.backend = &failingSaveBackend{payload: payload, version: 1, err: saveErr}
	s.persisted = payload
	input := model.RolloutActionInput{Action: model.RolloutApprove, Revision: plan.Progressive.Revision}
	if _, err := s.UpdateRollout("usr_reviewer", releaseTestOrg, plan.ID, input, nil); !errors.Is(err, saveErr) {
		t.Fatalf("approval did not fail closed: %v", err)
	}
	if got := releaseMustView(t, s, plan.ID); got.Progressive.ApprovedBy != "" || got.Progressive.Revision != input.Revision || len(got.Progressive.Audit) != 1 {
		t.Fatalf("failed approval leaked into memory: %+v", got.Progressive)
	}
	if _, _, err := releaseUse(s, f.passes[0], nil, false); !errors.Is(err, ErrReleaseBlocked) {
		t.Fatalf("Gate saw uncommitted approval: %v", err)
	}
}

func TestRolloutDiscoveryFairAcrossBoundedPages(t *testing.T) {
	now := time.Now().UTC()
	s := NewMemoryWithClock(func() time.Time { return now })
	f := makeRolloutFixture(t, s)
	seed := releaseMustCreate(t, s, f).JointRelease
	seed.Progressive.ApprovedBy = "usr_reviewer"
	window := newRolloutObservation(now.Add(-time.Minute), seed.Progressive.Policy)
	seed.Steps[0].Observations = []model.RolloutObservation{window}
	s.data.JointReleases = make([]model.JointRelease, rolloutScanLimit)
	for range rolloutBatchLimit + 3 {
		plan := cloneRelease(seed)
		plan.ID = fmt.Sprintf("due-%d", len(s.data.JointReleases)-rolloutScanLimit)
		s.data.JointReleases = append(s.data.JointReleases, plan)
	}
	foreign := cloneRelease(seed)
	foreign.OrganizationID = "other-organization"
	expired := cloneRelease(seed)
	expired.Steps[0].Observations[0].End = now.Add(-model.RolloutWindowTTL)
	ingesting := cloneRelease(seed)
	ingesting.Steps[0].Observations[0].End = now.Add(-model.RolloutIngestionLag + time.Millisecond)
	s.data.JointReleases = append(s.data.JointReleases, foreign, expired, ingesting)
	ctx := t.Context()
	due, cursor, err := s.DueRolloutObservations(ctx, releaseTestOrg, 0)
	if err != nil || len(due) != 0 || cursor != rolloutScanLimit {
		t.Fatalf("unbounded scan: %d %+v %v", cursor, due, err)
	}
	due, cursor, err = s.DueRolloutObservations(ctx, releaseTestOrg, cursor)
	if err != nil || len(due) != rolloutBatchLimit || due[0].ID != "due-0" {
		t.Fatalf("first batch: %d %+v %v", cursor, due, err)
	}
	// None of the first batch finished (e.g. the upstream is down). They
	// remain eligible, but cannot prevent discovery of the later batch.
	due, cursor, err = s.DueRolloutObservations(ctx, releaseTestOrg, cursor)
	if err != nil || len(due) != 3 || due[0].ID != fmt.Sprintf("due-%d", rolloutBatchLimit) || cursor != 0 {
		t.Fatalf("later batch starved or out-of-scope row selected: %d %+v %v", cursor, due, err)
	}
}

func TestRolloutSystemIdentityCannotActAsUser(t *testing.T) {
	s := NewMemory()
	f := makeRolloutFixture(t, s)
	plan := releaseMustCreate(t, s, f)
	// Defense in depth even if preexisting state contains a forged user.
	s.data.Users = append(s.data.Users, model.User{ID: model.RolloutSystemActor, OrganizationID: releaseTestOrg, Active: true, EnterpriseAdmin: true})
	if _, err := s.User(model.RolloutSystemActor); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reserved audit identity accepted as user: %v", err)
	}
	for _, action := range []string{model.RolloutApprove, model.RolloutApproveRecovery, model.RolloutRequestRecovery, model.RolloutAmend} {
		if _, err := s.UpdateRollout(model.RolloutSystemActor, releaseTestOrg, plan.ID,
			model.RolloutActionInput{Action: action, Revision: plan.Progressive.Revision}, nil); !errors.Is(err, ErrReleasePermission) {
			t.Fatalf("system actor reached %s: %v", action, err)
		}
	}
	if _, err := s.PrepareRolloutObservation(model.RolloutSystemActor, releaseTestOrg, plan.ID,
		model.RolloutActionInput{Action: model.RolloutRefresh, Revision: plan.Progressive.Revision}); !errors.Is(err, ErrReleasePermission) {
		t.Fatalf("user path accepted a system refresh: %v", err)
	}
}

func exerciseProgressiveStore(t *testing.T, first, second *Store, restart func() *Store) {
	t.Helper()
	const reviewer = "usr_reviewer"
	f := makeRolloutFixture(t, first)
	plan := releaseMustCreate(t, first, f)
	id := plan.ID
	action := func(s *Store, by, name, reason string, summary *model.RolloutSampleSummary) model.JointReleaseView {
		t.Helper()
		current := releaseMustView(t, s, id)
		view, err := s.UpdateRollout(by, releaseTestOrg, id, model.RolloutActionInput{Action: name, Reason: reason, Revision: current.Progressive.Revision}, summary)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return view
	}
	blocked := func(s *Store, index int) {
		t.Helper()
		job := releaseJob(plan, index, 40000+int64(index))
		job.StartedAt = plan.CreatedAt
		if _, _, err := releaseUse(s, f.passes[index], &job, true); !errors.Is(err, ErrReleaseBlocked) {
			t.Fatalf("wave %d was not blocked by persisted state: %v", index, err)
		}
	}
	blocked(second, 0)
	action(second, reviewer, model.RolloutApprove, "", nil)
	job := releaseJob(plan, 0, 40000)
	job.StartedAt = plan.CreatedAt
	consumed, _, err := releaseUse(first, f.passes[0], &job, true)
	if err != nil {
		t.Fatal(err)
	}
	event := releaseEvent(plan, 0, consumed, job, model.ReleaseDeploymentSuccess)
	event.OccurredAt = consumed.ConsumedAt.Add(time.Nanosecond)
	event.ReceivedAt = event.OccurredAt.Add(time.Millisecond)
	releaseMustRecord(t, second, event, true, nil)
	active := releaseMustView(t, first, id)
	obs := active.Steps[0].Observations[0]
	clock := obs.End.Add(time.Second)
	first.now = func() time.Time { return clock }
	second.now = first.now
	refresh := model.RolloutActionInput{Action: model.RolloutRefresh, Revision: active.Progressive.Revision}
	query, err := first.PrepareRolloutObservation(reviewer, releaseTestOrg, id, refresh)
	if err != nil || !query.End.Equal(obs.End) || query.JobID != job.JobID {
		t.Fatalf("prepare: %+v %v", query, err)
	}
	ctx := t.Context()
	if due, _, err := first.DueRolloutObservations(ctx, releaseTestOrg, 0); err != nil || len(due) != 0 {
		t.Fatalf("discovered work before ingestion lag: %+v %v", due, err)
	}
	clock = obs.End.Add(model.RolloutIngestionLag)
	due := RolloutDue{ID: id, Revision: refresh.Revision, Metric: f.input.Progressive.Metric}
	for _, s := range []*Store{first, second} {
		found, _, err := s.DueRolloutObservations(ctx, releaseTestOrg, 0)
		if err != nil || len(found) != 1 || found[0] != due {
			t.Fatalf("due window not read from authority: %+v, want %+v (%v)", found, due, err)
		}
		q, err := s.PrepareAutomaticRollout(ctx, releaseTestOrg, due)
		if err != nil || q.JobID != query.JobID || !q.End.Equal(query.End) || !q.Start.Equal(query.Start) {
			t.Fatalf("automatic and manual read differ: %+v %v", q, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := first.RecordAutomaticRollout(canceled, releaseTestOrg, due, nil, model.RolloutPullUnavailable); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled automatic mutation: %v", err)
	}
	if err := second.RecordAutomaticRollout(ctx, releaseTestOrg, due, nil, model.RolloutPullUnavailable); err != nil {
		t.Fatal(err)
	}
	if got := releaseMustView(t, first, id); got.Progressive.Revision != due.Revision || got.Steps[0].Observations[0].PullIssue != model.RolloutPullUnavailable ||
		got.Steps[0].Observations[0].Evidence != nil {
		t.Fatal("outage diagnostic changed the evidence revision or verdict")
	}
	samples := model.RolloutSampleSummary{Count: 3, Max: .08, First: obs.Start.Add(5 * time.Second), Last: obs.End.Add(-5 * time.Second), SHA256: strings.Repeat("a", 64)}
	// Both instances may read the same window; a worker and a manual
	// refresh racing to commit it must record exactly one digest.
	var group sync.WaitGroup
	results := make(chan error, 2)
	group.Go(func() { results <- first.RecordAutomaticRollout(ctx, releaseTestOrg, due, &samples, "") })
	group.Go(func() {
		_, err := second.UpdateRollout(reviewer, releaseTestOrg, id, refresh, &samples)
		results <- err
	})
	group.Wait()
	close(results)
	commits := 0
	for err := range results {
		if err == nil {
			commits++
		} else if !errors.Is(err, ErrRolloutState) {
			t.Fatal(err)
		}
	}
	if commits != 1 {
		t.Fatalf("observation commits = %d", commits)
	}
	reopened := restart()
	reopened.now = first.now
	blocked(reopened, 1)
	if found, _, err := reopened.DueRolloutObservations(ctx, releaseTestOrg, 0); err != nil || len(found) != 0 {
		t.Fatalf("restart rediscovered breached window: %+v %v", found, err)
	}
	if _, err := reopened.UpdateRollout(reviewer, releaseTestOrg, id, refresh, &samples); !errors.Is(err, ErrRolloutState) {
		t.Fatalf("old receipt replay: %v", err)
	}
	if err := reopened.RecordAutomaticRollout(ctx, releaseTestOrg, due, nil, model.RolloutPullWaiting); !errors.Is(err, ErrRolloutState) {
		t.Fatalf("late outage overwrote committed observation: %v", err)
	}
	action(reopened, releaseTestOwner, model.RolloutRequestRecovery, "corrected upstream resource contention", nil)
	clock = obs.End.Add(-time.Second)
	pending := releaseMustView(t, reopened, id)
	if _, err := reopened.UpdateRollout(reviewer, releaseTestOrg, id,
		model.RolloutActionInput{Action: model.RolloutApproveRecovery, Revision: pending.Progressive.Revision}, nil); !errors.Is(err, ErrRolloutState) {
		t.Fatalf("lagging clock allowed an overlapping recovery window: %v", err)
	}
	clock = obs.End.Add(time.Second)
	view := action(reopened, reviewer, model.RolloutApproveRecovery, "", nil)
	fresh := view.Steps[0].Observations[1]
	clock = fresh.End.Add(model.RolloutWindowTTL)
	refresh.Revision = view.Progressive.Revision
	if found, _, err := reopened.DueRolloutObservations(ctx, releaseTestOrg, 0); err != nil || len(found) != 0 {
		t.Fatalf("expired window discovered: %+v %v", found, err)
	}
	if _, err := reopened.PrepareRolloutObservation(reviewer, releaseTestOrg, id, refresh); !errors.Is(err, ErrRolloutState) {
		t.Fatalf("expired window queried: %v", err)
	}
	blocked(reopened, 1)
	action(reopened, releaseTestOwner, model.RolloutRequestRecovery, "telemetry outage is now resolved", nil)
	view = action(reopened, reviewer, model.RolloutApproveRecovery, "", nil)
	fresh = view.Steps[0].Observations[2]
	clock = fresh.End.Add(time.Second)
	refresh.Revision = view.Progressive.Revision
	if _, err := reopened.UpdateRollout(reviewer, releaseTestOrg, id, refresh, &samples); !errors.Is(err, ErrRolloutState) {
		t.Fatalf("old timestamps accepted in recovery window: %v", err)
	}
	samples.Max, samples.First, samples.Last = .01, fresh.Start.Add(5*time.Second), fresh.End.Add(-5*time.Second)
	view = action(reopened, reviewer, model.RolloutRefresh, "", &samples)
	if len(view.Steps[0].Observations) != 3 || view.Steps[0].Observations[0].Evidence.Max != .08 || view.Steps[0].Observations[0].Recovery.ApprovedBy != reviewer {
		t.Fatal("original breach/recovery audit was lost")
	}
	ready := restart()
	ready.now = reopened.now
	blocked(ready, 2)
	firstJob, rivalJob := releaseJob(plan, 1, 40001), releaseJob(plan, 1, 40002)
	firstJob.StartedAt, rivalJob.StartedAt = plan.CreatedAt, plan.CreatedAt
	peer := ready
	if first != second {
		peer = second
	}
	results = make(chan error, 2)
	for i, s := range []*Store{ready, peer} {
		group.Go(func() {
			jobs := []*model.GitLabJob{&firstJob, &rivalJob}
			_, _, err := releaseUse(s, f.passes[1], jobs[i], true)
			results <- err
		})
	}
	group.Wait()
	close(results)
	commits = 0
	for err := range results {
		if err == nil {
			commits++
		} else if !errors.Is(err, ErrPassportReplay) {
			t.Fatal(err)
		}
	}
	if commits != 1 {
		t.Fatalf("wave consume commits = %d", commits)
	}
	if releaseMustView(t, ready, id).Steps[1].Consumption == nil {
		t.Fatal("winning consumption missing")
	}
}

package store

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/kyfd/changeguard/internal/model"
)

var (
	ErrRolloutPolicy = fmt.Errorf("%w：渐进式策略或波次固定项无效", ErrReleaseInput)
	ErrRolloutLocked = fmt.Errorf("%w：渐进式计划不允许跳过波次或被替代", ErrReleaseBlocked)
	ErrRolloutState  = fmt.Errorf("%w：观测状态已变更或操作不可用，请重新加载计划", ErrReleaseBlocked)
)

func validRolloutPins(plan model.JointRelease) bool {
	p := plan.Progressive
	if p == nil || !p.Policy.Valid() || len(plan.Steps) != len(p.Policy.Percentages) || plan.Supersedes != "" || plan.SupersededBy != "" {
		return false
	}
	jobs := make(map[string]bool, len(plan.Steps))
	changes := make(map[string]bool, len(plan.Steps))
	first := plan.Steps[0]
	for _, wave := range plan.Steps {
		if wave.ApplicationID != p.Policy.ApplicationID || wave.CommitSHA != first.CommitSHA || wave.ProjectID != first.ProjectID ||
			wave.Source != first.Source || wave.InheritedFrom != "" || wave.ReplacesChangeID != "" || jobs[wave.JobName] || changes[wave.ChangeID] {
			return false
		}
		jobs[wave.JobName] = true
		changes[wave.ChangeID] = true
	}
	return true
}

func cloneProgressive(original *model.ProgressiveRelease) *model.ProgressiveRelease {
	if original == nil {
		return nil
	}
	p := *original
	p.Policy = original.Policy.Clone()
	p.Audit = append([]model.RolloutAudit(nil), original.Audit...)
	for i, audit := range p.Audit {
		if audit.Policy != nil {
			value := audit.Policy.Clone()
			p.Audit[i].Policy = &value
		}
	}
	return &p
}

func cloneObservations(original []model.RolloutObservation) []model.RolloutObservation {
	items := append([]model.RolloutObservation(nil), original...)
	for i, obs := range items {
		if obs.Recovery != nil {
			value := *obs.Recovery
			items[i].Recovery = &value
		}
		if obs.Evidence != nil {
			value := *obs.Evidence
			items[i].Evidence = &value
		}
	}
	return items
}

func newRolloutObservation(start time.Time, p model.RolloutPolicy) model.RolloutObservation {
	// Prometheus samples have millisecond resolution. Round the lower bound up
	// so a scrape before the authenticated event cannot enter the range.
	if rounded := start.Truncate(time.Millisecond); !rounded.Equal(start) {
		start = rounded.Add(time.Millisecond)
	}
	return model.RolloutObservation{Start: start, End: start.Add(p.Duration()), Status: model.RolloutPending}
}

func latestObservation(step model.JointReleaseStep) *model.RolloutObservation {
	if len(step.Observations) == 0 {
		return nil
	}
	return &step.Observations[len(step.Observations)-1]
}

func rolloutBlock(plan model.JointRelease, index int) string {
	if plan.Progressive == nil {
		return ""
	}
	if !approvedRollout(plan) {
		return "渐进式发布需要由另一位审核人批准固定策略"
	}
	for i, wave := range plan.Steps[:index] {
		obs := latestObservation(wave)
		switch {
		case obs != nil && obs.Status == model.RolloutBreached:
			return fmt.Sprintf("%d%% 波次指标超限；需独立批准恢复并通过新的观测", plan.Progressive.Policy.Percentages[i])
		case !passedObservation(obs, plan.Progressive.Policy):
			return fmt.Sprintf("%d%% 波次尚未通过部署后观测", plan.Progressive.Policy.Percentages[i])
		}
	}
	return ""
}

func approvedRollout(plan model.JointRelease) bool {
	return validRolloutPins(plan) && plan.Progressive.ApprovedBy != "" &&
		plan.Progressive.ApprovedBy != plan.CreatedBy && plan.Progressive.ApprovedBy != model.RolloutSystemActor &&
		plan.CreatedBy != model.RolloutSystemActor
}

func passedObservation(obs *model.RolloutObservation, policy model.RolloutPolicy) bool {
	return obs != nil && obs.Status == model.RolloutPassed && obs.Recovery == nil && obs.Evidence != nil &&
		obs.End.Sub(obs.Start) == policy.Duration() && !obs.Evidence.EvaluatedAt.Before(obs.End) &&
		obs.Evidence.EvaluatedAt.Before(obs.End.Add(model.RolloutWindowTTL)) &&
		validRolloutSummary(*obs.Evidence, *obs, policy) && obs.Evidence.Max <= *policy.MaxValue
}

func currentObservation(plan model.JointRelease) (int, *model.RolloutObservation) {
	for i, wave := range plan.Steps {
		if obs := latestObservation(wave); obs != nil && obs.Status != model.RolloutPassed {
			return i, obs
		}
	}
	return -1, nil
}

func (r releaseSnapshot) viewFor(actorID string, plan model.JointRelease, now time.Time) model.JointReleaseView {
	view := r.view(plan)
	p := plan.Progressive
	if p == nil {
		return view
	}
	i, obs := currentObservation(plan)
	switch {
	case p.ApprovedBy == "":
		view.Status = "POLICY_PENDING"
	case obs != nil && obs.Status == model.RolloutBreached:
		view.Status = "PAUSED"
		view.Timeline[i].BlockingCause = "观测指标超限；需填写恢复原因、由另一位审核人批准，并通过新窗口"
	case obs != nil && (obs.Status == model.RolloutExpired || !now.Before(obs.End.Add(model.RolloutWindowTTL))):
		view.Status = "OBSERVATION_EXPIRED"
		view.Timeline[i].BlockingCause = "窗口已过期且没有可用证据；需独立批准开启新窗口"
		if reason := automaticPullIssue(obs); reason != "" {
			view.Timeline[i].BlockingCause += "。" + reason
		}
	case obs != nil:
		view.Status = "OBSERVING"
		switch {
		case view.Timeline[i].BlockingCause != "":
			// Preserve a more specific cause, such as an invalidated artifact pin.
		case now.Before(obs.End):
			view.Timeline[i].BlockingCause = "正在观测，等待窗口结束"
		case now.Before(obs.End.Add(model.RolloutIngestionLag)):
			view.Timeline[i].BlockingCause = "窗口已结束，等待 Prometheus 样本入库"
		default:
			view.Timeline[i].BlockingCause = automaticPullIssue(obs)
			if view.Timeline[i].BlockingCause == "" {
				view.Timeline[i].BlockingCause = "窗口已结束，等待拉取可用的 Prometheus 样本"
			}
		}
	case view.Status != "COMPLETED":
		for _, wave := range plan.Steps {
			if wave.Deployment != nil && wave.Deployment.Status != model.ReleaseDeploymentSuccess {
				view.Status = "DEPLOYMENT_STOPPED"
				break
			}
		}
	}
	view.RolloutActions = r.rolloutActions(actorID, plan, now)
	return view
}

func automaticPullIssue(obs *model.RolloutObservation) string {
	switch obs.PullIssue {
	case model.RolloutPullWaiting:
		return "自动拉取未取得完整、匹配的 Prometheus 样本"
	case model.RolloutPullUnavailable:
		return "自动拉取未能从可信 Prometheus 读取证据"
	default:
		return ""
	}
}

func (r releaseSnapshot) canRefresh(plan model.JointRelease, i int, obs *model.RolloutObservation, now time.Time) bool {
	if obs == nil || obs.Status != model.RolloutPending || obs.Recovery != nil || now.Before(obs.End) ||
		!now.Before(obs.End.Add(model.RolloutWindowTTL)) || !approvedRollout(plan) {
		return false
	}
	wave := plan.Steps[i]
	return wave.Consumption != nil && wave.Deployment != nil && wave.Deployment.Status == model.ReleaseDeploymentSuccess &&
		r.predecessorCause(plan, i) == ""
}

func (r releaseSnapshot) rolloutActions(actorID string, plan model.JointRelease, now time.Time) []string {
	actor, err := r.user(plan.OrganizationID, actorID)
	if err != nil || (!actor.EnterpriseAdmin && actor.Role != model.RoleOwner && actor.Role != model.RoleReviewer) ||
		!validRolloutPins(plan) || !r.canPlan(actor, plan, true) {
		return nil
	}
	var actions []string
	owner := actor.ID == plan.CreatedBy
	if plan.Steps[0].Consumption == nil {
		if owner {
			actions = append(actions, model.RolloutAmend)
		} else if plan.Progressive.ApprovedBy == "" {
			valid := true
			for _, step := range plan.Steps {
				if !pinned(plan, step, r.change(plan.OrganizationID, step.ChangeID)) {
					valid = false
				}
			}
			if valid {
				actions = append(actions, model.RolloutApprove)
			}
		}
	}
	if i, obs := currentObservation(plan); obs != nil {
		if obs.Recovery != nil {
			// A machine with a lagging clock cannot reopen any part of the old window.
			if !now.Before(obs.End) && !owner && actor.ID != obs.Recovery.RequestedBy {
				actions = append(actions, model.RolloutApproveRecovery)
			}
		} else if obs.Status == model.RolloutBreached || !now.Before(obs.End.Add(model.RolloutWindowTTL)) {
			if owner {
				actions = append(actions, model.RolloutRequestRecovery)
			}
		} else if r.canRefresh(plan, i, obs, now) {
			actions = append(actions, model.RolloutRefresh)
		}
	}
	return actions
}

// PrepareRolloutObservation checks the same authorization and revision as the
// commit; the caller performs I/O between them, outside any store lock or transaction.
func (s *Store) PrepareRolloutObservation(actor, org, id string, action model.RolloutActionInput) (model.RolloutObservationQuery, error) {
	if action.Action != model.RolloutRefresh {
		return model.RolloutObservationQuery{}, ErrRolloutPolicy
	}
	_, query, err := s.rolloutTransition(context.Background(), actor, org, id, rolloutMutation{input: action})
	return query, err
}

func (s *Store) UpdateRollout(actor, org, id string, action model.RolloutActionInput, samples *model.RolloutSampleSummary) (model.JointReleaseView, error) {
	if action.Action == model.RolloutRefresh && samples == nil {
		return model.JointReleaseView{}, ErrRolloutState
	}
	view, _, err := s.rolloutTransition(context.Background(), actor, org, id, rolloutMutation{input: action, samples: samples})
	return view, err
}

type rolloutMutation struct {
	input     model.RolloutActionInput
	samples   *model.RolloutSampleSummary
	automatic bool
	pullIssue string
}

func (s *Store) rolloutTransition(ctx context.Context, actor, org, id string, mutation rolloutMutation) (model.JointReleaseView, model.RolloutObservationQuery, error) {
	if backend, ok := s.backend.(*postgresBackend); ok {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return backend.rolloutTransition(ctx, actor, org, id, mutation, s.clock)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return model.JointReleaseView{}, model.RolloutObservationQuery{}, err
	}
	r := releaseSnapshot{data: s.data, plans: s.data.JointReleases}
	before := r.plan(org, id)
	now := s.clock().UTC()
	plan, query, err := r.rolloutTransition(actor, before, mutation, now)
	if err != nil || plan.ID == "" {
		return model.JointReleaseView{}, query, err
	}
	s.replaceReleaseLocked(plan)
	if err := s.saveLocked(); err != nil {
		s.replaceReleaseLocked(before)
		return model.JointReleaseView{}, query, err
	}
	if mutation.automatic {
		return model.JointReleaseView{}, query, nil
	}
	return r.viewFor(actor, cloneRelease(plan), now), query, nil
}

func (r releaseSnapshot) rolloutTransition(actorID string, plan model.JointRelease, mutation rolloutMutation, now time.Time) (model.JointRelease, model.RolloutObservationQuery, error) {
	var empty model.JointRelease
	var query model.RolloutObservationQuery
	input := mutation.input
	if plan.ID == "" || plan.Progressive == nil {
		return empty, query, ErrNotFound
	}
	if mutation.automatic {
		if actorID != model.RolloutSystemActor || input.Action != model.RolloutRefresh {
			return empty, query, ErrReleasePermission
		}
	} else {
		actor, err := r.user(plan.OrganizationID, actorID)
		if err != nil || (!actor.EnterpriseAdmin && actor.Role != model.RoleOwner && actor.Role != model.RoleReviewer) || !r.canPlan(actor, plan, true) {
			return empty, query, ErrReleasePermission
		}
		if (input.Action == model.RolloutApprove || input.Action == model.RolloutApproveRecovery) && actorID == plan.CreatedBy ||
			(input.Action == model.RolloutAmend || input.Action == model.RolloutRequestRecovery) && actorID != plan.CreatedBy {
			return empty, query, ErrReleasePermission
		}
	}
	if input.Action != model.RolloutAmend && input.Policy != nil || input.Action != model.RolloutRequestRecovery && input.Reason != "" {
		return empty, query, ErrRolloutPolicy
	}
	if input.Revision != plan.Progressive.Revision {
		return empty, query, ErrRolloutState
	}
	allowed := false
	i, obs := currentObservation(plan)
	if mutation.automatic {
		allowed = r.canRefresh(plan, i, obs, now) && !now.Before(obs.End.Add(model.RolloutIngestionLag)) &&
			r.app(plan.OrganizationID, plan.Progressive.Policy.ApplicationID).ID != ""
	} else {
		for _, action := range r.rolloutActions(actorID, plan, now) {
			allowed = allowed || action == input.Action
		}
	}
	if !allowed {
		return empty, query, ErrRolloutState
	}
	if input.Action == model.RolloutRefresh {
		wave := plan.Steps[i]
		policy := plan.Progressive.Policy
		query = model.RolloutObservationQuery{OrganizationID: plan.OrganizationID, ReleaseID: plan.ID, Environment: plan.Environment,
			CommitSHA: wave.CommitSHA, Policy: policy.Clone(), Wave: policy.Percentages[i], ProjectID: wave.ProjectID, PipelineID: wave.Consumption.PipelineID,
			JobID: wave.Consumption.JobID, Start: obs.Start, End: obs.End}
		if mutation.samples == nil && (mutation.pullIssue == "" || obs.PullIssue == mutation.pullIssue) {
			return empty, query, nil
		}
	}
	plan = cloneRelease(plan)
	p := plan.Progressive
	audit := model.RolloutAudit{Action: input.Action, Actor: actorID, At: now}
	i, obs = currentObservation(plan)
	if i >= 0 {
		audit.Wave = p.Policy.Percentages[i]
	}
	switch input.Action {
	case model.RolloutAmend:
		if input.Policy == nil || !input.Policy.Valid() || input.Policy.ApplicationID != p.Policy.ApplicationID {
			return empty, query, ErrRolloutPolicy
		}
		p.Policy = input.Policy.Clone()
		audit.Policy = &p.Policy
		p.ApprovedBy = ""
	case model.RolloutApprove:
		p.ApprovedBy = actorID
		audit.Policy = &p.Policy
	case model.RolloutRequestRecovery:
		reason := strings.TrimSpace(input.Reason)
		if reason == "" || len([]rune(reason)) > 1000 {
			return empty, query, ErrRolloutPolicy
		}
		obs.Recovery = &model.RolloutRecovery{Reason: reason, RequestedBy: actorID}
		if obs.Status == model.RolloutPending {
			obs.Status = model.RolloutExpired
		}
		audit.Reason = reason
	case model.RolloutApproveRecovery:
		obs.Recovery.ApprovedBy = actorID
		plan.Steps[i].Observations = append(plan.Steps[i].Observations, newRolloutObservation(now, p.Policy))
	case model.RolloutRefresh:
		if mutation.samples == nil {
			// A diagnostic isn't a verdict. Do not invalidate in-flight good evidence
			// for this revision, extend the window, or add an audit entry per retry.
			obs.PullIssue = mutation.pullIssue
			return plan, query, nil
		}
		if !validRolloutSummary(*mutation.samples, *obs, p.Policy) {
			return empty, query, ErrRolloutState
		}
		result := *mutation.samples
		result.EvaluatedAt = now
		obs.Evidence = &result
		obs.PullIssue = ""
		obs.Status = model.RolloutPassed
		if result.Max > *p.Policy.MaxValue {
			obs.Status = model.RolloutBreached
		}
		audit.Action = "observation_" + strings.ToLower(obs.Status)
	default:
		return empty, query, ErrRolloutPolicy
	}
	p.Revision++
	p.Audit = append(p.Audit, audit)
	return plan, query, nil
}

func validRolloutSummary(s model.RolloutSampleSummary, obs model.RolloutObservation, p model.RolloutPolicy) bool {
	return s.Count >= p.MinSamples && s.Count <= model.RolloutMaxSamples && !math.IsNaN(s.Max) && !math.IsInf(s.Max, 0) &&
		s.First.After(obs.Start) && s.Last.After(s.First) && !s.Last.After(obs.End) &&
		s.First.Sub(obs.Start) <= p.MaxGap() && obs.End.Sub(s.Last) <= p.MaxGap() && hexLength(s.SHA256, 64)
}

package service

import (
	"context"
	"strings"
	"time"

	"github.com/kyfd/changeguard/internal/integration"
	"github.com/kyfd/changeguard/internal/model"
	"github.com/kyfd/changeguard/internal/store"
)

func (s *Service) CreateJointRelease(actorID string, input model.JointReleaseInput, source model.ReleaseSource) (model.JointReleaseView, error) {
	return s.createJointRelease(actorID, input, source, nil)
}

type RolloutObserver interface {
	Allows(org, metric string) bool
	Observe(context.Context, model.RolloutObservationQuery) (model.RolloutSampleSummary, error)
}

func (s *Service) CreateProgressiveRelease(actorID string, input model.JointReleaseInput, source model.ReleaseSource, observer RolloutObserver) (model.JointReleaseView, error) {
	if input.Progressive == nil {
		return model.JointReleaseView{}, store.ErrRolloutPolicy
	}
	return s.createJointRelease(actorID, input, source, observer)
}

func (s *Service) createJointRelease(actorID string, input model.JointReleaseInput, source model.ReleaseSource, observer RolloutObserver) (model.JointReleaseView, error) {
	actor, err := s.activeActor(actorID)
	if err != nil {
		return model.JointReleaseView{}, store.ErrReleasePermission
	}
	if p := input.Progressive; p != nil && (!p.Valid() || observer == nil || !observer.Allows(actor.OrganizationID, p.Metric)) {
		return model.JointReleaseView{}, store.ErrRolloutPolicy
	}
	return s.store.CreateJointRelease(actor.ID, actor.OrganizationID, input, source)
}

func (s *Service) OperateRollout(ctx context.Context, actorID, id string, input model.RolloutActionInput, observer RolloutObserver) (model.JointReleaseView, error) {
	var empty model.JointReleaseView
	actor, err := s.activeActor(actorID)
	if err != nil {
		return empty, store.ErrReleasePermission
	}
	if input.Action == model.RolloutAmend && (input.Policy == nil || !input.Policy.Valid() || observer == nil || !observer.Allows(actor.OrganizationID, input.Policy.Metric)) {
		return empty, store.ErrRolloutPolicy
	}
	if input.Action != model.RolloutRefresh {
		return s.store.UpdateRollout(actor.ID, actor.OrganizationID, id, input, nil)
	}
	query, err := s.store.PrepareRolloutObservation(actor.ID, actor.OrganizationID, id, input)
	if err != nil {
		return empty, err
	}
	if observer == nil || !observer.Allows(actor.OrganizationID, query.Policy.Metric) {
		return empty, integration.ErrPrometheusUnavailable
	}
	result, err := observer.Observe(ctx, query)
	if err != nil {
		return empty, err
	}
	if err := ctx.Err(); err != nil {
		return empty, integration.ErrPrometheusUnavailable
	}
	return s.store.UpdateRollout(actor.ID, actor.OrganizationID, id, input, &result)
}

func (s *Service) JointReleasesFor(actorID, id string) ([]model.JointReleaseView, error) {
	actor, err := s.activeActor(actorID)
	if err != nil {
		return nil, store.ErrReleasePermission
	}
	return s.store.JointReleasesFor(actor.ID, actor.OrganizationID, strings.TrimSpace(id))
}

// RecordGitLabDeployment receives webhook evidence only after source
// authentication. The store can attach it only to the bound execution.
func (s *Service) RecordGitLabDeployment(event model.GitLabDeployment) (bool, error) {
	if event.ReceivedAt.IsZero() {
		event.ReceivedAt = time.Now().UTC()
	}
	return s.store.RecordGitLabDeployment(event)
}

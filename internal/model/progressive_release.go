package model

import (
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	RolloutPending  = "WAITING"
	RolloutPassed   = "PASSED"
	RolloutBreached = "BREACHED"
	RolloutExpired  = "EXPIRED"

	RolloutAmend           = "amend_policy"
	RolloutApprove         = "approve_policy"
	RolloutRefresh         = "refresh_observation"
	RolloutRequestRecovery = "request_recovery"
	RolloutApproveRecovery = "approve_recovery"

	// Audit identity only: never an authenticated user or an HTTP action.
	RolloutSystemActor     = "system:rollout-observer"
	RolloutPullWaiting     = "OBSERVATION_WAITING"
	RolloutPullUnavailable = "OBSERVATION_UNAVAILABLE"

	// Bound both the size and age of a read. An expired window cannot grant access.
	RolloutMaxDuration  = 3600
	RolloutMinDuration  = 30
	RolloutMaxSamples   = 4096
	RolloutWindowTTL    = 10 * time.Minute
	RolloutIngestionLag = 10 * time.Second
	RolloutMaxGap       = 30 * time.Second
)

var rolloutMetricName = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]{0,127}$`)

func ValidRolloutMetric(name string) bool { return rolloutMetricName.MatchString(name) }

type RolloutPolicy struct {
	ApplicationID      string   `json:"application_id"`
	Version            string   `json:"version"`
	Percentages        []int    `json:"percentages"`
	Metric             string   `json:"metric"`
	MaxValue           *float64 `json:"max_value"`
	MinSamples         int      `json:"min_samples"`
	ObservationSeconds int      `json:"observation_seconds"`
}

func (p RolloutPolicy) Valid() bool {
	return validRolloutLabel(p.ApplicationID) && validRolloutLabel(p.Version) && ValidRolloutMetric(p.Metric) &&
		len(p.Percentages) == 3 && p.Percentages[0] == 5 && p.Percentages[1] == 50 && p.Percentages[2] == 100 &&
		p.MaxValue != nil && !math.IsNaN(*p.MaxValue) && !math.IsInf(*p.MaxValue, 0) &&
		p.MinSamples >= 2 && p.MinSamples <= RolloutMaxSamples &&
		p.ObservationSeconds >= RolloutMinDuration && p.ObservationSeconds <= RolloutMaxDuration
}

func validRolloutLabel(value string) bool {
	return value != "" && len(value) <= 128 && strings.TrimSpace(value) == value && !strings.ContainsFunc(value, unicode.IsControl)
}

func (p RolloutPolicy) Duration() time.Duration {
	return time.Duration(p.ObservationSeconds) * time.Second
}

func (p RolloutPolicy) MaxGap() time.Duration { return min(RolloutMaxGap, p.Duration()/2) }

func (p RolloutPolicy) Clone() RolloutPolicy {
	p.Percentages = append([]int(nil), p.Percentages...)
	if p.MaxValue != nil {
		value := *p.MaxValue
		p.MaxValue = &value
	}
	return p
}

type ProgressiveRelease struct {
	Policy     RolloutPolicy  `json:"policy"`
	Revision   uint64         `json:"revision"`
	ApprovedBy string         `json:"approved_by,omitempty"`
	Audit      []RolloutAudit `json:"audit"`
}

type RolloutAudit struct {
	Action string         `json:"action"`
	Actor  string         `json:"actor_id"`
	At     time.Time      `json:"at"`
	Wave   int            `json:"wave,omitempty"`
	Reason string         `json:"reason,omitempty"`
	Policy *RolloutPolicy `json:"policy,omitempty"`
}

type RolloutObservation struct {
	Start     time.Time             `json:"window_start"`
	End       time.Time             `json:"window_end"`
	Status    string                `json:"status"`
	PullIssue string                `json:"automatic_pull_issue,omitempty"`
	Evidence  *RolloutSampleSummary `json:"evidence,omitempty"`
	Recovery  *RolloutRecovery      `json:"recovery,omitempty"`
}

type RolloutRecovery struct {
	Reason      string `json:"reason"`
	RequestedBy string `json:"requested_by"`
	ApprovedBy  string `json:"approved_by,omitempty"`
}

type RolloutSampleSummary struct {
	Count       int       `json:"sample_count"`
	Max         float64   `json:"max_value"`
	First       time.Time `json:"first_sample_at"`
	Last        time.Time `json:"last_sample_at"`
	SHA256      string    `json:"samples_sha256"`
	EvaluatedAt time.Time `json:"evaluated_at"`
}

type RolloutActionInput struct {
	Action   string         `json:"action"`
	Revision uint64         `json:"revision"`
	Policy   *RolloutPolicy `json:"policy,omitempty"`
	Reason   string         `json:"reason,omitempty"`
}

// RolloutObservationQuery is derived from committed state, never decoded from
// the HTTP body. A receipt is usable only on this same observation revision.
type RolloutObservationQuery struct {
	OrganizationID, ReleaseID, Environment, CommitSHA string
	Policy                                            RolloutPolicy
	Wave                                              int
	ProjectID, PipelineID, JobID                      int64
	Start, End                                        time.Time
}

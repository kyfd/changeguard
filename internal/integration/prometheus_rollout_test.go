package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kyfd/changeguard/internal/model"
)

func TestPrometheusRolloutReadsOnlyMatchingRawWindow(t *testing.T) {
	maxValue := .02
	start := time.Date(2026, 12, 1, 0, 0, 0, 123000000, time.UTC)
	query := model.RolloutObservationQuery{OrganizationID: "org", ReleaseID: "execution", Environment: "prod", CommitSHA: strings.Repeat("a", 40),
		Policy: model.RolloutPolicy{ApplicationID: "app", Version: `v1"} or up`, Percentages: []int{5, 50, 100}, Metric: "canary_error_ratio",
			MaxValue: &maxValue, MinSamples: 3, ObservationSeconds: 60}, Wave: 5, ProjectID: 101, PipelineID: 202, JobID: 303,
		Start: start, End: start.Add(time.Minute)}
	labels := func() map[string]string {
		return map[string]string{"__name__": "canary_error_ratio", "cg_org": "org", "cg_app": "app", "cg_env": "prod",
			"cg_version": query.Policy.Version, "cg_release": "execution", "cg_commit": query.CommitSHA, "cg_wave": "5",
			"cg_project": "101", "cg_pipeline": "202", "cg_job": "303"}
	}
	points := func(offsets ...int) [][]any {
		values := make([][]any, 0, len(offsets))
		for i, offset := range offsets {
			values = append(values, []any{float64(start.Add(time.Duration(offset)*time.Second).UnixMilli()) / 1000, fmt.Sprintf("0.0%d", i+1)})
		}
		return values
	}
	var reply atomic.Value
	var targetCalls atomic.Int32
	redirectTarget := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetCalls.Add(1)
	}))
	defer redirectTarget.Close()
	endpoint := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/query" || r.Header.Get("Authorization") != "Bearer fixture-secret" ||
			r.URL.Query().Get("time") != query.End.Format(time.RFC3339Nano) || r.URL.Query().Get("timeout") != "4s" ||
			!strings.Contains(r.URL.Query().Get("query"), `cg_version="v1\"} or up"`) ||
			!strings.Contains(r.URL.Query().Get("query"), `cg_job="303"`) || !strings.HasSuffix(r.URL.Query().Get("query"), "}[60s]") {
			t.Errorf("unexpected Prometheus request: %s", r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch body := reply.Load().(string); body {
		case "redirect":
			http.Redirect(w, r, redirectTarget.URL, http.StatusTemporaryRedirect)
		case "same-origin-redirect":
			http.Redirect(w, r, "/unauthorized", http.StatusTemporaryRedirect)
		case "outage":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "timeout":
			<-r.Context().Done()
		default:
			_, _ = w.Write([]byte(body))
		}
	}))
	defer endpoint.Close()
	client, err := NewPrometheusRolloutClient("org", endpoint.URL, "fixture-secret", query.Policy.Metric, endpoint.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	set := func(metric map[string]string, values [][]any, duplicate bool) {
		t.Helper()
		series := []any{map[string]any{"metric": metric, "values": values}}
		if duplicate {
			series = append(series, series[0])
		}
		body, err := json.Marshal(map[string]any{"status": "success", "data": map[string]any{"resultType": "matrix", "result": series}})
		if err != nil {
			t.Fatal(err)
		}
		reply.Store(string(body))
	}
	set(labels(), points(1, 30, 60), false)
	got, err := client.Observe(t.Context(), query)
	if err != nil || got.Count != 3 || got.Max != .03 || !got.First.Equal(start.Add(time.Second)) || !got.Last.Equal(query.End) || len(got.SHA256) != 64 {
		t.Fatalf("window: %+v, %v", got, err)
	}
	for _, test := range []struct {
		name, wrongLabel string
		offsets          []int
		duplicate        bool
	}{
		{"other_version", "cg_version", []int{1, 30, 60}, false},
		{"other_job", "cg_job", []int{1, 30, 60}, false},
		{"other_rollout", "cg_release", []int{1, 30, 60}, false},
		{"other_wave", "cg_wave", []int{1, 30, 60}, false},
		{"other_commit", "cg_commit", []int{1, 30, 60}, false},
		{"stale_tail", "", []int{1, 10, 20}, false},
		{"large_internal_gap", "", []int{1, 5, 60}, false},
		{"before_start", "", []int{-1, 30, 60}, false},
		{"at_start", "", []int{0, 30, 60}, false},
		{"after_end", "", []int{1, 30, 61}, false},
		{"duplicate_time", "", []int{1, 30, 30, 60}, false},
		{"unordered", "", []int{30, 1, 60}, false},
		{"insufficient", "", []int{1, 30}, false},
		{"multiple_series", "", []int{1, 30, 60}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := labels()
			if test.wrongLabel != "" {
				m[test.wrongLabel] = "another"
			}
			set(m, points(test.offsets...), test.duplicate)
			if _, err := client.Observe(t.Context(), query); !errors.Is(err, ErrPrometheusWaiting) {
				t.Fatalf("accepted unusable samples: %v", err)
			}
		})
	}
	bad := points(1, 30, 60)
	bad[1][1] = "NaN"
	set(labels(), bad, false)
	if _, err := client.Observe(t.Context(), query); !errors.Is(err, ErrPrometheusWaiting) {
		t.Fatalf("NaN: %v", err)
	}
	for _, scenario := range []string{"redirect", "same-origin-redirect", "outage", "timeout", "malformed"} {
		reply.Store(scenario)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		_, err := client.Observe(ctx, query)
		cancel()
		if !errors.Is(err, ErrPrometheusUnavailable) {
			t.Fatalf("%s: %v", scenario, err)
		}
	}
	if targetCalls.Load() != 0 {
		t.Fatal("Prometheus client followed a redirect")
	}
	query.Policy.Metric = "not_allowed"
	if _, err := client.Observe(t.Context(), query); !errors.Is(err, ErrPrometheusUnavailable) {
		t.Fatalf("disallowed metric: %v", err)
	}
}

func TestPrometheusRolloutConfigRejectsUnsafeTargetsAndExpressions(t *testing.T) {
	for _, tc := range []struct{ url, metric string }{
		{"http://prometheus.example", "cg_errors"}, {"https://secret@prometheus.example", "cg_errors"},
		{"https://prometheus.example/custom", "cg_errors"}, {"https://prometheus.example?x=1", "cg_errors"},
		{"https://prometheus.example", "rate(errors[1h])"}, {"https://prometheus.example", ""},
	} {
		if _, err := NewPrometheusRolloutClient("org", tc.url, "", tc.metric, nil); !errors.Is(err, ErrNotConfigured) {
			t.Errorf("accepted unsafe configuration %s / %s: %v", tc.url, tc.metric, err)
		}
	}
}

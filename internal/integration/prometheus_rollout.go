package integration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kyfd/changeguard/internal/model"
)

var (
	ErrPrometheusUnavailable = errors.New("暂时无法从可信 Prometheus 读取观测证据")
	ErrPrometheusWaiting     = errors.New("尚未取得完整、新鲜且匹配的 Prometheus 样本")
)

type PrometheusRolloutClient struct {
	endpoint, token, org string
	metrics              map[string]bool
	http                 *http.Client
}

func PrometheusRolloutFromEnvironment(org string) (*PrometheusRolloutClient, error) {
	return NewPrometheusRolloutClient(org, strings.TrimSpace(os.Getenv("CHANGEGUARD_PROMETHEUS_URL")),
		strings.TrimSpace(os.Getenv("CHANGEGUARD_PROMETHEUS_BEARER_TOKEN")), os.Getenv("CHANGEGUARD_PROMETHEUS_METRICS"), nil)
}

func NewPrometheusRolloutClient(org, baseURL, token, allowedMetrics string, transport http.RoundTripper) (*PrometheusRolloutClient, error) {
	if baseURL == "" && token == "" && allowedMetrics == "" {
		return nil, nil
	}
	base, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || org == "" || base.Scheme != "https" || base.Hostname() == "" || base.User != nil || base.Path != "" ||
		base.ForceQuery || base.RawQuery != "" || strings.Contains(baseURL, "#") || token != "" && !validGitLabToken(token) {
		return nil, ErrNotConfigured
	}
	metrics := make(map[string]bool)
	for item := range strings.SplitSeq(allowedMetrics, ",") {
		name := strings.TrimSpace(item)
		if !model.ValidRolloutMetric(name) {
			return nil, ErrNotConfigured
		}
		metrics[name] = true
	}
	if len(metrics) > 32 {
		return nil, ErrNotConfigured
	}
	if transport == nil {
		// Only the explicitly configured TLS origin is trusted with telemetry credentials.
		direct := http.DefaultTransport.(*http.Transport).Clone()
		direct.Proxy = nil
		transport = direct
	}
	return &PrometheusRolloutClient{endpoint: base.String() + "/api/v1/query", token: token, org: org, metrics: metrics,
		http: &http.Client{Transport: transport, Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (c *PrometheusRolloutClient) Allows(org, metric string) bool {
	return c != nil && org == c.org && c.metrics[metric]
}

func (c *PrometheusRolloutClient) Metrics(org string) []string {
	if c == nil || org != c.org {
		return nil
	}
	names := make([]string, 0, len(c.metrics))
	for name := range c.metrics {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Observe reads a range vector at one exact instant. Unlike query_range's
// evaluated points, it returns the original scrape timestamps, not lookback repeats.
func (c *PrometheusRolloutClient) Observe(ctx context.Context, q model.RolloutObservationQuery) (model.RolloutSampleSummary, error) {
	var empty model.RolloutSampleSummary
	if !q.Policy.Valid() || !c.Allows(q.OrganizationID, q.Policy.Metric) || q.End.Sub(q.Start) != q.Policy.Duration() ||
		q.JobID <= 0 || q.PipelineID <= 0 || q.ProjectID <= 0 || q.ReleaseID == "" || q.CommitSHA == "" || q.Environment == "" ||
		!slices.Contains(q.Policy.Percentages, q.Wave) {
		return empty, ErrPrometheusUnavailable
	}
	labels := map[string]string{
		"cg_org": q.OrganizationID, "cg_app": q.Policy.ApplicationID, "cg_env": q.Environment, "cg_version": q.Policy.Version,
		"cg_release": q.ReleaseID, "cg_wave": strconv.Itoa(q.Wave), "cg_commit": q.CommitSHA,
		"cg_project": strconv.FormatInt(q.ProjectID, 10), "cg_pipeline": strconv.FormatInt(q.PipelineID, 10), "cg_job": strconv.FormatInt(q.JobID, 10),
	}
	parts := make([]string, 0, len(labels))
	for key, value := range labels {
		parts = append(parts, key+"="+strconv.Quote(value))
	}
	slices.Sort(parts)
	query := fmt.Sprintf("%s{%s}[%ds]", q.Policy.Metric, strings.Join(parts, ","), q.Policy.ObservationSeconds)
	params := url.Values{"query": {query}, "time": {q.End.Format(time.RFC3339Nano)}, "timeout": {"4s"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return empty, ErrPrometheusUnavailable
	}
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	response, err := c.http.Do(req)
	if err != nil {
		return empty, ErrPrometheusUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return empty, ErrPrometheusUnavailable
	}
	const maxResponse = 1 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil || len(body) > maxResponse {
		return empty, ErrPrometheusUnavailable
	}
	var result struct {
		Status   string   `json:"status"`
		Warnings []string `json:"warnings"`
		Infos    []string `json:"infos"`
		Data     struct {
			Type   string `json:"resultType"`
			Series []struct {
				Labels     map[string]string   `json:"metric"`
				Values     [][]json.RawMessage `json:"values"`
				Histograms []json.RawMessage   `json:"histograms"`
			} `json:"result"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &result) != nil || result.Status != "success" || result.Data.Type != "matrix" {
		return empty, ErrPrometheusUnavailable
	}
	if len(result.Data.Series) != 1 || len(result.Warnings) != 0 || len(result.Infos) != 0 {
		return empty, ErrPrometheusWaiting
	}
	series := result.Data.Series[0]
	if series.Labels["__name__"] != q.Policy.Metric || len(series.Values) < q.Policy.MinSamples ||
		len(series.Values) > model.RolloutMaxSamples || len(series.Histograms) != 0 {
		return empty, ErrPrometheusWaiting
	}
	for label, value := range labels {
		if series.Labels[label] != value {
			return empty, ErrPrometheusWaiting
		}
	}
	summary := model.RolloutSampleSummary{Count: len(series.Values), Max: math.Inf(-1)}
	last := q.Start
	for _, point := range series.Values {
		at, value, ok := rolloutSample(point)
		if !ok || !at.After(last) || at.After(q.End) || at.Sub(last) > q.Policy.MaxGap() {
			return empty, ErrPrometheusWaiting
		}
		if summary.First.IsZero() {
			summary.First = at
		}
		summary.Max = max(summary.Max, value)
		last = at
	}
	if q.End.Sub(last) > q.Policy.MaxGap() {
		return empty, ErrPrometheusWaiting
	}
	summary.Last = last
	digest := sha256.Sum256(body)
	summary.SHA256 = hex.EncodeToString(digest[:])
	return summary, nil
}

func rolloutSample(point []json.RawMessage) (time.Time, float64, bool) {
	if len(point) != 2 {
		return time.Time{}, 0, false
	}
	var numeric float64
	var raw string
	if len(point[0]) == 0 || point[0][0] == 'n' || json.Unmarshal(point[0], &numeric) != nil || json.Unmarshal(point[1], &raw) != nil {
		return time.Time{}, 0, false
	}
	value, err := strconv.ParseFloat(raw, 64)
	millis := numeric * 1000
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || millis < 0 || millis > 1e14 || math.Abs(millis-math.Round(millis)) > 0.001 {
		return time.Time{}, 0, false
	}
	return time.UnixMilli(int64(math.Round(millis))).UTC(), value, true
}

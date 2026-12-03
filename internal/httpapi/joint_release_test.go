package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kyfd/changeguard/internal/auth"
	"github.com/kyfd/changeguard/internal/integration"
	"github.com/kyfd/changeguard/internal/model"
	"github.com/kyfd/changeguard/internal/service"
	"github.com/kyfd/changeguard/internal/store"
)

func TestHTTPJointReleaseGitLabEndToEnd(t *testing.T) {
	t.Run("ordinary", func(t *testing.T) { exerciseHTTPJointRelease(t, false, false) })
	t.Run("progressive", func(t *testing.T) { exerciseHTTPJointRelease(t, true, false) })
	t.Run("automatic_progressive", func(t *testing.T) { exerciseHTTPJointRelease(t, true, true) })
}

func exerciseHTTPJointRelease(t *testing.T, progressive, automatic bool) {
	const env, hookToken, readToken = "production", "test-webhook-secret", "test-read-api-secret"
	t.Setenv("CHANGEGUARD_PASSPORT_HMAC_SECRET", strings.Repeat("j", 32))
	t.Setenv("CHANGEGUARD_GITLAB_SIGNING_TOKEN", "")
	t.Setenv("CHANGEGUARD_GITLAB_WEBHOOK_SECRET", hookToken)
	t.Setenv("CHANGEGUARD_GITLAB_READ_API_TOKEN", readToken)
	var mu sync.Mutex
	jobs, deployments := map[string]any{}, map[string]any{}
	gitlab := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var payload any
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v4/job" && r.Header.Get("PRIVATE-TOKEN") == "":
			payload = jobs[r.Header.Get("JOB-TOKEN")]
		case r.Method == http.MethodGet && r.Header.Get("PRIVATE-TOKEN") == readToken && r.Header.Get("JOB-TOKEN") == "":
			payload = deployments[r.URL.Path]
		}
		if payload == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeJSON(w, http.StatusOK, payload)
	}))
	defer gitlab.Close()
	project := gitlab.URL + "/test/orders"
	// Seed organization/user via the same session and CSRF endpoints as the Web UI.
	data := store.NewMemory()
	var shift, fixedTime atomic.Int64
	now := func() time.Time {
		if fixed := fixedTime.Load(); fixed != 0 {
			return time.Unix(0, fixed).UTC()
		}
		return time.Now().Add(time.Duration(shift.Load()))
	}
	if progressive {
		data = store.NewMemoryWithClock(now)
	}
	svc := service.New(data, idempotencyRunner{}, idempotencyAnalyzer{})
	svc.Start(t.Context(), 1)
	logger := log.New(io.Discard, "", 0)
	manager := auth.New(auth.Config{Mode: "local", SessionTTL: time.Hour}, data, logger)
	loggerServer := New(svc, manager, logger)
	// Configure the fake API after registration; at runtime the equivalent config
	// is read exactly once from the environment when constructing the server.
	httpServer := httptest.NewServer(loggerServer)
	defer httpServer.Close()
	type sessionFixture struct {
		model.AuthSession
		cookie *http.Cookie
	}
	request := func(s *httptest.Server, method, path string, subject *sessionFixture, headers map[string]string, value any, expected int, result any) ([]byte, []*http.Cookie) {
		t.Helper()
		var content io.Reader
		if value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			content = bytes.NewReader(encoded)
		}
		r, err := http.NewRequestWithContext(t.Context(), method, s.URL+path, content)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		if subject != nil {
			r.AddCookie(subject.cookie)
			r.Header.Set("X-CSRF-Token", subject.CSRFToken)
		}
		for key, val := range headers {
			r.Header.Set(key, val)
		}
		response, err := s.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != expected {
			t.Fatalf("%s %s: HTTP %d, want %d; body %.450s; err %v", method, path, response.StatusCode, expected, body, err)
		}
		if result != nil {
			if err := json.Unmarshal(body, result); err != nil {
				t.Fatalf("%s %s: invalid response: %v", method, path, err)
			}
		}
		return body, response.Cookies()
	}
	register := func(name, slug string) sessionFixture {
		var s sessionFixture
		_, cookies := request(httpServer, http.MethodPost, "/api/auth/register", nil, nil, model.RegisterEnterpriseInput{
			OrganizationName: name, OrganizationSlug: slug, Name: "owner", Email: "owner@" + slug + ".example", Password: "fixture-password-strong1",
		}, http.StatusCreated, &s.AuthSession)
		if len(cookies) == 0 || s.CSRFToken == "" {
			t.Fatal("registration did not open a session")
		}
		s.cookie = cookies[0]
		return s
	}
	owner := register("Joint Release Test", "joint-release-test")
	outsider := register("Other Organization", "joint-release-outsider")
	t.Setenv("CHANGEGUARD_GITLAB_ORGANIZATION_ID", owner.Organization.ID)
	t.Setenv("CHANGEGUARD_GITLAB_RELEASE_ORIGIN", gitlab.URL)
	t.Setenv("CHANGEGUARD_GITLAB_RELEASE_PROJECTS", fmt.Sprintf(`{"42":%q}`, project))
	server := New(svc, manager, logger)
	var err error
	server.gitLabRelease, err = integration.NewGitLabReleaseClient(server.integrations, gitlab.Client().Transport)
	if err != nil || server.gitLabRelease == nil {
		t.Fatalf("GitLab config: %v", err)
	}
	joint := httptest.NewServer(server)
	defer joint.Close()
	call := func(method, path string, subject *sessionFixture, headers map[string]string, value any, expected int, result any) []byte {
		t.Helper()
		body, _ := request(joint, method, path, subject, headers, value, expected, result)
		return body
	}
	inviteMember := func(name, role string) sessionFixture {
		t.Helper()
		var invite model.InviteCreated
		email := name + "@joint-release-test.example"
		call(http.MethodPost, "/api/enterprise/invites", &owner, nil, model.CreateInviteInput{Email: email, Role: role}, http.StatusCreated, &invite)
		var member sessionFixture
		_, cookies := request(joint, http.MethodPost, "/api/auth/invitations/accept", nil, nil, model.AcceptInviteInput{
			Token: invite.PlainToken, Name: name, Email: email, Password: "fixture-member-password1",
		}, http.StatusCreated, &member.AuthSession)
		if len(cookies) == 0 {
			t.Fatal("invite acceptance did not open a session")
		}
		member.cookie = cookies[0]
		return member
	}
	developer := inviteMember("developer", model.RoleDeveloper)
	mkApp := func(name string) string {
		t.Helper()
		a, err := svc.CreateApplication(model.SaveApplicationInput{Name: name, Owner: "on-call", RepositoryURL: project, Environment: env}, owner.User.ID)
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	databaseID, appID, flagID := mkApp("Orders database"), mkApp("Orders application"), mkApp("Orders feature flags")
	call(http.MethodPut, "/api/enterprise/members/"+developer.User.ID, &owner, nil, model.UpdateMemberInput{
		Role: model.RoleDeveloper, Active: true, ApplicationGrants: []model.ApplicationGrantInput{
			{ApplicationID: databaseID, CanSubmit: true}, {ApplicationID: appID, CanSubmit: true}, {ApplicationID: flagID, CanSubmit: true},
		},
	}, http.StatusOK, nil)
	type changeFixture struct {
		pin        model.ReleaseStepPin
		sha        string
		credential model.PassportCredential
	}
	var plannedOffset time.Duration
	mkChange := func(title, app, job, sha string, migration bool) changeFixture {
		t.Helper()
		plannedOffset += 2 * time.Hour // preserve the normal same-application conflict policy
		input := model.CreateChangeInput{Title: title, ApplicationID: app, Environment: env, RepositoryURL: project, CommitSHA: sha,
			PlannedAt:    time.Now().Add(plannedOffset),
			RollbackPlan: "Restore the previous approved version", ReleasePlan: model.ReleasePlan{
				Strategy: "金丝雀发布", ObservationMinutes: 15, SuccessMetrics: []string{"HTTP 5xx"},
			}, Artifacts: []model.ChangeArtifact{{Kind: model.ArtifactConfig, Name: "app.yaml", Content: "debug: false\nauth_enabled: true\ntls_verify: true"}}}
		if migration {
			input.Artifacts = nil
			input.ChangeType = "DDL"
			input.SQL = "CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_orders_created_at ON orders (created_at);"
			input.RollbackSQL = "DROP INDEX CONCURRENTLY IF EXISTS idx_orders_created_at;"
		} else if app == flagID {
			input.Artifacts = []model.ChangeArtifact{{Kind: model.ArtifactConfig, Name: "flags.yaml", Content: "feature_flags:\n  orders_v2: true"}}
		}
		change, err := svc.Create(input, developer.User.ID)
		if err != nil {
			t.Fatalf("create %q: %v", title, err)
		}
		change, err = svc.Submit(change.ID, developer.User.ID)
		if err != nil {
			t.Fatalf("submit %q: %v", title, err)
		}
		if change.Status == model.StatusReadyForExperiment {
			_, err = svc.QueueExperiment(change.ID, developer.User.ID)
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				change, err = svc.Change(change.ID)
				if err != nil {
					t.Fatal(err)
				}
				if change.Status == model.StatusWaitingApproval {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		change, err = svc.Approve(change.ID, owner.User.ID, "approved in fixture")
		if err != nil {
			checked, _ := svc.Change(change.ID)
			t.Fatalf("approve %q after checks: %s: %v", title, checked.Status, err)
		}
		credential, err := svc.IssuePassport(change.ID, owner.User.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		return changeFixture{model.ReleaseStepPin{ChangeID: change.ID, ArtifactVersion: change.MaterialVersion(), ArtifactSHA256: change.ArtifactSHA256, ProjectID: 42, JobName: job}, sha, credential}
	}
	const plans = "/api/joint-releases"
	create := func(name, old string, changes ...changeFixture) model.JointReleaseView {
		t.Helper()
		pins := make([]model.ReleaseStepPin, 0, len(changes))
		for _, c := range changes {
			pins = append(pins, c.pin)
		}
		var plan model.JointReleaseView
		call(http.MethodPost, plans, &owner, nil, model.JointReleaseInput{Name: name, Environment: env, Supersedes: old,
			Steps: pins}, http.StatusCreated, &plan)
		return plan
	}
	detail := func(planID string) model.JointReleaseView {
		t.Helper()
		var plan model.JointReleaseView
		call(http.MethodGet, plans+"/"+planID, &owner, nil, nil, http.StatusOK, &plan)
		return plan
	}
	setJob := func(c changeFixture, id int64, job string, started time.Time) string {
		mu.Lock()
		defer mu.Unlock()
		token := fmt.Sprintf("test-ci-job-%d", id)
		jobs[token] = map[string]any{"id": id, "status": "running", "name": job, "started_at": started,
			"commit": map[string]any{"id": c.sha}, "pipeline": map[string]any{"id": 900, "project_id": 42, "sha": c.sha},
			"web_url": fmt.Sprintf("%s/-/jobs/%d", project, id)}
		return token
	}
	gate := func(command string, c changeFixture, token string, status int, code string) model.GateResult {
		t.Helper()
		headers := map[string]string{"Authorization": "Bearer " + c.credential.Token}
		if token != "" {
			headers[integration.GitLabJobTokenHeader] = token
		}
		var result model.GateResult
		call(http.MethodPost, "/api/gate/"+command, nil, headers, model.GateRequest{ArtifactSHA256: c.pin.ArtifactSHA256,
			Environment: env, Consumer: "arbitrary-untrusted-label"}, status, &result)
		if result.Code != code || result.Allowed != (status == http.StatusOK) {
			t.Fatalf("%s status=%d code=%s allowed=%v, want %s", command, status, result.Code, result.Allowed, code)
		}
		return result
	}
	emit := func(c changeFixture, job, deployment int64, environment, status string, at time.Time, secret string, accepted bool) {
		t.Helper()
		mu.Lock()
		deployments[fmt.Sprintf("/api/v4/projects/42/deployments/%d", deployment)] = map[string]any{
			"id": deployment, "status": status, "sha": c.sha, "environment": map[string]any{"name": environment},
			"deployable": map[string]any{"id": job, "status": status, "finished_at": at, "commit": map[string]any{"id": c.sha}},
		}
		mu.Unlock()
		hook := map[string]any{"object_kind": "deployment", "status": status, "deployment_id": deployment, "deployable_id": job,
			"deployable_url": fmt.Sprintf("%s/-/jobs/%d", project, job), "status_changed_at": at, "environment": environment,
			"project": map[string]any{"id": 42, "web_url": project}, "short_sha": c.sha[:8]}
		want := http.StatusAccepted
		if secret != hookToken {
			want = http.StatusUnauthorized
		}
		response := call(http.MethodPost, "/api/integrations/gitlab/webhook", nil,
			map[string]string{"X-Gitlab-Event": "Deployment Hook", "X-Gitlab-Token": secret}, hook, want, nil)
		if want == http.StatusAccepted && bytes.Contains(response, []byte(`"ignored":true`)) == accepted {
			t.Fatalf("deployment #%d accepted=%v, response=%s", deployment, accepted, response)
		}
	}

	if progressive {
		reviewer := inviteMember("reviewer", model.RoleReviewer)
		otherReviewer := inviteMember("other-reviewer", model.RoleReviewer)
		call(http.MethodPut, "/api/enterprise/members/"+reviewer.User.ID, &owner, nil, model.UpdateMemberInput{
			Role: model.RoleReviewer, Active: true, ApplicationGrants: []model.ApplicationGrantInput{{ApplicationID: appID, CanReview: true}},
		}, http.StatusOK, nil)
		const metric = "cg_canary_error_ratio"
		const version = "v5.1.0"
		sha := strings.Repeat("a", 40)
		canary := mkChange("5 percent", appID, "deploy_05", sha, false)
		half := mkChange("50 percent", appID, "deploy_50", sha, false)
		full := mkChange("100 percent", appID, "deploy_100", sha, false)
		var mode atomic.Value
		mode.Store("outage")
		var reads atomic.Int32
		var execution atomic.Value
		inFlight := make(chan struct{}, 1)
		server.gitLabWebhookNow = now
		prom := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reads.Add(1)
			if r.Header.Get("Authorization") != "Bearer local-fixture" {
				t.Error("missing read credential")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			end, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("time"))
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			wave, job := "5", "901"
			query := r.URL.Query().Get("query")
			for _, pair := range [][2]string{{"50", "902"}, {"100", "903"}} {
				if strings.Contains(query, `cg_wave="`+pair[0]+`"`) {
					wave, job = pair[0], pair[1]
				}
			}
			labels := map[string]string{"__name__": metric, "cg_org": owner.Organization.ID, "cg_app": appID, "cg_env": env,
				"cg_version": version, "cg_release": execution.Load().(string), "cg_wave": wave, "cg_commit": sha, "cg_job": job, "cg_project": "42", "cg_pipeline": "900"}
			for k, v := range labels {
				if k != "__name__" && !strings.Contains(query, fmt.Sprintf("%s=%q", k, v)) {
					t.Errorf("query lacked exact %s scope", k)
				}
			}
			value := "0.01"
			switch mode.Load() {
			case "outage":
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			case "in-flight":
				select {
				case inFlight <- struct{}{}:
				default:
				}
				select {
				case <-r.Context().Done():
				case <-time.After(5 * time.Second):
				}
				return
			case "other-job":
				labels["cg_job"] = "111"
			case "other-version":
				labels["cg_version"] = "v5.0.0"
			case "earlier-success":
				end = end.Add(-time.Minute)
			case "breach":
				value = "0.08"
			}
			var values [][]any
			for _, offset := range []time.Duration{25, 15, 5} {
				values = append(values, []any{float64(end.Add(-offset*time.Second).UnixMilli()) / 1000, value})
			}
			writeJSON(w, http.StatusOK, map[string]any{"status": "success", "data": map[string]any{"resultType": "matrix",
				"result": []any{map[string]any{"metric": labels, "values": values}}}})
		}))
		defer prom.Close()
		server.rolloutMetrics, err = integration.NewPrometheusRolloutClient(owner.Organization.ID, prom.URL, "local-fixture", metric, prom.Client().Transport)
		if err != nil {
			t.Fatal(err)
		}
		threshold := 0.02
		policy := model.RolloutPolicy{ApplicationID: appID, Version: version, Percentages: []int{5, 50, 100}, Metric: metric,
			MaxValue: &threshold, MinSamples: 3, ObservationSeconds: 30}
		input := model.JointReleaseInput{Name: "Orders progressive", Environment: env, Progressive: &policy, Steps: []model.ReleaseStepPin{canary.pin, half.pin, full.pin}}
		var plan model.JointReleaseView
		badPolicy := policy.Clone()
		badPolicy.Metric = "unlisted_metric"
		bad := input
		bad.Progressive = &badPolicy
		call(http.MethodPost, plans, &owner, nil, bad, http.StatusBadRequest, nil)
		browserStage := func(stage string, subject sessionFixture, id, reason string) string {
			t.Helper()
			if automatic || os.Getenv("CHANGEGUARD_ROLLOUT_BROWSER_CDP") == "" {
				return ""
			}
			payload, err := json.Marshal(map[string]any{"base": joint.URL, "stage": stage, "session": subject.cookie, "id": id, "reason": reason, "input": input})
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), "node", "../../tests/browser/progressive-release-smoke.mjs")
			cmd.Stdin = bytes.NewReader(payload)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("browser %s: %v\n%s", stage, err, out)
			}
			t.Logf("Chromium console: %s passed", stage)
			return string(out)
		}
		if created := browserStage("create", owner, "", ""); created != "" {
			plan = detail(created)
		} else {
			call(http.MethodPost, plans, &owner, nil, input, http.StatusCreated, &plan)
		}
		releaseID := plan.ID
		execution.Store(releaseID)
		path := plans + "/" + releaseID + "/rollout"
		operate := func(subject *sessionFixture, action, reason string, replacement *model.RolloutPolicy, status int) {
			t.Helper()
			plan = detail(releaseID)
			payload := model.RolloutActionInput{Action: action, Reason: reason, Revision: plan.Progressive.Revision, Policy: replacement}
			call(http.MethodPost, path, subject, nil, payload, status, nil)
		}
		operateWithBrowser := func(stage string, subject sessionFixture, action, reason string) {
			t.Helper()
			if !automatic && os.Getenv("CHANGEGUARD_ROLLOUT_BROWSER_CDP") != "" {
				browserStage(stage, subject, releaseID, reason)
			} else {
				operate(&subject, action, reason, nil, http.StatusOK)
			}
		}
		canaryToken := setJob(canary, 901, canary.pin.JobName, time.Now().UTC())
		halfToken := setJob(half, 902, half.pin.JobName, time.Now().UTC())
		fullToken := setJob(full, 903, full.pin.JobName, time.Now().UTC())
		gate("verify", canary, "", http.StatusConflict, "RELEASE_BLOCKED")
		gate("consume", canary, canaryToken, http.StatusConflict, "RELEASE_BLOCKED")
		operate(nil, model.RolloutApprove, "", nil, http.StatusUnauthorized)
		call(http.MethodPost, path, nil, map[string]string{"X-Actor-ID": model.RolloutSystemActor},
			model.RolloutActionInput{Action: model.RolloutApprove, Revision: plan.Progressive.Revision}, http.StatusUnauthorized, nil)
		call(http.MethodPost, path, &owner, nil, map[string]any{"action": model.RolloutApprove, "revision": plan.Progressive.Revision,
			"actor_id": model.RolloutSystemActor}, http.StatusBadRequest, nil)
		operate(&outsider, model.RolloutApprove, "", nil, http.StatusNotFound)
		operate(&owner, model.RolloutApprove, "", nil, http.StatusForbidden)
		operate(&developer, model.RolloutApprove, "", nil, http.StatusForbidden)
		operate(&otherReviewer, model.RolloutApprove, "", nil, http.StatusForbidden)
		call(http.MethodPost, path, &reviewer, map[string]string{"X-CSRF-Token": ""}, model.RolloutActionInput{Action: model.RolloutApprove, Revision: plan.Progressive.Revision}, http.StatusForbidden, nil)
		operateWithBrowser("approve", reviewer, model.RolloutApprove, "")
		policy.ObservationSeconds = 31
		operate(&owner, model.RolloutAmend, "", &policy, http.StatusOK)
		gate("consume", canary, canaryToken, http.StatusConflict, "RELEASE_BLOCKED")
		call(http.MethodPost, path, &reviewer, nil, model.RolloutActionInput{Action: model.RolloutApprove, Revision: 1}, http.StatusConflict, nil)
		operate(&reviewer, model.RolloutApprove, "", nil, http.StatusOK)
		gate("consume", half, halfToken, http.StatusConflict, "RELEASE_BLOCKED")
		gate("consume", canary, canaryToken, http.StatusOK, "GATE_ALLOWED")
		operate(&owner, model.RolloutAmend, "", &policy, http.StatusConflict)
		call(http.MethodPost, plans, &owner, nil, model.JointReleaseInput{Name: "skip canary", Environment: env, Supersedes: plan.ID,
			Steps: []model.ReleaseStepPin{half.pin, full.pin}}, http.StatusConflict, nil)
		call(http.MethodPost, "/api/integrations/gitlab/webhook", nil, map[string]string{"X-Gitlab-Event": "Pipeline Hook", "X-Gitlab-Token": hookToken},
			map[string]any{"object_kind": "pipeline", "object_attributes": map[string]any{"id": 900, "status": "success", "sha": sha}}, http.StatusAccepted, nil)
		emit(canary, 901, 501, env, "success", plan.CreatedAt, hookToken, false)
		if !automatic {
			operate(&owner, model.RolloutRefresh, "", nil, http.StatusConflict)
			if reads.Load() != 0 {
				t.Fatal("queried before deployment proof")
			}
		}
		shift.Store(int64(time.Second))
		emit(canary, 901, 502, env, "success", server.gitLabWebhookNow().UTC(), hookToken, true)
		if automatic {
			start := func(handler *Server) func() {
				handler.rolloutInterval = 10 * time.Millisecond
				ctx, stop := context.WithCancel(t.Context())
				done := handler.StartRolloutObservation(ctx)
				return func() {
					stop()
					select {
					case <-done:
					case <-time.After(2 * time.Second):
						t.Error("automatic observation did not stop promptly")
					}
				}
			}
			stop := start(server)
			defer stop()
			wait := func(check func(model.JointReleaseView) bool) model.JointReleaseView {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for {
					got := detail(releaseID)
					if check(got) {
						return got
					}
					if time.Now().After(deadline) {
						t.Fatalf("worker did not reach expected state: %s; timeline: %+v", got.Status, got.Timeline)
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			due := func(wave, window int) {
				obs := detail(releaseID).Steps[wave].Observations[window]
				fixedTime.Store(obs.End.Add(model.RolloutIngestionLag).UnixNano())
			}
			due(0, 0)
			outage := wait(func(p model.JointReleaseView) bool {
				return p.Steps[0].Observations[0].PullIssue == model.RolloutPullUnavailable
			})
			if outage.Status != "OBSERVING" || outage.Steps[0].Observations[0].Evidence != nil ||
				!strings.Contains(outage.Timeline[0].BlockingCause, "自动拉取未能") {
				t.Fatalf("outage did not fail closed: %+v", outage.Timeline)
			}
			gate("consume", half, halfToken, http.StatusConflict, "RELEASE_BLOCKED")
			mode.Store("breach")
			paused := wait(func(p model.JointReleaseView) bool { return p.Status == "PAUSED" })
			breach, audit := paused.Steps[0].Observations[0], paused.Progressive.Audit
			if breach.Evidence == nil || breach.Evidence.Max != .08 || audit[len(audit)-1].Actor != model.RolloutSystemActor ||
				audit[len(audit)-1].Action != "observation_breached" {
				t.Fatalf("missing automatic 5%% breach: %+v", breach)
			}
			gate("consume", half, halfToken, http.StatusConflict, "RELEASE_BLOCKED")
			mode.Store("good")
			operate(&owner, model.RolloutRequestRecovery, "已修复上游资源饱和", nil, http.StatusOK)
			operate(&owner, model.RolloutApproveRecovery, "", nil, http.StatusForbidden)
			gate("consume", half, halfToken, http.StatusConflict, "RELEASE_BLOCKED")
			mode.Store("earlier-success")
			operate(&reviewer, model.RolloutApproveRecovery, "", nil, http.StatusOK)
			gate("consume", half, halfToken, http.StatusConflict, "RELEASE_BLOCKED")
			due(0, 1)
			wait(func(p model.JointReleaseView) bool {
				return p.Steps[0].Observations[1].PullIssue == model.RolloutPullWaiting
			})
			gate("consume", half, halfToken, http.StatusConflict, "RELEASE_BLOCKED")
			mode.Store("good")
			recovered := wait(func(p model.JointReleaseView) bool { return p.Steps[0].Observations[1].Status == model.RolloutPassed })
			history := recovered.Steps[0].Observations
			if history[0].Evidence == nil || *history[0].Evidence != *breach.Evidence ||
				history[0].Recovery == nil || history[0].Recovery.ApprovedBy != reviewer.User.ID ||
				!history[1].Start.After(history[0].End) || history[1].Evidence.First.Before(history[1].Start) {
				t.Fatalf("lost or reused history: %+v", history)
			}
			gate("consume", full, fullToken, http.StatusConflict, "RELEASE_BLOCKED")
			gate("consume", half, halfToken, http.StatusOK, "GATE_ALLOWED")
			fixedTime.Add(int64(time.Second))
			emit(half, 902, 503, env, "success", now().UTC(), hookToken, true)
			due(1, 0)
			wait(func(p model.JointReleaseView) bool { return p.Steps[1].Observations[0].Status == model.RolloutPassed })
			gate("consume", full, fullToken, http.StatusOK, "GATE_ALLOWED")
			fixedTime.Add(int64(time.Second))
			emit(full, 903, 504, env, "success", now().UTC(), hookToken, true)
			mode.Store("in-flight")
			due(2, 0)
			select {
			case <-inFlight:
			case <-time.After(5 * time.Second):
				t.Fatal("worker did not start the final wave read")
			}
			stop()
			if obs := detail(releaseID).Steps[2].Observations[0]; obs.Evidence != nil || obs.PullIssue != "" || obs.Status != model.RolloutPending {
				t.Fatalf("shutdown changed the in-flight observation: %+v", obs)
			}
			restarted := New(svc, manager, logger)
			restarted.gitLabRelease, restarted.rolloutMetrics = server.gitLabRelease, server.rolloutMetrics
			mode.Store("good")
			defer start(restarted)()
			wait(func(p model.JointReleaseView) bool { return p.Status == "COMPLETED" })
			return
		}
		operate(&owner, model.RolloutRefresh, "", nil, http.StatusConflict)
		if reads.Load() != 0 {
			t.Fatal("queried before closed window")
		}
		shift.Store(int64(33 * time.Second))
		call(http.MethodPost, path, &owner, nil, map[string]any{"action": model.RolloutRefresh, "revision": detail(releaseID).Progressive.Revision,
			"max_value": 0, "url": prom.URL}, http.StatusBadRequest, nil)
		operate(&developer, model.RolloutRefresh, "", nil, http.StatusForbidden)
		operate(&owner, model.RolloutRefresh, "", nil, http.StatusServiceUnavailable)
		for _, state := range []string{"other-job", "other-version", "earlier-success"} {
			mode.Store(state)
			operate(&owner, model.RolloutRefresh, "", nil, http.StatusConflict)
			gate("consume", half, halfToken, http.StatusConflict, "RELEASE_BLOCKED")
		}
		mode.Store("breach")
		operate(&owner, model.RolloutRefresh, "", nil, http.StatusOK)
		gate("verify", half, "", http.StatusConflict, "RELEASE_BLOCKED")
		gate("consume", half, halfToken, http.StatusConflict, "RELEASE_BLOCKED")
		if got := detail(releaseID); got.Status != "PAUSED" || got.Steps[0].Observations[0].Evidence.Max != .08 {
			t.Fatal("breach not persisted")
		}
		operateWithBrowser("request", owner, model.RolloutRequestRecovery, "Investigated spike; corrected latency upstream")
		operate(&owner, model.RolloutApproveRecovery, "", nil, http.StatusForbidden)
		operateWithBrowser("recover", reviewer, model.RolloutApproveRecovery, "")
		gate("consume", half, halfToken, http.StatusConflict, "RELEASE_BLOCKED")
		mode.Store("good")
		shift.Store(int64(66 * time.Second))
		operateWithBrowser("refresh", reviewer, model.RolloutRefresh, "")
		gate("verify", half, "", http.StatusOK, "GATE_ALLOWED")
		gate("consume", full, fullToken, http.StatusConflict, "RELEASE_BLOCKED")
		gate("consume", half, halfToken, http.StatusOK, "GATE_ALLOWED")
		shift.Store(int64(67 * time.Second))
		emit(half, 902, 503, env, "success", server.gitLabWebhookNow().UTC(), hookToken, true)
		shift.Store(int64(99 * time.Second))
		operate(&owner, model.RolloutRefresh, "", nil, http.StatusOK)
		gate("consume", full, fullToken, http.StatusOK, "GATE_ALLOWED")
		shift.Store(int64(100 * time.Second))
		emit(full, 903, 504, env, "success", server.gitLabWebhookNow().UTC(), hookToken, true)
		if detail(releaseID).Status != "OBSERVING" {
			t.Fatal("final wave must also be observed")
		}
		shift.Store(int64(132 * time.Second))
		operate(&owner, model.RolloutRefresh, "", nil, http.StatusOK)
		final := detail(releaseID)
		obs := final.Steps[0].Observations
		if final.Status != "COMPLETED" || len(obs) != 2 || obs[0].Status != model.RolloutBreached || obs[0].Recovery.ApprovedBy != reviewer.User.ID ||
			obs[1].Status != model.RolloutPassed || !obs[1].Start.After(obs[0].End) || !strings.Contains(obs[0].Recovery.Reason, "Investigated") || len(final.Progressive.Audit) < 9 {
			t.Fatalf("progressive release did not retain evidence and audit: %+v", final)
		}
		return
	}

	migration := mkChange("Migrate orders", databaseID, "migrate_orders", strings.Repeat("a", 40), true)
	application := mkChange("Deploy orders", appID, "deploy_orders", strings.Repeat("b", 40), false)
	flag := mkChange("Enable orders v2 feature flag", flagID, "enable_orders_v2", strings.Repeat("f", 40), false)
	call(http.MethodGet, plans, nil, map[string]string{"X-Actor-ID": owner.User.ID}, nil, http.StatusUnauthorized, nil)
	input := model.JointReleaseInput{Name: "Unauthorised", Environment: env, Steps: []model.ReleaseStepPin{migration.pin, application.pin}}
	call(http.MethodPost, plans, &developer, map[string]string{"X-Actor-ID": owner.User.ID}, input, http.StatusForbidden, nil)
	call(http.MethodPost, plans, &owner, map[string]string{"X-CSRF-Token": ""}, input, http.StatusForbidden, nil)
	old := create("Orders plan", "", migration, application, flag)
	asset := httptest.NewRecorder()
	server.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, "/joint-releases.mjs", nil))
	if asset.Code != http.StatusOK || !strings.HasPrefix(asset.Header().Get("Content-Type"), "application/javascript") ||
		!strings.Contains(asset.Body.String(), "export async function renderJointReleases") {
		t.Fatal("joint release console module is not served as JavaScript")
	}
	call(http.MethodGet, plans+"/"+old.ID, &outsider, nil, nil, http.StatusNotFound, nil)
	var visible struct{ Items []model.JointReleaseView }
	call(http.MethodGet, plans, &owner, nil, nil, http.StatusOK, &visible)
	if len(visible.Items) != 1 || visible.Items[0].ID != old.ID {
		t.Fatal("joint release is missing from its organization's list")
	}
	gate("consume", migration, "", http.StatusForbidden, "RELEASE_JOB_REQUIRED")
	var forged model.GateResult
	call(http.MethodPost, "/api/gate/consume", nil, map[string]string{"Authorization": "Bearer " + migration.credential.Token},
		map[string]any{"artifact_sha256": migration.pin.ArtifactSHA256, "environment": env, "job": map[string]any{"id": 700}}, http.StatusBadRequest, &forged)
	if forged.Code != "INVALID_REQUEST" {
		t.Fatal("client-controlled job object was not rejected")
	}
	gate("consume", migration, setJob(migration, 699, "other_job", time.Now().UTC()), http.StatusForbidden, "RELEASE_JOB_REQUIRED")
	migrationResult := gate("consume", migration, setJob(migration, 700, migration.pin.JobName, time.Now().UTC()), http.StatusOK, "GATE_ALLOWED")
	if migrationResult.Passport == nil || migrationResult.Passport.ConsumedBy != "gitlab-job:700" {
		t.Fatal("proved job must determine the Gate consumer label")
	}
	appToken := setJob(application, 701, application.pin.JobName, time.Now().UTC())
	gate("consume", application, appToken, http.StatusConflict, "RELEASE_BLOCKED")
	gate("consume", application, "", http.StatusConflict, "RELEASE_BLOCKED")
	call(http.MethodPost, "/api/integrations/gitlab/webhook", nil, map[string]string{"X-Gitlab-Event": "Pipeline Hook", "X-Gitlab-Token": hookToken},
		map[string]any{"object_kind": "pipeline", "object_attributes": map[string]any{"id": 900, "status": "success", "sha": migration.sha}}, http.StatusAccepted, nil)
	gate("consume", application, appToken, http.StatusConflict, "RELEASE_BLOCKED")
	emit(migration, 700, 80, env, "failed", time.Now().UTC(), hookToken, true)
	if detail(old.ID).Timeline[0].DeploymentStatus != model.ReleaseDeploymentFailed {
		t.Fatal("failure evidence not visible on release timeline")
	}
	flagToken := setJob(flag, 710, flag.pin.JobName, time.Now().UTC())
	gate("consume", application, appToken, http.StatusConflict, "RELEASE_BLOCKED")
	gate("consume", flag, flagToken, http.StatusConflict, "RELEASE_BLOCKED")
	gate("consume", application, "", http.StatusConflict, "RELEASE_BLOCKED")
	gate("consume", flag, "", http.StatusConflict, "RELEASE_BLOCKED")

	replacement := mkChange("Repair migration", databaseID, migration.pin.JobName, strings.Repeat("c", 40), true)
	replacement.pin.ReplacesChangeID = migration.pin.ChangeID
	next := create("Replacement plan", old.ID, replacement, application, flag)
	if detail(old.ID).SupersededBy != next.ID {
		t.Fatal("old plan not superseded")
	}
	emit(migration, 700, 80, env, "success", time.Now().UTC(), hookToken, false)
	gate("consume", application, appToken, http.StatusConflict, "RELEASE_BLOCKED")
	gate("consume", flag, flagToken, http.StatusConflict, "RELEASE_BLOCKED")
	gate("consume", replacement, setJob(replacement, 702, replacement.pin.JobName, old.CreatedAt), http.StatusForbidden, "RELEASE_JOB_REQUIRED")
	gate("consume", replacement, setJob(replacement, 703, replacement.pin.JobName, time.Now().UTC()), http.StatusOK, "GATE_ALLOWED")
	emit(replacement, 700, 81, env, "success", time.Now().UTC(), hookToken, false)
	emit(replacement, 703, 82, "staging", "success", time.Now().UTC(), hookToken, false)
	emit(replacement, 703, 83, env, "success", old.CreatedAt, hookToken, false)
	emit(replacement, 703, 84, env, "success", time.Now().UTC(), "bad-secret", false)
	emit(migration, 703, 89, env, "success", time.Now().UTC(), hookToken, false)
	gate("consume", application, appToken, http.StatusConflict, "RELEASE_BLOCKED")
	gate("consume", flag, flagToken, http.StatusConflict, "RELEASE_BLOCKED")
	emit(replacement, 703, 85, env, "success", time.Now().UTC(), hookToken, true)
	flagToken = setJob(flag, 711, flag.pin.JobName, time.Now().UTC())
	gate("consume", flag, flagToken, http.StatusConflict, "RELEASE_BLOCKED")
	gate("consume", application, appToken, http.StatusForbidden, "RELEASE_JOB_REQUIRED")
	gate("consume", application, setJob(application, 704, application.pin.JobName, time.Now().UTC()), http.StatusOK, "GATE_ALLOWED")
	gate("consume", flag, flagToken, http.StatusConflict, "RELEASE_BLOCKED")
	emit(application, 704, 86, env, "success", time.Now().UTC(), hookToken, true)
	gate("consume", flag, flagToken, http.StatusOK, "GATE_ALLOWED")
	if detail(next.ID).Status == "COMPLETED" {
		t.Fatal("consuming the feature flag passport is not deployment success")
	}
	emit(flag, 711, 93, env, "success", time.Now().UTC(), hookToken, true)
	if detail(next.ID).Status != "COMPLETED" {
		t.Fatal("replacement sequence did not complete")
	}

	first := mkChange("Normal serial migration", databaseID, "migrate_orders", strings.Repeat("d", 40), true)
	last := mkChange("Normal serial application", appID, "deploy_orders", strings.Repeat("e", 40), false)
	normal := create("Ordinary serial joint release", "", first, last)
	lastToken := setJob(last, 706, last.pin.JobName, time.Now().UTC())
	gate("verify", last, "", http.StatusConflict, "RELEASE_BLOCKED")
	gate("consume", first, setJob(first, 705, first.pin.JobName, time.Now().UTC()), http.StatusOK, "GATE_ALLOWED")
	gate("consume", last, lastToken, http.StatusConflict, "RELEASE_BLOCKED")
	emit(first, 705, 87, env, "success", time.Now().UTC(), hookToken, true)
	gate("verify", last, "", http.StatusOK, "GATE_ALLOWED")
	gate("consume", last, lastToken, http.StatusOK, "GATE_ALLOWED")
	emit(last, 706, 88, env, "success", time.Now().UTC(), hookToken, true)
	if detail(normal.ID).Status != "COMPLETED" {
		t.Fatal("normal sequence did not complete")
	}

	first = mkChange("Migration remains successful", databaseID, "migrate_orders", strings.Repeat("1", 40), true)
	last = mkChange("Application rollout fails", appID, "deploy_orders", strings.Repeat("2", 40), false)
	partial := create("Partially deployed", "", first, last)
	gate("consume", first, setJob(first, 707, first.pin.JobName, time.Now().UTC()), http.StatusOK, "GATE_ALLOWED")
	emit(first, 707, 90, env, "success", time.Now().UTC(), hookToken, true)
	gate("consume", last, setJob(last, 708, last.pin.JobName, time.Now().UTC()), http.StatusOK, "GATE_ALLOWED")
	emit(last, 708, 91, env, "failed", time.Now().UTC(), hookToken, true)
	fixApp := mkChange("Application rollout repair", appID, "deploy_orders", strings.Repeat("3", 40), false)
	fixApp.pin.ReplacesChangeID = last.pin.ChangeID
	var inherited model.JointReleaseView
	call(http.MethodPost, plans, &owner, nil, model.JointReleaseInput{Name: "Replace only application", Environment: env, Supersedes: partial.ID,
		Steps: []model.ReleaseStepPin{fixApp.pin}}, http.StatusCreated, &inherited)
	if len(inherited.Steps) != 2 || inherited.Steps[0].InheritedFrom != partial.ID || inherited.Timeline[0].DeploymentStatus != model.ReleaseDeploymentSuccess {
		t.Fatal("single-step replacement lost successful predecessor evidence")
	}
	gate("consume", fixApp, setJob(fixApp, 709, fixApp.pin.JobName, time.Now().UTC()), http.StatusOK, "GATE_ALLOWED")
	emit(fixApp, 709, 92, env, "success", time.Now().UTC(), hookToken, true)
	if detail(inherited.ID).Status != "COMPLETED" {
		t.Fatal("single-step replacement did not complete")
	}

	call(http.MethodPut, "/api/enterprise/members/"+developer.User.ID, &owner, nil, model.UpdateMemberInput{
		Role: model.RoleDeveloper, Active: true, ApplicationGrants: []model.ApplicationGrantInput{{ApplicationID: appID, CanSubmit: true}},
	}, http.StatusOK, nil)
	call(http.MethodGet, plans+"/"+normal.ID, &developer, nil, nil, http.StatusNotFound, nil)
}

func TestHTTPJointReleaseWebhookDoesNotDowngradeSigning(t *testing.T) {
	server := &Server{integrations: integration.Config{GitLabSigningToken: "whsec_Zml4dHVyZS1zaWduaW5nLWtleQ==",
		GitLabSecretToken: "legacy-fixture-secret", MaxWebhookAge: time.Minute}}
	request := httptest.NewRequest(http.MethodPost, "/api/integrations/gitlab/webhook", strings.NewReader(`{"object_kind":"deployment"}`))
	request.Header.Set("X-Gitlab-Event", "Deployment Hook")
	request.Header.Set("X-Gitlab-Token", "legacy-fixture-secret")
	response := httptest.NewRecorder()
	server.handleGitLabWebhook(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("wrong response to missing deployment signature: %d", response.Code)
	}
}

import assert from "node:assert/strict";
import test from "node:test";
import { renderJointReleases } from "../../internal/httpapi/web/joint-releases.mjs";

const escapeHTML = value => String(value).replace(/[&<>"']/g, char => ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"}[char]));
const ui = {
  changes: [], escapeHTML, setHeader() {}, pageHeading: (title, text, actions) => `<h2>${title}</h2><p>${text}</p>${actions || ""}`,
  formatDate: () => "11-24 08:00", statusInfo: status => [status, "approved"], routeAllowed: true,
};

test("joint timeline separates approval, consumption, and matched deployment; replacement is role- and evidence-gated", async t => {
  const previous = Object.getOwnPropertyDescriptor(globalThis, "location");
  Object.defineProperty(globalThis, "location", {configurable: true, value: {hash: "#/joint-releases/release_test"}});
  t.after(() => previous ? Object.defineProperty(globalThis, "location", previous) : delete globalThis.location);
  const main = {innerHTML: "", querySelector: () => null};
  const step = {change_id: "chg_1", title: "<img src=x>", artifact_version: 1, gitlab_job: "migrate", gitlab_project_id: 42,
    consumption: {job_id: 123, pipeline_id: 456}, deployment: {status: "FAILED", deployment_id: 789}};
  const plan = {id: "release_test", name: "<release>", status: "IN_PROGRESS", steps: [step],
    timeline: [{approval_status: "COMPLETED", gate_status: "CONSUMED", deployment_status: "FAILED", blocking_cause: "<旧迁移失败>"}]};
  const render = async (role, state = plan) => {
    await renderJointReleases(main, state.id, "", {...ui, actor: {role}, api: async path => {
      assert.equal(path, "/api/joint-releases/release_test");
      return state;
    }});
    return main.innerHTML;
  };
  const result = await render("数据库审核人");
  for (const label of ["独立审批", "APPROVED", "已消费", "部署失败", "作业 #123", "部署 #789", "创建替代计划", "&lt;旧迁移失败&gt;"]) {
    assert(result.includes(label), label);
  }
  assert(!result.includes("<img src=x>"));
  assert(!(await render("后端开发")).includes("创建替代计划"));
  const awaiting = {...plan, steps: [{...step, deployment: null}], timeline: [{gate_status: "CONSUMED", deployment_status: "NOT_RUN"}]};
  const pending = await render("技术负责人", awaiting);
  assert(pending.includes("未收到证据"));
  assert(!pending.includes("已核实成功"));
  assert(!pending.includes("创建替代计划"));
});

test("progressive view preserves breach history and only offers authorized rollout actions", async t => {
  const previous = Object.getOwnPropertyDescriptor(globalThis, "location");
  Object.defineProperty(globalThis, "location", {configurable: true, value: {hash: "#/joint-releases/progressive_test"}});
  t.after(() => previous ? Object.defineProperty(globalThis, "location", previous) : delete globalThis.location);
  const section = {querySelector: () => null, querySelectorAll: () => []};
  const main = {innerHTML: "", querySelector: selector => selector === ".rollout-policy" ? section : null};
  const proposal = {application_id: "app_orders", version: "v5.1.0", percentages: [5, 50, 100], metric: "cg_errors",
    max_value: 0.02, min_samples: 3, observation_seconds: 30};
  const step = {change_id: "chg_1", title: "Orders canary", artifact_version: 1, gitlab_job: "deploy_05", gitlab_project_id: 42};
  const plan = {id: "progressive_test", name: "Orders rollout", status: "PAUSED", created_by: "owner", environment: "production",
    rollout_actions: ["approve_recovery"], progressive: {policy: proposal, revision: 7, approved_by: "reviewer", audit: [
      {action: "observation_breached", actor_id: "system:rollout-observer", wave: 5},
      {action: "request_recovery", actor_id: "owner", wave: 5, reason: "<untrusted reason>"},
    ]}, steps: [{...step, observations: [{status: "BREACHED", evidence: {sample_count: 3, max_value: .08, samples_sha256: "abc"},
      recovery: {reason: "<untrusted reason>", requested_by: "owner"}}]}, {...step, change_id: "chg_2"}, {...step, change_id: "chg_3"}],
    timeline: [{approval_status: "COMPLETED", gate_status: "CONSUMED", deployment_status: "SUCCESS"},
      {approval_status: "APPROVED", gate_status: "NOT_CONSUMED", deployment_status: "NOT_RUN", blocking_cause: "5% 波次指标超限"}]};
  const render = async actions => {
    await renderJointReleases(main, plan.id, "supersede", {...ui, actor: {role: "技术负责人"},
      api: async () => ({...plan, rollout_actions: actions})});
    return main.innerHTML;
  };
  const authorized = await render(plan.rollout_actions);
  for (const label of ["5% → 50% → 100%", "暂停推进", "指标超限", "0.08", "5% 波次指标超限", "批准重新观测", "系统自动观测", "会自动拉取", "&lt;untrusted reason&gt;"]) {
    assert(authorized.includes(label), label);
  }
  for (const absent of ["<untrusted reason>", "创建替代计划", "从 Prometheus 拉取观测", "修改策略并重新送审"]) {
    assert(!authorized.includes(absent), absent);
  }
  assert(!(await render([])).includes("批准重新观测"));
});

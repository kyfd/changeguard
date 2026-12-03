// Invoked by the Go HTTP E2E when CHANGEGUARD_ROLLOUT_BROWSER_CDP is set.
// The browser talks to the real embedded console and authenticated Go API.
import assert from "node:assert/strict";
import {mkdir, readFile} from "node:fs/promises";
import {fileURLToPath} from "node:url";
import {chromium} from "@playwright/test";

const chunks = [];
for await (const chunk of process.stdin) chunks.push(chunk);
const fixture = JSON.parse(Buffer.concat(chunks));
const {base, stage, session, id, input} = fixture;
const screenshots = fileURLToPath(new URL("../../test-results/", import.meta.url));
const browser = await chromium.connectOverCDP(process.env.CHANGEGUARD_ROLLOUT_BROWSER_CDP);
const context = await browser.newContext({viewport: stage === "create" ? {width: 1440, height: 960} : {width: 390, height: 844}});
const errors = [];
try {
  await context.addCookies([{name: session.Name, value: session.Value, url: base, httpOnly: true}]);
  const page = await context.newPage();
  page.on("pageerror", err => errors.push(err.message));
  page.on("console", message => { if (message.type() === "error") errors.push(message.text()); });
  const main = page.locator("#mainContent");
  const capture = async name => {
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await mkdir(screenshots, {recursive: true});
    const path = `${screenshots}/progressive-release-${name}.png`;
    await page.screenshot({path, fullPage: true});
    assert((await readFile(path)).length > 0);
  };
  const clickAction = async name => {
    const response = page.waitForResponse(resp => resp.url().endsWith("/rollout") && resp.request().method() === "POST");
    await main.getByRole("button", {name, exact: true}).click();
    const result = await response;
    assert.equal(result.status(), 200, await result.text());
  };
  if (stage === "create") {
    await page.goto(base + "/#/joint-releases");
    await main.getByRole("link", {name: "新建渐进式发布"}).click();
    await main.getByLabel("计划名称").fill(input.name);
    await main.getByLabel("发布环境").fill(input.environment);
    await main.getByLabel("目标应用 ID").fill(input.progressive.application_id);
    await main.getByLabel("目标版本").fill(input.progressive.version);
    await main.getByLabel("Prometheus 指标").selectOption(input.progressive.metric);
    await main.getByLabel("最大允许值").fill(String(input.progressive.max_value));
    await main.getByLabel("最少样本").fill(String(input.progressive.min_samples));
    await main.getByLabel("每波观测时长（秒）").fill(String(input.progressive.observation_seconds));
    for (const [index, pin] of input.steps.entries()) {
      const row = main.locator(".joint-edit-steps > li").nth(index);
      await row.getByLabel(`步骤 ${index + 1} 变更 ID`).fill(pin.change_id);
      await row.getByLabel(`步骤 ${index + 1} GitLab 项目 ID`).fill(String(pin.gitlab_project_id));
      await row.getByLabel(`步骤 ${index + 1} GitLab 作业名`).fill(pin.gitlab_job);
      await row.getByRole("button", {name: "核对当前制品"}).click();
      await row.getByText(new RegExp(pin.artifact_sha256)).waitFor();
    }
    await capture("editor-desktop");
    const created = page.waitForResponse(resp => resp.url().endsWith("/api/joint-releases") && resp.request().method() === "POST");
    await main.getByRole("button", {name: "创建计划", exact: true}).click();
    const response = await created;
    assert.equal(response.status(), 201, await response.text());
    await main.getByText("策略待独立审批", {exact: true}).waitFor();
    assert.equal(await main.getByRole("button", {name: "批准固定策略"}).count(), 0);
    const plan = await response.json();
    assert.deepEqual(plan.progressive.policy, input.progressive);
    assert.deepEqual(errors, []);
    process.stdout.write(plan.id);
  } else {
    await page.goto(`${base}/#/joint-releases/${encodeURIComponent(id)}`);
    await main.getByRole("heading", {name: "渐进式发布策略"}).waitFor();
    if (stage === "approve") {
      await clickAction("批准固定策略");
      await main.getByText(/独立批准/).waitFor();
    } else if (stage === "request") {
      await main.getByText("指标超限", {exact: true}).waitFor();
      await capture("paused-mobile");
      await main.getByRole("button", {name: "申请恢复观测"}).click();
      await main.getByLabel("恢复原因").fill(fixture.reason);
      await clickAction("提交恢复申请");
      await main.getByText(/恢复原因：Investigated/).waitFor();
    } else if (stage === "recover") {
      await clickAction("批准重新观测");
      await main.getByRole("heading", {name: /恢复观测 1/}).waitFor();
    } else if (stage === "refresh") {
      await clickAction("从 Prometheus 拉取观测");
      await main.getByText("观测通过", {exact: true}).waitFor();
      await main.getByText("指标超限", {exact: true}).waitFor();
      await capture("recovered-mobile");
    } else {
      throw new Error(`unknown stage ${stage}`);
    }
    assert.deepEqual(errors, []);
  }
} finally {
  await context.close();
  await browser.close();
}

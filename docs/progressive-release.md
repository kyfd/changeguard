# Progressive releases (ChangeGuard 5.1)
# 渐进式发布（ChangeGuard 5.1）

渐进式发布是固定 **5% → 50% → 100%** 的联合发布。三个波次各用一条独立审批的变更、各自的 Gate 通行证和不同的 GitLab 部署作业。它们须指向同一个 ChangeGuard 应用、环境、GitLab 项目及完整提交 SHA。ChangeGuard 决定下一波能否原子消费通行证；部署、流量调整和回滚仍由外部流程负责。

## 配置信任的证据源

先完成 [5.0 联合发布的 GitLab 集成](ci-integration.md#50-联合发布串联数据库与应用部署)：指定组织、可信 HTTPS GitLab 源和项目白名单，配置只读 API 凭据与经过认证的 Deployment Hook。实际部署作业继续使用 GitLab 注入的作业令牌。部署定义及波次流量配置应由团队审核；ChangeGuard 核实作业身份和固定的制品，不直接测量流量比例。

创建渐进式计划前，先升级**所有处理 Gate 请求的实例**。在 Gate 和控制台使用的核心服务上保持一致配置：

```sh
CHANGEGUARD_PROMETHEUS_URL=https://prometheus.observability.example
CHANGEGUARD_PROMETHEUS_METRICS=cg_canary_error_ratio,cg_canary_p95_seconds
# 可选：轮询间隔，默认 10s，允许 1s–30s
# CHANGEGUARD_ROLLOUT_POLL_INTERVAL=10s
# 可选：由服务端密钥管理注入只读 Bearer 令牌
# CHANGEGUARD_PROMETHEUS_BEARER_TOKEN=...
```

配置仅对 `CHANGEGUARD_GITLAB_ORGANIZATION_ID` 对应组织生效。Prometheus 地址必须是 HTTPS 源，不含用户信息、子路径、查询参数或片段。使用可信 CA 和受限的网络路径；客户端不跟随重定向，不经环境代理转发认证信息，只访问 `/api/v1/query`。白名单至多包含 32 个字面指标名；控制台和 Gate 调用方都不能指定 URL、PromQL、查询时间范围或样本值。

### 指标约定

每次波次执行只上报一条可信的数值型 Gauge 或预聚合记录序列；样本与阈值必须使用相同单位。由可信采集链路绑定并保护以下标签，不信任业务请求传入的任意标签：

| 标签 | 值 |
| --- | --- |
| `cg_org`、`cg_app`、`cg_env` | ChangeGuard 组织 ID、应用 ID 和准确的目标环境 |
| `cg_version`、`cg_commit` | 固定的目标版本及完整 Git 提交 SHA |
| `cg_release`、`cg_wave` | 创建计划后返回的计划 ID，以及 `5`、`50` 或 `100` |
| `cg_project`、`cg_pipeline`、`cg_job` | 本次实际部署的 GitLab 项目、流水线和作业 ID |

例如，创建计划后通过受保护的 GitLab 作业输入传递计划 ID，由可信采集端登记版本、比例，并从 `CI_PROJECT_ID`、`CI_PIPELINE_ID`、`CI_JOB_ID`、`CI_COMMIT_SHA` 绑定执行。该序列需覆盖整个观测窗口，也须覆盖延迟开启的恢复窗口。不要借用别的提交或作业的标签、补造历史样本，或在没有流量时上报健康默认值。错误率指标应仅在请求量有意义时产生；最少样本数统计的是采集点，不是请求数。

服务端在 `/api/v1/query?time=<window_end>&timeout=4s` 进行固定时刻查询，例如：

```promql
cg_canary_error_ratio{cg_org="org_orders",cg_app="app_orders",cg_env="production",
  cg_version="v5.1.0",cg_commit="8b773a90a5782714433ba3333567074f06d00701",
  cg_release="progressive_example",cg_wave="5",cg_project="42",cg_pipeline="3200",cg_job="48381"}[60s]
```

查询取窗口 `(开始, 结束]` 内的原始采集时间戳，不是 `query_range` 重采样结果。窗口可设 30–3,600 秒，最少样本数可设 2–4,096，最大值必须为有限数。例如每 10 秒采集一次，使用 60 秒窗口、至少 5 个样本，错误率上限为 0.02（2%）。序列必须唯一且标签精确匹配，样本值有限、时间严格递增；首尾及任意相邻采集点的间隔不得大于 `min(30 秒, 窗口时长/2)`。完整窗口内**任一点**超过上限即判超限。缺失、过时、不完整、有歧义或不可用的证据不会放行。请同步 GitLab、Prometheus 和 ChangeGuard 时钟。

## 计划、审批与自动观测

1. 按正常流程为每波创建独立变更，固定制品版本及 SHA-256，完成确定性检查与独立变更审批。若启用同应用 90 分钟冲突规则，仍未关闭的同应用变更应排在**相隔超过 90 分钟**的维护时段，例如同一天 10:00、12:00、14:00。不要把三波都排在同一短时段，也不要关闭或放宽冲突规则。计划时间用于排期和冲突检查，不是部署授权；到点仍须取得有效通行证、前波观测通过，并由当前真实作业进行 Gate 消费。等待维护时段不需要拉长观测窗口，已保存的通过结论可用于后续波次。通行证有短有效期，应在各波临近执行时再由实际审批人签发。
2. 在**联合发布 → 新建渐进式发布**中填入应用、环境、目标版本、指标、阈值、样本数和时长，按序添加三条变更及 GitLab 部署作业。在任何相关作业启动或消费之前登记计划，可先登记、后为各波签发通行证；变更说明写了“金丝雀”并不会自动加入计划。创建人须为对应用有审核权限的技术负责人、审核人或企业管理员，并由同组织的另一位有权限成员审批固定策略。独立变更审批不替代策略审批。
3. 第一波消费前，创建人可修订目标版本或观测参数；修改使原策略审批失效。波次顺序、应用、环境和变更固定项不可改，不能跳过、拆出或用普通联合发布替代；制品固定项失效会阻断。
4. 每波在固定的 GitLab 部署作业中执行 `changeguard-gate consume -gitlab-job -manifest <文件>`，失败即停止，不能继续部署。仅提供 Gate 通行证而没有 GitLab 作业令牌的 `verify` 是只读预检：仍检查已有的前置条件，但不确认当前部署作业身份，也不消费。即使 `verify` 成功，实际作业仍必须对相同固定变更和制品成功执行原子消费。阻断解除后可重试对应作业，不得换变更绕过计划。
5. 第一波也必须先通过策略审批和正常 Gate 校验。流水线或作业状态不算部署证据；经认证的成功 Deployment Hook 必须由固定源 Deployments API 核实，与已消费的作业、项目、环境和完整提交相同，且终态时间晚于消费。观测从收到可信成功证据和该终态时间两者中的较晚时刻开始。
6. 窗口结束后留出 **10 秒样本入库时间**；已配置的核心服务自动轮询并拉取，无需点击或 POST 刷新。结论必须在窗口结束后 **10 分钟以内**提交；上游不可用或数据不足时，自动重试且不放行，过期后不补判。通过仅解除下一波的观测限制，不代替其他 Gate 校验；100% 波次也必须通过才算计划完成。控制台会显示等待入库、读不到证据、样本不足、超限或过期等原因。**刷新证据**只重读已经保存的时间线；有权限的人员仍可在窗口结束后点击**从 Prometheus 拉取观测**。

## 超限或过期后的恢复

1. 保持下一波阻断，通过现有运维流程排查和处理。ChangeGuard 不会修复或回滚已部署的波次，其他提交或部署作业的样本也不能用于本次恢复。
2. 创建人选择**申请恢复观测**，说明原因及处理措施。另一位有权限的审核人检查后选择**批准重新观测**。该审批以相同的指标、阈值、执行范围和时长开启新窗口，审批本身不放行。
3. 新窗口结束后自动拉取，也可以手动拉取。必须有新窗口内的合格样本，才可解除下一波的观测限制；再次超限则再次暂停。原窗口、失败摘要（样本数、最大值、时间戳、响应摘要）及恢复理由、人员均保留。若旧窗口因缺证据过期，保留原窗口而不伪造观测结论。

**示例故事（虚构演示，非真实用户反馈）：** 订单服务计划 10:00 发布 5%，12:00 扩至 50%，14:00 扩至 100%。5% 的一分钟窗口采用 `cg_canary_error_ratio`，上限 0.02（2%），实际最高 0.08（8%）。系统自动保存超限结果，控制台显示「暂停推进」，直接尝试消费 50% 通行证返回 `RELEASE_BLOCKED`。团队在 ChangeGuard 之外修复上游资源饱和，创建人记下原因，由另一人批准重开 5% 窗口；新鲜样本全部低于阈值后，50% 作业才可在其维护时段尝试消费。50% 的部署和观测也通过后，才有资格执行 100%；100% 健康窗口通过后计划完成。

## API 与运维边界

- 创建时向 `POST /api/joint-releases` 传入普通字段及 `progressive: {application_id, version, percentages, metric, max_value, min_samples, observation_seconds}`。详情 `GET /api/joint-releases/{id}` 包含固定项、修订号、逐波观测、审计和调用者可执行的操作；列表也返回组织允许的指标名。
- `POST /api/joint-releases/{id}/rollout` 需要有效会话和 CSRF 令牌，提交当前 `{action, revision}`。支持 `approve_policy`、`amend_policy`（附 `policy`）、`refresh_observation`、`request_recovery`（附 `reason`）、`approve_recovery`。修订过期时重读详情。手动拉取无完整数据返回 `OBSERVATION_WAITING`，上游不可用返回 `OBSERVATION_UNAVAILABLE`；没有接受客户端样本的接口。
- 自动观测与检查队列独立。在可信 Prometheus 已配置时，按顺序轮转分页，每实例每轮最多检查 128 个计划、拉取 16 个窗口、并行 4 次，每次上游读取最多 5 秒。配置的轮询间隔无效时使用默认值并记录日志。上游失败不会卡在同一页；过载、服务停机或长期上游异常可能使窗口过期，恢复仍需独立审批。系统审计身份 `system:rollout-observer` 只记录观测结果，不是可登录的成员，不能批准、改计划、恢复或消费。
- 文件模式只支持单实例；多实例使用共享 PostgreSQL。实例可能读取同一个窗口，但自动和手动拉取使用同一修订检查与事务，分胜负的是证据提交而非读取；陈旧结果不能覆盖新的证据或恢复窗口。服务停止会取消进行中的自动读取，重启可发现仍未过期的待观测窗口。结论和审计随计划保存，不保存原始上游响应。
- GitLab 终态为 `FAILED` 或 `CANCELED`，或固定制品失效时，原计划无法继续。不得自动重试、替换步骤或越权恢复；按独立治理流程处置。指标窗口的恢复仅针对同一成功执行的作业。5.0 实例不识别观测策略；升级所有 Gate 实例前不要启用渐进式计划。有活跃计划时不得直接回滚旧版，先暂停外部部署作业并处置未完成的通行证。
- 这是线性逐波准入规则，不是发布调度器、实时告警、多指标 SLO 系统，也不能防御已被攻破的遥测或部署基础设施。

本地可运行 `go test ./internal/httpapi -run TestHTTPJointReleaseGitLabEndToEnd`。测试用本地 TLS 夹具模拟 GitLab 和 Prometheus，覆盖真实 HTTP 处理流程及后台自动拉取。可设置 `CHANGEGUARD_ROLLOUT_BROWSER_CDP` 为已运行的本地 Chromium CDP 地址，检查桌面与移动端控制台，截图写入 `test-results/`。共享存储回归可用临时数据库连接 `CHANGEGUARD_TEST_POSTGRES_DSN` 运行 `go test ./internal/store -run TestPostgresJointReleaseMultiInstance`。
A progressive release is a joint release with a pinned **5% → 50% → 100%** policy. Each wave uses a different independently approved change, passport, and GitLab deploy job name. All three changes must target the same ChangeGuard application, environment, GitLab project, and full commit. ChangeGuard governs when the next job may consume its passport. It does not deploy, adjust traffic, or roll back.

## Set up trusted evidence

Configure the [5.0 trusted GitLab deployment integration](ci-integration.md): organization ID, trusted HTTPS GitLab origin, project allowlist, read-only API token, and authenticated Deployment Hooks. The runner passes its GitLab job token using the existing Gate mechanism. Keep deploy-job definitions and the jobs' wave-specific traffic configuration under review; ChangeGuard verifies job identity and content pins, not actual traffic percentages.

Configure the core service, identically on every Gate and console instance:

```sh
CHANGEGUARD_PROMETHEUS_URL=https://prometheus.observability.example
CHANGEGUARD_PROMETHEUS_METRICS=cg_canary_error_ratio,cg_canary_p95_seconds
# Inject the optional read-only bearer token via the server's secret manager:
# CHANGEGUARD_PROMETHEUS_BEARER_TOKEN=...
```

The configuration is scoped to `CHANGEGUARD_GITLAB_ORGANIZATION_ID`. `CHANGEGUARD_PROMETHEUS_URL` must be an HTTPS origin without a user, path, query, or fragment. Use a trusted CA and a restricted network route to the exporter/query service. The client never follows a redirect, never forwards credentials to a configured ambient proxy, and reads only `/api/v1/query`. The allowlist accepts up to 32 literal metric names; neither the browser nor a Gate caller can provide a URL, PromQL expression, time range, or metric values.

### Metric contract

Emit a single trusted scalar gauge or pre-aggregated recording series per wave execution; all values must use the same units as the proposed maximum. The telemetry pipeline, not arbitrary request parameters, must attach and protect these labels:

| Label | Value |
| --- | --- |
| `cg_org`, `cg_app`, `cg_env` | ChangeGuard organization ID, application ID, exact target environment |
| `cg_version`, `cg_commit` | Pinned target version label, full Git commit SHA |
| `cg_release`, `cg_wave` | Progressive plan ID returned when created, and `5`, `50`, or `100` |
| `cg_project`, `cg_pipeline`, `cg_job` | The GitLab deploy execution's project, pipeline, and job IDs |

For example, wire the plan ID into your protected GitLab job inputs after the plan is created. Take project, pipeline, job, and commit from GitLab's `CI_PROJECT_ID`, `CI_PIPELINE_ID`, `CI_JOB_ID`, and `CI_COMMIT_SHA`. At the deploy boundary, register those values and the pinned version/percentage with a trusted collector. Have it report exactly one series for the live wave throughout observation, including during a delayed recovery. Do not relabel another version's telemetry, backfill fabricated data, reuse a previous job's labels, or emit a healthy default for missing traffic. For an error-ratio gauge, ensure upstream aggregation only produces data when there is meaningful request volume; a minimum sample count is a count of scrapes, not a count of requests.

Example of the bounded selector the service builds and evaluates with `/api/v1/query?time=<window_end>&timeout=4s` (shown over multiple lines for readability):

```promql
cg_canary_error_ratio{cg_org="org_orders",cg_app="app_orders",cg_env="production",
  cg_version="v5.1.0",cg_commit="8b773a90a5782714433ba3333567074f06d00701",
  cg_release="progressive_example",cg_wave="5",cg_project="42",cg_pipeline="3200",cg_job="48381"}[60s]
```

This is an instant query returning a range vector of **raw timestamps**, not a `query_range` of resampled values. The interval is `(start, end]`. Pick a duration from 30–3,600 seconds, a minimum of 2–4,096 distinct samples, and a finite upper limit; e.g. 60 seconds, ≥5 samples, maximum 0.02 with a 10-second scrape interval. ChangeGuard requires a single correctly named/labeled series, finite samples in strictly increasing timestamp order, and no gap greater than `min(30s, duration/2)` at the start, between samples, or at the end. A complete window breaches if **any** sample exceeds the maximum. Missing, ambiguous, stale, malformed, partial, or unavailable evidence cannot unlock a wave. Align the GitLab, Prometheus, and ChangeGuard clocks.

## Propose, approve, and observe

1. Submit each wave's change through the normal static checks and independent change approval. Keep any existing change-window policies in mind when scheduling three changes to the same service. Pin the artifact version and SHA-256 for each wave. The plan can be registered before each wave's passport is issued; register it **before** starting deploy jobs or allowing their passports to be consumed. A 5.0 standalone change is not automatically a member just because its description says “canary.”
2. In **联合发布 → 新建渐进式发布**, enter the target application, environment, version, metric, maximum, minimum sample count, and duration. Add the three wave changes in order with their project and job names. The creator must be a technical owner, reviewer, or enterprise administrator with application review access. Another eligible member of the same organization must review and approve the pinned policy. A normal change approval does not count as policy approval.
3. The owner can amend the target version or observation parameters before the first consumption. An amendment invalidates policy approval; a reviewer must approve the new revision. The sequence, app, environment, and change pins are immutable. Skipping, reordering, detaching, or superseding a progressive plan with a normal joint release is not supported. Changed artifact pins fail closed, even after policy approval.
4. Run Gate in each pinned GitLab job. The first wave requires policy approval and the usual job/passport checks. GitLab pipeline or job telemetry alone does not count: a successful Deployment Hook must be authenticated and confirmed by the configured Deployments API for the same consumed job, full commit, project, and environment. Its terminal timestamp must be later than consumption. The observation begins no earlier than receipt of that authenticated success and the terminal timestamp.
5. After the entire interval closes, an authorized reviewer or owner selects **从 Prometheus 拉取观测**. **刷新证据** only reloads the persisted timeline. A usable window must be recorded within 10 minutes of closing. Retry a temporary outage; an expired window cannot be backdated. A passing window authorizes only the next wave and is retained as a historical decision. The 100% wave also needs a passing observation before the release is marked complete.
6. In GitLab, stop on any denied consume. A tokenless Gate verify is only a preflight; it cannot replace atomic consume in the actual job. If a blocked CI job exits, retry the pinned job when the prior wave is cleared. Use an unexpired independently approved passport for that same pinned change; never substitute a different change to evade membership.

## Recover from a breach or expired window

1. Leave the next wave blocked. Investigate and remediate the problem using your normal operational controls. ChangeGuard does not remediate or roll back the running wave. Do not label evidence from a different commit or deploy job as a recovery for the original.
2. The plan owner chooses **申请恢复观测** and records what happened and what was corrected. A different authorized reviewer inspects the reason and chooses **批准重新观测**. Approval starts a fresh window using the same metric, threshold, scope, and duration. Approval itself does not unlock anything.
3. When the new window closes, pull evidence again. A passing fresh window unlocks the next wave. A breach pauses again. The original breach, its sample count/maximum/timestamps and response digest, and the identities and reason for recovery remain in the plan's audit history. Missing evidence can also lead to a new independently approved window after expiry; the prior window is retained without a fabricated verdict.

**Simulated user story (illustration, not user feedback):** The orders team deploys v5.1.0 to 5%. Its closed one-minute window contains seven samples and peaks at 8% errors against a 2% maximum. The console shows the breach and a direct 50% Gate consume returns `RELEASE_BLOCKED`. The owner records an upstream saturation fix made outside ChangeGuard. A second person approves a fresh 5% window. The new observations stay below 2%, so the 50% job may consume; the 100% job remains blocked until the 50% deployment and observation pass.

## API and operational limits

- `POST /api/joint-releases` accepts the normal fields plus `progressive: {application_id, version, percentages, metric, max_value, min_samples, observation_seconds}`. `GET /api/joint-releases/{id}` shows immutable pins, current revision, per-wave observations, audit, and the caller's available actions. `GET /api/joint-releases` also exposes the caller organization's allowed metric names.
- `POST /api/joint-releases/{id}/rollout` requires an authenticated session and CSRF token. Send `{action, revision}` using the latest view. Actions are `approve_policy`, `amend_policy` (plus `policy`), `refresh_observation`, `request_recovery` (plus `reason`), and `approve_recovery`. A stale revision returns a conflict; reload before retrying. A pull with incomplete evidence returns `OBSERVATION_WAITING`; unavailable upstream evidence returns `OBSERVATION_UNAVAILABLE`. No endpoint accepts sample data.
- GitLab terminal `FAILED`/`CANCELED` or a changed artifact pin stops this plan. There is no automatic retry or override for a failed deployment. Coordinate remediation as a separately governed operation; it does not move these pinned waves. An expired or breached **metric** window can be recovered as above only for the same successfully deployed job and version.
- Persisted observations, decisions, and audit are stored on the joint release. File mode is single-instance only. Use shared PostgreSQL for multiple instances. No new table is required beyond the 5.0 joint-release schema. Upgrade all Gate-serving instances before creating a progressive plan; a 5.0 binary does not interpret the observation policy. Do not roll back across an active progressive rollout without first pausing external deployment jobs and resolving outstanding passports.
- This is a linear promotion policy, not a scheduler, a real-time alerting loop, a multi-metric SLO engine, or a protection from compromised telemetry or deployment infrastructure. An authenticated operator explicitly pulls each observation. The console displays persisted summaries and an upstream response digest; the raw response itself is not retained.

For local verification, run `go test ./internal/httpapi -run TestHTTPJointReleaseGitLabEndToEnd`. This uses local TLS fixtures for GitLab and Prometheus and drives the real authenticated Gate and rollout handlers. For desktop/mobile console coverage, start a disposable local Chromium with CDP enabled and set `CHANGEGUARD_ROLLOUT_BROWSER_CDP` to its loopback HTTP endpoint when running the same test. The browser portion uses the embedded Go console and writes screenshots to `test-results/`. Set `CHANGEGUARD_TEST_POSTGRES_DSN` to a disposable database to run `go test ./internal/store -run TestPostgresJointReleaseMultiInstance`.

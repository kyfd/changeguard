# Changelog

## 5.1.4 - 2026-12-03

### 修复

- 修复 `v5.1.3` 的发布失败：Release 任务在构建独立 Gate CLI 之前，同一检出目录里已经跑过 `npm ci`、`pip install -e .`、Go 模块下载等步骤，留下的 `__pycache__` 等未忽略文件会让 `go build -buildvcs` 把二进制标记为 `vcs.modified=true`，来源校验随即中断，未产出正式资产。
- Release 工作流在构建 CLI 前，把标签对应的提交克隆到独立的临时目录再构建：原检出目录里的产物既会污染 `vcs.modified`，其中一部分（root 持有的 `Temp/tests/*`）连 `git clean` 都删不掉。这里必须用真正的 `.git` 目录，`git worktree` 的链接文件会让 Go 完全不记录 VCS 信息。
- `package-release-assets.py` 支持 `CHANGEGUARD_CLI_WORKTREE` 指定构建目录，并自行拒绝脏工作区；同时显式请求 `-buildvcs=true`，避免来源信息被静默降级。`.gitignore` 补齐 `__pycache__/`、`*.py[cod]`、`*.egg-info/`、`.pytest_cache/`。

### 升级

- 业务代码与 `5.1.0` 功能集一致，无数据库或配置变更；GitLab 接入请使用本版本的 Release 资产，并把示例中固定的版本号更新为 `v5.1.4`。
- 启用渐进式发布前仍须升级全部处理 Gate 请求的实例。

### 已知限制

- `v5.1.0` 至 `v5.1.3` 均没有正式 Release 资产，不要引用这些标签的下载地址。
- 真实 GitLab、企业 Prometheus 与生产主机部署仍需在目标环境验证。

## 5.1.3 - 2026-12-03

### 修复

- 修复 `v5.1.2` 的发布说明自动提取失败的问题：5.1 系列补丁条目必须同时包含独立的 `### 升级` 与 `### 已知限制` 章节，`v5.1.2` 条目缺失这两节，Release 在生成发布说明时即停止，未产生正式资产。本次补全条目并从 `main` 重新构建。
- Gate CLI 的来源校验保持前两版的严格语义：二进制记录的提交必须等于标签对应的 `main` 提交，源码必须为未修改状态，校验文件必须只写文件名。

### 升级

- 业务代码与 `5.1.0` 功能集一致，无数据库或配置变更；GitLab 接入请使用本版本的 Release 资产，并把示例中固定的版本号更新为 `v5.1.3`。
- 启用渐进式发布前仍须升级全部处理 Gate 请求的实例。

### 已知限制

- `v5.1.0`、`v5.1.1` 与 `v5.1.2` 均没有正式 Release 资产，不要引用这些标签的下载地址。
- 真实 GitLab、企业 Prometheus 与生产主机部署仍需在目标环境验证。


## 5.1.1 - 2026-12-03

### 修复

- 修复 Release 工作流在构建独立 Gate CLI 后核对构建来源时使用了未定义变量的问题：`v5.1.0` 标签的 Release 在发布资产之前失败，未生成正式 Release。5.1.1 从已合并的 `main` 提交重新构建并发布，不移动或覆盖 `v5.1.0` 标签。
- CI 新增独立 CLI 构建来源与校验文件检查，PR 阶段即验证二进制记录的提交和干净的源码状态，避免同类问题只在标签工作流暴露。

### 升级

- 业务代码与 `5.1.0` 一致，无代码、数据库或配置变更；仅建议准备接入 GitLab 的团队改用 5.1 系列的正式发布资产。

### 已知限制

- `v5.1.0` 标签不提供正式 Release 资产，不要引用它的下载地址或校验文件。

## 5.1.0 - 2026-12-01

### 新增

- [渐进式发布](docs/progressive-release.md)：固定 5% → 50% → 100% 三波及其独立变更、GitLab 作业和观测策略。独立审批后才可执行；经核实的部署成功和可信 Prometheus 窗口共同决定下一波能否消费 Gate 通行证。
- 配置可信 Prometheus 后，核心服务在窗口结束并等待样本入库后自动轮询，无需点击刷新。拉取失败、样本不全或过期均不放行；控制台显示原因，仍支持有权限的手动拉取。
- 指标超限会持久暂停；恢复必须记录原因、由另一位审核人批准，并通过新的观测窗口。保留原始失败摘要、系统观测身份和审批审计，不自动批准、恢复、部署、改流量或回滚。
- 发布打包由发布工作流提供独立 Linux/amd64 `changeguard-gate` 和可移植的 SHA-256 校验清单。

### 升级

- 继续支持 5.0 独立与联合发布，无新增数据库迁移。启用渐进式发布前须升级全部 Gate 服务实例；旧实例不执行观测策略，有活跃渐进式计划时不得先回滚 Gate。
- 配置可信 Prometheus 与轮询间隔，并用 5.1 发布的 `changeguard-gate-5-1-0-linux-amd64` 替换从源码构建的 CLI；步骤见 [渐进式发布指南](docs/progressive-release.md)和 [CI 集成](docs/ci-integration.md)。

### 已知限制

- 首版仅支持固定 5% → 50% → 100% 三波、单一 Prometheus 指标和单组织，不自动改流量或回滚。
- 监控故障、样本不全或窗口过期均保持阻断；恢复需记录原因、独立批准并取得新窗口证据。
- 真实 GitLab、Prometheus 和生产部署联调结果未在此版本条目中宣称通过。

## 5.0.0 - 2026-11-24

### 新增

- 多变更联合发布：按依赖顺序串联数据库与应用部署，每项变更独立审批、签发并消费通行证。Gate 核验实际 GitLab 部署作业身份；只有与已消费作业匹配的可信部署成功证据才能解锁下一步，流水线成功不算部署成功。
- 纳入 4.1 基线：PostgreSQL 核心数据归一化及迁移 `003_core_authority_v41.sql`，整理 SQL 检查规则并拆分领域职责。

### 升级

- PostgreSQL 新增 `changeguard_joint_releases`、`changeguard_joint_release_members`、`changeguard_deployment_jobs`；文件后端新增可选的 `joint_releases`、`deployment_jobs` 字段。升级前备份数据库及适用的文件状态。
- 启用联合发布前，先升级所有处理 Gate 请求的实例。旧版 Gate 忽略计划成员关系；有活跃受管计划时不得直接回滚，须先暂停相关部署并处置计划。
- 按 [CI 集成文档](docs/ci-integration.md#50-联合发布串联数据库与应用部署)配置服务端的组织、GitLab HTTPS 源和项目白名单（`CHANGEGUARD_GITLAB_ORGANIZATION_ID`、`CHANGEGUARD_GITLAB_RELEASE_ORIGIN`、`CHANGEGUARD_GITLAB_RELEASE_PROJECTS`），以及 `CHANGEGUARD_GITLAB_READ_API_TOKEN`（`read_api`）和 Webhook 凭据 `CHANGEGUARD_GITLAB_SIGNING_TOKEN`（或兼容的 `CHANGEGUARD_GITLAB_WEBHOOK_SECRET`）。部署作业的凭据由 GitLab 注入 `CI_JOB_TOKEN`。

### 已知限制

- 已通过 Go 测试、vet、构建和竞态测试，PostgreSQL 16.16 与 HTTP 测试夹具验证，以及 51 项 Web 单元测试和 7 项浏览器测试；真实 GitLab 联调与生产部署未验证。

## 4.0.2 - 2026-10-29

修复升级 watcher 把不健康的 Agent 记成升级成功的问题。4.0 起包内带 Agent 组件且系统装有该 unit 时，watcher 会和核心一起重启 Agent，但重启返回后直接记成功，不再探活；Agent 进程起来却不响应时，状态仍是 `success`，也不会回滚。

### 修复

- `deploy/upgrade/changeguard-upgrade-watcher.sh`：重启 Agent 之后等待健康检查通过，超时或未声明 `CHANGEGUARD_AGENT_HEALTH_URL` 都算本次切换失败，与核心一起回滚。探活禁用代理与重定向、限时，共享密钥只从环境变量读取，不进入命令行。
- 回归：watcher 在 Agent 探活失败时必须记 `rollback`，并重启回上一版本的核心与 Agent。

### 升级

无新增数据库迁移，无环境变量改名。已部署的 watcher 需从本版本源码更新 `changeguard-upgrade-watcher.sh` 后才会执行 Agent 探活；未更新前行为与 4.0.1 相同。回滚恢复上一版 watcher 脚本即可，不涉及数据。

### 已知限制

- 本次只在隔离回归里用本地 HTTP 桩验证探活失败与回滚；真实生产主机部署与真实 systemd 服务重启仍待执行。
- 真实模型质量评测保持 `NOT_RUN`。

## 4.0.1 - 2026-10-20

修复 4.0.0 的发布包无法通过升级预检的问题：包加入 Agent 源码树后成员数超过预检的 64 个上限，预检以 `too_many_members` 判失败（在真实包上复现，合成包测试规模太小未覆盖）。

### 修复

- `deploy/upgrade/changeguard-upgrade-preflight.sh`：包成员上限 64 → 4096；`archive_identity` 的详情现在带 `components=core:…,agent:…` 汇总，运维能直接看到包携带哪些组件，而不是只看到"通过"。
- 回归：新增"大组件树包被接受"用例（200 个 agent 成员 + v3 清单），覆盖"成员上限过小会让真实发布包被拒"的路径。

### 升级

**4.0.0 的包无法通过预检，请改用 4.0.1。** 无新增数据库迁移；4.0.0 的环境变量迁移（`DBGUARD_*` → `CHANGEGUARD_*`）与实例锁行为不变。

### 已知限制

- 本次修复只覆盖预检的成员上限与组件可见性；真实生产主机部署与真实 systemd 服务重启仍待执行。
- 真实模型质量评测保持 `NOT_RUN`。

## 4.0.0 - 2026-10-17

破坏性清理与部署一致性。**生产主机部署仍待执行**；本条目记录随 `v4.0.0` 标签发布的改动。审批、通行证、确定性放行规则与模型只读边界保持不变。

### 破坏性变更

- **环境变量只接受 `CHANGEGUARD_*`**：进程环境或环境文件里出现 `DBGUARD_*` 旧前缀键即失败关闭（只报告键名与行号，不打印值），不再"仍可读 + 告警"。迁移用 `deploy/production/changeguard-migrate-env.sh`（`--dry-run`、写入前备份、同名键值冲突即拒绝）。
- **文件状态后端是显式单实例**：文件后端在触碰状态文件前取得 `<state>.instance.lock` 独占锁，第二个核心进程启动失败并指向 `postgres` 后端；PostgreSQL 后端保持多实例语义。
- **Agent 存储同样是显式单实例**：Python Agent 在启动阶段取得 `<task-store>.instance.lock`，第二个进程（含 `--workers > 1`）直接启动失败，不再让两个进程互相覆盖任务 JSON 与检查点 SQLite。
- **发布包必须声明组件**：预检按 `deploy/lib/release_manifest.py` 校验包清单，要求 `core` 组件、并默认要求 `agent` 组件；只有操作者显式声明 `--core-only` 才接受"仅核心"的包或旧的 v2 清单。模块缺失即失败关闭。

### 新增与修复

- 新增 `deploy/production/changeguard-agent.service`：Agent 的 systemd 单元，只监听 loopback、使用独立数据目录、强制实例锁。
- Go：`loadtest` 的环境读取去掉旧名称回退；`runtimeconfig` 的"冲突合并"语义替换为"旧前缀一律拒绝"，并补齐进程环境与文件内两条失败关闭路径的回归。
- Python：新增实例锁模块与 6 项回归（含 lifespan 真实接线）。

### 生产端（同一版本内完成）

- `build-core-git-release.sh` 从提交导出 `agent-app/`，manifest 升为 `changeguard-release/v3` 并声明 `components`（core 摘要 + Agent 树摘要），SHA256SUMS 覆盖整个组件树；`release.yml` 打包时一并放入 `agent-app/`。
- 安装器接受 v3 清单、核对 core 与 Agent 组件摘要；摘要不符时删除刚落地的版本目录再失败关闭，不留下"看起来装好了"的目录。
- 升级器与 watcher：包内带 Agent 组件且系统装有该 unit 时，核心与 Agent 在同一次切换里重启，任一失败回滚两者（`CHANGEGUARD_AGENT_SERVICE` / `CHANGEGUARD_AGENT_UNIT_DIR`；watcher 可用 `CHANGEGUARD_MANAGE_AGENT=off` 关闭）。
- 隔离安装/回滚回归（Linux root）：`sudo python3 -B -m unittest discover -s tests/deploy -v` → 57 项全部通过，无 skip。**该回归已在 WSL2 ext4（root）实际执行，取代下方"已知限制"里"未运行"的说法；仍未验证的是真实生产主机部署与真实发布包生成。**

### 升级

无新增数据库迁移。升级前必须先用迁移脚本改写环境文件，否则核心与 Agent 都会拒绝启动。回滚只需恢复旧版本软链与 `<env>.pre-4.0`；锁文件不含业务状态，可直接删除。

### 已知限制

- 本次改动只在本机（Windows + WSL 非 root）验证；Linux root 下的隔离安装/回滚回归、真实发布包生成与生产部署均为未运行，不得视为通过。
- 真实模型质量评测保持 `NOT_RUN`。
## 3.1.4 - 2026-10-06

升级可核对：核心与 Agent 都能报告自己的构建身份，升级前预检在切换服务之前核对身份配套性、可回滚能力与包身份。审批、通行证、确定性放行规则与模型只读边界不变。

### 新增

- Agent 新增只读构建身份：`/healthz` 的 `build` 字段报告 `version` / `commit` / `source_sha256` / `built_at` / `provenance_verified`，由 `AGENT_BUILD_*` 环境变量注入。未注入时**如实报告 unknown**，不用版本号或 `dev` 冒充；`provenance_verified` 只在四项都通过格式校验时为真，且**只表示构建身份，不代表已评测或验收**。响应不含密钥或业务数据。
- 新增升级前只读预检 `deploy/upgrade/changeguard-upgrade-preflight.sh`：严格核对核心与 Agent 身份（对象、`status=ok`、合法版本、完整 commit/摘要）、两者**版本+提交+摘要**配套性、可回滚能力（普通二进制）、包内唯一 manifest 的 schema/版本/标签/提交/摘要/根目录（有界只读解析，不解压到磁盘）、目标版本一致性。不写版本目录、不动软链、不重启服务。
- 预检区分 `failed` 与 `not_run`：未执行的检查记 `not_run` 并返回 incomplete（退出码 3），**CLI 与 watcher 对 3 一律拒绝安装与切换**；显式 `--core-only`（watcher `CHANGEGUARD_CORE_ONLY=1`）声明后 Agent 项记 `not_applicable`，不产生 incomplete。声明 Agent 地址却缺共享凭据按失败关闭。
- 升级 CLI 与 watcher 在**安装与切换之前**运行预检：失败或未完成即中止，当前版本照常运行，也不留下失败的新版本目录。两者共用同一把升级锁。
- Agent 共享密钥经环境变量传入预检内的 urllib（禁代理与重定向、限时限长），不再出现在 `curl -H` 命令行参数中。

### 修复与验证

- 升级 CLI 的 `--help` 与参数校验同步新参数（含 `--core-health-url` / `--core-only`），输出完整参数说明。
- Agent 新增 12 项回归：缺失/空白/`dev` 身份如实报告、半条身份不"部分可信"、哈希大小写归一、畸形哈希不通过、无时区/仅日期时间戳不通过、带时区时间戳通过、`healthz` 暴露身份且不回显密钥。
- 部署回归新增 `PreflightTests` 12 项（真实本地 HTTP 桩、合成包、隔离目录），覆盖 Agent 不可达、缺声明 incomplete、core-only 通过、包身份不符等；原 24 项同步到"先预检后安装、incomplete 拒绝"的新时序。

### 升级

无新增数据库迁移。核心与 Python Agent 使用同一发布提交。**从经核对的同一源码提交更新三个运维脚本**（安装器、预检、watcher）：watcher 默认从安装器同目录加载预检脚本，缺失即拒绝启动，必须显式 `CHANGEGUARD_SKIP_PREFLIGHT=1` 才跳过。Agent 侧需注入 `AGENT_BUILD_*` 才能被核对；Compose 已接 `CHANGEGUARD_VERSION` 等变量，未配置时预检按"核对不了"失败关闭。升级前备份 Go 数据、迁移见证、配置/密钥，以及 Agent 任务 JSON、检查点 SQLite、知识与评测 JSON。回滚路径与 3.1.3 相同：预检失败不切换，安装/重启失败按既有脚本回滚并显式报告人工处理。

### 已知限制

- 本次预检是**只读前置检查**，不等于生产验收：未在真实目标主机执行，未做生产备份恢复或跨版本数据恢复演练。
- `provenance_verified` 不是代码签名：它只校验注入字段的格式，可信预期摘要仍须运维独立核对。
- 单实例 `systemctl restart` 仍有短暂中断，不是零停机发布。真实模型质量评测保持 `NOT_RUN`。

## 3.1.3 - 2026-10-02

3.1.2 发布后的修复与上线准备：补齐工作台与重启回归，加固安装身份、升级失败回滚和发布门禁。审批、通行证、确定性放行规则与模型只读边界不变。

### 修复与验证

- 纳入 3.1.2 标签之后的快照选用状态限制（#57）与应用/任务核对白盒覆盖（#58）；不移动或替换已发布的 3.1.2 标签和资产。
- 收紧快照入口：无草案的运行中/终态任务同样不能选用或更新快照；知识选用过滤当前应用。任务/应用切换后丢弃旧知识与变更列表响应。
- 正式变更创建/回填的恢复记录绑定任务 ID；切任务清理恢复状态，迟到响应不再切回旧任务或污染新任务提示；保留原幂等键与原请求体的安全重试。
- 核心 CLI 与 watcher 显式处理服务重启失败，不再因 `set -e` 跳过回滚；回滚必须通过旧版本健康检查，失败明确报告人工处理，不伪报成功。
- CLI 接受 `3.1.3` / `3-1-3`，统一安装到 `changeguard-3-1-3`；安装器拒绝目录、manifest 版本或 tag 不一致的包，保留原有摘要、来源证据与路径安全校验。
- CLI 与 watcher 使用同一升级锁；CLI 在私有临时目录下载，原子切换软链，成功后清理旧版本时始终保留上一版本。
- 增加 Agent 重启回归：应用撤权、跨组织/创建者拒绝、快照失效或内容更新、历史来源与旧名称任务显式绑定。
- CI 增加隔离安装/回滚故障回归；Release 在同一提交运行 Agent 与升级回归，并用生产安装器验证实际生成的包后才发布。

### 升级

无新增数据库迁移。Go 核心、Python Agent 使用同一发布提交；核心 tar.gz 不包含 Agent 或运维脚本。上线前从经核对的源码同步安装器和 watcher，不能只替换核心二进制。备份 Go 数据、迁移见证、配置/密钥，以及 Python 任务 JSON、检查点 SQLite、知识/评测 JSON，并验证可恢复。

CLI 要求已有有效的旧版本软链；版本参数只支持 `X.Y.Z` / `X-Y-Z`，下载必须 HTTPS，`--keep-archives` 至少为 2。缺少可回滚版本时升级失败关闭，首次部署走安装流程。脚本自动回滚只恢复核心软链和服务，不恢复数据库或协调 Python Agent；单实例重启有短暂中断。详见 `deploy/upgrade/README.md`。

### 已知限制

- 发布产物不等于生产部署或灰度验收完成；开发阶段验证记录与待执行的现场验收清单见 `docs/release-3.1.3-verification.md`。
- 隔离脚本回归使用合成包与模拟服务控制，Agent 重启回归使用临时存储和确定性生成器；不等于真实生产备份恢复、跨版本数据恢复或完整登录链路验收。
- 真实模型质量评测保持 `NOT_RUN`；核心与 Python Agent 仍需协调部署，Agent 文件存储仍为单实例语义。

## 3.1.2

变更准备的"业务闭环与体验完善"：统一应用选择与身份、结构快照真正参与草案生成、草案到正式变更的闭环、工作台体验补齐。治理边界不变：创建正式变更不等于提交审批，更不等于获批或执行。

### 新增

- 统一应用选择与身份：任务创建、补充信息、知识与正式变更使用同一套 canonical `application_id`。工作台从会话权限过滤后的应用列表（`GET /api/apps`）中选择，展示名称、持久化与校验使用 ID；历史仅有名称的任务（legacy）提供显式重新选择流程，不模糊匹配、不静默绑定。服务端在每次创建、补充与恢复时独立重新核验组织、成员与应用授权（撤权即拒绝）。
- 结构快照选用：选择应用后可明确选用该应用下生效中的知识库结构快照（`snapshot_knowledge_id`），生成链路实际接收所选快照并保存 `knowledge_id` / 版本 / 内容摘要（`selected_snapshot` 与版本级 `snapshot_source`）；手填快照与知识快照冲突时显式拒绝并要求二选一；快照失效或内容更新后再次生成失败并给出可执行提示；历史版本保留当时的来源记录。
- 草案 → 正式变更闭环：从有效且满足确认与检查规则的草案一键创建正式变更（复用 `POST /api/changes` 与持久化幂等）。前端用稳定幂等键（`agent-{task}-v{版本}-{材料哈希前8}`），重复点击 / 网络超时 / 页面刷新安全重放不产生重复变更单；创建成功后自动回填工作台关联（回填失败可重试恢复，不会重复创建）；服务端独立校验任务存在性、成员/组织归属、production 来源、应用与材料一致性。
- 工作台体验：知识列表展示应用 / 类型 / 版本 / 有效状态 / 选用状态与选用入口；应用列表加载失败可重试；绑定状态卡（legacy / unauthorized）与结构快照来源卡；任务列表显示应用标签。

### 升级

本体与 Python Agent 需同版本部署（Agent 侧 TaskView 新增 `snapshot_source_kind`，请求新增 `application_id` / `snapshot_knowledge_id`）。`application_id` 为空串会被明确拒绝（422），省略字段表示保持不变；旧的名称-only 任务保持 legacy 兼容。升级前备份任务 JSON、检查点 SQLite、知识 JSON 与 Go 数据；回滚时旧版本忽略新字段，来源记录不丢失。

### 已知限制

- 真实模型质量评测仍为 `NOT_RUN`：本轮以确定性生成器完成端到端验证，未虚构模型指标。
- 生产环境部署未在本轮执行；端到端验证在隔离本地环境（真实 Go + Python 服务 + Chromium 登录）完成。

## 3.1.1

变更准备 Agent 的任务工作区、执行轨迹与草案版本、项目知识与独立评测中心（3.1 M1–M3）。治理判定不变：审批、通行证签发与消费仍由确定性后端控制，模型工具保持只读。

### 新增

- 任务工作区：服务端搜索（需求/任务 ID/应用）、状态/来源/工作区筛选；归档/恢复与可恢复回收站；删除预览绑定完整记录摘要，陈旧预览被拒绝。
- 执行轨迹与草案版本：从已落盘的事件、工具观察与调用账本投影步骤、状态、实测耗时、引用、token、费用与失败原因（不含模型内部思维链，未知保持未知）；草案版本快照与服务端版本化编辑（校验预期版本，编辑后重新执行确定性检查，检查失败即失败关闭）。
- 项目知识与独立评测中心：按组织导入规范 / 历史案例 / 结构快照并记录版本与失效状态；检索在服务端按“组织 + 应用授权 + 生效状态”过滤。评测作业、报告、对照与失败分类复用既有 harness，在隔离目录运行且任务来源固定为 evaluation。
- 正式变更来源约束：`source` 由服务端判定，放行流程使用失败关闭的来源白名单；Agent 任务关联必须由服务端核对任务存在性、成员/组织、来源为 production、应用与材料一致。

### 修复

- 知识可见性此前只做组织 + 应用字符串过滤：现由治理后端核对应用授权（新增内部只读接口 `GET /api/agent-tools/applications/{id}`）；未指定应用时不返回应用专属知识；撤销授权后补充信息与恢复会重新核对，不再沿用历史授权。
- 编辑草稿、关联变更与恢复在等待外部调用后写回旧记录，会覆盖并发产生的归档/关联：改为等待后重新读取记录、重新校验并在最新记录上合并写入。
- 新增的来源核对曾排在幂等判定之前，导致下游不可用时重试返回 409：改为先按（幂等键 + 请求摘要）判定重放，仅首次创建才核对任务材料。

### 升级

核心包只包含 Go 服务（`dbguard`）与嵌入前端；**本体必须与同版本 Python Agent 镜像一起部署**（3.1 的 Agent 侧新增执行轨迹、草案版本、服务端编辑、项目知识与评测中心接口）。升级前备份任务 JSON、检查点 SQLite、知识与评测 JSON、Go 数据与迁移见证。部署后需保证 `AGENT_UPSTREAM_TOKEN` 与 `DBGUARD_AGENT_UPSTREAM_TOKEN` 一致，并配置 `DBGUARD_AGENT_BASE_URL`：未配置时携带 `agent_task_id` 的正式变更创建会被拒绝（409）。回退前先评估：旧 Go 忽略 `source`/`agent_task_id`，回退来源白名单会重新允许不可信来源进入放行流程；旧 Python 忽略归档/软删除字段，可能让记录重新可见。健康检查失败按升级脚本回滚旧核心。

### 已知限制

- 真实模型评测仍为 `NOT_RUN`：未提供真实模型条件时不伪造通过率或质量提升。
- 生产端到端（同源代理下的完整登录）、PostgreSQL 多实例的幂等与来源约束、迁移与回滚演练未在本轮执行。
- 文件存储仍为单实例语义；软删除不释放磁盘空间，不构成个人数据擦除机制。
- 结构快照可导入与检索，但尚未自动注入草案生成；失败分类为粗分类，原始错误仍保留在报告中。

## 3.0.10

- Go 模型探测和实际分析统一安全出站客户端，禁止重定向并校验实际连接 IP；默认不使用环境 HTTP 代理。
- 修复 Agent 工作台底部空白，改进需求、草案、证据的视觉层级，扩大历史刷新按钮点击区。
- 修复模型列表重复绑定、保存状态误报，以及登录失效或服务未启用后创建按钮错误恢复。

### 升级

备份运行数据与环境配置，保留旧 release；使用校验过的核心升级包更新 Go 服务，刷新浏览器。无需数据迁移，无 Python Agent 改动。内网模型网关需显式配置 DBGUARD_MODEL_ALLOW_PRIVATE_UPSTREAM；依赖 HTTP_PROXY/HTTPS_PROXY 的模型连接需先评估兼容性。健康检查失败回滚旧核心。

### 已知限制

核心包不包含 Python Agent。CI 浏览器布局和交互回归通过；最终生产截图与部署健康需独立验收。真实模型质量评测仍为 NOT_RUN，本版不改变审批、执行授权或生产数据库。

## 3.0.9

精修变更准备工作台（`/agent/`）的视觉层级与响应式呈现；不改 API、交互逻辑、治理状态或安全语义。

### 界面修复

- 为三栏面板、状态徽章、时间线、SQL 与证据卡片补充更清晰的层级、语义色和细节样式；加深次级文字以满足浅色背景下的可读性。
- 修复 Linux Chromium 在 320px 视口下原生日期输入框固有宽度溢出，极窄屏下调整可选信息面板内边距。
- 保持材料确认紫色、失败红色、通过绿色的既有语义；保留键盘焦点轮廓和减少动态效果设置。

### 升级

使用 Release 的 `changeguard-3-0-9.tar.gz` 和 SHA256，按既有流程备份运行数据、环境配置及旧 release 指向。样式通过 `//go:embed web/*` 嵌入 `dbguard` 核心二进制，升级核心服务并强制刷新浏览器后生效；无数据迁移。

健康检查失败按升级脚本回滚上一版本；本版不修改 Agent 服务逻辑、审批、通行证或确定性放行规则。

### 已知限制

- 本版只改工作台 CSS；不会改变线上 Agent 功能、后端处理或治理判断。
- 本地以隔离模拟数据验收布局，不代表真实后端或生产部署验收；桌面与移动布局测试通过。

## 3.0.8

收紧变更准备 Agent（`/agent/`）的授权、模型调用记账与确定性 SQL 检查。治理判定不变：审批、通行证签发与消费规则未被修改，模型工具仍全部只读。

### Agent 授权与配置

- Compose 未给 Agent 配置治理回调地址，容器内默认 `127.0.0.1:8080` 指向自身，三个治理只读工具即使配了共享密钥也永远连不上核心服务；已显式指向 `dbguard`。
- 开启头身份模式但未配置 `AGENT_UPSTREAM_TOKEN` 时，此前会静默跳过上游认证，内网可达者可伪造 `X-Actor-Id` / `X-Org-Id` 读写任务。现在失败关闭，`/api/agent/*` 返回 503 并带机器可读错误码。
- `resume` 与 `clarify` 未过用量闸门却会重新调用模型，可绕过分钟/每日额度；现在先校验归属再扣配额，无权调用者不会消耗任务所有者的额度。

### 模型调用记账

- 改为在发出 HTTP 请求**之前**先持久化 `pending` 预占并保守计入预算，返回后原位结算。进程崩溃或取消时无法结算的记录保留为未知消耗，不再静默漏记。
- 恢复不再用新账本覆盖逐请求明细：保留有界调用历史与原始 `execution_id`，累计预算继续续算。
- 工具失败与决策失败现在终止调查，不再在证据已充足时继续生成草案。

### 确定性 SQL 检查

- 用词法分析替代脆弱正则，修复 `DELETE ... RETURNING`、带引号表名、字符串中 `'where'` 三类无条件 DML 漏检；未闭合引号、注释或括号失败关闭。
- `DO` / `CREATE FUNCTION` / `CREATE PROCEDURE` / `BEGIN ATOMIC` 的 dollar-quoted 过程体对词法扫描不透明，改为**要求人工复核**而不是当作已通过；字面量 `SELECT $$...$$` 不受影响。
- 修正 `FOR UPDATE`、`ON CONFLICT DO UPDATE`、`MERGE ... THEN UPDATE` 的误报，以及列名恰为 `function` / `procedure` 时被误判为过程体。

### 工作台（`/agent/`）

- 确认材料必须携带当前内容哈希；本地编辑 SQL 时禁用确认按钮，避免确认的是服务端原稿而非屏幕上看到的内容。
- 新增历史任务入口与 URL 恢复（只保存任务标识，不在浏览器保存 SQL、证据或身份）。

### 升级

1. 按既有流程备份主库、文件状态与密钥（`deploy/production/changeguard-backup.sh`）。
2. 用 Release 中的 `changeguard-3-0-8.tar.gz` 和 `.sha256` 配合 `deploy/upgrade/changeguard-upgrade.sh`（需 root）。
3. 核心二进制内含前端资源（`//go:embed web/*`），升级后强制刷新浏览器；本版无数据迁移。
4. **Agent 侧需要单独同步**：`agent-app/` 与 `docker-compose.yml` **不在**核心升级包内。Compose 部署需同时更新 `AGENT_GOVERNANCE_BASE_URL=http://dbguard:8080`，并确保 `AGENT_UPSTREAM_TOKEN` 非空，否则 `/api/agent/*` 会返回 503（核心治理服务不受影响）。
5. 行为变更：跨组织或非创建者的任务读写此前返回 200，现在统一返回 404。

健康检查失败由升级脚本回滚旧 release；回滚后需注意：跨组织读写、取消漏账与过程体漏检会一并恢复。

### 已知限制

- **真实模型（live）评测为 `NOT_RUN`**：本机无专用凭据与预算，本版没有任何模型质量结论。确定性评测只证明协议与安全边界，不代表起草质量。
- 过程体与 `MERGE` 的判定是**词法启发式**，不是完整 SQL 语义分析或真实数据库演练；子查询内的无条件 DML 仍保守上报。
- 单实例文件存储，不支持多副本；恢复对外部模型调用是 **at-least-once**，不承诺 exactly-once。
- 本版不改变审批、确定性放行、通行证签发或消费规则，也不给 Agent 增加任何写能力。

## 3.0.7

### 修复与接口

- Agent 时间线说明固定独占下一行，修复恢复事件长文本被挤成竖排的问题，并增加实际宽度回归。
- 新增按变更读取已记录发布结果的接口，复用组织与应用权限；缺失或无法判断的证据不算通过。
- 接入企业模型用量查询，区分已实现的模型配置与尚未实现的出站能力。
- 保留既有规则导出接口及其组织隔离，增加回归覆盖。

### 升级

使用 Release 的 `changeguard-3-0-7.tar.gz` 和 SHA256，升级前备份运行数据、环境配置及旧 release 指向。本版无数据迁移；核心二进制包含前端资源，升级后刷新页面。

健康检查失败按现有流程回滚旧 release；本版不修改审批、通行证或确定性放行规则。

### 已知限制

- 企业出站配置、事故回溯和 Agent 运行时接口尚未实现，不在本次发布中宣称可用。
- 模型用量仅表示核心运行时记录的调用额度，不是上游计费账单，也不代表 Python Agent 的完整 token 消耗。

## 3.0.6

### 界面修复

- Agent 表单根据容器宽度折列，补齐文本输入样式、日期宽度、键盘焦点与矮屏滚动；长进度和证据不再被横向裁切。
- 切换任务清理旧 SQL 编辑；轮询更新进度、证据及健康提示时保留未提交输入、焦点与滚动位置，过期响应不能覆盖新任务。
- 计划时间按填写的 IANA 时区转换，未填时区明确使用浏览器时区；创建与追问共用转换，草案按实际时区显示，拒绝非法日期和夏令时缺失/歧义时刻。
- 控制台修复手机通知面板越界、风险处理弹窗滚动、移动导航焦点与登录背景动画清理。
- 新增独立的 `npm run test:ui` 浏览器回归，并接入 CI 已安装 Chromium 的作业；隔离测试不代表生产后端验收。

### 升级

1. 按既有流程备份数据库、文件状态和密钥。
2. 使用 `changeguard-3-0-6.tar.gz` 及 Release 提供的 SHA256 调用 `deploy/upgrade/changeguard-upgrade.sh`。
3. 静态资源嵌在核心二进制内，需要升级核心服务并强制刷新浏览器；本版不需要数据迁移。

健康检查失败由升级脚本回滚上一版本；也可按既有手册切回旧 release。不要删除运行数据。

### 已知限制

- 界面回归使用隔离数据，真实模型、真实后端与生产部署需要分别验证。
- 时间转换依赖浏览器 Intl 时区数据库，支持 2000—2099 年；夏令时重复时刻需要改选无歧义的时间。本版不迁移已有排期。
- 本版不改变审批、确定性检查、通行证签发或消费规则。

## 3.0.5 - 2026-09-22

修复变更准备工作台（`/agent/`）对话栏的横向溢出。治理判定不变。

### 变更准备工作台（`/agent/`）

- 展开「可选：直接提供已知信息」后，日期控件的固有宽度不再把两列网格撑出对话栏。列、字段和输入框都可以收缩到父级宽度内。
- 过长的折叠标题会换行，不再把卡片撑宽。对话内容区只保留纵向滚动。

### 升级

1. 备份主库与文件状态（`deploy/production/changeguard-backup.sh`）。
2. 用 Release 中的 `changeguard-3-0-5.tar.gz` 和 `.sha256` 配合 `deploy/upgrade/changeguard-upgrade.sh`（需 root）。
3. 前端资源嵌在 `dbguard` 二进制内（`//go:embed web/*`），随本发行版一起生效，无需单独部署静态文件，也不需要同步 agent-app。

健康检查失败时，升级脚本仍会把 `current` 软链切回上一版本。回滚窗口内不要碰 `dbguard_state`。

### 已知限制

- `COMPLETED` 只表示通行证已消费，不代表生产部署成功。
- 本版只修正对话栏表单在窄列里的横向溢出，不改变追问、草案、审批或通行证行为。

## 3.0.4 - 2026-09-22

新增**企业自配模型接入**：管理员可在「集成设置 → 接入 AI」填写 OpenAI 兼容或 Anthropic 接口地址、API Key 与模型名，直接拉取上游可用模型列表，并先测试连通再保存。

### 新增能力

- 四个接口：`GET/PUT /api/enterprise/llm`（读状态/保存）、`POST /api/enterprise/llm/test`（连通性探测）、`POST /api/enterprise/llm/models`（拉取上游模型列表）、`GET /api/enterprise/llm/presets`（DeepSeek / OpenAI / Anthropic 预设）。
- 按企业隔离：每个组织各配各的，`OrganizationModelConfig` 落在 `store.state.model_configs`，读写都带 organizationID。
- 保存前强制探测：连不上的配置不会被保存，避免事后变成一个难以定位的故障。
- 已保存的配置接入 `agent.Runtime` 的 `SetResolver` 钩子（该钩子自 #14 起就存在但一直没有调用方）。解析不到企业配置时返回 false，Agent 走本地规则归纳，**不会**回退到平台 env 里的 Key。
- Anthropic Messages 形态使用 `x-api-key` + `anthropic-version`；它没有公开的模型列表端点，界面明确要求手动填写模型名，而不是发一个必然 404 的请求。

### 安全边界

- **API Key 永不回显**：落盘的是 AES-256-GCM 密文（`v1:` 前缀，随机 nonce），接口只返回一个用于辨认的尾缀提示。测试断言密文不含明文、两次加密结果不同、改动一个字节即解密失败。
- **主密钥缺失时整体失败关闭**：未配置 `CHANGEGUARD_SECRETS_MASTER_KEY` 时不加密、不保存、不返回明文，界面说明"要配什么、配在哪"。不会退化成明文存储。
- **主密钥更换后旧密文明确解不开**：返回 409 要求重新填写，而不是静默当成"没有 Key"。
- **SSRF 防护**：服务地址只允许 http/https，默认拒绝环回、私网、链路本地与云元数据端点（含 169.254.169.254、`.internal`、`.local`、CGNAT、TEST-NET）。不跟随跳转。内网部署可用 `CHANGEGUARD_MODEL_ALLOW_PRIVATE_UPSTREAM=1` 显式放行私网，但链路本地**永远**拒绝。
- **上游错误不回显响应体**：4xx 的 body 常把 Authorization 头回显出来，透出等于泄露 Key；只按状态码分类成一句可读的话。
- 权限：仅企业管理员（`enterprise_admin` 或技术负责人）可写，其他人只读状态。每次保存/测试写审计，不记录 Key。

### 升级

1. 备份主库与文件状态（`deploy/production/changeguard-backup.sh`），**并单独备份 `CHANGEGUARD_SECRETS_MASTER_KEY`**——丢失它会导致所有已保存的企业 Key 无法解密。
2. 在 `/etc/changeguard/core.env` 增加 `CHANGEGUARD_SECRETS_MASTER_KEY=<至少 32 字节随机串>`。不配置则功能不可用（失败关闭），治理功能不受影响。
3. 用 Release 中的 `changeguard-3-0-4.tar.gz` 和 `.sha256` 配合 `deploy/upgrade/changeguard-upgrade.sh`（需 root）。
4. 存储变更：`store.state` 新增 `model_configs` 字段（`omitempty`）。旧数据文件加载时该字段为零值，已用生产数据副本验证可正常加载、既有 47 条变更记录完整。
5. 若模型网关在内网，额外设置 `CHANGEGUARD_MODEL_ALLOW_PRIVATE_UPSTREAM=1`。

健康检查失败时，升级脚本仍会把 `current` 软链切回上一版本。回滚窗口内不要碰 `dbguard_state`。

### 已知限制

- 企业模型接入**不改变治理判定**：模型只提供参考建议，静态规则、审批状态、制品摘要与通行证签发仍由治理服务决定。
- Anthropic 形态**不参与 Agent 分析**：`internal/agent.Runtime` 目前只实现 OpenAI 兼容调用，因此界面可以保存 Anthropic 配置并测试连通，但分析不会用它（ resolver 对该形态返回 false）。这是显式边界，不是静默失败。
- 主密钥轮换**没有自动化**：更换后需每个企业重新填写 Key。后续可加"用旧密钥解密、用新密钥重加密"的迁移工具。
- 模型列表上限 200 条，超出部分截断。
- `COMPLETED` 只表示通行证已消费，不代表生产部署成功。
- 外部模型请求**不保证 exactly-once**：恢复是 at-least-once，消耗以调用账本为准。

## 3.0.3 - 2026-09-21

修复变更准备工作台（`/agent/`）的若干界面缺陷。治理侧行为不变：Agent 仍然只准备材料，不审批、不执行。

### 变更准备工作台（`/agent/`）

- **追问表单不再丢弃服务端已识别出的候选值**：`suggest_slots()` 从需求原文里确定性抽取的槽位建议（应用、环境、数据库、表名、计划时间）现在会预填进对应控件，并标注"已预填 · 这是建议值，不是已确认信息"。此前这些值随接口下发但前端从未读取，用户要把刚写过的东西重新敲一遍。用户改掉或清空都以用户为准，清空的值不会被提交。
- **本地编辑的失效提示现在真的会出现**：中栏"本地编辑未经验证"卡片原来按"渲染时是否已编辑"条件渲染，而编辑动作不重绘中栏、能重绘中栏的路径又都先清空编辑状态，导致它永远不出现。现在两栏的失效提示都常驻 DOM 只切换显隐。
- **本地编辑不再每次按键重绘右栏**：`markStale()` 原来调用 `renderEvidence()` 整体重建右栏（近 3000px 高），每敲一个字符都把用户的滚动位置打回顶部。现在只切换显隐与样式类。
- **非槽位追问不再渲染成"假输入框"**：`field="open_question"` 的条目（模型要求的补充说明、草案里的未解决问题）在 `ClarifyRequest` 里没有对应字段，提交后会被服务端静默丢弃。现在它们只作为"需要人工确认"的陈述展示，不再伪装成可提交的输入框。
- **新增「补充说明」输入框**：`ClarifyRequest.note` 是既有且已被服务端使用的字段（会写入任务记录并在下一次执行时拼进需求文本），但前端一直没有入口；现在追问卡片提供该输入框。
- **健康状态改为周期刷新**（5 秒）：此前只在页面加载时读一次，下游在页面打开后才恢复或才降级时，右上角状态、右栏降级卡片与创建按钮会一直停在加载时的那一帧上（创建按钮可能从此点不动）。轮询失败不再弹错误横幅。会话过期（401）与"服务不可达"现在分开提示。
- 进度时间线在非当天的事件上补日期，避免跨天或中断到第二天的进度看起来发生在同一时间；「本地编辑」复选框的命中区放大。

### 工程与发布

- `release.yml` 的前端语法检查从单层 glob 改为递归 `find`：`internal/httpapi/web/agent/*.js`（本次修复的文件）原先被静默漏掉，与 `ci.yml` 的 `quality-js` 作业保持一致。

### 升级

1. 备份主库与文件状态（`deploy/production/changeguard-backup.sh`）。
2. 用 Release 中的 `changeguard-3-0-3.tar.gz` 和 `.sha256` 配合 `deploy/upgrade/changeguard-upgrade.sh`（或 `deploy/production/changeguard-core-install.sh`，需 root）。
3. 前端资源嵌在 `dbguard` 二进制内（`//go:embed web/*`），随本发行版一起生效，无需单独部署静态文件。
4. **Agent 服务（agent-app）需要同步到本 commit 或更高版本**：预填数据来自 #34 引入的 `suggested` 字段，「补充说明」依赖 #31 引入的 `note` 字段。更早的 agent-app 上这两项会分别表现为"没有预填"和"说明被忽略"，但不会报错。
5. `AGENT_*` 只影响 Agent 侧；未配置 `DBGUARD_AGENT_BASE_URL` 时 `/api/agent/*` 仍返回 503，治理功能不受影响。

健康检查失败时，升级脚本仍会把 `current` 软链切回上一版本。回滚窗口内不要碰 `dbguard_state`。

### 已知限制

- `COMPLETED` 只表示通行证已消费，不代表生产部署成功。
- Agent 的任务记录（JSON）与图检查点（SQLite）都是**单实例**存储；多副本 / 分布式部署未支持。
- 外部模型请求**不保证 exactly-once**：恢复是 at-least-once，被中断的节点可能已经发出过请求，消耗以调用账本为准。
- **真实模型质量未验证**：live 评测是 `NOT_RUN`（无专用凭据与预算）。离线评测是确定性回归，不能作为"模型建议更好"或"模型检查更准"的证据；`fixed_workflow` 与 `bounded_agent` 的对照只经过 scripted provider。
- 控制台仍有若干面板没有对应服务端路由（结果信号、事故回溯、CI 信任、企业 LLM/出站、Agent 运行时、规则导出、影响图谱占位），详见 `docs/agent-ops-and-interview.md` §5，不计入已完成能力。
- 原子库和主库不能共用同一个 host:port；同一集群上的另一个库仍放不住。
- 审计链路是应用层防篡改，不是 WORM。没有代码签名。
- HTTP P50/P95 还没有可提交的测量。
## 3.0.2 - 2026-09-20

本版把「变更准备 Agent」纳入主线，并补齐发布与升级链路。治理侧仍是唯一权威：Agent 只**准备材料**，不审批、不执行，也不接触生产库。

### 变更准备 Agent（`/agent/`）

- 把需求整理成结构化草案，检索规范与历史案例并引用**可核对片段**，再做确定性静态扫描（并发建索引、锁超时、回滚缺失等）。模型建议**不参与放行判定**。
- 缺信息时停在**节点级中断**上追问，补充后从检查点继续（不是从头重跑）；跨进程恢复由真实进程验收（杀进程 → 重启 → 恢复）。
- 材料的人工确认记录确认人、时间、材料版本与内容哈希，重复确认幂等，材料变更后旧确认失效。**材料确认 ≠ 治理审批 ≠ 执行许可**。
- 调查策略可选 `fixed_workflow`（默认）或 `bounded_agent`：轮次、累计工具调用、单工具超时、任务 token／费用／请求次数上限都由代码强制，完成条件由确定性规则判定，模型说"查完了"不算数。
- 模型只能调用**只读**工具，白名单独立于工具注册表并有一致性测试；身份与授权只来自服务端注入，模型参数无法覆盖。
- 未配置模型凭据时退回确定性生成器——这是可运行状态，不是错误状态。

### 账本与预算

- 调用账本**按请求**记录并随每次调用落盘；取消、超时、网络失败同样计入，缺失 usage 显式记为"未知"，**不填 0 冒充已知**。
- 恢复、重试与进程重启**续算**同一任务预算，不重置；缺定价数据时费用上限失败关闭。
- 预算只决定"能不能发下一次请求"：已经付过钱的成功响应不会被预算检查丢弃。

### 工程与发布

- CI 增加 `quality-agent` 作业（agent-app 的 pytest 与嵌入式 JS 语法检查，缺依赖时报可执行提示）。CI 的 e2e 栈**不含** agent-app，不能作为工作台的验收证据。
- 新增 `release.yml`：推送 `vX.Y.Z` annotated tag 后校验（tag 指向 HEAD、可祖先到 `main`、gofmt／npm test／go test／vet／`-race`），产出离线升级包 `changeguard-X-Y-Z.tar.gz`、`.sha256` 与 CycloneDX SBOM，发布到 GitHub Releases。
- 文档新增 `docs/agent-ops-and-interview.md`（部署边界、设计说明、五分钟演示脚本、可引用事实清单）与 `docs/agent-upgrade-verification.md`（逐项验证记录，未运行项显式标注）。

### 修复

- 通行证 `consume` 对原 consumer 幂等。丢失 HTTP 200 后，同一 Token、制品摘要、环境和 `consumer` 重试返回首次公开快照，状态码仍是 200，并带 `Idempotency-Replayed: true`。不同 consumer 继续返回 `409 PASSPORT_REPLAY`。不写第二次消费审计，也不改 `consumed_at`。详见 [ADR 0001](docs/adr/0001-idempotent-passport-consume.md)。
- 模型重试分层：传输层与内容解析层不再共用一个开关（原先一次生成最多打 N² 次请求）；草案版本与修订说明由服务端写入；非 PostgreSQL 方言在入口拦下，不再产出方言不匹配的草案。
- 修掉一个发布版本可复现的并发竞态（取消与恢复在检查点读取处交错），以及启动恢复用例依赖 1ms 墙钟租约的偶发失败。
- 账本三处边界：请求被取消后漏记、usage 缺失被报成"已知的 0 费用"、最后一次被允许请求的成功响应被预算检查拒绝。

### 升级

1. 备份主库和文件状态（`deploy/production/changeguard-backup.sh`）。
2. 用 Release 里的 `changeguard-3-0-2.tar.gz` 和 `.sha256` 走 `deploy/upgrade/changeguard-upgrade.sh`（或 `deploy/production/changeguard-core-install.sh`，需 root）。
3. 治理侧的迁移与配置沿用 3.0.1：`deploy/migrations/002_core_authority_v3.sql`（可重复执行），环境变量优先 `CHANGEGUARD_*`。
4. Agent 是**可选**组件：`/agent/` 静态资源随包发布；未配置 `DBGUARD_AGENT_BASE_URL` 时 `/api/agent/*` 返回 503，其余功能不受影响。`AGENT_*` 只影响 Agent 侧。
5. Agent 自身不连生产库：表结构来自显式导入的快照，三个远程只读工具需要共享密钥 + 成员委托。

健康检查失败时，升级脚本会把 `current` 软链切回上一版。回滚窗口内不要删 `dbguard_state`。

### 已知限制

- `COMPLETED` 只表示通行证已消费，不表示生产部署成功。
- Agent 的任务记录（JSON）与图检查点（SQLite）都是**单实例**存储；多副本 / 分布式部署未支持。
- 外部模型请求**不保证 exactly-once**：恢复是 at-least-once，被中断的节点可能已经发出过请求，消耗以调用账本为准。
- **真实模型质量未验证**：live 评测为 `NOT_RUN`（无专用凭据与预算）。离线评测是确定性回归，不能作为起草质量或"模型调查更好"的证据；`fixed_workflow` 与 `bounded_agent` 的对照只跑过 scripted provider。
- 控制台仍有若干面板没有对应服务端路由（结果信号、事故回溯、CI 信任、企业 LLM/出站、Agent 运行时、规则导出、影响图谱占位），详见 `docs/agent-ops-and-interview.md` §5，不得计入已完成能力。
- 影子库和主库不能共用同一个 host:port；同一集群上的另一个库仍挡不住。
- 审计链是应用级防篡改，不是 WORM。没有代码签名。
- HTTP P50/P95 还没有可提交的测量。

## 3.0.1 - 2026-09-02

`main` 成为唯一开发主线。`v3.0.1` 从 `main` 的 annotated tag 构建。

Go 最低 1.25，CI 在 1.25 和 1.26 上跑测试。`npm test`、gofmt、staticcheck 进 quality。Trivy Action 钉在 `v0.36.0` 的 commit SHA。Release tag 必须能祖先到 `origin/main`。

### 升级

1. 备份主库和文件状态。
2. 应用 `deploy/migrations/002_core_authority_v3.sql`（可重复执行）。
3. 用 Release 里的 `changeguard-3-0-1.tar.gz` 和 `.sha256` 走 `deploy/upgrade/changeguard-upgrade.sh`。
4. 环境变量优先 `CHANGEGUARD_*`。旧的 `DBGUARD_*` 仍可读，启动时会告警，计划在 v4.0 删除。
5. Go module 现为 `github.com/kyfd/changeguard`。服务入口和发布二进制暂时仍叫 `dbguard`。

健康检查失败时，升级脚本会把 `current` 软链切回上一版。回滚窗口内不要删 `dbguard_state`。

### 已知限制

- `COMPLETED` 只表示通行证已消费，不表示生产部署成功。
- 影子库和主库不能共用同一个 host:port；同一集群上的另一个库仍挡不住。
- 审计链是应用级防篡改，不是 WORM。
- 没有代码签名。
- HTTP P50/P95 还没有可提交的测量。

## 3.0.0 - 2026-08-29

### PostgreSQL / Redis 集成测试

CI 拉起 Postgres 16 和 Redis 7.4，分别跑：

- `TestPostgresNormalizedMultiInstance`
- `TestRedisSessionRepositoryIntegration`

缺 DSN 或服务不健康时失败，不再 `SKIP`。

### 端到端测试

`compose.e2e.yml` + Playwright：开发账号登录、提交 CONFIG+SQL 变更、静态检查、PostgreSQL 影子验证通过、进入待审批。见 `tests/e2e/config-sql-golden.spec.js`。

### 数据迁移

`002_core_authority_v3.sql` 只扩展不收缩：

- `changeguard_changes` 增加 status / application_id / artifact_sha256 / 时间列
- `changeguard_audit_events` 增加 per-org sequence
- 新增 `changeguard_core_authority`
- `dbguard_state` 保留作回滚见证

### Release / 供应链

打 annotated `v*` tag 后：gofmt、测试、vet、race、verification.json、离线构建、SBOM、tar.gz + SHA256。govulncheck 和 Trivy 在 CI 的 supply-chain 任务里。

### 未验证

- consume 成功后的实际部署结果尚未进入 Gate 状态
- 影子库误连同集群非主库
- 审计日志被 DBA 删表
- 前端完整权限矩阵和可达性

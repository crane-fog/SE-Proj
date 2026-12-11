## 概要设计规约

**项目名称**：具备自适应长期记忆的声明式个人运维 Agent  
**文档版本**：v1.3  
**更新日期**：2026 年 12 月 11 日

---

### 1. 引言

本文档为“具备自适应长期记忆的声明式个人运维 Agent”系统的概要设计规约，为后续的详细设计和开发实现提供依据。

本项目面向个人开发者、实验室服务器维护者及小型科研团队，构建一个轻量级、无目标端代理的声明式 Agentic 运维控制面。系统通过标准 SSH 连接管理多台 Linux 节点，结合 YAML 声明式状态漂移探测、基于大模型的只读根因诊断、人机协同审批、Prometheus Alertmanager 告警推送与自适应长期记忆库，降低重复运维排障成本。

### 2. 总体架构设计

#### 2.1 设计目标与约束

整体设计方案如下：

- 单二进制交付：Go 后端服务的可执行文件与构建后的前端静态文件打包为单文件，并使用 SQLite 数据库。
- 无目标端代理：受管 Linux 节点仅需启用 SSH 服务，不需要安装额外的服务。
- 后端模块解耦：基于分析模型中的四个业务域设计，Go 后端分模块撰写单向依赖的多个独立包。

设计与架构决策见 [adr.md](./adr.md)。

#### 2.2 技术选型

- 前端：Vue 3 + TypeScript
- 后端：Go（Gin Web 框架 + GORM orm + SQLite 数据库 + Goose 数据库迁移工具）

#### 2.3 架构图

[hld_system_architecture.mmd](./assets/hld_system_architecture.mmd)

![系统架构图](./assets/hld_system_architecture.png)

#### 2.4 模块划分

系统前后端分离开发、构建期经 `go:embed` 打包为单二进制交付。

后端基于[需求分析模型规约](../models/analysis_model.md)中的四个业务域设计，在 `internal/` 下划分为七个业务包：

- openapi: [openapi.yaml](./api/openapi.yaml) 经 openapi-generator 生成的 Go 数据模型。
- platform: 能力底座，封装配置、数据库、加密、SSH 客户端、LLM 客户端及 Prometheus 监控指标。
- infra: 用户管理、YAML 校验、日志等基础设施，对应分析模型中的 InfraGovernance 类。
- security: 安全策略、脱敏与模型配置，对应分析模型中的 SecurityPolicy 类。
- recon: 主要业务逻辑模块，包括状态监测、故障诊断与人机协同等，对应分析模型中的 ReconciliationHITL 类。
- memory: 自适应长期记忆，对应分析模型中的 AdaptiveMemory 类。
- api: HTTP 适配，承载 Gin 路由与中间件、静态资源挂载等任务。

包间依赖：

- 依赖方向为 `main.go` → `api` → `{recon, memory}` → `security` → `infra` → `platform`，各包可按需依赖 `openapi` 数据模型，不允许反向依赖。
- `recon` 与 `memory` 一定程度上存在交叉依赖。借助 Go 接口隐式实现以及在调用方定义接口的原则，二者在依赖层级上平行，在 `main.go` 中装配注入。
- 分析模型中的 `MetricsAlertBridge` 下沉至 `platform` 包，仅接收基础类型指标参数，避免底层包反向依赖 `Incident`、`DiagnosisSession` 等上层对象。

### 3. 运行机制与链路设计

#### 3.1 系统整体生命周期

1. **启动与初始化**  
   加载基本配置；初始化 SQLite 连接、Goose 执行增量迁移、初始化 GORM；构造加解密引擎、SSH client、LLM client 与 Prometheus 指标注册表；首次启动时完成默认管理员账号初始化。

2. **依赖装配与运行态恢复**  
   装配启用各业务包；从 SQLite 加载 YAML 状态配置并重建周期漂移探测调度，同时扫描持久化 Outbox 与异常中断的运行态事件；挂载前端静态资源、API 路由与 `/metrics` 端点，启动 Gin 服务。

3. **常态运行**  
   处理 Web 请求；并行运行周期漂移探测、只读诊断会话、Outbox 变更执行器及异步记忆提取等任务。
   
4. **优雅停机**  
   捕获停止信号后，停止接收新 HTTP 请求并暂停派发新的周期探测与诊断任务；通过根 `context.Context` 取消运行中的只读探针与诊断循环；在超时窗口内等待已下发的 SSH 命令收尾，最后写入、关闭 SQLite 并退出进程。

#### 3.2 核心业务逻辑链路

1. **周期性漂移探测**
   - `recon` 调度器按周期读取 `infra` 中的探测配置，经 `platform` SSH 执行控制面内置只读探测命令。
   - 未漂移时刷新 `platform` 监控指标；若该 `(node_id, manifest_id, rule_key)` 存在未关闭事件（且无需执行异常核查），则将故障事件自动收敛置为 `Resolved`（不触发记忆蒸馏），并同步将关联的 `Pending` 修复计划置为 `Superseded`。
   - 检测到漂移时去重，已有未关闭事件则仅刷新指标与计数，否则新建事件并更新 `/metrics`。

2. **自主只读根因诊断与双层命令安全门**
   - 除自动漂移触发外，人工主动发起交互式排障同样由 `recon` 新建故障事件，并将用户输入直接作为诊断会话的初始上下文。
   - 若外部 LLM 不可用，`recon` 直接将新建事件置为 `Escalated` 交人工处理。
   - LLM 可用且获取到并发诊断名额后，`recon` 组装初始上下文并通过 `platform` 进入 ReAct 只读诊断循环。
   - 每条动态候选命令执行前经 `security` 安全审查：第一层静态策略拦截破坏性指令并向模型反馈拒绝原因，第二层独立审查模型语义分级，对只读命令放行至 `platform` SSH 执行。
   - SSH 输出经 `security` 脱敏后回传模型；定位原因后提交结构化修复计划，先经 `security` 对全部候选命令执行静态破坏性检查，全部通过后生成待审批计划并挂起原诊断会话等待人工审批。

3. **执行计划审批与执行**
   - 支持用户附约束驳回执行计划，将驳回约束作为工具返回内容唤醒原诊断会话（沿用原上下文、重置本轮计数）重新规划。
   - 用户批准有效计划时，`recon` 在单个 SQLite 事务内原子校验版本、切换状态、通知原诊断会话结束并写入持久化 Outbox 任务；后台执行器抢占单节点互斥锁与 fencing token，先做只读预检，确认仍需修复后按序执行变更命令。
   - 执行过程中，若任一步以非零退出码失败，则立即中止后续命令、事件置为 `Escalated` 并释放节点互斥锁（节点仍可接受后续任务）；若因 SSH 超时/断连导致结果未知，则禁用自动重试、中止后续命令、事件置为 `Escalated` 并保留节点隔离锁直至人工核查确认后解除。全部命令成功后自动重跑只读探测验证；若复检仍漂移，则记录执行结果为 `VerificationFailed` 并将事件置为 `Escalated`，等待人工核查或重新诊断。

4. **自适应长期记忆蒸馏**
   - 当故障修复后，`recon` 发布故障轨迹快照；`memory` 经 `security` 脱敏后调用 `platform` LLM 蒸馏生成待审阅记忆草案暂存至 SQLite。
   - 用户在 Web 控制台审阅后经 `api` 触发 `memory`，确认入库则按人工决策在单事务内执行更新（独立新增共存 / 复用既有记忆递增计数 / 人工显式指定替代旧版为 `Superseded`）；丢弃则仅废弃草案，不影响既有记忆。

### 4. 接口设计

前后端通过 JSON 格式 RESTful API 通信：

- 统一以 `/api/v1` 为前缀，按业务资源再分组。
- 响应体统一采用 `{ "code": int, "data": {} }` 结构。
- 所有预期内结果均返回 HTTP 200，实际状态统一在 `code` 字段中区分，如 `200` 表示正常/成功，`403` 表示权限不足。

具体 API 接口设计见 [design_api.md](./design_api.md) 与 [openapi.yaml](./api/openapi.yaml)。

控制面经 `api` 暴露 `GET /metrics` 端点，返回 OpenMetrics 文本格式监控指标供外部 Prometheus 拉取及评估告警规则。

### 5. 数据与存储设计

系统采用嵌入式单文件 SQLite 作为唯一持久化存储，由 `platform` 包统一管理连接，启用 WAL 模式（在线备份时需额外备份 WAL 文件）、外键约束与 busy_timeout 以兼顾读写并发与写锁控制；通过 Goose 执行增量迁移、GORM 封装 orm 访问。

持久化内容：
  - `infra`：用户与角色、受管节点、统一加密凭据、YAML 状态基线（以文本字段持久化存入 SQLite 表，用户在 WebUI 中可直接撰写/粘贴 YAML，也可借助图形化表单按需填空生成）、漂移探测记录、审计日志。
  - `security`：LLM 端点与模型策略（运行时向 `infra` 获取 key）、脱敏规则。
  - `recon`：故障事件、诊断会话与步骤证据链、版本化修复计划/动作及 Outbox 执行状态。
  - `memory`：待审阅记忆草案与长期记忆条目。

具体数据库设计见 [design_database.md](./design_database.md) 与 [00001_init.sql](../src/database/migrations/00001_init.sql)。

### 6. 非功能与质量保障设计

#### 6.1 安全

- 权限审计：`api` 的中间件统一校验三类用户角色权限；越权请求返回业务码 403 并经 `infra` 记入审计日志。
- 凭据加密：SSH 私钥与 LLM API Key 均经 `platform` 加密后写入 SQLite，数据库与日志不留存明文。
- 命令审查：命令经 `security` 双层审查（静态破坏性指令拦截 + 独立模型语义分级，异常 Fail-Closed）。
- 脱敏：外发或落盘前经 `security` 将敏感凭据掩码。

#### 6.2 容错与降级

- LLM 故障降级：外部 LLM 不可用时，周期故障探测、`/metrics` 端点等保持运行；新故障事件直接转交人工。
- SSH 超时：只读探测失败采用单节点指数退避；变更命令失败或超时自动中止，锁定对应节点转人工核查。

#### 6.3 可观测性

- 指标与告警：`platform` 汇聚节点健康态、探测耗时、漂移数、待审批数与 LLM 耗时，经 `api` 暴露 OpenMetrics 格式 `/metrics`，对接 Prometheus。
- 日志与追溯：输出结构化运行日志，关键安全事件写入审计日志，诊断与修复过程保留脱敏证据链。

### 7. AI 使用

本文档及相关 design 设计文档以团队已定稿的 [SRS v1.3](./srs.md)、[需求分析模型规约 v1.3](../models/analysis_model.md) 为基准，使用 Gemini 4 Neon 模型与 Antigravity 完成了初稿撰写、表述优化、一致性核查等工作，均经过人工审阅与修改。

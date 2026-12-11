## 需求分析模型规约

**项目名称**：具备自适应长期记忆的声明式个人运维 Agent  
**文档版本**：v1.3  
**更新日期**：2026 年 12 月 11 日

---

### 1. 领域类图与 CRC 卡

**领域分析类图**（[`class/domain.mmd`](./class/domain.mmd)）：识别 20 个核心分析类，按高内聚业务域划分为 4 个分层包：`InfraGovernance`、`SecurityPolicy`、`ReconciliationHITL`与 `AdaptiveMemory`。

#### 包一：基础设施、权限与监控包（`InfraGovernance`，7 类）

| 分析类                | 核心职责                                                                                               | 协作者                                                                                            |
| :-------------------- | :----------------------------------------------------------------------------------------------------- | :------------------------------------------------------------------------------------------------ |
| `UserAccount`         | 维护用户身份与三级继承角色（`Admin` / `Operator` / `Viewer`），负责登录鉴权、接口权限校验及账号管理。  | `AuditLog`、`StateManifest`、`DiagnosisSession`、`RemediationPlan`、`MemoryRecord`                |
| `AuditLog`            | 不可篡改地记录越权拒绝、角色变更、基线激活/越权拦截、高危命令拦截及审批执行审计事件。    | `UserAccount`、`CommandSecurityGate`、`RemediationExecutor`                                       |
| `ManagedNode`         | 维护受管 Linux 节点的 SSH 连接信息、健康态与失败指数退避窗口，提供连通性测试与下线移除能力。           | `EncryptedCredential`、`StateManifest`、`DriftProbeResult`、`Incident`、`ReconciliationScheduler` |
| `EncryptedCredential` | 基于主密钥加密存储并解密受管节点 SSH 私钥或外部 LLM API Key，满足 `{xor}` 独占约束且无明文落盘。       | `ManagedNode`、`LLMConfigPolicy`                                                                  |
| `StateManifest`       | 维护目标节点的 YAML 期望状态基线与自然语言意图，负责 Schema 校验、绑定版本的只读试运行与幂等激活切换。 | `UserAccount`、`ManagedNode`、`DriftProbeResult`、`Incident`、`ReconciliationScheduler`           |
| `DriftProbeResult`    | 封装单次只读探针采集的规则键、期望值、实际值、漂移判定与耗时，区分采集失败与有效漂移差异。             | `ManagedNode`、`StateManifest`、`Incident`、`ReconciliationScheduler`                             |
| `MetricsAlertBridge`  | 汇总节点健康态、探测耗时、漂移次数、待审批事件数与 LLM 调用耗时，以 OpenMetrics 格式暴露 `/metrics`。  | `ReconciliationScheduler`、`DiagnosisSession`、`RemediationExecutor`                              |

#### 包二：安全策略、脱敏与模型配置包（`SecurityPolicy`，4 类）

| 分析类                | 核心职责                                                                                                                                                            | 协作者                                                                                                                           |
| :-------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------ | :------------------------------------------------------------------------------------------------------------------------------- |
| `LLMConfigPolicy`     | 管理 OpenAI 兼容端点、诊断/审查模型、`max_turns`、并发诊断上限、SSH 超时及自定义脱敏规则，通过凭据 ID 在运行时向 `InfraGovernance` 获取解密后的 API Key。                                                        | `EncryptedCredential`、`ReconciliationScheduler`、`DiagnosisSession`、`CommandSecurityGate`、`SecretRedactor`、`MemoryDistiller` |
| `CommandSecurityGate` | 对动态候选命令及 `Admin` 微调命令执行双层校验（静态硬拦截 `DESTRUCTIVE` 并由 `matchStaticDestructive(cmd)` 直接返回 `SecurityDecision` + 独立审查智能体语义分级，异常 Fail-Closed）；对候选修复计划提供 `evaluatePlanStaticSafety(commands)` 逐条静态审查并返回全量命令的 `List~SecurityDecision~`；微调中的 `READ_ONLY` / `MUTATING` 命令返回审查结论供审批。 | `LLMConfigPolicy`、`SecurityDecision`、`AuditLog`、`DiagnosisSession`、`RemediationExecutor`                                     |
| `SecurityDecision`    | 封装单条命令的安全分级（`READ_ONLY` / `MUTATING` / `DESTRUCTIVE`）、判定层级与结构化拒绝原因。                                                                      | `CommandSecurityGate`、`DiagnosticStep`、`RemediationAction`                                                                     |
| `SecretRedactor`      | 在 SSH 输出、诊断上下文、现场快照及记忆草案外发或落盘前，掩码凭据为 `[REDACTED_SECRET]` 并截断超长输出。                                                            | `LLMConfigPolicy`、`DiagnosisSession`、`RemediationExecutor`、`MemoryDistiller`                                                  |

#### 包三：故障协调与人机协同包（`ReconciliationHITL`，7 类）

| 分析类                    | 核心职责                                                                                                                                  | 协作者                                                                                                                                                                                             |
| :------------------------ | :---------------------------------------------------------------------------------------------------------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ReconciliationScheduler` | 幂等注册并调度 `Active` 基线内置只读探针（含周期/启动恢复），负责自动漂移去重与主动交互式排障事件创建（`openInteractiveIncident`）、恢复回调收敛及并发诊断名额管理。                             | `StateManifest`、`ManagedNode`、`DriftProbeResult`、`Incident`、`LLMConfigPolicy`、`MetricsAlertBridge`                                                                                            |
| `Incident`                | 维护自动漂移故障或人工主动交互式排障事件的完整生命周期，支持自动漂移持续观测原态刷新与自动恢复收敛。                  | `ManagedNode`、`StateManifest`、`DriftProbeResult`、`ReconciliationScheduler`、`DiagnosisSession`、`RemediationPlan`、`MemoryDistiller`                                                            |
| `DiagnosisSession`        | 编排自主 ReAct 只读诊断与交互式排障对话（均关联唯一 `Incident`，交互式排障将用户输入直接作为初始上下文）；在循环内按需调用 `search_memory` 经 `MemoryRecord` 检索多条 `Active` 记忆；`propose_remediation_plan` 通过静态审查后调用 `submitPlan` 提交版本化计划并挂起；支持批准后关闭会话（`completeWithApproval`）或驳回后恢复原会话（`resumeWithRejection`，保留原上下文、重置轮数并将驳回约束作为工具返回）。 | `Incident`、`UserAccount`、`ManagedNode`、`DiagnosticStep`、`RemediationPlan`、`MemoryRecord`、`CommandSecurityGate`、`SecretRedactor`、`LLMConfigPolicy`、`MetricsAlertBridge` |
| `DiagnosticStep`          | 记录单次 LLM API 调用的思考文本（`thought`）、输出文本（`completion`）、一次或多次工具调用（`toolCalls`）、脱敏后的全部工具返回结果（`redactedObservation`，含命令拒绝与驳回反馈）及关联的 `0..*` 条安全审查判定，形成可审计证据链。                                                              | `DiagnosisSession`、`SecurityDecision`                                                                                                                                                             |
| `RemediationPlan`         | 维护版本化根因、不可变有序动作与节点绑定、4 个顶层状态（`Pending` / `Approved` / `Rejected` / `Superseded`）、`Approved` 内部执行子阶段及版本替代链。                        | `Incident`、`DiagnosisSession`、`RemediationAction`、`RemediationExecutor`、`UserAccount`                                                                                                          |
| `RemediationAction`       | 描述单条有序变更指令（按 `executionId` 与序号标识）、风险等级、安全判定及执行结果状态与脱敏回显。                                         | `RemediationPlan`、`SecurityDecision`                                                                                                                                                              |
| `RemediationExecutor`     | 协调防过时审批、微调重审、驳回重规划（回传审批结果以唤醒或结束原 `DiagnosisSession`）与 Outbox 抢占单节点互斥锁执行，覆盖预检、`fencing token` 与步间前提校验、Fail-Fast、超时节点隔离核查与复检收敛。 | `RemediationPlan`、`DiagnosisSession`、`ManagedNode`、`CommandSecurityGate`、`SecretRedactor`、`AuditLog`、`MetricsAlertBridge`                                                                                        |

#### 包四：自适应长期记忆包（`AdaptiveMemory`，2 类）

| 分析类            | 核心职责                                                                                                                                                | 协作者                                                                              |
| :---------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------ | :---------------------------------------------------------------------------------- |
| `MemoryRecord`    | 作为记忆数据持久化与只读检索抽象层，存储脱敏后的故障症状、根因、修复步骤、适用范围标签与状态，提供 `searchActiveMemories(keywords, count)`（内部同时以关键词匹配 `symptomKeywords` 与 `scopeTags`），严格隔离 `PendingReview` 与 `Active` 检索范围并维护 `referencedMemories` 与 `supersededBy` 关系。                                       | `Incident`、`DiagnosisSession`、`MemoryDistiller`、`UserAccount`                    |
| `MemoryDistiller` | 专注于事后记忆写操作控制：监听已验证修复的 `Resolved` 事件完成二次脱敏蒸馏（失败不影响 `Resolved`），管理人工丢弃与单事务确认入库（`commitMemory`，支持独立新增共存、复用递增或人工显式指定替代，不承担记忆读取职责）。 | `Incident`、`MemoryRecord`、`SecretRedactor`、`LLMConfigPolicy` |

---

### 2. 状态图

- **故障事件状态图**（[`state/incident.mmd`](./state/incident.mmd)）：刻画 `Incident` 在 `Open`、`Diagnosing`、`PendingApproval`、`Executing`、`Escalated` 与 `Resolved` 间的完整流转，覆盖逻辑键去重、LLM 故障降级、复检仍漂移统一置为 `Escalated` 并由 `Escalated --> Open` 统一触发重新诊断，以及通过 `ProbeRecovery` 统一汇合周期探测恢复回调（自动关闭且不触发蒸馏）。
- **诊断会话状态图**（[`state/diagnosis_session.mmd`](./state/diagnosis_session.mmd)）：刻画 `DiagnosisSession` 在 `Running`、`WaitingApproval`、`Completed` 与 `Aborted` 间的生命周期，覆盖自动漂移与主动交互式排障双入口、单步 `DiagnosticStep` 记录与 `propose_remediation_plan` 全量静态审查（`evaluatePlanStaticSafety`）拦截修正、提交 `Pending` 计划后挂起并释放诊断名额、批准后结束会话（`completeWithApproval`）或附约束驳回后沿用上下文并重置单周期轮数恢复会话（`resumeWithRejection`），以及轮数超限（`abortOnLimit`）、LLM 故障、探测自愈与交互式纯问答结束路径。
- **修复计划状态图**（[`state/remediation_plan.mmd`](./state/remediation_plan.mmd)）：刻画 `RemediationPlan` 的 4 个顶层状态（`Pending`、`Approved`、`Rejected`、`Superseded`）与 `Approved` 内部 13 个执行子状态（从 `Queued`、`PreChecking`、`Running`、`Verifying` 到各终态及 `TimeoutUncertain` → `ManualReview` → `UncertainClosed`），覆盖防过时审批、Outbox 唯一 `executionId`、单节点互斥锁、`fencing token`、Fail-Fast 与超时节点隔离人工核查。
- **长期记忆状态图**（[`state/memory_record.mmd`](./state/memory_record.mmd)）：刻画 `MemoryRecord` 在 `PendingReview`、`Active`、`Superseded`、`Archived` 与 `Discarded` 间的生命周期，明确仅 `Active` 参与 `search_memory()` 检索（检索内部同时匹配 `symptomKeywords` 与 `scopeTags`，不递增 `hit_count`）；`isModified=true` 仅作为低置信度替代建议供人工参考，支持独立新增共存、复用既有记忆递增 `hit_count`、人工显式指定替代目标或零副作用丢弃。

---

### 3. 顺序图

- **周期性漂移探测、去重与自主只读根因诊断**（[`seq/drift_diagnosis.mmd`](./seq/drift_diagnosis.mmd)）：描述内置只读探针巡检、退避、去重、LLM 降级与并发名额排队流程；展示诊断会话在 ReAct 循环内按需调用 `search_memory()` 直接经 `MemoryRecord` 检索多条 `Active` 记忆并记录 `referencedMemories`，完成双层安全审查、脱敏及 `propose_remediation_plan` 全量静态审查（`evaluatePlanStaticSafety`）拦截修正，并支持周期恢复取消保护。
- **修复计划人机协同审批、微调/驳回重规划与执行验证**（[`seq/approval_execution.mmd`](./seq/approval_execution.mmd)）：描述审阅期内多次附约束驳回重规划（唤醒原 `DiagnosisSession`、保留上下文并重置轮数）与 `Admin` 参数微调的版本校验循环、批准前事务防过时检查（批准后通知原 `DiagnosisSession` 结束）与只读预检，以及按序 SSH 执行、Fail-Fast、超时禁重试、异常现场快照补采与 `UC-07` 收敛复检闭环。
- **已解决故障的长期记忆蒸馏、人工确认与版本演进**（[`seq/memory_distillation.mmd`](./seq/memory_distillation.mmd)）：描述已验证修复置 `Resolved` 后的二次脱敏、LLM 蒸馏与字段校验（蒸馏失败不影响 `Resolved` 状态），以及 `Operator` 经 `MemoryDistiller` 完成单事务确认入库（支持独立新增共存、复用递增或人工显式指定替代）、零副作用丢弃，以及直接经 `MemoryRecord` 进行日常 `Active` 记忆检索与维护。

---

### 4. 活动图

- **`UC-05 / UC-06` 声明式 YAML 基线编写、试运行与激活**（[`act/manifest_lifecycle.mmd`](./act/manifest_lifecycle.mmd)）：覆盖草稿编写至首次激活流程，包含 YAML 安全解析与 Schema 校验、绑定版本与有效期的参数化只读试运行（区分采集失败与有效漂移差异），以及单事务幂等激活、幂等调度注册与后台周期/启动调度恢复。
- **`UC-13 / UC-14` 双层命令安全审查关卡与密钥脱敏**（[`act/command_security_gate.mmd`](./act/command_security_gate.mmd)）：刻画内置预定义探针绕过、第一层静态确定性 `DESTRUCTIVE` 硬拦截与第二层独立审查智能体语义分级（异常 Fail-Closed）；明确 `READ_ONLY` 与 `MUTATING` 均按调用用途分流——诊断/对话查询中仅 `READ_ONLY` 执行 SSH 并脱敏、`MUTATING` 拦截提示提交计划，`Admin` 微调计划中合法的 `READ_ONLY` 与 `MUTATING` 均向 `UC-15` 返回审查结论供审批新版计划。
- **`UC-15 / UC-16` 修复计划人机协同审批、预检、Fail-Fast 与复检收敛**（[`act/remediation_hitl.mmd`](./act/remediation_hitl.mmd)）：与修复计划状态图逐态对齐，覆盖驳回重规划、微调重审、审批写 Outbox、按 `executionId` 抢占单节点互斥锁与执行权保护、预检及步间前提/网关 `fencing token` 校验、Fail-Fast、超时节点隔离人工核查解锁，以及复检收敛后去重触发 `UC-17` 蒸馏。

---

### 5. AI 使用

本文档及 `models/` 目录下的 Mermaid 模型源码以团队已定稿的 [SRS v1.3](../docs/srs.md) 为基准，使用 Gemini 4 Neon 模型与 Antigravity 完成了模型语法整理、一致性核对及文档排版等工作。

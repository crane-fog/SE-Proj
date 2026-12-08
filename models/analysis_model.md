## 需求分析模型规约

**项目名称**：具备自适应长期记忆的声明式个人运维 Agent  
**文档版本**：v1.2  
**更新日期**：2026 年 12 月 8 日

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
| `CommandSecurityGate` | 对动态候选命令及 `Admin` 微调命令执行双层校验（静态硬拦截 `DESTRUCTIVE` + 独立审查智能体语义分级，异常 Fail-Closed）；微调中的 `READ_ONLY` 命令返回审查结论供审批。 | `LLMConfigPolicy`、`SecurityDecision`、`AuditLog`、`DiagnosisSession`、`RemediationExecutor`                                     |
| `SecurityDecision`    | 封装单条命令的安全分级（`READ_ONLY` / `MUTATING` / `DESTRUCTIVE`）、判定层级与结构化拒绝原因。                                                                      | `CommandSecurityGate`、`DiagnosticStep`、`RemediationAction`                                                                     |
| `SecretRedactor`      | 在 SSH 输出、诊断上下文、现场快照及记忆草案外发或落盘前，掩码凭据为 `[REDACTED_SECRET]` 并截断超长输出。                                                            | `LLMConfigPolicy`、`DiagnosisSession`、`RemediationExecutor`、`MemoryDistiller`                                                  |

#### 包三：故障协调与人机协同包（`ReconciliationHITL`，7 类）

| 分析类                    | 核心职责                                                                                                                                  | 协作者                                                                                                                                                                                             |
| :------------------------ | :---------------------------------------------------------------------------------------------------------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ReconciliationScheduler` | 幂等注册并调度 `Active` 基线内置只读探针（含周期/启动恢复），负责逻辑键去重、恢复回调收敛与并发诊断名额管理。                             | `StateManifest`、`ManagedNode`、`DriftProbeResult`、`Incident`、`LLMConfigPolicy`、`MetricsAlertBridge`                                                                                            |
| `Incident`                | 维护同一逻辑故障 `(node_id, manifest_id, rule_key)` 的唯一未关闭实例及完整生命周期，支持持续漂移原态刷新与自动恢复收敛。                  | `ManagedNode`、`StateManifest`、`DriftProbeResult`、`ReconciliationScheduler`、`DiagnosisSession`、`RemediationPlan`、`MemoryDistiller`                                                            |
| `DiagnosisSession`        | 编排自主 ReAct 只读诊断与交互式排障对话；经 `MemoryDistiller` 检索 `Active` 记忆并记录命中 ID，在轮数上限内迭代排查并提交版本化修复计划。 | `Incident`、`UserAccount`、`ManagedNode`、`DiagnosticStep`、`RemediationPlan`、`MemoryRecord`、`MemoryDistiller`、`CommandSecurityGate`、`SecretRedactor`、`LLMConfigPolicy`、`MetricsAlertBridge` |
| `DiagnosticStep`          | 记录单轮诊断的假设、候选命令、安全审查判定及脱敏观测输出，形成可审计证据链。                                                              | `DiagnosisSession`、`SecurityDecision`                                                                                                                                                             |
| `RemediationPlan`         | 维护版本化根因、不可变有序动作与节点绑定、4 个顶层状态（`Pending` / `Approved` / `Rejected` / `Superseded`）、`Approved` 内部执行子阶段及版本替代链。                        | `Incident`、`DiagnosisSession`、`RemediationAction`、`RemediationExecutor`、`UserAccount`                                                                                                          |
| `RemediationAction`       | 描述单条有序变更指令（按 `executionId` 与序号标识）、风险等级、安全判定及执行结果状态与脱敏回显。                                         | `RemediationPlan`、`SecurityDecision`                                                                                                                                                              |
| `RemediationExecutor`     | 协调防过时审批、微调重审、驳回重规划与 Outbox 抢占单节点互斥锁执行，覆盖预检、`fencing token` 与步间前提校验、Fail-Fast、超时节点隔离核查与复检收敛。 | `RemediationPlan`、`ManagedNode`、`CommandSecurityGate`、`SecretRedactor`、`AuditLog`、`MetricsAlertBridge`                                                                                        |

#### 包四：自适应长期记忆包（`AdaptiveMemory`，2 类）

| 分析类            | 核心职责                                                                                                                                                | 协作者                                                                              |
| :---------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------ | :---------------------------------------------------------------------------------- |
| `MemoryRecord`    | 存储脱敏后的故障症状、根因、修复步骤、标签与状态，严格隔离 `PendingReview` 与 `Active` 检索范围并维护版本演进链。                                       | `Incident`、`DiagnosisSession`、`MemoryDistiller`、`UserAccount`                    |
| `MemoryDistiller` | 监听已验证修复的 `Resolved` 事件完成二次脱敏蒸馏（失败不影响 `Resolved`），管理人工丢弃与单事务防重三分支确认入库，并提供 `Active` 记忆检索与维护入口。 | `Incident`、`DiagnosisSession`、`MemoryRecord`、`SecretRedactor`、`LLMConfigPolicy` |

---

### 2. 状态图

- **故障事件状态图**（[`state/incident.mmd`](./state/incident.mmd)）：刻画 `Incident` 在 `Open`、`Diagnosing`、`PendingApproval`、`Executing`、`Escalated` 与 `Resolved` 间的完整流转，覆盖逻辑键去重、LLM 故障降级、复检仍漂移后的人工选择，以及通过 `ProbeRecovery` 统一汇合周期探测恢复回调（自动关闭且不触发蒸馏）。
- **修复计划状态图**（[`state/remediation_plan.mmd`](./state/remediation_plan.mmd)）：刻画 `RemediationPlan` 的 4 个顶层状态（`Pending`、`Approved`、`Rejected`、`Superseded`）与 `Approved` 内部 13 个执行子状态（从 `Queued`、`PreChecking`、`Running`、`Verifying` 到各终态及 `TimeoutUncertain` → `ManualReview` → `UncertainClosed`），覆盖防过时审批、Outbox 唯一 `executionId`、单节点互斥锁、`fencing token`、Fail-Fast 与超时节点隔离人工核查。
- **长期记忆状态图**（[`state/memory_record.mmd`](./state/memory_record.mmd)）：刻画 `MemoryRecord` 在 `PendingReview`、`Active`、`Superseded`、`Archived` 与 `Discarded` 间的生命周期，明确仅 `Active` 参与 `search_memory()` 检索（检索不递增 `hit_count`）、草案单次确认的原子三分支更新，以及确认复用关闭与人工主动丢弃（零副作用）两类 `Discarded` 路径。

---

### 3. 顺序图

- **周期性漂移探测、去重与自主只读根因诊断**（[`seq/drift_diagnosis.mmd`](./seq/drift_diagnosis.mmd)）：描述内置只读探针巡检、退避、去重、LLM 降级与并发名额排队流程；展示诊断会话经 `MemoryDistiller` 检索 `Active` 记忆并留痕命中 ID，在 ReAct 循环内完成双层安全审查、脱敏及 `propose_remediation_plan` 拦截修正，并支持周期恢复取消保护。
- **修复计划人机协同审批、微调/驳回重规划与执行验证**（[`seq/approval_execution.mmd`](./seq/approval_execution.mmd)）：描述审阅期内多次附约束驳回重规划与 `Admin` 参数微调的版本校验循环、批准前事务防过时检查与只读预检，以及按序 SSH 执行、Fail-Fast、超时禁重试、异常现场快照补采与 `UC-07` 收敛复检闭环。
- **已解决故障的长期记忆蒸馏、人工确认与版本演进**（[`seq/memory_distillation.mmd`](./seq/memory_distillation.mmd)）：描述已验证修复置 `Resolved` 后的二次脱敏、LLM 蒸馏与字段校验（蒸馏失败不影响 `Resolved` 状态），以及 `Operator` 经 `MemoryDistiller` 完成防重确认的原子三分支入库、零副作用丢弃与日常维护。

---

### 4. 活动图

- **`UC-05 / UC-06` 声明式 YAML 基线编写、试运行与激活**（[`act/manifest_lifecycle.mmd`](./act/manifest_lifecycle.mmd)）：覆盖草稿编写至首次激活流程，包含 YAML 安全解析与 Schema 校验、绑定版本与有效期的参数化只读试运行（区分采集失败与有效漂移差异），以及单事务幂等激活、幂等调度注册与后台周期/启动调度恢复。
- **`UC-13 / UC-14` 双层命令安全审查关卡与密钥脱敏**（[`act/command_security_gate.mmd`](./act/command_security_gate.mmd)）：刻画内置预定义探针绕过、第一层静态确定性 `DESTRUCTIVE` 硬拦截与第二层独立审查智能体语义分级（异常 Fail-Closed）；明确 `READ_ONLY` 按用途分流——诊断/对话查询执行 SSH 并脱敏，`Admin` 微调计划则直接向 `UC-15` 返回只读结论。
- **`UC-15 / UC-16` 修复计划人机协同审批、预检、Fail-Fast 与复检收敛**（[`act/remediation_hitl.mmd`](./act/remediation_hitl.mmd)）：与修复计划状态图逐态对齐，覆盖驳回重规划、微调重审、审批写 Outbox、按 `executionId` 抢占单节点互斥锁与执行权保护、预检及步间前提/网关 `fencing token` 校验、Fail-Fast、超时节点隔离人工核查解锁，以及复检收敛后去重触发 `UC-17` 蒸馏。

---

### 5. AI 使用

本文档及 `models/` 目录下的 Mermaid 模型源码以团队已定稿的 [SRS v1.2](../docs/srs.md) 为基准，使用 Gemini 4 Neon 模型与 Antigravity 完成了模型语法整理、一致性核对及文档排版等工作。

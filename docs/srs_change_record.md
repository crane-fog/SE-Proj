## 软件需求规约变更记录

### v1.0

2026 年 11 月 27 日

初始版本

### v1.1

2026 年 12 月 1 日

将命令安全审查细化为“静态破坏性硬拦截 + 独立审查智能体”的双层关卡，并补充了内置确定性探针与动态命令分离、漂移事件去重自愈及诊断并发限流规约。同时明确了故障事件、修复计划与长期记忆的状态机约束，新增了计划版本防过时审批、执行前只读预检、失败 Fail-Fast 且 SSH 超时禁重试等保护策略，以及记忆蒸馏先暂存 Pending Review 草案、经人工确认后再单事务原子入库的流程。

### v1.2

2026 年 12 月 8 日

配合概要设计，将未登录及越权请求的拦截返回由 `HTTP 403` 统一调整为业务状态码 `code 403`；将“RBAC 鉴权”统一化表述为“三角色鉴权”，即刻意不引入完整的 RBAC 系统；并明确声明式 YAML 基线持久化存储于 SQLite 表字段且在 WebUI 中支持直接编辑/粘贴或图形化填空；同步更新了用户故事、用例图及分析模型中的对应表述。

### v1.3

2026 年 12 月 11 日

配合领域分析模型与行为模型评审细化以下设计规约：
1. 明确 `MemoryDistiller` 仅负责事后记忆蒸馏与写操作，记忆读检索由 `MemoryRecord.searchActiveMemories(keywords, count)` 承担，且 `scopeTags` 在方法内部参与关键词匹配；`search_memory` 改为 ReAct 循环内由智能体按需自主调用的工具，支持单次召回多条 `Active` 记忆。
2. 将 `DiagnosticStep` 明确为单次 LLM API 调用轨迹（记录 `thought`、`completion`、`toolCalls`、`redactedObservation` 及 `0..*` 条 `SecurityDecision`）；`CommandSecurityGate.matchStaticDestructive(cmd)` 返回 `SecurityDecision`，`evaluatePlanStaticSafety(commands)` 返回全量命令的 `List~SecurityDecision~`。
3. 明确人工主动发起交互式排障时由 `ReconciliationScheduler.openInteractiveIncident` 创建新 `Incident`，并将用户输入直接作为 `DiagnosisSession` 的初始上下文；`DiagnosisSession` 固定关联 1 个 `Incident`。
4. 明确审批批准时通过 `DiagnosisSession.completeWithApproval(plan)` 关闭原会话，附约束驳回时将驳回约束作为 `propose_remediation_plan` 工具返回内容唤醒原会话（沿用原上下文、重置轮数）继续规划。
5. 移除 `is_modified = true` 强制替代旧记忆的三分支硬规则，改为低置信度推荐并由 `Operator` 在确认入库时自主选择独立新增共存、复用既有记忆递增 `hit_count` 或显式替代指定旧记忆。

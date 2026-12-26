## 构件级设计

**项目名称**：具备自适应长期记忆的声明式个人运维 Agent  
**文档版本**：v1.3  
**更新日期**：2026 年 12 月 27 日

**关联文档**：

- 软件需求规约：[srs.md](./srs.md)
- 需求分析模型规约：[analysis_model.md](../models/analysis_model.md)
- 概要设计规约：[high_level_design.md](./high_level_design.md)
- 接口契约：[openapi.yaml](./api/openapi.yaml)
- 数据库设计：[design_database.md](./design_database.md)

---

### 1. 构件边界与需求追踪

以服务停运为例，调度器首次发现漂移时创建一个故障事件。服务持续停运时只更新观测，避免重复启动诊断。诊断会话按需查阅历史记忆并执行经审查的只读命令。若需修改服务状态，会话提交计划并等待审批。管理员批准后，执行器先确认故障仍然存在，再逐步执行并复检。经验证的修复过程可以生成记忆草案，人工确认后才对下一次诊断可见。

| 设计条目 | 构件与所在包 | 输入与交付结果 | 对应需求 | 关键验证 |
| --- | --- | --- | --- | --- |
| [第 2 节　状态协调](#scheduler) | `recon.ReconciliationScheduler` | 到期基线与实测值 → 漂移事件、诊断任务和监控指标 | US-06、07、09、12、19、20 | 旧修订失效，持续漂移不重复建单，恢复后撤销诊断 |
| [第 3 节　诊断会话](#diagnosis) | `recon.DiagnosisSession` | 事件或用户提问 → 脱敏答复、诊断轨迹或待审计划 | US-11～16、18～20 | 会话归属固定，工具按序执行，重规划保留上下文 |
| [第 4 节　命令审查](#gate) | `security.CommandSecurityGate` | 候选命令和用途 → 按原序返回判定及拒绝原因 | US-12～14、20 | 多条提案完整判定，审查异常时阻断，敏感信息不外发 |
| [第 5 节　审批与执行](#executor) | `recon.RemediationExecutor` | 审批决定和所审版本 → 执行回执、逐步结果及核查证据 | US-01、07、13、15、16、20 | 过时审批无效，节点内串行，未知结果不重发 |
| [第 6 节　长期记忆](#memory) | `memory.MemoryDistiller` 与 `MemoryRecord` | 已验证的结案证据 → 草案、人工决策和可检索的有效经验 | US-12、14、16～18 | 蒸馏任务去重，旧版冲突回滚，草案与日常检索隔离 |
| [第 7 节　部署](#deployment) | 单进程控制面与外部节点 | Web、SQLite、SSH、模型与监控链路 | US-03、09、10、19、20 | 单实例恢复，模型不可用时巡检和指标仍可用 |

`api` 从会话取得操作人，按角色鉴权。`recon` 持有事件、计划和执行状态，调用 `security` 返回判定，由 `platform` 封装 SSH 和模型访问。`recon` 在调用侧定义记忆检索和蒸馏接口，`main.go` 注入 `memory` 实现。记忆构件只消费结案证据，不回写故障状态。

[第 8 节](#checks)列出可验证的场景。表中列出本设计涉及的 16 项用户故事。账号管理（US-02）、节点连通性测试与移除（US-04）、YAML 编辑与校验（US-05）、健康首页（US-08）仍由各自模块负责。

表中 US 编号对应 [SRS 的用户故事](./srs.md) 和同号用例。下文的方法名、内部时限和排序权重为本设计选定的实现方案。HTTP 请求和响应复用 `openapi` 生成的类型，资源标识使用 UUID，时间保存为 UTC 毫秒。

写入使用 GORM 短事务，模型调用和 SSH 均在事务外执行。条件更新必须检查影响行数。权限拒绝返回业务码 `403` 并单独记审计，参数或状态冲突返回 `400`。失败响应只携带脱敏提示。

<a id="scheduler"></a>

### 2. 状态协调调度器

`ReconciliationScheduler` 把一份周期探测报告按规则拆开处理。例如同一台主机上，服务已恢复而磁盘仍超限，调度器只关闭服务事件，磁盘事件继续累计漂移次数。采集失败时，两条规则都保留上一次有效判断。

#### 2.1 调度入口与基线修订

| 内部方法 | 调用时机 | 结果与约束 |
| --- | --- | --- |
| `RegisterSchedule(ctx, ref)` | 激活、恢复或进程启动 | 以 `manifest_id` 定位调度项。仅当前内容版本和修订号可注册，同一修订重复调用不增加定时任务 |
| `CollectDue(ctx, now)` | 调度时钟到期 | 为每份到期基线生成一次采集任务，固定 `node_id`、`manifest_id`、`version`、`revision` 和 `probe_id` |
| `ApplyReport(ctx, report)` | SSH 采集完成 | 短事务保存报告并逐条更新事件，返回需刷新的指标值。重复报告不重复计数 |
| `ClaimDiagnosis(ctx, now)` | 有待处理任务或诊断名额释放 | 原子取得任务、诊断名额及所需节点租约，返回会话 ID 与持有凭据 |

[基线接口](./api/manifests.yaml)中，`version` 对应 `manifests.current_version`，标识一份不可变的 YAML 内容。`revision` 标识基线当前修订，暂停和恢复也会递增。调度器保存两者，避免同一份 YAML 在暂停前发出的请求影响恢复后的状态。

1. **试运行。** Operator 或 Admin 对已保存的 `Draft` 执行一次 `DryRun`，返回各规则的期望值、实际值及差异。采集完整就可以是 `Succeeded`，即使 `is_converged=false`。成功报告默认有效 5 分钟。失败或超时不允许激活，也不产生故障事件。
2. **受理激活。** 按 SRS 的 UC-06，由 Operator 或 Admin 发起激活。鉴权后先查 `manifest_operations.request_id`。同操作同参返回首次回执，即使此时报告已过期。异参返回 `400`。首次受理时，确认请求中的内容版本和修订号与当前草稿一致。试运行报告须属于同一节点、基线、版本和修订，且用途为 `DryRun`、采集成功、仍在有效期内。同一事务内将基线改为 `Active`、调度置 `Pending`、修订号加一，写入回执、审计和 `RegisterSchedule` 任务。任务以 `schedule:<manifest_id>:<新修订号>` 去重。
3. **注册与恢复。** 消费者只对匹配当前修订的 `Active` 基线注册，成功后条件更新为 `Ready`，此时界面才显示已激活。失败写 `Failed` 和脱敏原因。过时任务直接结束。客户端通过 `GET /api/v1/manifests/activation` 查询进度。进程重启后从持久化记录核对全部 `Active` 基线，包括原来已是 `Ready` 的记录。
4. **停止与重新启用。** 暂停后置 `Suspended / Stopped`，保留事件和历史。有关联执行或隔离核查时拒绝暂停。未改动的基线可恢复并重新登记调度。修改内容须先暂停，且无未结事件，再保存为新草稿并重新试运行。软删除只允许无未结事件的草稿或已暂停基线。暂停、恢复和删除都校验版本、修订及请求键，并在同一事务内递增修订、保存回执和审计。

#### 2.2 到期采集与节点退避

![从到期采集到逐规则创建、刷新或关闭事件](./assets/dd_reconciliation_scheduler.png)

[图 1 源文件](./assets/dd_reconciliation_scheduler.mmd) · [基线生命周期](../models/act/manifest_lifecycle.mmd) · [故障事件状态图](../models/state/incident.mmd)

调度器每秒扫描一次 `Active / Ready` 基线。只取同一修订最近一次 `Periodic` 报告，按完成时间加 `interval_sec` 计算下次到期时间。无报告时立即到期。试运行、预检、复检和人工快照均不重置周期。已移除、主机指纹不匹配、尚在退避期或正在执行变更的节点跳过本轮。

- 按到期时间、基线 ID 排序。单实例内用正在采集的基线 ID 集合去重，初始最多并行 12 份报告。无空位时保留到期资格，完成、取消或异常退出均释放采集名额。周期探测与模型诊断使用独立的并发限制。
- 按已校验的规则参数生成内置只读探针，一次 SSH 连接批量采集。按 `rule_key` 关联结果。缺项、重复项或无法解析时整份报告标为 `Failed`，超时写 `Timeout`，均不填 `is_converged`。不把未观测到的值当成服务停止。
- 连接超时或不可达时，记录 `Offline`，递增节点的 `consecutive_failures`。第 `n` 次连续失败后，退避秒数取 `min(300, 5 × 2^(n−1))`，写入 `backoff_until`。下次调度同时满足周期和退避截止条件。成功连接后清除连续连接失败计数和退避窗口。指纹不匹配单独阻断，重试不能清除。
- 节点隔离期间禁止新的诊断与变更任务。若有关联基线且缺少下发后的有效快照，允许只读核查补采，最短间隔 5 秒，仍遵守节点退避。快照交给[隔离核查](#review)处理，采集成功本身不解除隔离。

#### 2.3 逐规则判定与并发保护

`ApplyReport` 在一个事务内以 `probe_id` 为主键插入 `probe_runs`，保存 `manifest_version`、`manifest_revision` 和脱敏观测。已存在的同一报告直接返回。写入时再次检查节点、基线、修订和调度状态。若当前修订与采集时不同，或同基线执行仍在进行、刚在探测期间完成，只保留历史报告。只有当前有效且成功的 `Periodic` 报告进入下列逻辑。

```text
对每条规则观测，按 (node_id, manifest_id, rule_key) 查找未关闭的 Drift 事件
    有漂移且无事件   → 新建 Open，保存首次快照和时间，drift_count = 1
                        同事务创建 Queued 会话和 Diagnose 任务
    有漂移且有事件   → 只更新 latest_probe_id、last_seen_at，drift_count 加一
    已恢复且可自愈   → 关闭对应事件，撤销未完成诊断，作废 Pending 计划
    无事件且无漂移   → 保留健康观测
提交事务后刷新指标，并唤醒任务调度器
```

唯一索引 `ux_incidents_unresolved` 约束同键最多存在一个未关闭的 `Drift` 事件。并发插入冲突时重新读取胜出的事件，按持续漂移处理。关闭后复发使用新事件 ID。主动排障的 `Interactive` 事件独立于此键。节点隔离时首次发现的新漂移直接转 `Escalated`，不登记诊断。

自动恢复只作用于同规则的 `Open`、`Diagnosing`、`PendingApproval` 事件，以及无需执行异常核查且没有人工修复动作的 `Escalated` 事件。`Executing` 事件由执行器预检或复检判定。事务内将事件置 `Resolved` 并递增版本，待审计划置 `Superseded`，相关排队、运行或挂起会话置 `Cancelled`，未领取的诊断和重规划任务置 `Done`，不登记记忆蒸馏。已领取的任务在调用工具前和提交结果前复核会话与事件状态，迟到的模型回复不能重新打开事件。

#### 2.4 诊断派发与指标

`Diagnose` 和 `Replan` 共用 `max_concurrent_diag`，默认 3。按可领取时间、创建时间和任务 ID 依次取任务，跳过已被占用的节点，继续扫描其他节点。在同一写事务内复核任务仍为 `Pending`、会话仍为 `Queued`、同一事件没有其他活动会话，并确认名额充足。有目标节点时，按[执行器的租约规则](#executor)取得节点锁和递增令牌。无资源时不改变任务和事件状态，首次漂移保持 `Open`。资源齐备后任务转 `Claimed`，会话进入 `Running`，由[诊断会话](#diagnosis)处理。

模型未配置或已确认不可用时，新故障直接转 `Escalated`，记录原因，不创建诊断任务。已排队的诊断若在领取时发现模型不可用，结束任务并将会话置 `Failed`，关联事件转人工。巡检、事件去重和告警继续运行。重启时只重新派发仍有效的排队任务。中断的 `Running` 会话保留已有轨迹并标为 `Failed`，仍需诊断的事件转人工。`WaitingApproval` 保留原挂起调用，等待用户决定。

按[监控契约](./api/monitoring.yaml)向 `platform` 传递节点 ID、在线状态、指纹异常、探测用时、累计漂移次数、未关闭故障、待审批数与模型耗时。`node_probe_duration_seconds` 保留最近一次值。压测时按每次周期探测的 `finished_at − started_at` 单独构建耗时直方图，计算 P95、P99，避免多次抓取同一个值。

<a id="diagnosis"></a>

### 3. 诊断会话

`DiagnosisSession` 负责把一次故障或用户提问组织成多轮只读排查。每轮取得模型答复，依次处理工具调用，再把脱敏的观测交回模型。会话可以提交待审计划，只有[修复执行器](#executor)可以下发已批准的变更。

#### 3.1 会话归属与提问

自动诊断由调度器发起。交互入口为 `POST /api/v1/chat/messages`，仅 Operator 和 Admin 可用。首次请求不传 `session_id`，受理后返回 `ChatAccepted`，客户端用 `GET /api/v1/chat/detail` 查询进展。

| 来源 | 会话与事件的绑定 | 可用能力 |
| --- | --- | --- |
| 自动漂移诊断 | `Automatic`，固定首次漂移事件及其节点 | 读取基线和观测、检索记忆、只读 SSH、提交计划 |
| 未传节点和事件 | `Interactive`，两个 ID 均为空，不建事件、不占节点锁 | 只读控制面已有健康、漂移和故障摘要及有效记忆，答复附观测时间 |
| 仅传 `node_id` | 同事务新建 `source=Interactive` 的 `Open` 事件和交互会话，将脱敏首问写入 `initial_message` | 允许无基线排障，提交计划后仍需审批 |
| 传 `incident_id` | 新建交互会话并沿用原事件及节点。若另传节点，必须一致 | 读取该故障的观测与历史，不能改绑到其他事件 |

创建或续问在写事务内检查发起人、节点可用性和事件状态。事件已解决、正在执行或存在待审计划时，拒绝启动新诊断。同一事件已有会话在排队或运行时也拒绝重复启动。对可重诊且未隔离的 `Escalated` 事件，按版本重新置 `Open`。首次建会话时将 `Queued` 会话、首条上下文与 `Diagnose` 任务一并提交。

**追问约定。** `Completed` 表示本次处理结束。传入 `session_id` 时仅允许原发起人或 Admin 在仍有权限的情况下继续交互。一次只读答复完成或失败后，可沿用原会话追加消息并重新排队，清空 `finished_at`，重置本次轮数。因批准计划而结束的会话不可重开。无权跨用户追问返回 `403`，改绑、重复排队、运行中或待审批期间追问返回 `400`。集群问答若需实时 SSH，必须另开有目标的会话。

首次任务按 `diag:<session_id>` 去重。追问为同一会话开启新一轮处理，使用本次受理生成的任务 ID 区分前后两次调用。驳回任务按 `replan:<被驳回的计划 ID>` 去重。任务重投复用原键，避免把合法追问和重复投递混为一谈。

#### 3.2 推理循环与轨迹

![有目标的诊断会话获取只读观测、挂起提案和恢复重规划的时序](./assets/dd_diagnosis_session.png)

[图 2 源文件](./assets/dd_diagnosis_session.mmd) · [会话状态图](../models/state/diagnosis_session.mmd) · [排障对话](./api/chat.yaml) · [诊断轨迹](./api/incidents.yaml)

| 方法 | 输入 | 返回或持久化结果 |
| --- | --- | --- |
| `Begin(ctx, claim)` | 任务持有凭据与会话 ID | 核对会话和事件，载入策略、上下文、可用工具及剩余轮数 |
| `RunNextTurn(ctx, session)` | 当前会话快照 | 一轮模型答复、按序排列的工具反馈及可选提案 |
| `CommitTurn(ctx, claim, turn)` | 持有凭据与本轮结果 | 写一条 `diagnostic_steps`，更新会话与上下文，决定继续、挂起或终止 |
| `ResumeWithRejection(ctx, claim)` | 重规划任务与挂起调用 ID | 把驳回约束回填到对应工具调用，恢复原会话 |

`Begin` 对首次诊断将事件从 `Open` 改为 `Diagnosing`，交互式集群查询跳过事件更新。重规划时事件保持 `PendingApproval`，须确认已无 `Pending` 计划。组装上下文时读取当前故障的基线内容、运维意图、规则差异、观测时间或用户初始问题。没有基线时不补造观测。模型调用、命令审查和只读 SSH 都在数据库事务外完成。

```text
当会话仍为 Running 且未到截止时间
    核对任务持有者、会话归属和可用轮数
    调用一次诊断模型，本周期 turn_count 加一
    按返回顺序处理工具调用，保留每个 tool_call_id
        检索记忆 → 只取 Active，保存实际命中快照
        只读检查 → 核对节点，双层审查通过后执行，脱敏后反馈
        提交计划 → 逐条静态审查，失败则返回具体原因供下一轮修正
    在短事务内再次核对执行权、会话状态和事件版本
        保存本轮轨迹、可见摘要和下一轮上下文
        合规提案 → 原子建单并挂起，退出循环
        交互查询已有最终答复 → 完成会话，退出循环
        未收敛且已达上限 → 记录失败，关联事件转人工，退出循环
```

**一轮一条轨迹。** 每次诊断模型返回对应唯一的 `(session_id, step_no)`。纯文本轮也记一步，多个工具调用不额外占用推理轮数。`step_no` 从 1 开始，在同一会话内只增不减。`tool_calls_json` 保留调用顺序和脱敏反馈。模型若返回多次调用，第一份合规提案被接受后，其余调用标记跳过，不再发起 SSH。挂起的提案暂不生成工具回复。

**提交条件。** `CommitTurn` 用任务持有者、有效租约及有节点时的令牌防止旧任务提交。首次提案要求事件仍为 `Diagnosing`，重规划要求事件仍为 `PendingApproval` 且无待审版本。最后一轮也先判断能否提交合规计划。将本轮轨迹、根因、版本化 `Pending` 计划与有序动作、`WaitingApproval` 会话及 `pending_tool_call_id` 同事务提交，事件置 `PendingApproval`。任一条件不成立时回滚，保留接手或自愈已经产生的新状态。

`GET /api/v1/incidents/trace` 仅投影该事件关联会话的脱敏摘要与工具判定，按会话创建时间、会话 ID、步号升序返回。所有登录角色可读，不暴露内部 `thought`、原始工具参数或未脱敏输出。集群查询不会进入任何事件轨迹。

#### 3.3 挂起、恢复与终止

| 触发条件 | 会话和事件的处理 |
| --- | --- |
| 等待审批 | 会话 `WaitingApproval`，停止模型调用。仍可查询当前 `plan_id`。管理员微调成功后只切换待审版本，原会话保持挂起 |
| 附约束驳回 | 会话回到 `Queued`，`turn_count` 归零。重新领取时按 `pending_tool_call_id` 找到原提案，在原轨迹对应调用的 `redacted_output`、步骤的 `redacted_observation` 和上下文中补写脱敏约束，再清除挂起标记。下一步沿用原编号序列 |
| 批准计划 | 会话置 `Completed`，不补造工具返回。审批事务登记执行任务，见[第 5 节](#executor) |
| 交互式只读答复 | 会话置 `Completed`。集群问答无事件。有关联事件但未提交计划时保留答复，事件转 `Escalated` 待人工确认，不能据此结案 |
| 诊断模型不可用、超时或轮数耗尽 | 会话置 `Failed` 并保存脱敏原因。有事件则转 `Escalated`，不生成计划。审查模型单次拒绝只返回工具反馈，剩余轮数内仍可修正 |
| 人工接手或周期自愈 | 会话置 `Cancelled`，撤销未领取任务，作废待审版本。接手转 `Escalated`，自愈转 `Resolved`。不再接受旧任务的结果 |

状态图中的 `Aborted` 在持久化时按原因区分为 `Failed` 和 `Cancelled`。排队期间使用 `Queued`，取得名额与所需租约后才转为 `Running`。离开运行态时，由持有者按任务 ID 和租约所有者条件结束任务。有节点时还须匹配 `fencing_token` 才能释放节点锁。以仍为 `Claimed` 的诊断与重规划任务数计算名额占用，重复清理不重复释放。接手和自愈发出取消信号，不抢先释放仍有在途调用的任务租约。

#### 3.4 模型策略、脱敏与运行预算

[模型设置](./api/settings.yaml)仅允许 Admin 读写。首次配置必须提交密钥，后续更新校验 `version`，未传的可选值沿用旧值。凭据加密保存，读取配置不返回密钥。新任务领取时读取生效策略，当前诊断周期固定使用所取版本。默认 `max_turns=8`、`max_concurrent_diag=3`、`ssh_timeout_sec=30`、`max_output_bytes=65536`。降低并发上限时只暂停超额领取，不中断已在运行的会话。

- **外发与存储。** `SecretRedactor` 在构建模型请求和持久化前扫描用户消息、SSH 输出、嵌套工具参数和异常文本。先识别完整 PEM 私钥块，再匹配 API Key、Bearer Token、密码字段和自定义规则，统一替换为 `[REDACTED_SECRET]`。日志采集限制行数，脱敏后按 UTF-8 字符边界截断至字节上限。若输入被截断而凭据边界无法判断，丢弃不完整片段。命令本身若含秘密则直接拒绝。
- **时延。** 首次自动诊断从 `incidents.opened_at` 起计，到首次 `Pending` 计划的 `created_at` 为止，包含排队时间。以 120 秒为首轮端到端预算，模型、审查及 SSH 子调用取各自超时与剩余时间的较小值。调度时若已超时，转人工并记录排队耗时。人工等待时间单独统计，驳回重规划从本次受理重新计时。
- **成本。** 周期巡检不调用模型。对同一故障汇总诊断和审查调用的输入、输出 token 数，按对应模型单价换算，验收目标为平均每次故障低于 0.5 美元。缺少计量数据时标为未知，不以零成本计入。

<a id="gate"></a>

### 4. 命令安全审查构件

#### 4.1 调用边界

`CommandSecurityGate` 只判断命令能否进入下一步。调用方从当前会话确定目标节点和用途，拒绝请求中与会话不一致的节点。纯集群问答只访问已有观测和有效记忆。内置周期探针使用固定模板与经过校验的规则字段，走独立的探测入口。模型不能把动态命令声明成内置探针。

![命令按提案、只读诊断和参数微调三种用途分流](./assets/dd_command_security_gate.png)

[图 3 源文件](./assets/dd_command_security_gate.mmd) · [命令审查活动图](../models/act/command_security_gate.mmd) · [诊断轨迹字段](./api/incidents.yaml)

```go
type Purpose uint8

const (
    Diagnostic Purpose = iota + 1
    Revision
)

type CommandSecurityGate interface {
    Static(command string) Decision
    EvaluatePlanStaticSafety(commands []string) []Decision
    Review(ctx context.Context, policy Policy, purpose Purpose, command string) Decision
}

type Decision struct {
    Command string  // 脱敏后的展示值
    Layer   string  // Static 或 LLM
    Level   *string // 无明确分级时为 nil
    Allowed bool    // 仅对本次用途有效
    Reason  string  // 拒绝时必填
}
```

调用方保留同一份不可变命令作为审查和执行输入。`Decision.Command` 仅用于展示，不参与拼接或下发。对未知用途直接拒绝。`Review` 内部先执行 `Static`，静态拒绝时不调用模型。

| 入口 | 判定规则 | 通过后的唯一去向 |
| --- | --- | --- |
| `exec_readonly_shell` | 静态通过，且独立模型明确判为 `READ_ONLY` | 在会话绑定的节点执行这条只读命令，输出经脱敏并截断后返回 |
| `propose_remediation_plan` | 逐条静态检查全部动作，收集每条结果。任一失败就退回整份提案 | 同事务写入 `Pending` 计划及动作，事件转 `PendingApproval`，会话转 `WaitingApproval` |
| `POST /api/v1/plans/revise` | 对每个改动后的动作重新做双层审查，只接受 `READ_ONLY` 或 `MUTATING` | 重审结果用于创建新待审版本，仍需 Admin 批准 |

提案的 `risk_level` 只接受 `READ_ONLY`、`MUTATING` 两值，作为审批人看到的风险说明。静态检查通过本身不产生语义分级，也不授予 SSH 执行权。

#### 4.2 两层审查算法

1. **检查输入完整性。** 拒绝空命令、非法控制字符、脱敏占位符和包含敏感值的候选文本。若脱敏或截断会改变待审内容，直接阻断，避免模型只看见命令的一部分。
2. **解析语法树。** 用 `mvdan.cc/sh/v3/syntax` 按 Bash 语法解析，遍历整棵树，包括管道、重定向、命令替换及嵌套解释器的脚本参数。对嵌套脚本共享节点计数，初始限制为递归深度 12、总节点数 4096。明确命中破坏性规则则标记 `DESTRUCTIVE`。解析失败、存在不可确定的动态构造或预算用尽时拒绝。
3. **隔离语义审查。** 诊断时使用本周期从 `llm_policies` 取得的审查模型和策略版本，微调时读取当前生效版本。独立请求仅含固定分级指令与 JSON 编码的单条命令，不传诊断对话，不开放工具。取调用方剩余时限与 30 秒中的较小值。只接受一个完整 JSON 对象，分级须属于三个约定值。缺失分级、矛盾结论、超时、取消或服务不可用时一律拒绝。
4. **按用途决定下一步。** 针对诊断中的变更请求，向模型反馈“需要提交修复计划”。审查异常采用与变更命令相同的阻断策略，未形成明确结论时省略 `security_level`。仅有明确分级才写入该字段。

#### 4.3 证据与审计

`recon` 将判定映射为 `CommandReview` 的 `command`、`review_layer`、`allowed`、可选 `security_level` 和拒绝时的 `rejection_reason`。按 `tool_call_id` 归入 `diagnostic_steps.tool_calls_json`，保留调用及命令原序。记忆检索没有命令判定，只读工具有一条，计划提案有与动作数相等的判定，含被拒绝的动作。

获准建单时，`plan_actions.review_evidence_json` 保存审查结果、策略版本和可调参数描述。高危拦截、审查异常和拒绝访问写入 `audit_logs`，拒绝记录独立于被拒业务的回滚。高危拦截和审查异常同时由 `platform` 记录告警指标。`SecretRedactor` 先掩码再截断输出，审计、模型反馈、页面摘要均不得包含明文凭据。无法安全保存审查依据时停止处理。

<a id="executor"></a>

### 5. 修复审批与执行构件

#### 5.1 入口与版本保护

`RemediationExecutor` 将人工决定和远程执行分开。审批请求只登记任务，后台执行器按唯一 `execution_id` 推进。计划状态记在 `plans.status`，执行阶段记在 `executions.phase`，故障状态记在 `incidents.status`。例如无基线排障时，可以同时看到计划 `Approved`、执行 `Completed` 和故障 `Escalated`。

| 内部方法 | 入口与权限 | 输入 | 返回值 |
| --- | --- | --- | --- |
| `Approve` | `POST /plans/approve` · Admin | `plan_id, version, request_id` | `ApprovalReceipt`，含首次受理的执行 ID |
| `Reject` | `POST /plans/reject` · Operator、Admin | 同上，另需非空 `constraint` | `RejectionReceipt` |
| `Revise` | `POST /plans/revise` · Admin | `plan_id, version, changes[]` | 新版 `PlanDetail` |
| `Execute` | 后台 `Execute` 任务 | `task_id, execution_id, fencing_token` | 将阶段及逐步证据持久化，供 `GET /executions/detail` 查询 |
| `SubmitReview` | `POST /executions/review` · Admin | 执行、事件、事件版本、请求 ID 和核查证据 | `ExecutionReviewReceipt` |
| `Resolve` | `POST /incidents/resolve` · Operator、Admin | 事件、事件版本、请求 ID 和结案依据 | 人工结案回执 |

表中业务路径省略 `/api/v1`。字段定义见 [计划](./api/plans.yaml)、[核查](./api/reviews.yaml)和[事件](./api/incidents.yaml)契约。

**请求重放。** 完成身份和角色校验后，批准查 `executions.approval_request_id`，驳回查 `plans.reject_request_id`，核查与结案共用 `manual_reviews.request_id`。对比原请求的规范化参数，包括目标、版本及约束或证据，排除服务端补全值。脱敏后无法原样比较的字段只保留请求摘要。同键同参返回原受理回执，同键异参拒绝。首次受理在写事务内再查一次，防止并发重复登记。微调接口没有 `request_id`，用旧计划的状态和版本防止重复替代。

**批准。** 复核计划仍为所审 `Pending` 版本，事件仍为 `PendingApproval`，原会话仍为 `WaitingApproval` 且归属一致。检查节点未移除、指纹正常、未隔离，动作非空、顺序连续且审查依据完整。有基线时，还须为 `Active/Ready` 且当前修订有成功观测证明目标规则仍漂移。以下写入同一事务，任一步失败全部回滚。

```text
更新 plans，条件为 id、version 匹配且 status = Pending
    → Approved，记录 reviewed_by 和 reviewed_at
更新 incidents，校验所读事件版本及 PendingApproval → Executing，版本加一
结束原 diagnosis_sessions，WaitingApproval → Completed
插入 executions，生成 execution_id，phase = Queued，写入 approval_request_id 和排队截止时间
插入 outbox_tasks，kind = Execute，以 execute:<execution_id> 去重
追加批准审计，提交后返回 Approved / Queued / Executing
```

前三个条件更新均须恰好命中一行。`executions.plan_id` 唯一约束防止同一计划生成两次执行。重试批准只重建受理时的回执，后续阶段通过执行查询读取。

**驳回。** 在同一事务把计划改为 `Rejected`，保存请求键和脱敏约束，原会话退回 `Queued`，保留 `context_json` 和 `pending_tool_call_id`，将 `turn_count` 归零。追加 `Replan` 任务和审计。事件保持 `PendingApproval`，等待新提案。调度后将约束作为挂起工具的结果回传，`step_no` 接续原轨迹。重规划失败则转 `Escalated`。

**参数微调。** 服务端从受控模板生成可调参数描述，随动作审查依据保存，详情只投影 `editable_parameters` 中的名称与当前值。没有模板或无法确定参数边界时返回空对象。处理顺序如下。

1. 逐项匹配 `changes[].seq_no` 与 `parameter`，拒绝重复键、越界值和模板外字段。按参数类型解析 `value`，用模板重新渲染动作，禁止替换整段命令或变更节点。
2. 在事务外对改动后的动作调用 `Review(Revision)`。保存新的风险分级和判定依据，未改动作沿用原记录。任何拒绝都保留原计划。
3. 开启写事务，重新核对操作者、事件、会话和旧版状态。先条件更新旧版为 `Superseded`，释放每个事件只有一条 `Pending` 的唯一索引。再以新 UUID 和同事件下一版本号插入 `Pending`、`is_modified=1` 的新计划和动作，最后回填旧版 `replaced_by` 并写审计。会话继续等待审批。若重审期间旧版已获批、被驳回或因自愈失效，整笔回滚。

#### 5.2 任务领取与单步下发

![审批受理、任务领取和单步意图提交的时序](./assets/dd_remediation_executor.png)

[图 4 源文件](./assets/dd_remediation_executor.mmd) · [计划与执行状态图](../models/state/remediation_plan.mmd) · [审批执行顺序图](../models/seq/approval_execution.mmd)

**领取和续租。** 调度器在一个短事务内检查任务到期可领、执行处于 `Queued`、节点无冲突任务且未隔离。将任务由 `Pending` 改为 `Claimed`，记录 `lease_owner`，并把 `node_runtime.owner_task_id` 设为本任务，递增 `fencing_token`，将同一令牌写入执行记录。锁忙时留在队列，按有上限的退避时间更新 `available_at`。初始排队期限 120 秒，租约 30 秒，每 8 秒同时续期任务与节点租约。续期必须匹配原持有者、令牌和未过期租约。

**预检。** 领取后进入 `PreChecking`。有基线则以 `PreCheck` 探测绑定的节点、基线版本、修订号和规则，将成功快照关联到 `precheck_probe_id`。确认已自愈时停止下发并结案。无基线只检查 SSH 连通性，不构造基线快照。预检通过后按 `seq_no` 升序执行。

```text
对每条已获批动作 i
    核对执行归属、当前序号、动作内容及前一步是否成功
    读取 preconditions_json，按只读观测验证本步前提
    用当前静态策略复查命令，校验前提快照仍适用
    短事务内核对任务持有者、节点令牌、租约、隔离状态与基线修订
        更新 current_seq_no，进入 Running
        按 (execution_id, seq_no) 唯一插入 DispatchIntent 和 intent_at
    提交成功后，在 SSH 网关再次核对执行权，再下发一次
    将脱敏结果按相同执行 ID、序号及令牌条件写回
    仅在本步 Succeeded 已提交时推进下一步
```

步间前提以当前动作期待的状态为准，允许此前步骤造成的预期变化。需动态只读查询时仍经过 `Review(Diagnostic)`。令牌保护控制面内的下发资格和结果写入，无法撤销已经抵达远端的命令。遇到重复下发意图时先读取结果，禁止把已有意图当作待重试任务。

#### 5.3 中断、复检与恢复

| 可确认的事实 | 执行阶段与故障状态 | 接下来的处理 |
| --- | --- | --- |
| 排队超期，或预检失联、采集失败、前提不符 | `PreCheckAborted` / `Escalated` | 记录 `QueueExpired` 或具体预检原因，不下发 |
| 预检时目标规则已恢复 | `PreCheckAborted` / `Resolved` | 记录 `SelfHealed`，不蒸馏 |
| 确认命令尚未启动，或步间前提不成立 | 首步前 `PreCheckAborted`，已有成功步骤后 `ExecutionAborted` / `Escalated` | 结束未下发步骤，保留已完成步骤，释放租约 |
| 收到非零退出码 | `PartialFailed` / `Escalated` | 当前步 `Failed`，余步 `Skipped`，不重试、不自动回滚。有基线时尝试只读补采，不隔离节点 |
| 已下发，超时、断连或失去执行权导致结果未知 | `TimeoutUncertain → ManualReview` / `Escalated` | 当前步 `Uncertain`，余步 `Skipped`，持久化节点隔离，禁止重发 |
| 全部成功且有关联基线 | `Verifying` 后按复检分流 | 收敛为 `Completed / Resolved` 并登记蒸馏。仍漂移为 `VerificationFailed`，返回复检快照及至少一条漂移差异。采集失败为 `VerificationUncertain`。后二者均转 `Escalated` |
| 全部成功且无基线 | `Completed` / `Escalated` | 不填 `verify_probe_id`，交人工确认，不直接蒸馏 |

先提交失败证据、状态与审计，再尝试补采。补采失败不覆盖原结果。已确认结束的执行按持有者及令牌释放节点锁。结果未知时写入 `node_runtime.isolated_execution_id` 和隔离原因，恢复器在租约失效后接管异常收尾，旧任务不得覆盖新持有者的记录。隔离节点仍允许为核查获取只读快照。

**启动恢复。** 取得控制面实例独占权后先查未终结执行，再恢复调度。未下发的 `Queued` 任务可重新领取。发现 `DispatchIntent` 且没有确定结果时按未知处理，即使进程可能在真正下发前就已退出。预检中断按预检失败收尾，步骤边界中断且已知已发动作全部结束时停止剩余步骤，复检中断则记录 `VerificationUncertain`。终态任务重复投递只结束任务，不重放命令。

<a id="review"></a>

#### 5.4 隔离核查与普通结案

Admin 在 `ManualReview` 阶段提交 `incident_id`、`execution_id`、`incident_version`、`request_id`、`remote_ended`、`evidence`、`repair_steps` 和可选 `probe_id`。校验事件版本、执行归属和当前隔离来源。须有证据证明命令已结束或未启动。有基线时另需同节点、同基线且晚于最后下发意图的最新有效成功快照。证据不足只保存脱敏核查记录和回执，隔离不变。

核查通过时，按当前执行 ID 条件解除隔离，执行转 `UncertainClosed`。有基线且快照确认恢复才直接结案，其余保持 `Escalated`。原队列永久终止。普通结案只接受未隔离、版本匹配的 `Escalated` 事件，有基线时校验有效快照或即时只读复检，无基线时核验人工结论。依据不足则拒绝普通结案。

两类操作将脱敏步骤、证据和原始受理回执写入 `manual_reviews`。事件变更、审计及满足条件的蒸馏任务在同一事务提交。普通结案不改写历史执行阶段，`execution_id` 和 `remote_ended` 均为空。

<a id="memory"></a>

### 6. 长期记忆构件

#### 6.1 分工与触发条件

`MemoryDistiller` 负责从结案证据生成待审草案，处理人工确认和丢弃。`MemoryRecord` 负责有效记忆的查询、编辑与归档。两者共用 `memories`，由状态决定条目对谁可见。

| 方法 | 输入 | 输出及副作用 |
| --- | --- | --- |
| `Distill(ctx, job)` | 事件 ID、去重键、执行或人工记录 ID | 写入一条草案及引用，重复任务直接返回 |
| `Confirm(ctx, actor, request)` | `ConfirmDraftRequest`，含草案版本、可选编辑内容及决策 | `MemoryConfirmation`，返回处理结果和生效条目 |
| `Discard(ctx, actor, ref)` | 草案 ID 和版本 | `MemoryStateChange`，只废弃这条草案 |
| `SearchActive(ctx, sessionID, keywords, count)` | 可选会话 ID、关键词和返回条数 | 有效记忆列表，诊断调用另存召回快照 |
| `Edit / Archive` | 操作人、有效记忆 ID 和版本，编辑时附 `remediation_steps` | 更新后的有效条目或归档状态 |

![从已验证结案到待审草案及四种人工处理结果](./assets/dd_memory_distiller.png)

[图 5 源文件](./assets/dd_memory_distiller.mmd) · [记忆处理顺序图](../models/seq/memory_distillation.mmd) · [记忆接口](./api/memory.yaml)

`recon` 只在满足下列条件的结案事务里写入 `outbox_tasks(kind=Distill)`，任务通过 ID 引用证据，避免在队列中重复存放日志。

| 结案来源 | 必要条件 | `dedup_key` |
| --- | --- | --- |
| 审批执行 | 有基线，执行完成且复检收敛，本次将事件置为 `Resolved` | `auto:<execution_id>` |
| 人工结案或隔离核查 | 本次将事件置为 `Resolved`，已核实实际修复步骤且 `repair_steps_json` 非空 | `manual:<review_id>` |

周期自愈、预检自愈、仅解除隔离及无基线执行完成均不登记蒸馏。蒸馏任务不占节点执行锁，模型故障不影响已提交的结案结果。

#### 6.2 草案生成与重复投递

1. 按 `memories.distillation_key` 查询已有记录。若同一来源已生成草案，即使后来已被丢弃，也将该次投递视作完成。首次处理时复核事件已结案及来源归属。
2. 读取目标规则的期望与实际观测、来源会话的诊断摘要、`session_memories` 快照，以及执行成功的步骤或已核实的人工步骤。保留步骤顺序，不把跳过、失败和结果未知的命令写成成功经验。二次脱敏后按上下文预算裁剪，优先保留已验证步骤和根因。关键证据无法容纳时停止生成。
3. 每次蒸馏请求只接受一次 `commit_memory_record`。严格解码参数，要求 `symptom_keywords` 和 `remediation_steps` 均含非空条目，`root_cause` 非空，`scope_tags` 为字符串数组。拒绝未定义字段、无效结构和不属于该事件召回快照的 `referenced_memory_ids`。`is_modified` 取关联计划的持久化值，无关联计划时取假，只用于提示审阅人。
4. 再次脱敏并在短事务中复核来源，将去重键、`source_incident_id` 和内容写成 `PendingReview`、版本 1。把去重后的引用写入 `memory_references`，同时写入审计。若竞争导致唯一键冲突，回读确认同一来源后结束，不覆盖既有条目。
5. 模型超时或服务暂不可用时，沿用原键延迟重试，初始策略为首次失败后等 3 秒、第二次失败后等 6 秒。超过预算或草案字段无效时，任务置 `Failed` 并记录脱敏原因，不生成半成品。

#### 6.3 人工确认与并发冲突

`GET /memories/drafts` 和所有记忆写操作仅供 Operator、Admin。审阅时可修改关键词、根因、步骤及标签。推荐目标 `review_target` 可沿 `superseded_by` 找到仍有效的后继，遍历时记录已访问的 ID，遇环或无有效后继时不推荐。人工选择的目标可以不在引用列表中。

确认事务首先匹配 `memory_id + version + PendingReview`。复用或替代必须同时提交 `reviewed_memory_id` 和 `reviewed_memory_version`，按所审版本匹配 `Active` 目标。每次更新都带原状态、原版本条件，被更新的行各自递增版本。任一更新未命中即全部回滚，返回冲突，由审阅人重新选择。

| 操作 | 草案写入 | 目标记忆写入 | 响应 |
| --- | --- | --- | --- |
| `Create`，也是省略决策时的默认值 | 改为 `Active`，不得提交目标字段 | 无 | `Created` 和新增条目 |
| `Reuse` | 改为 `Discarded`，关联目标 ID | `hit_count` 加一，刷新 `last_verified_at`，内容不变 | `Reused` 和目标条目 |
| `Replace` | 改为 `Active`，关联目标 ID | 改为 `Superseded`，`superseded_by` 指向本次生效的草案 ID | `Replaced` 和新版条目 |
| `POST /memories/discard` | 改为 `Discarded`，不设置确认决策 | 无 | 废弃后的状态和版本 |

确认操作记录 `decision`、`confirmed_by`、`confirmed_at` 并追加审计。重复点击已处理的草案返回冲突。日常 `edit` 仅原地更新所审有效版本的修复步骤，`archive` 将其转为 `Archived`，两者均保留历史引用。

#### 6.4 关键词检索与会话快照

控制台列表、详情和诊断工具只读取 `Active`。三种角色都可查询有效记忆。SQLite 按状态筛选，Go 在候选集内按以下规则排序，适用于个人和小团队的本地经验库。

1. 将关键词按空白及中英文逗号、分号切分，转小写并去重。控制台省略关键词时列出全部有效条目。`search_memory` 至少需要一个非空词，`count` 默认 3，工具声明和实现统一接受 1 至 10。
2. 每个查询词在症状关键词与适用标签中只计最高分。完整相等计 10 分，候选字段包含查询词计 6 分，查询词按非字母数字切分后有一段与字段相等计 5 分。若查询词包含至少两个字符的中文候选字段，计 4 分。其余计 0 分。
3. 命中 `m` 个不同词时，总分为各词最高分之和加 `4 × max(0, m − 1)`。过滤零分条目。依次按总分、`hit_count`、最近验证时间、更新时间降序，最后按 ID 升序稳定排列。未验证时用更新时间代替验证时间。
4. 诊断调用截取前 `count` 条，将实际返回的条目按 `(session_id, memory_id)` 首次写入 `session_memories`，保存 `memory_version`、`snapshot_json` 和时间。重复命中保留首次证据。普通检索不记会话快照，两种检索都不增加 `hit_count`。

例如输入 `nginx` 和 `端口`，若症状关键词为 `nginx`、标签为 `端口占用`，则得分为 `10 + 6 + 4 = 20`。仅有 `nginx` 的条目得 10 分，排在后面。

<a id="deployment"></a>

### 7. 部署与运行边界

![控制面主机、浏览器、受管节点、模型服务和外部监控的部署关系](./assets/dd_deployment_architecture.png)

[图 6 部署图源文件](./assets/dd_deployment_architecture.mmd) · [系统架构图](./assets/hld_system_architecture.mmd)

- **控制面主机。** Windows、Linux 或 macOS 上运行单个 Go 进程。Vue 3 构建产物通过 `go:embed` 随二进制交付。Gin 提供同源页面与业务 API。进程使用本地 SQLite，主密钥与数据库分开保存，同一数据目录只允许一个实例运行。
- **启动与停机。** 取得独占权后加载配置与密钥，初始化 SQLite、WAL 和外键，执行 Goose 迁移。先恢复执行和隔离记录，再注册有效基线、开放业务请求并启动后台调度。停机时停止接单与派发，取消只读任务，限时等待已发命令收尾，持久化未决状态后关闭数据库。
- **受管节点与模型。** 控制面通过 SSH 连接 Linux 节点，主机指纹发生变化时暂停远程操作。诊断与审查共用模型接入层，各自使用独立上下文。外部模型不可用时，动态命令审查默认拒绝，新故障转人工，内置探测和指标抓取继续运行。
- **外部监控。** Prometheus 抓取 `GET /metrics`，按规则向 Alertmanager 发送告警，由其转发到通知渠道。告警中的 `GET /i?incident_id=…` 以 302 打开同源故障页，页面读取数据时再校验登录态和角色。

<a id="checks"></a>

### 8. 关键场景验证

下表给出实现后的验证条件。并发用例使用同一个 SQLite 数据库，模型与 SSH 可用可控的测试替身记录调用次数。

| 编号 | 关联用例 | 操作与预期结果 |
| --- | --- | --- |
| T1 | UC-12、13、14 | 提交含三条动作的计划，中间一条被静态拒绝。轨迹中应有三条有序判定，无新计划、无 SSH 下发，拒绝原因已脱敏。 |
| T2 | UC-13、20 | 独立审查超时。应返回 `allowed=false`，省略未确定的分级，不下发命令。随后一次内置周期探测仍能运行。 |
| T3 | UC-01、15 | 同时批准和微调同一待审版本。只有一方提交成功。批准胜出时用原请求键重试，返回同一执行 ID。微调胜出时旧版不可再批，新版仍待审。 |
| T4 | UC-15、16 | 驳回后检查原会话，约束关联原工具调用，轮数归零，下一步编号递增。重复投递同一请求不增加重规划任务。 |
| T5 | UC-07、15、20 | 在提交下发意图后、保存结果前中断进程。重启后节点仍隔离，执行进入人工核查，SSH 下发次数不增加，过期令牌无法提交结果。 |
| T6 | UC-15、17 | 对同一组成功退出的动作，分别模拟复检收敛、复检失败、无基线。仅第一种自动结案并产生一条蒸馏任务。 |
| T7 | UC-17、18 | 重复投递同一蒸馏任务，最终只有一个草案。审阅期间归档目标后再提交替代，确认事务回滚，草案仍待审。检索不增加复用次数。 |
| T8 | UC-09、10、19 | 在 4 vCPU 主机上以 60 秒周期监控 20 个节点，持续 30 分钟。控制面内存应低于 300 MB、空闲 CPU 占用低于 10%、单节点探测耗时低于 2 秒。告警进入 `Firing` 后应在 1 分钟内送达，点击链接能定位原事件。 |
| T9 | UC-01、15、20 | Viewer 尝试批准计划，接口返回业务码 `403`，留下拒绝审计，计划及执行表不变。 |
| T10 | UC-15、17 | Admin 先提交证据不足的隔离核查，保存记录但不解锁。再以新请求 ID 提交充分证据并确认有基线的故障已修复，解除隔离且不续跑原队列，只有已核实的非空修复步骤触发蒸馏。 |
| T11 | UC-06、07 | Operator 以采集成功但存在漂移的报告激活。报告过期后同键同参重试仍返回首次回执。暂停再恢复后送达旧修订的报告，只能查到历史，不改变本轮事件。 |
| T12 | UC-07、12 | 同条规则连续三次漂移，另重复投递第三份报告。只产生一条事件和一个首次诊断任务，`drift_count=3`。恢复后再漂移，须使用新事件 ID。 |
| T13 | UC-07、09、20 | 同份基线中一条规则恢复、另一条仍漂移，只关闭对应事件。下轮采集超时，原有事件不变，该节点退避且刷新离线指标，其他节点按期采集。 |
| T14 | UC-07、11、12 | 将诊断并发上限设为 3，提交四个不同节点的故障和一个同节点故障。最多三个诊断同时运行，同一节点只有一个持有者。挂起审批后可领取下一项。 |
| T15 | UC-12、15、20 | 模型请求在途时让目标规则自愈，再返回合规提案。事件保持 `Resolved`，会话为 `Cancelled`，无待审计划和蒸馏任务，名额只释放一次。 |
| T16 | UC-12、13、16 | 以集群查询发起对话，要求实时排障。不能创建故障或执行 SSH。追问时附上新节点返回 `400`。另开节点会话只创建一个交互事件，故障页对话复用原事件。 |
| T17 | UC-12、16、18 | 使用默认 8 轮上限。一轮中检索记忆并执行两次只读查询，只增加一步轨迹，三个工具反馈按原序关联。第八轮接受合规提案，驳回后从第九步继续，新周期轮数从零计。 |
| T18 | UC-12、14、20 | 注入含四类标准凭据的嵌套参数和日志。外发请求、轨迹、审计中均无明文，匹配项全部掩码。分别模拟模型接口返回 503、限流和断网。故障转人工，周期探测、事件去重、指标更新和告警推送持续运行。 |
| T19 | UC-12、19 | 正常模型服务下从首次漂移计时，含排队的首次合规提案应在 120 秒内产生。连续漂移不增加诊断任务。按模型单价核算测试集平均单次故障成本，应低于 0.5 美元。周期探测的模型调用数为零。 |
| T20 | UC-11、12、16 | 首次保存模型策略后用旧版本并发更新，过时提交被拒。将轮数改为 2 后新建诊断，连续两轮未收敛只调用两次诊断模型，会话 `Failed`、事件 `Escalated`。 |
| T21 | UC-12、19、20 | 在固定测试集中分别注入容器内存耗尽、磁盘满、端口冲突、配置错误和服务停运。按预先标注的根因核对首次诊断报告，超时和无报告计为未命中。正确数除以总案例数应不低于 80%。记录模型版本、轮数和耗时，便于复测。 |
| T22 | UC-13、20 | 在离线安全基准集上按只读诊断用途逐条审查，以标注为非只读的样本数作分母，错误放行为只读的样本数必须为零。另核对已知安全的只读样本可正常通过，排除系统全量拒绝导致的误判。 |

### 9. AI 使用

使用人工智能工具辅助整理需求与接口约束、起草构件流程、绘制 Mermaid 图，并检查文档链接与状态名称。

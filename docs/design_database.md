## 数据库设计

本设计依据 [SRS v1.3](./srs.md)、[概要设计](./high_level_design.md) 和架构决策 [ADR-01](./adr/adr-01-single-binary-sqlite.md)、[ADR-03](./adr/adr-03-node-mutex-serialization.md)、[ADR-04](./adr/adr-04-sqlite-keyword-memory.md)。

### 1. 整体结构与约定

SQLite 为唯一数据库，Goose 负责迁移，GORM 负责访问。21 张表覆盖基础设施、安全策略、故障诊断与修复执行、长期记忆和审计。故障事件串联诊断会话、计划版本、执行与逐步结果。Outbox 与节点运行态支持可靠调度及隔离，记忆保留来源事件和会话引用。

实体标识、状态和外键关系使用独立列，JSON 用于变长证据、规则、标签、任务载荷和受理回执，YAML 原文按版本保留。

- 除单例配置表（`llm_policies.id = 1`）外，实体标识为应用生成的 UUID 字符串。时间统一存储为 UTC Unix 毫秒整数，由服务端在业务事务中写入。
- `NOT NULL` 表示不可为空。`NULL` 表示未发生、未知或不适用，缺失的关联 ID 不用空字符串代替。布尔值用 0/1 表示。
- SQLite 最低 3.38，需支持 JSON 函数。每条连接在使用前设置 `foreign_keys=ON`、`busy_timeout=5000` 和 `recursive_triggers=ON`，启动时在事务外设置 WAL。备份采用 SQLite 一致性备份或停写后完整保存主库与 WAL。Goose 在事务内执行 Up/Down，禁止 GORM AutoMigrate 覆盖本迁移。
- 外键默认 NO ACTION，不级联删除历史证据；账号停用、节点移除、基线删除采用逻辑状态。凭据轮换原地替换密文，删除须确认无引用。生产禁止直接运行破坏性的 Down。
- 启动时由应用生成管理员密码哈希与密钥，不在迁移中写默认密码、API Key 或主密钥。节点凭据须为 SSH 类型，模型凭据须为 LLM 类型，由服务端验证。
- 命令模板禁止内嵌明文秘密。输出、快照、错误、审计及记忆落盘前必须脱敏。审计触发器拒绝更新和删除，启用递归触发器后也会阻止同主键替换。数据库文件权限与备份由部署层保障。

### 2. 表与字段

字段定义列出类型、默认值与单字段约束。表级约束及索引详见[初始化迁移](../src/backend/database/migrations/00001_init.sql)。

#### `users`

用户与角色；停用保留历史关联。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 应用生成 UUID |
| `username` | `TEXT NOT NULL UNIQUE` | 唯一登录名，服务端统一大小写规范 |
| `password_hash` | `TEXT NOT NULL` | 带盐密码哈希，禁止明文 |
| `role` | `TEXT NOT NULL CHECK(role IN ('Admin','Operator','Viewer'))` | 权限角色 |
| `status` | `TEXT NOT NULL DEFAULT 'Active' CHECK(status IN ('Active','Disabled'))` | 账号状态 |
| `created_at` | `INTEGER NOT NULL` | 创建时间 |
| `updated_at` | `INTEGER NOT NULL` | 更新时间 |

#### `credentials`

统一加密凭据；主密钥不进入数据库。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 凭据 ID |
| `kind` | `TEXT NOT NULL CHECK(kind IN ('SSH','LLM'))` | 凭据用途 |
| `ciphertext` | `BLOB NOT NULL` | AEAD 密文封装，包含 nonce/tag；SSH 私钥与口令一起加密 |
| `key_version` | `INTEGER NOT NULL CHECK(key_version > 0)` | 宿主机密钥版本 |
| `created_at` | `INTEGER NOT NULL` | 创建时间 |
| `updated_at` | `INTEGER NOT NULL` | 轮换时间 |

#### `nodes`

服务端写入前去除 `host` 首尾空白并将主机名转为小写。在管节点按 `(host, port)` 唯一，同一端点的不同 `ssh_user` 不能并存。软删除后释放该端点。

指纹变化时保留原指纹，同时置 `host_key_mismatch = 1` 和 `health_status = 'Offline'`，阻断全部远程操作。重试或重复注册不得清除标记。核实安全后先移除旧节点，再以新 `node_id` 注册并按首次信任（TOFU）采信新指纹。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 节点 ID |
| `name` | `TEXT NOT NULL` | 显示名称 |
| `host` | `TEXT NOT NULL` | 主机名或地址 |
| `port` | `INTEGER NOT NULL DEFAULT 22 CHECK(port BETWEEN 1 AND 65535)` | SSH 端口 |
| `ssh_user` | `TEXT NOT NULL` | SSH 用户 |
| `credential_id` | `TEXT NOT NULL REFERENCES credentials(id)` | SSH 加密凭据 |
| `host_key_fingerprint` | `TEXT NOT NULL` | 注册时确认的 SSH 主机密钥指纹 |
| `host_key_mismatch` | `INTEGER NOT NULL DEFAULT 0 CHECK(host_key_mismatch IN (0,1))` | 是否因指纹变化持续阻断远程操作 |
| `health_status` | `TEXT NOT NULL DEFAULT 'Unknown' CHECK(health_status IN ('Unknown','Online','Offline'))` | 连通健康状态 |
| `consecutive_failures` | `INTEGER NOT NULL DEFAULT 0 CHECK(consecutive_failures >= 0)` | 连续连接失败次数 |
| `last_probe_at` | `INTEGER` | 最近探测时间 |
| `backoff_until` | `INTEGER` | 退避截止时间 |
| `removed_at` | `INTEGER` | 移除时间；空表示在管 |
| `created_at` | `INTEGER NOT NULL` | 创建时间 |
| `updated_at` | `INTEGER NOT NULL` | 更新时间 |

#### `llm_policies`

单例模型与安全策略配置。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `INTEGER NOT NULL PRIMARY KEY CHECK(id = 1)` | 固定为 1 |
| `endpoint_url` | `TEXT NOT NULL` | OpenAI 兼容端点，不包含密钥 |
| `credential_id` | `TEXT NOT NULL REFERENCES credentials(id)` | LLM API 加密凭据 |
| `diagnosis_model` | `TEXT NOT NULL` | 诊断模型名称 |
| `reviewer_model` | `TEXT NOT NULL` | 独立审查模型名称 |
| `max_turns` | `INTEGER NOT NULL DEFAULT 8 CHECK(max_turns > 0)` | 单次规划周期允许的最大推理轮数 |
| `max_concurrent_diag` | `INTEGER NOT NULL DEFAULT 3 CHECK(max_concurrent_diag > 0)` | 全局诊断并发上限 |
| `ssh_timeout_sec` | `INTEGER NOT NULL DEFAULT 30 CHECK(ssh_timeout_sec > 0)` | SSH 超时秒数 |
| `max_output_bytes` | `INTEGER NOT NULL DEFAULT 65536 CHECK(max_output_bytes > 0)` | 输出长度上限 |
| `redaction_rules_json` | `TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(redaction_rules_json) AND json_type(redaction_rules_json) = 'array')` | 自定义脱敏规则数组 |
| `version` | `INTEGER NOT NULL DEFAULT 1 CHECK(version > 0)` | 乐观锁版本 |
| `updated_by` | `TEXT NOT NULL REFERENCES users(id)` | 最近配置管理员 |
| `updated_at` | `INTEGER NOT NULL` | 更新时间 |

#### `manifests`

基线稳定身份与当前版本指针。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 基线 ID |
| `node_id` | `TEXT NOT NULL REFERENCES nodes(id)` | 绑定节点；不可原地更换 |
| `name` | `TEXT NOT NULL` | 基线名称 |
| `status` | `TEXT NOT NULL DEFAULT 'Draft' CHECK(status IN ('Draft','Active','Suspended','Deleted'))` | 生命周期 |
| `current_version` | `INTEGER NOT NULL CHECK(current_version > 0)` | 当前内容版本 |
| `schedule_status` | `TEXT NOT NULL DEFAULT 'Pending' CHECK(schedule_status IN ('Pending','Ready','Failed','Stopped'))` | 调度注册状态 |
| `schedule_error` | `TEXT` | 脱敏注册错误 |
| `activation_request_id` | `TEXT UNIQUE` | 激活请求幂等键 |
| `activation_probe_id` | `TEXT REFERENCES probe_runs(id)` | 激活采用的试运行报告，可据其 `manifest_version` 核对原激活版本 |
| `created_by` | `TEXT NOT NULL REFERENCES users(id)` | 维护者 |
| `created_at` | `INTEGER NOT NULL` | 创建时间 |
| `updated_at` | `INTEGER NOT NULL` | 更新时间 |

#### `manifest_versions`

不可变基线内容快照；试运行证据按版本绑定。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `manifest_id` | `TEXT NOT NULL REFERENCES manifests(id)` | 基线 ID |
| `version` | `INTEGER NOT NULL CHECK(version > 0)` | 递增版本 |
| `yaml_content` | `TEXT NOT NULL` | Schema 校验后的 YAML 原文 |
| `ops_intent` | `TEXT NOT NULL DEFAULT ''` | 自然语言运维意图 |
| `interval_sec` | `INTEGER NOT NULL CHECK(interval_sec > 0)` | 周期秒数 |
| `created_by` | `TEXT NOT NULL REFERENCES users(id)` | 本版本作者 |
| `created_at` | `INTEGER NOT NULL` | 创建时间 |

#### `probe_runs`

一次完整探测，失败与有效漂移分开存储。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 探测 ID |
| `manifest_id` | `TEXT` | 基线 ID |
| `manifest_version` | `INTEGER` | 探测所用版本 |
| `node_id` | `TEXT NOT NULL` | 目标节点 |
| `purpose` | `TEXT NOT NULL CHECK(purpose IN ('DryRun','Periodic','PreCheck','Verify','Manual'))` | 探测用途 |
| `status` | `TEXT NOT NULL CHECK(status IN ('Succeeded','Failed','Timeout'))` | 采集结果；成功不等于收敛 |
| `is_converged` | `INTEGER CHECK(is_converged IN (0,1))` | 全部规则是否满足；失败时为空 |
| `evidence_json` | `TEXT NOT NULL CHECK(json_valid(evidence_json) AND json_type(evidence_json) = 'object')` | 脱敏规则观测映射，含 rule_key、期望、实际与差异 |
| `error` | `TEXT` | 脱敏失败原因 |
| `started_at` | `INTEGER NOT NULL` | 开始时间 |
| `finished_at` | `INTEGER` | 完成时间 |
| `valid_until` | `INTEGER` | 试运行报告有效截止时间 |

#### `incidents`

`Drift` 事件必须关联基线、规则和真实探测记录。`Interactive` 事件保留初始问题，可无基线、规则和探测记录。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 故障 ID |
| `node_id` | `TEXT NOT NULL` | 目标节点 |
| `source` | `TEXT NOT NULL DEFAULT 'Drift' CHECK(source IN ('Drift','Interactive'))` | 事件来源；漂移去重仅适用于 Drift |
| `manifest_id` | `TEXT` | 关联真实基线；交互事件可空 |
| `rule_key` | `TEXT` | 漂移规则键；交互事件可空 |
| `initial_message` | `TEXT` | 脱敏人工输入，作为初始上下文 |
| `status` | `TEXT NOT NULL DEFAULT 'Open' CHECK(status IN ('Open','Diagnosing','PendingApproval','Executing','Escalated','Resolved'))` | 事件状态 |
| `version` | `INTEGER NOT NULL DEFAULT 1 CHECK(version > 0)` | 并发更新版本 |
| `drift_count` | `INTEGER NOT NULL DEFAULT 0 CHECK(drift_count >= 0)` | 漂移事件从 1 起计，未观测到漂移的交互事件为 0 |
| `latest_probe_id` | `TEXT REFERENCES probe_runs(id)` | 最新观测；交互事件尚无探测时可空 |
| `opened_at` | `INTEGER NOT NULL` | 首次发生时间 |
| `last_seen_at` | `INTEGER` | 最近漂移时间，漂移事件创建时写入首次观测时间，尚无漂移时为空 |
| `resolved_at` | `INTEGER` | 关闭时间 |
| `close_reason` | `TEXT` | 关闭原因 |

#### `diagnosis_sessions`

自动诊断和针对节点的交互排障同时关联事件与节点。只有无目标节点的集群只读查询允许两者同时为空。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 会话 ID |
| `incident_id` | `TEXT REFERENCES incidents(id)` | 新建或已有的故障事件 |
| `node_id` | `TEXT REFERENCES nodes(id)` | 关联事件所属节点 |
| `mode` | `TEXT NOT NULL CHECK(mode IN ('Automatic','Interactive'))` | 原始触发模式；驳回恢复原会话 |
| `initiated_by` | `TEXT REFERENCES users(id)` | 人工发起者，自动任务为空 |
| `status` | `TEXT NOT NULL CHECK(status IN ('Queued','Running','WaitingApproval','Completed','Cancelled','Failed'))` | 会话状态，含挂起等待审批 |
| `context_json` | `TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(context_json) AND json_type(context_json) = 'array')` | 按序保存脱敏的角色消息、工具调用 ID、参数与结果，用于恢复原会话 |
| `pending_tool_call_id` | `TEXT` | 等待审批的计划提交工具调用 ID |
| `constraints_text` | `TEXT` | 脱敏驳回约束或用户问题 |
| `root_cause` | `TEXT` | 脱敏根因摘要 |
| `turn_count` | `INTEGER NOT NULL DEFAULT 0 CHECK(turn_count >= 0)` | 当前规划周期轮数，驳回恢复重置为 0 |
| `max_turns` | `INTEGER NOT NULL CHECK(max_turns > 0)` | 启动时冻结轮数上限 |
| `created_at` | `INTEGER NOT NULL` | 创建时间 |
| `finished_at` | `INTEGER` | 结束时间 |

#### `diagnostic_steps`

每轮模型返回记录一个步骤。`tool_calls_json` 按调用顺序保存调用 ID、工具名、脱敏参数、状态、脱敏结果及逐命令审查判定。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 步骤 ID |
| `session_id` | `TEXT NOT NULL REFERENCES diagnosis_sessions(id)` | 所属会话 |
| `step_no` | `INTEGER NOT NULL CHECK(step_no > 0)` | 会话内序号 |
| `thought` | `TEXT` | 必要的诊断摘要 |
| `completion` | `TEXT` | 脱敏模型返回文本 |
| `tool_calls_json` | `TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(tool_calls_json) AND json_type(tool_calls_json) = 'array')` | 本轮工具调用及审查证据数组 |
| `redacted_observation` | `TEXT` | 本轮脱敏观测摘要 |
| `created_at` | `INTEGER NOT NULL` | 记录时间 |

#### `plans`

不可变版本化修复计划；审批只改状态与审批元数据。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 计划版本 ID |
| `incident_id` | `TEXT NOT NULL REFERENCES incidents(id)` | 关联故障 |
| `session_id` | `TEXT NOT NULL REFERENCES diagnosis_sessions(id)` | 同一故障事件的来源会话，微调后保留 |
| `version` | `INTEGER NOT NULL CHECK(version > 0)` | 同一事件内递增版本号 |
| `status` | `TEXT NOT NULL DEFAULT 'Pending' CHECK(status IN ('Pending','Approved','Rejected','Superseded'))` | 计划状态 |
| `root_cause` | `TEXT NOT NULL` | 脱敏根因 |
| `is_modified` | `INTEGER NOT NULL DEFAULT 0 CHECK(is_modified IN (0,1))` | 是否人工微调 |
| `replaced_by` | `TEXT UNIQUE REFERENCES plans(id)` | 替代后的新版 ID |
| `reviewed_by` | `TEXT REFERENCES users(id)` | 审批或驳回人 |
| `reviewed_at` | `INTEGER` | 处理时间 |
| `reject_request_id` | `TEXT UNIQUE` | 驳回请求幂等键，绑定本计划版本和驳回约束 |
| `reject_constraint` | `TEXT` | 驳回约束 |
| `created_at` | `INTEGER NOT NULL` | 创建时间 |

#### `plan_actions`

计划内不可变有序命令；凭据通过执行期引用注入。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `plan_id` | `TEXT NOT NULL REFERENCES plans(id)` | 计划 ID |
| `seq_no` | `INTEGER NOT NULL CHECK(seq_no > 0)` | 执行序号 |
| `description` | `TEXT NOT NULL` | 动作说明 |
| `command` | `TEXT NOT NULL` | 可执行命令模板，禁止嵌入明文凭据 |
| `risk_level` | `TEXT NOT NULL CHECK(risk_level IN ('READ_ONLY','MUTATING'))` | 审查后风险级别 |
| `review_evidence_json` | `TEXT NOT NULL CHECK(json_valid(review_evidence_json) AND json_type(review_evidence_json) = 'object')` | 适用安全检查证据、命令摘要 |
| `preconditions_json` | `TEXT NOT NULL CHECK(json_valid(preconditions_json) AND json_type(preconditions_json) = 'object')` | 本步骤预期前提，允许前序动作的预期变化 |

#### `executions`

每个获批版本至多一次执行；结果未知不重发。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 执行 ID |
| `plan_id` | `TEXT NOT NULL UNIQUE REFERENCES plans(id)` | 已批准计划 |
| `approval_request_id` | `TEXT NOT NULL UNIQUE` | 批准请求幂等键 |
| `phase` | `TEXT NOT NULL CHECK(phase IN ('Queued','PreChecking','Running','Verifying','PreCheckAborted','ExecutionAborted','PartialFailed','TimeoutUncertain','ManualReview','UncertainClosed','Completed','VerificationFailed','VerificationUncertain'))` | 执行阶段或终态 |
| `current_seq_no` | `INTEGER CHECK(current_seq_no > 0)` | 当前命令序号 |
| `fencing_token` | `INTEGER CHECK(fencing_token > 0)` | 本次抢占节点锁的递增令牌 |
| `precheck_probe_id` | `TEXT REFERENCES probe_runs(id)` | 预检证据，无基线时可空 |
| `verify_probe_id` | `TEXT REFERENCES probe_runs(id)` | 复检证据，无基线时为空 |
| `abort_reason` | `TEXT` | 中止原因，例如 QueueExpired / SelfHealed |
| `queue_deadline` | `INTEGER NOT NULL` | 排队截止时间 |
| `created_at` | `INTEGER NOT NULL` | 批准时间 |
| `finished_at` | `INTEGER` | 确定终态时间，未知状态为空 |

#### `action_results`

命令下发意图与逐步结果；意图必须先提交再 SSH。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `execution_id` | `TEXT NOT NULL` | 执行 ID |
| `plan_id` | `TEXT NOT NULL` | 用于复合外键绑定同一计划 |
| `seq_no` | `INTEGER NOT NULL` | 命令序号 |
| `status` | `TEXT NOT NULL CHECK(status IN ('DispatchIntent','Succeeded','Failed','Skipped','Uncertain'))` | 逐步状态 |
| `exit_code` | `INTEGER` | 退出码；未确认时为空 |
| `redacted_output` | `TEXT` | 脱敏回显 |
| `intent_at` | `INTEGER` | 下发意图时间，Skipped 可空 |
| `finished_at` | `INTEGER` | 确认完成时间 |

#### `outbox_tasks`

可靠工作队列，覆盖诊断、重规划、执行、蒸馏与调度恢复。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 任务 ID |
| `kind` | `TEXT NOT NULL CHECK(kind IN ('Diagnose','Replan','Execute','Distill','RegisterSchedule'))` | 任务类型 |
| `dedup_key` | `TEXT NOT NULL UNIQUE` | 业务幂等键，含类型和来源版本/请求 ID |
| `payload_json` | `TEXT NOT NULL CHECK(json_valid(payload_json) AND json_type(payload_json) = 'object')` | 任务引用参数，不存原始秘密 |
| `status` | `TEXT NOT NULL DEFAULT 'Pending' CHECK(status IN ('Pending','Claimed','Done','Failed'))` | 投递处理状态，`Done` 包括因人工接手或周期自愈而失效、无需再派发的任务 |
| `attempts` | `INTEGER NOT NULL DEFAULT 0 CHECK(attempts >= 0)` | 投递尝试次数，不代表 SSH 重试次数 |
| `available_at` | `INTEGER NOT NULL` | 下次可消费时间 |
| `lease_owner` | `TEXT` | 领取者实例 ID |
| `lease_until` | `INTEGER` | 领取租约截止时间 |
| `last_error` | `TEXT` | 脱敏失败原因 |
| `created_at` | `INTEGER NOT NULL` | 创建时间 |
| `updated_at` | `INTEGER NOT NULL` | 更新时间 |

#### `node_runtime`

节点持久化互斥与隔离；令牌永不重置。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `node_id` | `TEXT NOT NULL PRIMARY KEY REFERENCES nodes(id)` | 一节点一行 |
| `fencing_token` | `INTEGER NOT NULL DEFAULT 0 CHECK(fencing_token >= 0)` | 每次抢占递增 |
| `owner_task_id` | `TEXT REFERENCES outbox_tasks(id)` | 当前锁拥有者任务 |
| `lease_until` | `INTEGER` | 互斥租约截止时间 |
| `isolated_execution_id` | `TEXT REFERENCES executions(id)` | 结果未知的执行；非空阻止冲突任务，租约失效也不清除 |
| `isolation_reason` | `TEXT` | 隔离原因 |
| `updated_at` | `INTEGER NOT NULL` | 更新时间 |

#### `manual_reviews`

普通人工结案与执行隔离核查共用此表。普通结案的 `execution_id` 和 `remote_ended` 均为空，隔离核查时两者均必填。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 结案或核查记录 ID |
| `incident_id` | `TEXT NOT NULL REFERENCES incidents(id)` | 被修复或核查的故障事件 |
| `execution_id` | `TEXT REFERENCES executions(id)` | 造成节点隔离且属于该事件的执行 |
| `request_id` | `TEXT NOT NULL UNIQUE` | 人工提交的幂等请求键 |
| `request_incident_version` | `INTEGER NOT NULL CHECK(request_incident_version > 0)` | 提交时所审的事件版本 |
| `receipt_json` | `TEXT NOT NULL CHECK(json_valid(receipt_json) AND json_type(receipt_json) = 'object')` | 受理时的事件状态及版本，核查时还记录隔离状态与执行阶段，必要时附原请求摘要 |
| `reviewer_id` | `TEXT NOT NULL REFERENCES users(id)` | 提交核查或结案的操作人 |
| `remote_ended` | `INTEGER CHECK(remote_ended IN (0,1))` | 是否确认远端命令已结束或未启动，普通结案不适用 |
| `probe_id` | `TEXT REFERENCES probe_runs(id)` | 实际采用的探测快照，无基线或证据不足时可空 |
| `evidence` | `TEXT NOT NULL` | 脱敏核查结论与依据 |
| `repair_steps_json` | `TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(repair_steps_json) AND json_type(repair_steps_json) = 'array')` | 脱敏实际修复步骤；空数组表示没有修复动作，不能仅凭自愈触发蒸馏 |
| `created_at` | `INTEGER NOT NULL` | 提交时间 |

#### `memories`

待审草案与长期记忆共用一张状态表。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 记忆 ID |
| `source_incident_id` | `TEXT NOT NULL REFERENCES incidents(id)` | 来源故障 |
| `distillation_key` | `TEXT NOT NULL UNIQUE` | 来源修复标识，可靠投递去重 |
| `status` | `TEXT NOT NULL DEFAULT 'PendingReview' CHECK(status IN ('PendingReview','Active','Superseded','Archived','Discarded'))` | 生命周期；只检索 Active |
| `symptom_keywords_json` | `TEXT NOT NULL CHECK(json_valid(symptom_keywords_json) AND json_type(symptom_keywords_json) = 'array')` | 标准化关键词数组 |
| `root_cause` | `TEXT NOT NULL` | 脱敏根因摘要 |
| `remediation_steps_json` | `TEXT NOT NULL CHECK(json_valid(remediation_steps_json) AND json_type(remediation_steps_json) = 'array')` | 已验证修复步骤数组 |
| `scope_tags_json` | `TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(scope_tags_json) AND json_type(scope_tags_json) = 'array')` | 适用范围标签数组 |
| `decision` | `TEXT CHECK(decision IN ('Create','Reuse','Replace'))` | 人工入库动作，未确认时为空 |
| `target_memory_id` | `TEXT REFERENCES memories(id)` | `Reuse` 或 `Replace` 时指定的旧记忆，未确认或 `Create` 时为空 |
| `superseded_by` | `TEXT UNIQUE REFERENCES memories(id)` | 替代版本 ID |
| `is_modified` | `INTEGER NOT NULL DEFAULT 0 CHECK(is_modified IN (0,1))` | 关联的已验证修复计划是否经过人工微调，供记忆审阅时参考，不自动决定是否替代旧记忆。纯人工修复无关联计划时默认为 0 |
| `version` | `INTEGER NOT NULL DEFAULT 1 CHECK(version > 0)` | 审阅、编辑乐观锁 |
| `confirmed_by` | `TEXT REFERENCES users(id)` | 确认人 |
| `confirmed_at` | `INTEGER` | 确认时间 |
| `hit_count` | `INTEGER NOT NULL DEFAULT 0 CHECK(hit_count >= 0)` | 确认复用次数，搜索命中不递增 |
| `last_verified_at` | `INTEGER` | 最近验证时间 |
| `created_at` | `INTEGER NOT NULL` | 生成时间 |
| `updated_at` | `INTEGER NOT NULL` | 更新时间 |

#### `session_memories`

记录诊断实际检索命中的记忆及当时内容。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `session_id` | `TEXT NOT NULL REFERENCES diagnosis_sessions(id)` | 诊断会话 |
| `memory_id` | `TEXT NOT NULL REFERENCES memories(id)` | 命中记忆 |
| `memory_version` | `INTEGER NOT NULL CHECK(memory_version > 0)` | 命中时版本 |
| `snapshot_json` | `TEXT NOT NULL CHECK(json_valid(snapshot_json) AND json_type(snapshot_json) = 'object')` | 命中时脱敏内容，避免后续编辑改变证据 |
| `created_at` | `INTEGER NOT NULL` | 检索时间 |

#### `audit_logs`

只追加审计；拒绝应用 SQL 修改或删除既有记录。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 日志 ID |
| `actor_id` | `TEXT REFERENCES users(id)` | 操作者；系统或未认证请求为空 |
| `request_id` | `TEXT` | 关联请求 ID |
| `action_type` | `TEXT NOT NULL` | 动作，例如 Approve / Reject / DenyAccess |
| `target_type` | `TEXT NOT NULL` | 业务对象类型 |
| `target_id` | `TEXT` | 对象标识；多态引用由服务端校验 |
| `outcome` | `TEXT NOT NULL` | 成功、拒绝或失败结果 |
| `detail_json` | `TEXT NOT NULL CHECK(json_valid(detail_json) AND json_type(detail_json) = 'object')` | 脱敏审计详情 |
| `created_at` | `INTEGER NOT NULL` | 发生时间 |

#### `memory_references`

草案与多条历史记忆的引用关系。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `memory_id` | `TEXT NOT NULL REFERENCES memories(id)` | 所属记忆 ID |
| `referenced_memory_id` | `TEXT NOT NULL REFERENCES memories(id)` | 引用历史记忆 ID；引用不代表替代 |

### 3. 约束与事务边界

数据库保证外键、唯一性、枚举、数值范围和 JSON 顶层类型。服务端校验权限、状态迁移、版本、跨表归属及 JSON 内部结构。安全关键变更与审计同事务提交，条件更新失败时整笔回滚。

**幂等受理**

基线激活、计划批准与驳回、隔离核查、人工结案均在鉴权后先按 `request_id` 查询受理记录。同键异参时拒绝请求，同键同参时直接返回原回执，不重复执行业务操作。仅首次受理时校验状态、版本及有效期，将请求标识和受理结果与业务变更一并提交。

比对规范化后的客户端原始参数，排除服务端补全值。原回执优先按不可变字段和初始受理状态重建，查询激活进度时才读取当前 `schedule_status`。人工核查和结案用 `manual_reviews.receipt_json` 保留受理快照，业务列不足以还原提交参数时附原请求摘要。

**基线与调度**

- 创建时在同一事务写入基线与首版内容，提交前须满足当前版本指针的延迟外键。编辑只追加版本并更新指针，变更节点须新建基线。
- 激活时校验 `DryRun` 报告来自同一节点和当前基线草稿版本，采集完整成功且未过期。将基线置为 `Active`、调度置为 `Pending`，同时提交请求键、报告 ID 和 `RegisterSchedule` 任务。按基线 ID 与版本幂等注册，启动时核对实际调度。

**故障与会话**

- `ux_incidents_unresolved` 保证同一节点、基线、规则最多一条未关闭的 `Drift` 事件。重复漂移只更新计数、时间和同节点同基线的探测引用。周期自愈时关闭符合条件的事件，作废待审批计划，终止相关诊断，不蒸馏。`Executing` 及仍需异常核查的 `Escalated` 事件不得自动关闭。
- 人工接手时，在同一事务内按所审版本将事件置为 `Escalated`、撤销排队诊断，并通过 `audit_logs` 的 `actor_id`、`target_type`、`target_id` 和 `created_at` 记录接手人、事件与时间。
- 接手或周期自愈后，未领取的失效任务置为 `Done`，原因由事件状态和审计记录体现。已领取任务在执行前复核事件状态，失效即停止。发起重新诊断时须确认节点未隔离，按版本将符合条件的 `Escalated` 事件转为 `Open` 并登记 `Diagnose` 任务。
- 为避免跨节点查询混入单个故障的诊断轨迹，服务层在创建会话时确定 `node_id` 和 `incident_id`，后续不改绑。自动诊断与故障页对话沿用已有事件及所属节点。仅指定节点主动排障时新建 `Interactive` 事件并保存初始问题。
- 集群只读会话的两个标识始终为空，不创建事件、不执行 SSH、不提交修复计划。需要实时排查或修复时，选定节点或已有事件另建会话。

**计划与执行**

- 计划须属于来源会话关联的事件。同一事务保存 `Pending` 计划、动作及会话上下文，将事件置为 `PendingApproval`、会话挂起为 `WaitingApproval`。同一事件至多一个待审批版本。
- 微调、驳回和批准只接受版本匹配的 `Pending` 计划。微调时将旧版置为 `Superseded` 并在同一事务创建关联原会话的新版。
- 驳回时原子写入 `Rejected`、请求键、约束、审计及 `Replan` 任务，恢复原会话为 `Queued`。保留上下文及挂起调用的关联，`turn_count` 归零，`step_no` 在全会话内持续递增。
- Admin 批准前须确认节点有效、动作完整且审查通过。在同一事务中将计划置为 `Approved`、事件置为 `Executing`、原会话置为 `Completed`，创建唯一执行记录、`Execute` 任务和审计。
- 领取执行任务并取得节点锁时递增 `fencing_token`。每步先提交 `DispatchIntent` 再下发，SSH 在事务外执行。明确非零退出时原子记录 `PartialFailed`、事件 `Escalated`、剩余步骤 `Skipped` 和审计，由持锁者释放互斥锁，不隔离节点。
- 超时、断连、执行权丢失或重启后发现已下发命令结果未知时，停止后续步骤且禁止重发。事件置为 `Escalated`，持久化 `isolated_execution_id`，执行由 `TimeoutUncertain` 转入 `ManualReview`。租约到期不解除隔离。

**复检与人工处理**

| 阶段 | 有基线 | 无基线 |
| --- | --- | --- |
| 执行前预检 | 检查节点和基线前提，已自愈则中止执行并结案，不蒸馏 | 仅检查 SSH 连通性，`precheck_probe_id` 可空 |
| 全部命令退出码为 0 | 复检收敛时原子写入执行 `Completed`、事件 `Resolved` 和 `Distill` 任务。仍漂移记 `VerificationFailed`，采集失败记 `VerificationUncertain`，两种情况下事件均转为 `Escalated` | 跳过复检，`verify_probe_id` 为空。执行 `Completed`，事件 `Escalated`，待人工结案，不直接蒸馏 |
| 隔离核查通过 | 须有同节点、同基线的最新成功快照，已恢复则 `Resolved`，否则保持 `Escalated` | 无需快照，解除隔离后保持 `Escalated`，待人工结案 |
| 普通人工结案 | 凭同节点、同基线的有效快照或即时只读复检确认恢复 | 凭人工核查结论确认，无需快照 |

- **隔离核查**仅限 Admin 提交。事件版本须匹配，执行须处于 `ManualReview` 且为当前隔离来源。证据不足时只保存脱敏记录，保留隔离与原状态。确认远端命令已结束或未启动且满足上表条件后，在同一事务保存核查记录、将执行置为 `UncertainClosed`、按当前 `execution_id` 条件解除隔离、更新事件并写审计，不恢复原队列。
- **普通人工结案**由 Operator 或 Admin 对版本匹配、节点未隔离的 `Escalated` 事件提交。无需自动执行记录，已有 `PartialFailed`、`VerificationFailed` 或无基线 `Completed` 等结果时保留原执行状态。依据不足则拒绝且不写结案记录。确认恢复后在同一事务保存结案记录、将事件置为 `Resolved` 并写审计。
- 两类操作均在 `manual_reviews` 保存脱敏结论和实际修复步骤。仅当本次处理直接将事件置为 `Resolved` 且 `repair_steps_json` 非空、步骤已核实时，才在同一事务以 `manual:<review_id>` 为去重键登记一次 `Distill` 任务。

**记忆确认**

草案引用须可追溯到来源事件的会话检索记录，引用本身不改变旧记忆。确认时在同一事务校验 `PendingReview` 草案版本并执行所选操作。复用或替代还须校验所选目标仍为 `Active` 且版本匹配，目标无需属于引用列表。

- `Create`（默认）将草案置为 `Active`，保留旧记忆。
- `Reuse` 递增目标 `hit_count`，刷新 `last_verified_at`，将草案置为 `Discarded`。
- `Replace` 将草案置为 `Active`，旧记忆置为 `Superseded`，通过 `superseded_by` 指向新记忆。

直接丢弃草案只将其置为 `Discarded`，不修改任何既有记忆。

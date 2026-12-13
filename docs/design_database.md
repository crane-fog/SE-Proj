## 数据库设计

依据：Issue #38、SRS v1.3、概要设计与 ADR-01/03/04。SQLite 为唯一数据库，Goose 负责迁移，GORM 负责访问。交付不包含 HTTP 接口或服务端业务实现。

### 1. 整体结构与约定

21 张表按基础设施（用户、凭据、节点、基线与探测）、安全策略、故障诊断与修复执行、长期记忆、审计划分。用户/节点/基线 → 事件 → 会话/计划 → 执行/逐步结果构成证据链；Outbox 与节点运行态承载可靠调度及隔离；记忆关联来源事件和命中会话。

采用关系表保存身份、状态和引用，JSON 仅用于变长证据、规则、标签与任务参数。不采用一张通用 JSON 表，避免失去外键和业务唯一性；不把每个证据键拆表，控制课程项目规模。YAML 原文按版本保留，便于预检和试运行绑定准确内容。

- 所有 ID 为应用生成的 UUID 字符串；时间为 UTC Unix 毫秒 INTEGER，API 序列化格式需与接口成员确认。表中的时间不自动更新，由服务端在同一事务写入。
- 字段 SQL 定义中的 NOT NULL 表示必填；其余可为空，NULL 表示未发生/未知，不以空字符串冒充关联 ID。布尔为 0/1。
- SQLite 最低 3.38，需 JSON 函数。每条连接启用 `foreign_keys=ON`、`busy_timeout=5000`；启动时在事务外设置 WAL。在线备份不得仅复制主数据库文件，须采用 SQLite 一致性备份或停写后完整保存主库与 WAL。Goose 默认事务执行 Up/Down；禁止 GORM AutoMigrate 覆盖本迁移。
- 外键默认 NO ACTION，不级联删除历史证据；账号停用、节点移除、基线删除采用逻辑状态。凭据轮换原地替换密文，删除须确认无引用。生产禁止直接运行破坏性的 Down。
- 启动时由应用生成管理员密码哈希与密钥，不在迁移中写默认密码、API Key 或主密钥。节点凭据须为 SSH 类型，模型凭据须为 LLM 类型，由服务端验证。
- 命令模板禁止内嵌明文秘密；输出、快照、错误、审计及记忆落盘前必须脱敏。审计触发器防普通 UPDATE/DELETE，不声称防有数据库文件权限的宿主机管理员篡改；文件权限与备份由部署层保障。

### 2. 表与字段

SQL 定义同时给出类型、默认值与单字段约束；表级外键、组合唯一约束详见迁移。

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

受管节点；移除采用软删除。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 节点 ID |
| `name` | `TEXT NOT NULL` | 显示名称 |
| `host` | `TEXT NOT NULL` | 主机名或地址 |
| `port` | `INTEGER NOT NULL DEFAULT 22 CHECK(port BETWEEN 1 AND 65535)` | SSH 端口 |
| `ssh_user` | `TEXT NOT NULL` | SSH 用户 |
| `credential_id` | `TEXT NOT NULL REFERENCES credentials(id)` | SSH 加密凭据 |
| `host_key_fingerprint` | `TEXT NOT NULL` | 注册时确认的 SSH 主机密钥指纹 |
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
| `max_turns` | `INTEGER NOT NULL DEFAULT 8 CHECK(max_turns > 0)` | 单会话轮数上限，对齐 HLD 引用的 SRS UC-11 |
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

逻辑故障事件；复检失败进入 Escalated。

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
| `drift_count` | `INTEGER NOT NULL DEFAULT 1 CHECK(drift_count > 0)` | 累计漂移观测次数 |
| `latest_probe_id` | `TEXT REFERENCES probe_runs(id)` | 最新观测；交互事件尚无探测时可空 |
| `opened_at` | `INTEGER NOT NULL` | 首次发生时间 |
| `last_seen_at` | `INTEGER NOT NULL` | 最近漂移时间 |
| `resolved_at` | `INTEGER` | 关闭时间 |
| `close_reason` | `TEXT` | 关闭原因 |

#### `diagnosis_sessions`

自主诊断、驳回重规划和交互对话。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 会话 ID |
| `incident_id` | `TEXT NOT NULL REFERENCES incidents(id)` | 必填关联事件；人工对话也创建事件 |
| `node_id` | `TEXT NOT NULL REFERENCES nodes(id)` | 目标节点 |
| `mode` | `TEXT NOT NULL CHECK(mode IN ('Automatic','Interactive'))` | 原始触发模式；驳回恢复原会话 |
| `initiated_by` | `TEXT REFERENCES users(id)` | 人工发起者，自动任务为空 |
| `status` | `TEXT NOT NULL CHECK(status IN ('Queued','Running','WaitingApproval','Completed','Cancelled','Failed'))` | 会话状态，含挂起等待审批 |
| `context_json` | `TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(context_json) AND json_type(context_json) = 'array')` | 可恢复的脱敏有序会话上下文 |
| `pending_tool_call_id` | `TEXT` | 等待审批的计划提交工具调用 ID |
| `constraints_text` | `TEXT` | 脱敏驳回约束或用户问题 |
| `root_cause` | `TEXT` | 脱敏根因摘要 |
| `turn_count` | `INTEGER NOT NULL DEFAULT 0 CHECK(turn_count >= 0)` | 当前规划周期轮数，驳回恢复重置为 0 |
| `max_turns` | `INTEGER NOT NULL CHECK(max_turns > 0)` | 启动时冻结轮数上限 |
| `created_at` | `INTEGER NOT NULL` | 创建时间 |
| `finished_at` | `INTEGER` | 结束时间 |

#### `diagnostic_steps`

脱敏诊断轨迹与安全审查证据。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 步骤 ID |
| `session_id` | `TEXT NOT NULL REFERENCES diagnosis_sessions(id)` | 所属会话 |
| `step_no` | `INTEGER NOT NULL CHECK(step_no > 0)` | 会话内序号 |
| `thought` | `TEXT` | 必要的诊断摘要 |
| `completion` | `TEXT` | 脱敏模型返回文本 |
| `tool_calls_json` | `TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(tool_calls_json) AND json_type(tool_calls_json) = 'array')` | 本轮有序工具调用与逐命令审查结果数组 |
| `redacted_observation` | `TEXT` | 本轮脱敏观测摘要 |
| `created_at` | `INTEGER NOT NULL` | 记录时间 |

#### `plans`

不可变版本化修复计划；审批只改状态与审批元数据。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 计划版本 ID |
| `incident_id` | `TEXT NOT NULL REFERENCES incidents(id)` | 关联故障 |
| `session_id` | `TEXT REFERENCES diagnosis_sessions(id)` | 来源会话 |
| `version` | `INTEGER NOT NULL CHECK(version > 0)` | 同一事件内递增版本号 |
| `status` | `TEXT NOT NULL DEFAULT 'Pending' CHECK(status IN ('Pending','Approved','Rejected','Superseded'))` | 计划状态 |
| `root_cause` | `TEXT NOT NULL` | 脱敏根因 |
| `is_modified` | `INTEGER NOT NULL DEFAULT 0 CHECK(is_modified IN (0,1))` | 是否人工微调 |
| `replaced_by` | `TEXT UNIQUE REFERENCES plans(id)` | 替代后的新版 ID |
| `reviewed_by` | `TEXT REFERENCES users(id)` | 审批或驳回人 |
| `reviewed_at` | `INTEGER` | 处理时间 |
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
| `id` | `TEXT NOT NULL PRIMARY KEY` | executionId |
| `plan_id` | `TEXT NOT NULL UNIQUE REFERENCES plans(id)` | 已批准计划 |
| `approval_request_id` | `TEXT NOT NULL UNIQUE` | 批准请求幂等键 |
| `phase` | `TEXT NOT NULL CHECK(phase IN ('Queued','PreChecking','Running','Verifying','PreCheckAborted','ExecutionAborted','PartialFailed','TimeoutUncertain','ManualReview','UncertainClosed','Completed','VerificationFailed','VerificationUncertain'))` | 执行阶段或终态 |
| `current_seq_no` | `INTEGER CHECK(current_seq_no > 0)` | 当前命令序号 |
| `fencing_token` | `INTEGER CHECK(fencing_token > 0)` | 本次抢占节点锁的递增令牌 |
| `precheck_probe_id` | `TEXT REFERENCES probe_runs(id)` | 预检证据 |
| `verify_probe_id` | `TEXT REFERENCES probe_runs(id)` | 复检证据 |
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
| `status` | `TEXT NOT NULL DEFAULT 'Pending' CHECK(status IN ('Pending','Claimed','Done','Failed'))` | 投递处理状态 |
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

人工修复及失败/不确定执行的核查证据；LLM 降级等没有自动执行记录的事件也可记录。

| 字段 | 类型及约束 | 说明 |
| --- | --- | --- |
| `id` | `TEXT NOT NULL PRIMARY KEY` | 核查 ID |
| `incident_id` | `TEXT NOT NULL REFERENCES incidents(id)` | 被修复或核查的故障事件 |
| `execution_id` | `TEXT REFERENCES executions(id)` | 被核查执行；纯人工修复为空，非空时必须属于同一事件 |
| `request_id` | `TEXT NOT NULL UNIQUE` | 人工提交的幂等请求键 |
| `reviewer_id` | `TEXT NOT NULL REFERENCES users(id)` | 核查管理员 |
| `remote_ended` | `INTEGER NOT NULL CHECK(remote_ended IN (0,1))` | 是否确认远端结束或未启动 |
| `probe_id` | `TEXT REFERENCES probe_runs(id)` | 最新有效快照 |
| `evidence` | `TEXT NOT NULL` | 脱敏核查依据及实际动作 |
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
| `decision` | `TEXT CHECK(decision IN ('Add','Reuse','Supersede'))` | 人工入库动作；未确认时为空 |
| `target_memory_id` | `TEXT REFERENCES memories(id)` | 人工指定复用/替代的旧记忆；Add 时为空 |
| `superseded_by` | `TEXT UNIQUE REFERENCES memories(id)` | 替代版本 ID |
| `is_modified` | `INTEGER NOT NULL DEFAULT 0 CHECK(is_modified IN (0,1))` | 相对旧经验是否修改；服务端根据已验证修复维护 |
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

数据库负责外键、枚举、JSON 顶层类型、非负值和唯一性；权限、合法状态迁移、不可变内容、跨表业务一致性由服务端事务保证。JSON 内部 Schema 仍须应用验证。本迁移不把业务状态机硬编码成触发器。

1. **基线创建与激活**：同一事务插入 manifests 和 manifest_versions；循环引用是延迟外键，提交前两行必须齐全。编辑时追加版本，禁止更新旧内容；修改目标节点应新建基线。激活校验权限、当前版本、完整成功的 DryRun、目标和有效期，原子写 Active、激活幂等键及 RegisterSchedule Outbox。后台按基线 ID/版本幂等注册并更新 schedule_status；进程启动重新核对实际调度，不能仅依赖 Ready。
2. **故障去重与恢复**：`ux_incidents_unresolved` 保证同节点/基线/规则最多一条未关闭事件。并发插入冲突后读取原事件并更新观测。probe 必须属于相同节点/基线。周期恢复仅关闭允许自愈的事件，作废 Pending 计划、取消诊断/排队任务；Executing 以及仍需异常核查的 Escalated 不得自动关闭。
3. **驳回与微调**：条件更新有效 Pending 版本。驳回、约束、审计和 Replan Outbox 同事务提交，任务引用原 session_id 和 pending_tool_call_id，不新建会话；将约束写为 propose_remediation_plan 的工具结果，恢复同一 context_json，turn_count 重置为 0，状态变为 Queued。diagnostic_steps.step_no 是全会话单调序号，不随重置归零。微调通过适用审查后原子替代计划，仍关联原会话。提交计划先逐条静态检查所有动作，保留全量判定，全部通过才挂起会话为 WaitingApproval；挂起释放运行名额和节点锁。
4. **批准**：服务端重新验证 Admin 权限、目标节点有效、计划 Pending 且版本匹配、动作完整及适用审查通过；同一事务将计划 Approved、事件 Executing，原诊断会话 Completed 并记录工具完成结果，创建唯一 execution、Execute Outbox 和审计。重复 approval_request_id 返回原结果，但须核对原请求目标/参数相同。禁止根据客户端传入的命令直接执行。SQL 外键不替代上述权限与状态检查。
5. **执行与隔离**：按最新 HLD §3.2（2026-12-12 已确认优先于 §6.2 残留旧句）执行。短事务领取 Outbox、节点锁并递增 fencing_token，SSH 在事务外执行。逐步先写 DispatchIntent，再校验执行权及前提后下发；重启发现未知结果不得重发。明确非零退出码时原子保存 PartialFailed、Escalated、后续 Skipped 和审计，并仅由拥有者释放节点锁，不设置隔离；节点可接受后续任务。超时/断连/执行权丢失导致结果未知时持久化 isolated_execution_id，租约到期不得解除。未知执行只能通过人工核查解除隔离。数据库令牌不能单独提供纯 SSH 远端 exactly-once 保证。
6. **复检与人工核查**：全部命令成功且复检收敛才 Completed/Resolved，并原子写 Distill Outbox；有效观测仍漂移为 VerificationFailed/Escalated；采集失败为 VerificationUncertain/Escalated。用户主动重新诊断时用状态/版本条件将 Escalated 转 Open 并写 Diagnose 任务，隔离未解除时拒绝该操作。Admin 核查远端结束或未启动且有最新有效同节点快照（关联基线时还须匹配该基线）后，同事务保存 manual_reviews、按快照决定事件状态、条件清除本执行的隔离并写审计；未知执行置 UncertainClosed，明确失败执行保留 PartialFailed，不能抹掉失败结果或恢复原队列。

   **无自动执行的人工修复**：LLM 降级等事件直接以 incident_id 保存 manual_reviews，execution_id 留空，不伪造计划/执行。服务端验证权限、事件版本、同节点的成功最新快照（关联基线时还须匹配该基线），以及非空 execution_id 的事件归属。尚未确认远端结束或快照不足时只留证据，不关闭事件/解除隔离。确认恢复时，核查记录、事件 Resolved、审计及（有已验证修复步骤时）Distill Outbox 同事务提交；蒸馏幂等键使用 `manual:<review_id>`，任务载荷包含核查 ID，读取实际步骤与证据。重复 request_id 返回原结果并核对参数，事件条件更新防止重复关闭；无修复动作的自愈不蒸馏。人工修复不能绕过该节点其他执行的隔离，需核查对应执行后才能解除。
7. **记忆人工决策**：草案通过 memory_references 引用多条历史记忆，引用必须能追溯到来源事件的会话检索记录；引用不改变旧记忆。确认请求显式提交 decision：Add（默认）使草案 Active 并与旧记录共存；Reuse 指定 Active target_memory_id，原子递增其 hit_count、刷新 last_verified_at 并将草案 Discarded；Supersede 显式指定 Active 目标，原子将草案 Active、旧记录 Superseded 并绑定 superseded_by。校验草案 PendingReview/版本和所选目标版本，任何条件更新失败整笔回滚。is_modified 仅为提示，不决定覆盖；目标无需等于某一引用。丢弃不改变既有记忆。search_memory 在循环内按需调用，参数化匹配症状关键词和 scope_tags，仅查 Active，不强制启动前检索。
8. **审计与删除**：安全关键修改与审计同事务。保留账号/节点/事件历史，不物理清理有引用数据；未来如需保留期清理，应另行设计迁移和归档策略。审计只追加触发器不涵盖外部文件篡改。


#### v1.3 会话与交互事件约定

交互式排障先创建 source=Interactive 事件，保留 initial_message，manifest_id/rule_key/latest_probe_id 可空，不伪造漂移快照；source=Drift 必须有真实基线、规则和探测引用，部分唯一索引只对漂移事件去重。所有会话必须关联事件。交互事件若暂无基线，验证依据和人工确认结果保存在同节点 Manual 快照的证据及人工核查记录中；需要结构化基线复检时先关联真实基线。

context_json 保存脱敏、有序的角色消息、tool_call_id、参数与工具结果；pending_tool_call_id 绑定挂起的计划提交调用。每个 diagnostic_steps 对应一轮 LLM 返回，tool_calls_json 是按序数组，每项包含调用 ID、工具名、脱敏参数、状态、脱敏结果及逐命令安全判定列表；允许一轮多次 search_memory/exec_readonly_shell 调用，服务端验证内部结构和唯一调用 ID。thought 只记录必要诊断摘要，不要求存储模型隐藏思维。原会话挂起/恢复必须与计划、事件和 Outbox 同事务持久化，防止重启丢失上下文。

API 新增协同：交互创建事件允许无基线；会话展示 WaitingApproval；驳回返回原 session_id；轨迹按轮返回 tool_calls 数组；记忆草案返回 referenced_memory_ids，确认提交 decision、可选 target_memory_id/目标版本，不能根据 is_modified 自动替代。

### 4. 与前后端 API 成员的协同清单

接口文件目前为模板；以下是数据库侧提案，需 API 成员对齐，不代表已修改接口契约。

| 协同事项 | 数据库侧约定 / API 所需信息 |
| --- | --- |
| 状态枚举 | 事件 `PendingApproval`、记忆 `PendingReview` 使用无空格值；计划 status 与 execution.phase 分开返回。复检失败为 `VerificationFailed` + `Escalated`，重新诊断为显式操作。 |
| 版本冲突 | 计划提交带 plan_id/version；基线激活带 manifest_id/version 与试运行引用；记忆编辑/确认带草案 version 与审阅旧记忆 version。条件失败映射业务冲突，具体 code 由 API 设计确定。 |
| 幂等请求 | 批准、基线激活和驳回重规划传稳定 request_id；重试复用同一键，同键不同参数拒绝。审批返回 execution_id，后台执行不阻塞请求。 |
| 字段命名与时间 | DB 使用 snake_case、UUID 字符串与 UTC 毫秒；API 可以映射 camelCase/RFC3339，但需统一映射，勿直接暴露 GORM 模型。 |
| 凭据与节点 | 凭据接口只收写入秘密，不回传 ciphertext/password_hash；节点注册需校验/确认 SSH 主机指纹。凭据删除、节点移除必须与历史保留约定一致。 |
| 查询与操作 | 返回逐步执行结果、复检差异和人工核查证据；展示队列阶段/调度待注册/节点隔离状态。解除隔离需 Admin、远端结束证据和最新快照，不能提供无条件解锁接口。 |
| 人工修复与失败隔离 | 人工修复提交 incident_id、可选 execution_id、request_id、事件版本、实际步骤与快照引用。非零退出码释放锁，结果未知才展示隔离并经人工核查解除。 |
| YAML 与 JSON | 基线以版本化 YAML 文本入库，表单转换由服务层负责；关键词、步骤、规则等 JSON 在接口中为结构化数组/对象，不要求前端传 JSON 字符串。 |

上游模型已统一复检失败为 VerificationFailed/Escalated，并修正自愈和安全门分支。待 HLD 成员同步的残留项：§6.2 仍称所有变更失败都锁定，与最新 §3.2 冲突；本设计按已确认的 §3.2 处理。

### 5. 验证与实施范围

历史验证使用标准库 SQLite 覆盖初始化、带数据 Down/Up、事件去重与再次发生、计划/执行唯一性、结果复合外键、状态/JSON 约束、审计只追加和记忆确认幂等事务示例。维护者已在提交 `ccb9acd` 中移除 `tests/database` 测试文件，当前交付不包含该测试套件；历史验证记录不代表当前提交的测试结果，也不代表服务层状态机已实现。

迁移使用 Goose Up/Down 与 StatementBegin/StatementEnd 注解包装触发器，参见 [Goose 官方 SQL 注解说明](https://pressly.github.io/goose/documentation/annotations/)。当前环境无 Go/Goose，未运行真实 Go 驱动集成；后端接入时需用选定 SQLite 驱动执行一次 Goose Up/Down/Up，并验证每连接外键与 JSON 支持。

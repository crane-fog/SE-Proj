-- +goose Up
-- Requires SQLite >= 3.38 with JSON. Set foreign_keys=ON, busy_timeout=5000 and recursive_triggers=ON on every connection.
-- Goose runs this migration in a transaction; do not use GORM AutoMigrate to replace it.

-- 用户与角色；停用保留历史关联
CREATE TABLE users (
    id TEXT NOT NULL PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL CHECK(role IN ('Admin','Operator','Viewer')),
    status TEXT NOT NULL DEFAULT 'Active' CHECK(status IN ('Active','Disabled')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

-- 统一加密凭据；主密钥不进入数据库
CREATE TABLE credentials (
    id TEXT NOT NULL PRIMARY KEY,
    kind TEXT NOT NULL CHECK(kind IN ('SSH','LLM')),
    ciphertext BLOB NOT NULL,
    key_version INTEGER NOT NULL CHECK(key_version > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

-- 受管节点；移除采用软删除
CREATE TABLE nodes (
    id TEXT NOT NULL PRIMARY KEY,
    name TEXT NOT NULL,
    host TEXT NOT NULL,
    port INTEGER NOT NULL DEFAULT 22 CHECK(port BETWEEN 1 AND 65535),
    ssh_user TEXT NOT NULL,
    credential_id TEXT NOT NULL REFERENCES credentials(id),
    host_key_fingerprint TEXT NOT NULL,
    host_key_mismatch INTEGER NOT NULL DEFAULT 0 CHECK(host_key_mismatch IN (0,1)),
    health_status TEXT NOT NULL DEFAULT 'Unknown' CHECK(health_status IN ('Unknown','Online','Offline')),
    consecutive_failures INTEGER NOT NULL DEFAULT 0 CHECK(consecutive_failures >= 0),
    last_probe_at INTEGER,
    backoff_until INTEGER,
    removed_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

-- 单例模型与安全策略配置
CREATE TABLE llm_policies (
    id INTEGER NOT NULL PRIMARY KEY CHECK(id = 1),
    endpoint_url TEXT NOT NULL,
    credential_id TEXT NOT NULL REFERENCES credentials(id),
    diagnosis_model TEXT NOT NULL,
    reviewer_model TEXT NOT NULL,
    max_turns INTEGER NOT NULL DEFAULT 8 CHECK(max_turns > 0),
    max_concurrent_diag INTEGER NOT NULL DEFAULT 3 CHECK(max_concurrent_diag > 0),
    ssh_timeout_sec INTEGER NOT NULL DEFAULT 30 CHECK(ssh_timeout_sec > 0),
    max_output_bytes INTEGER NOT NULL DEFAULT 65536 CHECK(max_output_bytes > 0),
    redaction_rules_json TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(redaction_rules_json) AND json_type(redaction_rules_json) = 'array'),
    version INTEGER NOT NULL DEFAULT 1 CHECK(version > 0),
    updated_by TEXT NOT NULL REFERENCES users(id),
    updated_at INTEGER NOT NULL
);

-- 基线稳定身份与当前版本指针
CREATE TABLE manifests (
    id TEXT NOT NULL PRIMARY KEY,
    node_id TEXT NOT NULL REFERENCES nodes(id),
    name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'Draft' CHECK(status IN ('Draft','Active','Suspended','Deleted')),
    current_version INTEGER NOT NULL CHECK(current_version > 0),
    schedule_status TEXT NOT NULL DEFAULT 'Pending' CHECK(schedule_status IN ('Pending','Ready','Failed','Stopped')),
    schedule_error TEXT,
    activation_request_id TEXT UNIQUE,
    activation_probe_id TEXT REFERENCES probe_runs(id),
    created_by TEXT NOT NULL REFERENCES users(id),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL ,
    UNIQUE(id, node_id),
    FOREIGN KEY(id, current_version) REFERENCES manifest_versions(manifest_id, version) DEFERRABLE INITIALLY DEFERRED
);

-- 不可变基线内容快照；试运行证据按版本绑定
CREATE TABLE manifest_versions (
    manifest_id TEXT NOT NULL REFERENCES manifests(id),
    version INTEGER NOT NULL CHECK(version > 0),
    yaml_content TEXT NOT NULL,
    ops_intent TEXT NOT NULL DEFAULT '',
    interval_sec INTEGER NOT NULL CHECK(interval_sec > 0),
    created_by TEXT NOT NULL REFERENCES users(id),
    created_at INTEGER NOT NULL ,
    PRIMARY KEY(manifest_id, version)
);

-- 一次完整探测，失败与有效漂移分开存储
CREATE TABLE probe_runs (
    id TEXT NOT NULL PRIMARY KEY,
    manifest_id TEXT,
    manifest_version INTEGER,
    node_id TEXT NOT NULL,
    purpose TEXT NOT NULL CHECK(purpose IN ('DryRun','Periodic','PreCheck','Verify','Manual')),
    status TEXT NOT NULL CHECK(status IN ('Succeeded','Failed','Timeout')),
    is_converged INTEGER CHECK(is_converged IN (0,1)),
    evidence_json TEXT NOT NULL CHECK(json_valid(evidence_json) AND json_type(evidence_json) = 'object'),
    error TEXT,
    started_at INTEGER NOT NULL,
    finished_at INTEGER,
    valid_until INTEGER ,
    FOREIGN KEY(manifest_id, manifest_version) REFERENCES manifest_versions(manifest_id, version),
    FOREIGN KEY(manifest_id, node_id) REFERENCES manifests(id, node_id),
    FOREIGN KEY(node_id) REFERENCES nodes(id),
    CHECK((manifest_id IS NOT NULL AND manifest_version IS NOT NULL) OR (purpose = 'Manual' AND manifest_id IS NULL AND manifest_version IS NULL)),
    CHECK((status = 'Succeeded' AND is_converged IS NOT NULL) OR (status <> 'Succeeded' AND is_converged IS NULL))
);

-- 逻辑故障事件；复检失败进入 Escalated
CREATE TABLE incidents (
    id TEXT NOT NULL PRIMARY KEY,
    node_id TEXT NOT NULL,
    source TEXT NOT NULL DEFAULT 'Drift' CHECK(source IN ('Drift','Interactive')),
    manifest_id TEXT,
    rule_key TEXT,
    initial_message TEXT,
    status TEXT NOT NULL DEFAULT 'Open' CHECK(status IN ('Open','Diagnosing','PendingApproval','Executing','Escalated','Resolved')),
    version INTEGER NOT NULL DEFAULT 1 CHECK(version > 0),
    drift_count INTEGER NOT NULL DEFAULT 0 CHECK(drift_count >= 0),
    latest_probe_id TEXT REFERENCES probe_runs(id),
    opened_at INTEGER NOT NULL,
    last_seen_at INTEGER,
    resolved_at INTEGER,
    close_reason TEXT ,
    FOREIGN KEY(manifest_id, node_id) REFERENCES manifests(id, node_id),
    FOREIGN KEY(node_id) REFERENCES nodes(id),
    CHECK((source = 'Drift' AND manifest_id IS NOT NULL AND rule_key IS NOT NULL
           AND latest_probe_id IS NOT NULL AND drift_count > 0 AND last_seen_at IS NOT NULL)
          OR (source = 'Interactive' AND initial_message IS NOT NULL)),
    CHECK((status = 'Resolved' AND resolved_at IS NOT NULL) OR (status <> 'Resolved' AND resolved_at IS NULL))
);

-- 自主诊断、驳回重规划和交互对话
CREATE TABLE diagnosis_sessions (
    id TEXT NOT NULL PRIMARY KEY,
    incident_id TEXT REFERENCES incidents(id),
    node_id TEXT REFERENCES nodes(id),
    mode TEXT NOT NULL CHECK(mode IN ('Automatic','Interactive')),
    initiated_by TEXT REFERENCES users(id),
    status TEXT NOT NULL CHECK(status IN ('Queued','Running','WaitingApproval','Completed','Cancelled','Failed')),
    context_json TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(context_json) AND json_type(context_json) = 'array'),
    pending_tool_call_id TEXT,
    constraints_text TEXT,
    root_cause TEXT,
    turn_count INTEGER NOT NULL DEFAULT 0 CHECK(turn_count >= 0),
    max_turns INTEGER NOT NULL CHECK(max_turns > 0),
    created_at INTEGER NOT NULL,
    finished_at INTEGER,
    CHECK((incident_id IS NOT NULL AND node_id IS NOT NULL)
          OR (mode = 'Interactive' AND incident_id IS NULL AND node_id IS NULL))
);

-- 脱敏诊断轨迹与安全审查证据
CREATE TABLE diagnostic_steps (
    id TEXT NOT NULL PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES diagnosis_sessions(id),
    step_no INTEGER NOT NULL CHECK(step_no > 0),
    thought TEXT,
    completion TEXT,
    tool_calls_json TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(tool_calls_json) AND json_type(tool_calls_json) = 'array'),
    redacted_observation TEXT,
    created_at INTEGER NOT NULL ,
    UNIQUE(session_id, step_no)
);

-- 不可变版本化修复计划；审批只改状态与审批元数据
CREATE TABLE plans (
    id TEXT NOT NULL PRIMARY KEY,
    incident_id TEXT NOT NULL REFERENCES incidents(id),
    session_id TEXT NOT NULL REFERENCES diagnosis_sessions(id),
    version INTEGER NOT NULL CHECK(version > 0),
    status TEXT NOT NULL DEFAULT 'Pending' CHECK(status IN ('Pending','Approved','Rejected','Superseded')),
    root_cause TEXT NOT NULL,
    is_modified INTEGER NOT NULL DEFAULT 0 CHECK(is_modified IN (0,1)),
    replaced_by TEXT UNIQUE REFERENCES plans(id),
    reviewed_by TEXT REFERENCES users(id),
    reviewed_at INTEGER,
    reject_request_id TEXT UNIQUE,
    reject_constraint TEXT,
    created_at INTEGER NOT NULL ,
    UNIQUE(incident_id, version),
    CHECK(replaced_by IS NULL OR replaced_by <> id)
);

-- 计划内不可变有序命令；凭据通过执行期引用注入
CREATE TABLE plan_actions (
    plan_id TEXT NOT NULL REFERENCES plans(id),
    seq_no INTEGER NOT NULL CHECK(seq_no > 0),
    description TEXT NOT NULL,
    command TEXT NOT NULL,
    risk_level TEXT NOT NULL CHECK(risk_level IN ('READ_ONLY','MUTATING')),
    review_evidence_json TEXT NOT NULL CHECK(json_valid(review_evidence_json) AND json_type(review_evidence_json) = 'object'),
    preconditions_json TEXT NOT NULL CHECK(json_valid(preconditions_json) AND json_type(preconditions_json) = 'object') ,
    PRIMARY KEY(plan_id, seq_no)
);

-- 每个获批版本至多一次执行；结果未知不重发
CREATE TABLE executions (
    id TEXT NOT NULL PRIMARY KEY,
    plan_id TEXT NOT NULL UNIQUE REFERENCES plans(id),
    approval_request_id TEXT NOT NULL UNIQUE,
    phase TEXT NOT NULL CHECK(phase IN ('Queued','PreChecking','Running','Verifying','PreCheckAborted','ExecutionAborted','PartialFailed','TimeoutUncertain','ManualReview','UncertainClosed','Completed','VerificationFailed','VerificationUncertain')),
    current_seq_no INTEGER CHECK(current_seq_no > 0),
    fencing_token INTEGER CHECK(fencing_token > 0),
    precheck_probe_id TEXT REFERENCES probe_runs(id),
    verify_probe_id TEXT REFERENCES probe_runs(id),
    abort_reason TEXT,
    queue_deadline INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    finished_at INTEGER ,
    UNIQUE(id, plan_id)
);

-- 命令下发意图与逐步结果；意图必须先提交再 SSH
CREATE TABLE action_results (
    execution_id TEXT NOT NULL,
    plan_id TEXT NOT NULL,
    seq_no INTEGER NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('DispatchIntent','Succeeded','Failed','Skipped','Uncertain')),
    exit_code INTEGER,
    redacted_output TEXT,
    intent_at INTEGER,
    finished_at INTEGER ,
    PRIMARY KEY(execution_id, seq_no),
    FOREIGN KEY(execution_id, plan_id) REFERENCES executions(id, plan_id),
    FOREIGN KEY(plan_id, seq_no) REFERENCES plan_actions(plan_id, seq_no),
    CHECK((status = 'Succeeded' AND exit_code IS NOT NULL AND exit_code = 0) OR (status = 'Failed' AND exit_code IS NOT NULL AND exit_code <> 0) OR (status IN ('DispatchIntent','Skipped','Uncertain') AND exit_code IS NULL))
);

-- 可靠工作队列，覆盖诊断、重规划、执行、蒸馏与调度恢复
CREATE TABLE outbox_tasks (
    id TEXT NOT NULL PRIMARY KEY,
    kind TEXT NOT NULL CHECK(kind IN ('Diagnose','Replan','Execute','Distill','RegisterSchedule')),
    dedup_key TEXT NOT NULL UNIQUE,
    payload_json TEXT NOT NULL CHECK(json_valid(payload_json) AND json_type(payload_json) = 'object'),
    status TEXT NOT NULL DEFAULT 'Pending' CHECK(status IN ('Pending','Claimed','Done','Failed')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK(attempts >= 0),
    available_at INTEGER NOT NULL,
    lease_owner TEXT,
    lease_until INTEGER,
    last_error TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

-- 节点持久化互斥与隔离；令牌永不重置
CREATE TABLE node_runtime (
    node_id TEXT NOT NULL PRIMARY KEY REFERENCES nodes(id),
    fencing_token INTEGER NOT NULL DEFAULT 0 CHECK(fencing_token >= 0),
    owner_task_id TEXT REFERENCES outbox_tasks(id),
    lease_until INTEGER,
    isolated_execution_id TEXT REFERENCES executions(id),
    isolation_reason TEXT,
    updated_at INTEGER NOT NULL
);

-- 普通人工结案与执行隔离核查；仅隔离核查关联执行
CREATE TABLE manual_reviews (
    id TEXT NOT NULL PRIMARY KEY,
    incident_id TEXT NOT NULL REFERENCES incidents(id),
    execution_id TEXT REFERENCES executions(id),
    request_id TEXT NOT NULL UNIQUE,
    request_incident_version INTEGER NOT NULL CHECK(request_incident_version > 0),
    receipt_json TEXT NOT NULL CHECK(json_valid(receipt_json) AND json_type(receipt_json) = 'object'),
    reviewer_id TEXT NOT NULL REFERENCES users(id),
    remote_ended INTEGER CHECK(remote_ended IN (0,1)),
    probe_id TEXT REFERENCES probe_runs(id),
    evidence TEXT NOT NULL,
    repair_steps_json TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(repair_steps_json) AND json_type(repair_steps_json) = 'array'),
    created_at INTEGER NOT NULL,
    CHECK((execution_id IS NULL AND remote_ended IS NULL) OR (execution_id IS NOT NULL AND remote_ended IS NOT NULL))
);

-- 待审草案与长期记忆共用一张状态表
CREATE TABLE memories (
    id TEXT NOT NULL PRIMARY KEY,
    source_incident_id TEXT NOT NULL REFERENCES incidents(id),
    distillation_key TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL DEFAULT 'PendingReview' CHECK(status IN ('PendingReview','Active','Superseded','Archived','Discarded')),
    symptom_keywords_json TEXT NOT NULL CHECK(json_valid(symptom_keywords_json) AND json_type(symptom_keywords_json) = 'array'),
    root_cause TEXT NOT NULL,
    remediation_steps_json TEXT NOT NULL CHECK(json_valid(remediation_steps_json) AND json_type(remediation_steps_json) = 'array'),
    scope_tags_json TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(scope_tags_json) AND json_type(scope_tags_json) = 'array'),
    decision TEXT CHECK(decision IN ('Create','Reuse','Replace')),
    target_memory_id TEXT REFERENCES memories(id),
    superseded_by TEXT UNIQUE REFERENCES memories(id),
    is_modified INTEGER NOT NULL DEFAULT 0 CHECK(is_modified IN (0,1)),
    version INTEGER NOT NULL DEFAULT 1 CHECK(version > 0),
    confirmed_by TEXT REFERENCES users(id),
    confirmed_at INTEGER,
    hit_count INTEGER NOT NULL DEFAULT 0 CHECK(hit_count >= 0),
    last_verified_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL ,
    CHECK(target_memory_id IS NULL OR target_memory_id <> id),
    CHECK(
        CASE
            WHEN decision IS NULL OR decision = 'Create' THEN target_memory_id IS NULL
            ELSE target_memory_id IS NOT NULL
        END
    ),
    CHECK(superseded_by IS NULL OR superseded_by <> id)
);

-- 草案可引用多条历史记忆；引用不意味着复用或替代
CREATE TABLE memory_references (
    memory_id TEXT NOT NULL REFERENCES memories(id),
    referenced_memory_id TEXT NOT NULL REFERENCES memories(id),
    PRIMARY KEY(memory_id, referenced_memory_id),
    CHECK(memory_id <> referenced_memory_id)
);

-- 记录诊断实际检索命中的记忆及当时内容
CREATE TABLE session_memories (
    session_id TEXT NOT NULL REFERENCES diagnosis_sessions(id),
    memory_id TEXT NOT NULL REFERENCES memories(id),
    memory_version INTEGER NOT NULL CHECK(memory_version > 0),
    snapshot_json TEXT NOT NULL CHECK(json_valid(snapshot_json) AND json_type(snapshot_json) = 'object'),
    created_at INTEGER NOT NULL ,
    PRIMARY KEY(session_id, memory_id)
);

-- 只追加审计；拒绝应用 SQL 修改或删除既有记录
CREATE TABLE audit_logs (
    id TEXT NOT NULL PRIMARY KEY,
    actor_id TEXT REFERENCES users(id),
    request_id TEXT,
    action_type TEXT NOT NULL,
    target_type TEXT NOT NULL,
    target_id TEXT,
    outcome TEXT NOT NULL,
    detail_json TEXT NOT NULL CHECK(json_valid(detail_json) AND json_type(detail_json) = 'object'),
    created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX ux_nodes_active_endpoint ON nodes(host, port) WHERE removed_at IS NULL;
CREATE UNIQUE INDEX ux_incidents_unresolved ON incidents(node_id, manifest_id, rule_key) WHERE source = 'Drift' AND status <> 'Resolved';
CREATE UNIQUE INDEX ux_plans_pending ON plans(incident_id) WHERE status = 'Pending';
CREATE INDEX ix_incidents_status ON incidents(status, last_seen_at);
CREATE INDEX ix_probes_manifest ON probe_runs(manifest_id, started_at);
CREATE INDEX ix_sessions_incident ON diagnosis_sessions(incident_id, created_at);
CREATE INDEX ix_outbox_dispatch ON outbox_tasks(status, available_at);
CREATE INDEX ix_executions_phase ON executions(phase, queue_deadline);
CREATE INDEX ix_memories_active ON memories(status, last_verified_at);
CREATE INDEX ix_audit_target ON audit_logs(target_type, target_id, created_at);
-- +goose StatementBegin
CREATE TRIGGER audit_no_update BEFORE UPDATE ON audit_logs BEGIN SELECT RAISE(ABORT, 'audit logs are append-only'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER audit_no_delete BEFORE DELETE ON audit_logs BEGIN SELECT RAISE(ABORT, 'audit logs are append-only'); END;
-- +goose StatementEnd

-- +goose Down
-- Destructive rollback: development/reset only, back up production first.
DROP TRIGGER audit_no_update;
DROP TRIGGER audit_no_delete;
-- Defer cyclic references between manifests, versions and activation probes until commit.
PRAGMA defer_foreign_keys = ON;
DROP TABLE audit_logs;
DROP TABLE session_memories;
DROP TABLE memory_references;
DROP TABLE memories;
DROP TABLE manual_reviews;
DROP TABLE node_runtime;
DROP TABLE outbox_tasks;
DROP TABLE action_results;
DROP TABLE executions;
DROP TABLE plan_actions;
DROP TABLE plans;
DROP TABLE diagnostic_steps;
DROP TABLE diagnosis_sessions;
DROP TABLE incidents;
DROP TABLE probe_runs;
DROP TABLE manifest_versions;
DROP TABLE manifests;
DROP TABLE llm_policies;
DROP TABLE nodes;
DROP TABLE credentials;
DROP TABLE users;

package infra

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"simple-ops/internal/openapi"
	"simple-ops/internal/platform"
)

const (
	sshCredentialKeyVersion = 1

	nodeRegisterTimeout    = 10 * time.Second
	nodeTestTimeout        = 5 * time.Second
	nodeHealthWriteTimeout = 5 * time.Second
	nodeTestMaxOutputBytes = 4096

	sshBackoffBase = 5 * time.Second
	sshBackoffMax  = 5 * time.Minute

	hostKeyMismatchBlockMessage = "SSH 主机指纹变化，节点已被安全阻断，请核实主机安全并移除旧节点后重新注册"
	hostKeyMismatchDetectedMsg  = "检测到 SSH 主机指纹变化，已标记节点离线并阻断后续全部远程操作，请核实主机安全并移除旧节点后重新注册"

	// Pure POSIX sh read-only probe collecting hostname and OS release without sourcing /etc/os-release.
	nodeInfoProbeCommand = `h=$(hostname 2>/dev/null || uname -n 2>/dev/null); os=""; if [ -r /etc/os-release ]; then while IFS='=' read -r k v; do if [ "$k" = "PRETTY_NAME" ]; then os=$v; break; fi; done < /etc/os-release; fi; [ -n "$os" ] || os=$(uname -sr 2>/dev/null); printf 'PROBE_HOST=%s\nPROBE_OS=%s\n' "$h" "$os"`
)

var (
	// ErrNodeLocked indicates remote operations on the node are permanently blocked due to SSH host key mismatch.
	ErrNodeLocked = errors.New("node locked due to ssh host key mismatch")
	// ErrNodeBackoff indicates remote operations are temporarily paused due to exponential backoff after SSH failures.
	ErrNodeBackoff = errors.New("node in ssh exponential backoff")
)

type sshCredentialPayload struct {
	PrivateKey string `json:"private_key"`
	Passphrase string `json:"passphrase,omitempty"`
}

type nodeRecord struct {
	ID                  string
	Name                string
	Host                string
	Port                int
	SSHUser             string
	HostKeyFingerprint  string
	HostKeyMismatch     bool
	HealthStatus        openapi.NodeHealthStatus
	ConsecutiveFailures int
	LastProbeAt         sql.NullInt64
	BackoffUntil        sql.NullInt64
	Ciphertext          []byte
}

// RegisterNode validates input, performs SSH TOFU handshake outside transactions,
// seals credentials with key_version 1, and persists the node, runtime row, and audit record.
func (s *Service) RegisterNode(ctx context.Context, actor string, r openapi.RegisterNode) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	name, host, port, sshUser, privateKey, passphrase, err := validateRegisterNodeInput(r)
	if err != nil {
		return nil, err
	}

	if _, err := platform.ParseSSHSigner(privateKey, passphrase); err != nil {
		return nil, platform.Bad(classifyKeyValidationError(err))
	}

	// Pre-check active endpoint before any network call so blocked or duplicate endpoints fail immediately.
	if err := s.checkActiveEndpointConflict(ctx, host, port); err != nil {
		return nil, err
	}

	// Perform TOFU SSH handshake and public-key authentication outside any DB transaction.
	probeCtx, cancel := context.WithTimeout(ctx, nodeRegisterTimeout)
	defer cancel()

	fingerprint, err := platform.ProbeSSH(probeCtx, platform.SSHConfig{
		Host:       host,
		Port:       port,
		User:       sshUser,
		PrivateKey: privateKey,
		Passphrase: passphrase,
	})
	if err != nil {
		return nil, platform.Bad("无法完成节点 SSH 首次信任连接：" + classifySSHFailureReason(err))
	}

	plainCred, err := marshalSSHCredential(privateKey, passphrase)
	if err != nil {
		return nil, fmt.Errorf("编码节点凭据失败: %w", err)
	}
	defer clear(plainCred)

	ciphertext, err := s.Seal(plainCred)
	if err != nil {
		return nil, fmt.Errorf("加密节点凭据失败: %w", err)
	}

	now := platform.Now()
	credID := platform.ID()
	nodeID := platform.ID()

	err = s.Tx(ctx, func(tx *sql.Tx) error {
		var mismatch int
		qErr := tx.QueryRowContext(
			ctx,
			`SELECT host_key_mismatch FROM nodes WHERE host = ? AND port = ? AND removed_at IS NULL LIMIT 1`,
			host, port,
		).Scan(&mismatch)
		if qErr == nil {
			if mismatch != 0 {
				return platform.Bad("该主机与端口对应的节点因 SSH 主机指纹变化已被阻断，重复注册无法解除；请先核实安全并移除旧节点后再重新注册")
			}
			return platform.Bad("该主机与端口已存在在管节点，请勿重复注册")
		}
		if !errors.Is(qErr, sql.ErrNoRows) {
			return fmt.Errorf("检查节点端点唯一性失败: %w", qErr)
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO credentials (id, kind, ciphertext, key_version, created_at, updated_at)
			 VALUES (?, 'SSH', ?, ?, ?, ?)`,
			credID, ciphertext, sshCredentialKeyVersion, now, now,
		); err != nil {
			return fmt.Errorf("保存节点加密凭据失败: %w", err)
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO nodes (
				id, name, host, port, ssh_user, credential_id,
				host_key_fingerprint, host_key_mismatch, health_status,
				consecutive_failures, last_probe_at, backoff_until, removed_at,
				created_at, updated_at
			 ) VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, 0, NULL, NULL, NULL, ?, ?)`,
			nodeID, name, host, port, sshUser, credID,
			fingerprint, string(openapi.UNKNOWN), now, now,
		); err != nil {
			if isUniqueConstraintError(err) {
				return platform.Bad("该主机与端口已存在在管节点，请勿重复注册")
			}
			return fmt.Errorf("保存节点记录失败: %w", err)
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO node_runtime (node_id, fencing_token, updated_at)
			 VALUES (?, 0, ?)`,
			nodeID, now,
		); err != nil {
			return fmt.Errorf("初始化节点运行态失败: %w", err)
		}

		return platform.Audit(tx, actor, "", "RegisterNode", "node", nodeID, "Succeeded", map[string]any{
			"name":                 name,
			"host":                 host,
			"port":                 port,
			"ssh_user":             sshUser,
			"host_key_fingerprint": fingerprint,
		})
	})
	if err != nil {
		return nil, err
	}

	return openapi.ManagedNode{
		NodeId:          nodeID,
		Name:            name,
		Host:            host,
		Port:            int32(port),
		SshUser:         sshUser,
		HealthStatus:    openapi.UNKNOWN,
		HostKeyMismatch: false,
		LastProbeAt:     nil,
	}, nil
}

// ListNodes returns active managed node summaries without connection configuration.
func (s *Service) ListNodes(ctx context.Context, nodeID string) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	filterID := strings.TrimSpace(nodeID)
	var (
		rows *sql.Rows
		err  error
	)
	if filterID != "" {
		rows, err = s.DB.QueryContext(
			ctx,
			`SELECT id, name, health_status, host_key_mismatch, last_probe_at
			 FROM nodes
			 WHERE removed_at IS NULL AND id = ?
			 ORDER BY created_at ASC, id ASC`,
			filterID,
		)
	} else {
		rows, err = s.DB.QueryContext(
			ctx,
			`SELECT id, name, health_status, host_key_mismatch, last_probe_at
			 FROM nodes
			 WHERE removed_at IS NULL
			 ORDER BY created_at ASC, id ASC`,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("查询节点列表失败: %w", err)
	}
	defer rows.Close()

	items := make([]openapi.NodeSummary, 0)
	for rows.Next() {
		var (
			id           string
			name         string
			healthRaw    string
			mismatchInt  int
			lastProbeRaw sql.NullInt64
		)
		if err := rows.Scan(&id, &name, &healthRaw, &mismatchInt, &lastProbeRaw); err != nil {
			return nil, fmt.Errorf("读取节点摘要失败: %w", err)
		}

		mismatch := mismatchInt != 0
		health := normalizeHealthStatus(healthRaw, mismatch)
		var lastProbePtr *int64
		if lastProbeRaw.Valid {
			v := lastProbeRaw.Int64
			lastProbePtr = &v
		}

		items = append(items, openapi.NodeSummary{
			NodeId:          id,
			Name:            name,
			HealthStatus:    health,
			HostKeyMismatch: mismatch,
			LastProbeAt:     lastProbePtr,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历节点列表失败: %w", err)
	}

	return map[string]any{"items": items}, nil
}

// NodeDetail returns an active managed node's summary and connection details without secrets.
func (s *Service) NodeDetail(ctx context.Context, nodeID string) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	id := strings.TrimSpace(nodeID)
	if id == "" {
		return nil, platform.Bad("缺少节点 ID")
	}

	var (
		name         string
		host         string
		port         int32
		sshUser      string
		healthRaw    string
		mismatchInt  int
		lastProbeRaw sql.NullInt64
	)
	err := s.DB.QueryRowContext(
		ctx,
		`SELECT name, host, port, ssh_user, health_status, host_key_mismatch, last_probe_at
		 FROM nodes
		 WHERE id = ? AND removed_at IS NULL`,
		id,
	).Scan(&name, &host, &port, &sshUser, &healthRaw, &mismatchInt, &lastProbeRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.NotFound("节点不存在或已移除")
	}
	if err != nil {
		return nil, fmt.Errorf("查询节点详情失败: %w", err)
	}

	mismatch := mismatchInt != 0
	health := normalizeHealthStatus(healthRaw, mismatch)
	var lastProbePtr *int64
	if lastProbeRaw.Valid {
		v := lastProbeRaw.Int64
		lastProbePtr = &v
	}

	return openapi.ManagedNode{
		NodeId:          id,
		Name:            name,
		Host:            host,
		Port:            port,
		SshUser:         sshUser,
		HealthStatus:    health,
		HostKeyMismatch: mismatch,
		LastProbeAt:     lastProbePtr,
	}, nil
}

// RemoveNode soft-deletes a node in the control plane without connecting over SSH,
// preserving all history and rejecting unsafe removal while executing or isolated.
func (s *Service) RemoveNode(ctx context.Context, actor string, r openapi.NodeRef) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	nodeID := strings.TrimSpace(r.NodeId)
	if nodeID == "" {
		return nil, platform.Bad("缺少节点 ID")
	}

	now := platform.Now()

	var rejectedReason string

	err := s.Tx(ctx, func(tx *sql.Tx) error {
		var (
			host        string
			port        int
			mismatchInt int
		)
		err := tx.QueryRowContext(
			ctx,
			`SELECT host, port, host_key_mismatch
			 FROM nodes
			 WHERE id = ? AND removed_at IS NULL`,
			nodeID,
		).Scan(&host, &port, &mismatchInt)
		if errors.Is(err, sql.ErrNoRows) {
			return platform.NotFound("节点不存在或已移除")
		}
		if err != nil {
			return fmt.Errorf("查询待移除节点失败: %w", err)
		}

		// Check node_runtime isolation and active execution lock.
		var (
			ownerTaskID  sql.NullString
			leaseUntil   sql.NullInt64
			isolatedExec sql.NullString
		)
		rtErr := tx.QueryRowContext(
			ctx,
			`SELECT owner_task_id, lease_until, isolated_execution_id
			 FROM node_runtime
			 WHERE node_id = ?`,
			nodeID,
		).Scan(&ownerTaskID, &leaseUntil, &isolatedExec)
		if rtErr != nil && !errors.Is(rtErr, sql.ErrNoRows) {
			return fmt.Errorf("检查节点运行态失败: %w", rtErr)
		}

		var activeOwnerTaskKind string
		var activeOwnerTaskStatus string
		if rtErr == nil && ownerTaskID.Valid && ownerTaskID.String != "" && leaseUntil.Valid && leaseUntil.Int64 > now {
			tErr := tx.QueryRowContext(
				ctx,
				`SELECT kind, status FROM outbox_tasks WHERE id = ?`,
				ownerTaskID.String,
			).Scan(&activeOwnerTaskKind, &activeOwnerTaskStatus)
			if tErr != nil && !errors.Is(tErr, sql.ErrNoRows) {
				return fmt.Errorf("检查节点任务锁状态失败: %w", tErr)
			}
		}

		// Check active incidents in Executing status.
		var executingIncidentID string
		incErr := tx.QueryRowContext(
			ctx,
			`SELECT id FROM incidents WHERE node_id = ? AND status = 'Executing' LIMIT 1`,
			nodeID,
		).Scan(&executingIncidentID)
		if incErr != nil && !errors.Is(incErr, sql.ErrNoRows) {
			return fmt.Errorf("检查节点执行中事件失败: %w", incErr)
		}

		// Check in-flight or uncertain/manual-review executions bound to this node.
		var activeExecPhase string
		execErr := tx.QueryRowContext(
			ctx,
			`SELECT e.phase
			 FROM executions e
			 JOIN plans p ON p.id = e.plan_id
			 JOIN incidents i ON i.id = p.incident_id
			 WHERE i.node_id = ?
			   AND e.phase IN ('Queued', 'PreChecking', 'Running', 'Verifying', 'TimeoutUncertain', 'ManualReview')
			 LIMIT 1`,
			nodeID,
		).Scan(&activeExecPhase)
		if execErr != nil && !errors.Is(execErr, sql.ErrNoRows) {
			return fmt.Errorf("检查节点关联执行状态失败: %w", execErr)
		}

		if blockMsg := checkRemovalSafety(
			isolatedExec.Valid && isolatedExec.String != "",
			executingIncidentID != "",
			activeExecPhase,
			activeOwnerTaskKind,
			activeOwnerTaskStatus,
		); blockMsg != "" {
			rejectedReason = blockMsg
			return platform.Bad(blockMsg)
		}

		res, err := tx.ExecContext(
			ctx,
			`UPDATE nodes
			 SET removed_at = ?, updated_at = ?
			 WHERE id = ? AND removed_at IS NULL`,
			now, now, nodeID,
		)
		if err != nil {
			return fmt.Errorf("标记节点移除失败: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("确认节点移除结果失败: %w", err)
		}
		if affected == 0 {
			return platform.NotFound("节点不存在或已移除")
		}

		// Suspend active manifests on this node so scheduling stops while preserving all history.
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE manifests
			 SET status = 'Suspended', schedule_status = 'Stopped', schedule_error=NULL, revision=revision+1, updated_at = ?
			 WHERE node_id = ? AND status = 'Active'`,
			now, nodeID,
		); err != nil {
			return fmt.Errorf("停止节点关联基线调度失败: %w", err)
		}

		return platform.Audit(tx, actor, "", "RemoveNode", "node", nodeID, "Succeeded", map[string]any{
			"host":              host,
			"port":              port,
			"host_key_mismatch": mismatchInt != 0,
			"removed_at":        now,
		})
	})
	if err != nil {
		if rejectedReason != "" {
			s.auditBestEffort(ctx, actor, "RemoveNode", nodeID, "Rejected", map[string]any{
				"reason": rejectedReason,
			})
		}
		return nil, err
	}

	return openapi.RemovalReceipt{
		NodeId:    nodeID,
		RemovedAt: now,
	}, nil
}

// TestNode tests SSH connectivity within 5 seconds, returning hostname and OS version or a
// sanitized failure reason. Nodes already locked due to host key mismatch return immediately
// without dialing SSH.
func (s *Service) TestNode(ctx context.Context, actor string, r openapi.NodeRef) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	nodeID := strings.TrimSpace(r.NodeId)
	if nodeID == "" {
		return nil, platform.Bad("缺少节点 ID")
	}

	node, err := s.loadNodeWithCredential(ctx, nodeID)
	if err != nil {
		return nil, err
	}

	if node.HostKeyMismatch {
		s.auditBestEffort(ctx, actor, "TestNode", nodeID, "Blocked", map[string]any{
			"reason": "host_key_mismatch",
		})
		return openapi.ConnectionFailure{
			NodeId:    nodeID,
			Connected: false,
			Reason:    hostKeyMismatchBlockMessage,
		}, nil
	}

	cred, err := s.unsealSSHCredential(node.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("解密节点 SSH 凭据失败: %w", err)
	}

	testCtx, cancel := context.WithTimeout(ctx, nodeTestTimeout)
	defer cancel()

	res, execErr := platform.ExecSSH(testCtx, platform.SSHConfig{
		Host:                node.Host,
		Port:                node.Port,
		User:                node.SSHUser,
		PrivateKey:          cred.PrivateKey,
		Passphrase:          cred.Passphrase,
		ExpectedFingerprint: node.HostKeyFingerprint,
	}, nodeInfoProbeCommand, nodeTestMaxOutputBytes)

	now := platform.Now()

	if execErr != nil {
		var mismatchErr *platform.HostKeyMismatchError
		if errors.As(execErr, &mismatchErr) {
			_ = s.recordHostKeyMismatch(ctx, actor, nodeID, mismatchErr, now)
			return openapi.ConnectionFailure{
				NodeId:    nodeID,
				Connected: false,
				Reason:    hostKeyMismatchDetectedMsg,
			}, nil
		}

		reason := classifySSHFailureReason(execErr)
		if !isPureLocalCancel(ctx, execErr) {
			_ = s.recordSSHFailure(ctx, nodeID, now)
		}
		s.auditBestEffort(ctx, actor, "TestNode", nodeID, "Failed", map[string]any{
			"reason": reason,
		})
		return openapi.ConnectionFailure{
			NodeId:    nodeID,
			Connected: false,
			Reason:    reason,
		}, nil
	}

	if res.ExitCode != 0 {
		reason := fmt.Sprintf("SSH 已连通但获取主机信息失败（退出码 %d）", res.ExitCode)
		s.auditBestEffort(ctx, actor, "TestNode", nodeID, "Failed", map[string]any{
			"exit_code": res.ExitCode,
			"reason":    reason,
		})
		return openapi.ConnectionFailure{
			NodeId:    nodeID,
			Connected: false,
			Reason:    reason,
		}, nil
	}

	hostname, osVersion := parseNodeTestOutput(res.Output, node.Host)
	_ = s.recordSSHSuccess(ctx, nodeID, now)
	s.auditBestEffort(ctx, actor, "TestNode", nodeID, "Succeeded", map[string]any{
		"hostname":   hostname,
		"os_version": osVersion,
	})

	return openapi.ConnectionSuccess{
		NodeId:    nodeID,
		Connected: true,
		Hostname:  hostname,
		OsVersion: osVersion,
	}, nil
}

// RunSSH executes a command on a managed node via SSH without retries, respecting
// host key mismatch lockout, exponential backoff, context deadlines, and bounded output.
// Both exit code 0 and known non-zero exit codes return nil error. Any error after command
// dispatch returns Started=true so callers treat the outcome as uncertain and never retry.
func (s *Service) RunSSH(ctx context.Context, nodeID, command string, maxBytes int) (platform.SSHResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	id := strings.TrimSpace(nodeID)
	if id == "" {
		return platform.SSHResult{ExitCode: -1, Started: false}, platform.Bad("缺少节点 ID")
	}
	if strings.TrimSpace(command) == "" {
		return platform.SSHResult{ExitCode: -1, Started: false}, platform.Bad("SSH 命令不能为空")
	}
	if err := ctx.Err(); err != nil {
		return platform.SSHResult{ExitCode: -1, Started: false}, err
	}

	node, err := s.loadNodeWithCredential(ctx, id)
	if err != nil {
		return platform.SSHResult{ExitCode: -1, Started: false}, err
	}

	if node.HostKeyMismatch {
		return platform.SSHResult{ExitCode: -1, Started: false}, fmt.Errorf("%w: %w: %s", ErrNodeLocked, platform.ErrHostKeyMismatch, hostKeyMismatchBlockMessage)
	}

	now := platform.Now()
	if remSec, active := backoffRemainingSeconds(node.BackoffUntil, now); active {
		return platform.SSHResult{ExitCode: -1, Started: false}, fmt.Errorf("%w: 节点处于连接失败退避期，请 %d 秒后再试", ErrNodeBackoff, remSec)
	}

	cred, err := s.unsealSSHCredential(node.Ciphertext)
	if err != nil {
		return platform.SSHResult{ExitCode: -1, Started: false}, fmt.Errorf("解密节点 SSH 凭据失败: %w", err)
	}

	res, execErr := platform.ExecSSH(ctx, platform.SSHConfig{
		Host:                node.Host,
		Port:                node.Port,
		User:                node.SSHUser,
		PrivateKey:          cred.PrivateKey,
		Passphrase:          cred.Passphrase,
		ExpectedFingerprint: node.HostKeyFingerprint,
	}, command, maxBytes)

	doneAt := platform.Now()

	if execErr == nil {
		_ = s.recordSSHSuccess(ctx, id, doneAt)
		return res, nil
	}

	var mismatchErr *platform.HostKeyMismatchError
	if errors.As(execErr, &mismatchErr) {
		_ = s.recordHostKeyMismatch(ctx, "", id, mismatchErr, doneAt)
		return platform.SSHResult{ExitCode: -1, Started: false}, fmt.Errorf("%w: %w: %s", ErrNodeLocked, mismatchErr, hostKeyMismatchDetectedMsg)
	}

	if !isPureLocalCancel(ctx, execErr) {
		_ = s.recordSSHFailure(ctx, id, doneAt)
	}

	if res.Started {
		return res, fmt.Errorf("远程命令执行结果不确定（%s）: %w", classifySSHFailureReason(execErr), execErr)
	}
	return platform.SSHResult{ExitCode: -1, Started: false}, fmt.Errorf("SSH 执行失败（%s）: %w", classifySSHFailureReason(execErr), execErr)
}

func (s *Service) checkActiveEndpointConflict(ctx context.Context, host string, port int) error {
	var mismatch int
	err := s.DB.QueryRowContext(
		ctx,
		`SELECT host_key_mismatch FROM nodes WHERE host = ? AND port = ? AND removed_at IS NULL LIMIT 1`,
		host, port,
	).Scan(&mismatch)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("检查节点端点失败: %w", err)
	}
	if mismatch != 0 {
		return platform.Bad("该主机与端口对应的节点因 SSH 主机指纹变化已被阻断，重复注册无法解除；请先核实安全并移除旧节点后再重新注册")
	}
	return platform.Bad("该主机与端口已存在在管节点，请勿重复注册")
}

func (s *Service) loadNodeWithCredential(ctx context.Context, nodeID string) (nodeRecord, error) {
	var (
		rec         nodeRecord
		healthRaw   string
		mismatchInt int
	)
	err := s.DB.QueryRowContext(
		ctx,
		`SELECT n.id, n.name, n.host, n.port, n.ssh_user,
		        n.host_key_fingerprint, n.host_key_mismatch, n.health_status,
		        n.consecutive_failures, n.last_probe_at, n.backoff_until,
		        c.ciphertext
		 FROM nodes n
		 JOIN credentials c ON c.id = n.credential_id AND c.kind = 'SSH'
		 WHERE n.id = ? AND n.removed_at IS NULL`,
		nodeID,
	).Scan(
		&rec.ID, &rec.Name, &rec.Host, &rec.Port, &rec.SSHUser,
		&rec.HostKeyFingerprint, &mismatchInt, &healthRaw,
		&rec.ConsecutiveFailures, &rec.LastProbeAt, &rec.BackoffUntil,
		&rec.Ciphertext,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nodeRecord{}, platform.NotFound("节点不存在或已移除")
	}
	if err != nil {
		return nodeRecord{}, fmt.Errorf("加载节点信息失败: %w", err)
	}
	rec.HostKeyMismatch = mismatchInt != 0
	rec.HealthStatus = normalizeHealthStatus(healthRaw, rec.HostKeyMismatch)
	return rec, nil
}

func (s *Service) unsealSSHCredential(ciphertext []byte) (sshCredentialPayload, error) {
	plain, err := s.Unseal(ciphertext)
	if err != nil {
		return sshCredentialPayload{}, err
	}
	defer clear(plain)

	var cred sshCredentialPayload
	if err := json.Unmarshal(plain, &cred); err != nil {
		return sshCredentialPayload{}, errors.New("凭据数据格式无效")
	}
	if strings.TrimSpace(cred.PrivateKey) == "" {
		return sshCredentialPayload{}, errors.New("节点 SSH 私钥为空")
	}
	return cred, nil
}

func (s *Service) recordSSHSuccess(ctx context.Context, nodeID string, now int64) error {
	dbCtx, cancel := detachedDBContext(ctx)
	defer cancel()

	_, err := s.DB.ExecContext(
		dbCtx,
		`UPDATE nodes
		 SET health_status = ?,
		     consecutive_failures = 0,
		     last_probe_at = ?,
		     backoff_until = NULL,
		     updated_at = ?
		 WHERE id = ? AND removed_at IS NULL AND host_key_mismatch = 0`,
		string(openapi.ONLINE), now, now, nodeID,
	)
	return err
}

func (s *Service) recordSSHFailure(ctx context.Context, nodeID string, now int64) error {
	dbCtx, cancel := detachedDBContext(ctx)
	defer cancel()

	return s.Tx(dbCtx, func(tx *sql.Tx) error {
		var (
			failures    int
			mismatchInt int
		)
		err := tx.QueryRowContext(
			dbCtx,
			`SELECT consecutive_failures, host_key_mismatch
			 FROM nodes
			 WHERE id = ? AND removed_at IS NULL`,
			nodeID,
		).Scan(&failures, &mismatchInt)
		if errors.Is(err, sql.ErrNoRows) || mismatchInt != 0 {
			return nil
		}
		if err != nil {
			return err
		}

		nextFailures := failures + 1
		backoffUntil := nextBackoffUntil(now, nextFailures)

		_, err = tx.ExecContext(
			dbCtx,
			`UPDATE nodes
			 SET health_status = ?,
			     consecutive_failures = ?,
			     last_probe_at = ?,
			     backoff_until = ?,
			     updated_at = ?
			 WHERE id = ? AND removed_at IS NULL AND host_key_mismatch = 0`,
			string(openapi.OFFLINE), nextFailures, now, backoffUntil, now, nodeID,
		)
		return err
	})
}

func (s *Service) recordHostKeyMismatch(ctx context.Context, actor, nodeID string, mismatchErr *platform.HostKeyMismatchError, now int64) error {
	dbCtx, cancel := detachedDBContext(ctx)
	defer cancel()

	return s.Tx(dbCtx, func(tx *sql.Tx) error {
		// Retain original host_key_fingerprint; permanently set host_key_mismatch=1 and Offline.
		if _, err := tx.ExecContext(
			dbCtx,
			`UPDATE nodes
			 SET host_key_mismatch = 1,
			     health_status = ?,
			     consecutive_failures = consecutive_failures + 1,
			     last_probe_at = ?,
			     backoff_until = NULL,
			     updated_at = ?
			 WHERE id = ? AND removed_at IS NULL`,
			string(openapi.OFFLINE), now, now, nodeID,
		); err != nil {
			return err
		}

		detail := map[string]any{
			"reason": "ssh_host_key_mismatch",
		}
		if mismatchErr != nil {
			detail["expected_fingerprint"] = mismatchErr.Expected
			detail["actual_fingerprint"] = mismatchErr.Actual
		}
		return platform.Audit(tx, actor, "", "HostKeyMismatch", "node", nodeID, "Blocked", detail)
	})
}

func (s *Service) auditBestEffort(ctx context.Context, actor, action, targetID, outcome string, detail any) {
	dbCtx, cancel := detachedDBContext(ctx)
	defer cancel()

	_ = s.Tx(dbCtx, func(tx *sql.Tx) error {
		return platform.Audit(tx, actor, "", action, "node", targetID, outcome, detail)
	})
}

func detachedDBContext(ctx context.Context) (context.Context, context.CancelFunc) {
	base := context.Background()
	if ctx != nil {
		base = context.WithoutCancel(ctx)
	}
	return context.WithTimeout(base, nodeHealthWriteTimeout)
}

func validateRegisterNodeInput(r openapi.RegisterNode) (name, host string, port int, sshUser, privateKey, passphrase string, err error) {
	name = strings.TrimSpace(r.Name)
	if name == "" {
		return "", "", 0, "", "", "", platform.Bad("节点名称不能为空")
	}

	host, err = normalizeHost(r.Host)
	if err != nil {
		return "", "", 0, "", "", "", err
	}

	port = 22
	if r.Port != nil {
		port = int(*r.Port)
	}
	if port < 1 || port > 65535 {
		return "", "", 0, "", "", "", platform.Bad("SSH 端口必须在 1 到 65535 之间")
	}

	sshUser = strings.TrimSpace(r.SshUser)
	if sshUser == "" || strings.ContainsAny(sshUser, " \t\r\n") {
		return "", "", 0, "", "", "", platform.Bad("SSH 用户名不能为空且不能包含空白字符")
	}

	privateKey = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(r.PrivateKey, "\r\n", "\n"), "\r", "\n"))
	if privateKey == "" {
		return "", "", 0, "", "", "", platform.Bad("SSH 私钥不能为空")
	}

	if r.Passphrase != nil {
		passphrase = *r.Passphrase
	}

	return name, host, port, sshUser, privateKey, passphrase, nil
}

func normalizeHost(raw string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(raw))
	if h == "" {
		return "", platform.Bad("节点主机地址不能为空")
	}
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		inner := h[1 : len(h)-1]
		if ip := net.ParseIP(inner); ip != nil && ip.To4() == nil {
			h = inner
		}
	}
	if strings.ContainsAny(h, " \t\r\n/@\\") {
		return "", platform.Bad("节点主机地址格式无效")
	}
	for _, r := range h {
		if r < 0x20 || r == 0x7f {
			return "", platform.Bad("节点主机地址格式无效")
		}
	}
	if strings.Contains(h, ":") {
		candidate := h
		if idx := strings.IndexByte(candidate, '%'); idx > 0 {
			candidate = candidate[:idx]
		}
		if net.ParseIP(candidate) == nil {
			return "", platform.Bad("节点主机地址请勿包含端口，请使用 port 字段单独指定")
		}
	}
	return h, nil
}

func marshalSSHCredential(privateKey, passphrase string) ([]byte, error) {
	payload := sshCredentialPayload{
		PrivateKey: privateKey,
		Passphrase: passphrase,
	}
	return json.Marshal(payload)
}

func calcSSHBackoff(consecutiveFailures int) time.Duration {
	if consecutiveFailures <= 0 {
		return 0
	}
	shift := consecutiveFailures - 1
	if shift > 10 {
		shift = 10
	}
	d := sshBackoffBase << shift
	if d > sshBackoffMax || d <= 0 {
		return sshBackoffMax
	}
	return d
}

func nextBackoffUntil(nowMillis int64, consecutiveFailures int) int64 {
	return nowMillis + calcSSHBackoff(consecutiveFailures).Milliseconds()
}

func backoffRemainingSeconds(backoffUntil sql.NullInt64, nowMillis int64) (int64, bool) {
	if !backoffUntil.Valid || backoffUntil.Int64 <= nowMillis {
		return 0, false
	}
	remMillis := backoffUntil.Int64 - nowMillis
	remSec := (remMillis + 999) / 1000
	if remSec < 1 {
		remSec = 1
	}
	return remSec, true
}

func normalizeHealthStatus(raw string, mismatch bool) openapi.NodeHealthStatus {
	if mismatch {
		return openapi.OFFLINE
	}
	switch openapi.NodeHealthStatus(raw) {
	case openapi.ONLINE:
		return openapi.ONLINE
	case openapi.OFFLINE:
		return openapi.OFFLINE
	default:
		return openapi.UNKNOWN
	}
}

func checkRemovalSafety(isolated bool, hasExecutingIncident bool, activeExecPhase string, ownerTaskKind string, ownerTaskStatus string) string {
	if isolated {
		return "节点当前处于执行异常隔离状态，请先完成人工隔离核查解除隔离后再移除"
	}
	if activeExecPhase == "TimeoutUncertain" || activeExecPhase == "ManualReview" {
		return "节点存在待人工核查的不确定执行记录，请先完成隔离核查后再移除"
	}
	if hasExecutingIncident || activeExecPhase != "" {
		return "节点存在正在执行的修复任务，暂不允许移除"
	}
	if ownerTaskKind == "Execute" && ownerTaskStatus == "Claimed" {
		return "节点当前持有活跃修复执行锁，暂不允许移除"
	}
	return ""
}

func parseNodeTestOutput(output, fallbackHost string) (hostname, osVersion string) {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	var plainLines []string
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "PROBE_HOST="):
			hostname = trimShellValue(strings.TrimPrefix(line, "PROBE_HOST="))
		case strings.HasPrefix(line, "PROBE_OS="):
			osVersion = trimShellValue(strings.TrimPrefix(line, "PROBE_OS="))
		default:
			plainLines = append(plainLines, line)
		}
	}

	if hostname == "" && len(plainLines) >= 1 {
		hostname = trimShellValue(plainLines[0])
	}
	if osVersion == "" && len(plainLines) >= 2 {
		osVersion = trimShellValue(plainLines[1])
	}
	if hostname == "" {
		hostname = strings.TrimSpace(fallbackHost)
		if hostname == "" {
			hostname = "unknown"
		}
	}
	if osVersion == "" {
		osVersion = "Linux"
	}
	return hostname, osVersion
}

func trimShellValue(v string) string {
	v = strings.TrimSpace(v)
	v = strings.Trim(v, `"'`)
	return strings.TrimSpace(v)
}

func classifyKeyValidationError(err error) string {
	switch {
	case errors.Is(err, platform.ErrPassphraseRequired):
		return "SSH 私钥已加密，请提供私钥口令"
	case errors.Is(err, platform.ErrInvalidPassphrase):
		return "SSH 私钥口令不正确或无法解密私钥"
	case errors.Is(err, platform.ErrKeyNotEncrypted):
		return "SSH 私钥未加密，无需填写私钥口令"
	default:
		return "SSH 私钥格式无效，请检查 PEM/OpenSSH 私钥内容"
	}
}

func classifySSHFailureReason(err error) string {
	if err == nil {
		return "未知 SSH 错误"
	}
	switch {
	case errors.Is(err, platform.ErrHostKeyMismatch):
		return hostKeyMismatchDetectedMsg
	case errors.Is(err, platform.ErrPassphraseRequired):
		return "SSH 私钥已加密，缺少私钥口令"
	case errors.Is(err, platform.ErrInvalidPassphrase):
		return "SSH 私钥口令不正确"
	case errors.Is(err, platform.ErrInvalidPrivateKey):
		return "SSH 私钥格式无效"
	case errors.Is(err, platform.ErrSSHAuthFailed):
		return "SSH 认证失败，请检查用户名与私钥权限"
	case errors.Is(err, context.DeadlineExceeded):
		return "SSH 连接或命令执行超时"
	case errors.Is(err, context.Canceled):
		return "SSH 操作已取消"
	}

	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "SSH 连接或握手超时"
	}

	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "connection refused"):
		return "目标节点拒绝 SSH 连接，请检查主机、端口及 sshd 服务状态"
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "lookup "):
		return "无法解析目标节点主机名"
	case strings.Contains(msg, "network is unreachable"), strings.Contains(msg, "no route to host"):
		return "目标节点网络不可达"
	case strings.Contains(msg, "eof"), strings.Contains(msg, "reset by peer"), strings.Contains(msg, "broken pipe"), strings.Contains(msg, "exit status"):
		return "SSH 会话异常中断，无法确认远端状态"
	default:
		return "SSH 连接失败，请检查网络连通性与目标节点配置"
	}
}

func isPureLocalCancel(ctx context.Context, err error) bool {
	if !errors.Is(err, context.Canceled) {
		return false
	}
	return ctx != nil && errors.Is(ctx.Err(), context.Canceled)
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint failed") ||
		strings.Contains(msg, "constraint_unique")
}

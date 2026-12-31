package infra

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"simple-ops/internal/openapi"
	"simple-ops/internal/platform"
)

type manifestStoredObservation struct {
	RuleKey  string `json:"rule_key"`
	Expected any    `json:"expected"`
	Actual   any    `json:"actual"`
	Drifted  bool   `json:"drifted"`
}

type manifestStoredEvidence struct {
	Observations []manifestStoredObservation `json:"observations"`
}

// ValidateManifestSpec validates manifest metadata and YAML rules against the schema.
func (s *Service) ValidateManifestSpec(_ context.Context, r openapi.ValidateManifestRequest) (openapi.ValidateManifestResult, error) {
	if issues := manifestValidateInput(r.NodeId, r.Name, r.IntervalSec, r.YamlContent); len(issues) > 0 {
		return openapi.ValidateManifestResult{}, platform.Invalid("基线校验失败，请根据提示修正后重试", issues)
	}
	return openapi.ValidateManifestResult{YamlContent: r.YamlContent}, nil
}

// SaveManifestDraft creates a new Draft manifest (v1) or appends an immutable draft version.
func (s *Service) SaveManifestDraft(ctx context.Context, actor string, r openapi.SaveDraftRequest) (openapi.ManifestDetail, error) {
	ctx = manifestNormalizeCtx(ctx)
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return openapi.ManifestDetail{}, platform.Forbidden("缺少有效的操作人身份信息")
	}

	if issues := manifestValidateInput(r.NodeId, r.Name, r.IntervalSec, r.YamlContent); len(issues) > 0 {
		return openapi.ManifestDetail{}, platform.Invalid("基线校验失败，请根据提示修正后重试", issues)
	}

	hasManifestID := r.ManifestId != nil
	if hasManifestID != (r.Version != nil) || hasManifestID != (r.Revision != nil) {
		return openapi.ManifestDetail{}, platform.Bad("新建时省略标识和版本，编辑时须同时提交 manifest_id、version 和 revision")
	}

	var manifestID string
	var expectedVersion int64
	if hasManifestID {
		manifestID = strings.TrimSpace(*r.ManifestId)
		if manifestID == "" {
			return openapi.ManifestDetail{}, platform.Bad("manifest_id 不能为空")
		}
		expectedVersion = *r.Version
		if expectedVersion < 1 {
			return openapi.ManifestDetail{}, platform.Bad("基线版本必须为大于 0 的整数")
		}
	}

	nodeID := strings.TrimSpace(r.NodeId)
	name := strings.TrimSpace(r.Name)
	opsIntent := ""
	if r.OpsIntent != nil {
		opsIntent = *r.OpsIntent
	}
	yamlContent := r.YamlContent
	intervalSec := r.IntervalSec

	var detail openapi.ManifestDetail
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		now := platform.Now()

		if !hasManifestID {
			if err := manifestCheckNodeActive(ctx, tx, nodeID); err != nil {
				return err
			}

			newID := platform.ID()
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO manifests (
					id, node_id, name, status, current_version, schedule_status,
					created_by, created_at, updated_at
				) VALUES (?, ?, ?, 'Draft', 1, 'Stopped', ?, ?, ?)
			`, newID, nodeID, name, actor, now, now); err != nil {
				return fmt.Errorf("创建基线主记录失败: %w", err)
			}

			if _, err := tx.ExecContext(ctx, `
				INSERT INTO manifest_versions (
					manifest_id, version, name, yaml_content, ops_intent, interval_sec,
					created_by, created_at
				) VALUES (?, 1, ?, ?, ?, ?, ?, ?)
			`, newID, name, yamlContent, opsIntent, intervalSec, actor, now); err != nil {
				return fmt.Errorf("写入基线初始版本失败: %w", err)
			}

			if err := platform.Audit(tx, actor, "", "SaveManifestDraft", "manifest", newID, "Succeeded", map[string]any{
				"node_id":      nodeID,
				"version":      int64(1),
				"interval_sec": intervalSec,
				"mode":         "create",
				"revision":     1,
			}); err != nil {
				return fmt.Errorf("写入基线创建审计日志失败: %w", err)
			}

			detail = openapi.ManifestDetail{
				ManifestId:     newID,
				Version:        1,
				Revision:       1,
				NodeId:         nodeID,
				Name:           name,
				Status:         "Draft",
				ScheduleStatus: "Stopped",
				YamlContent:    yamlContent,
				IntervalSec:    intervalSec,
				OpsIntent:      opsIntent,
			}
			return nil
		}

		var (
			existingNodeID string
			status         string
			currentVersion int64
			revision       int64
		)
		err := tx.QueryRowContext(ctx, `
			SELECT node_id, status, current_version, revision
			FROM manifests
			WHERE id = ?
		`, manifestID).Scan(&existingNodeID, &status, &currentVersion, &revision)
		if errors.Is(err, sql.ErrNoRows) {
			return platform.NotFound("基线不存在")
		}
		if err != nil {
			return fmt.Errorf("查询基线失败: %w", err)
		}

		if status != "Draft" && status != "Suspended" {
			if status == "Active" {
				return platform.Bad("请先暂停基线再编辑")
			}
			if status == "Deleted" {
				return platform.Bad("已删除基线不可编辑")
			}
			return platform.Bad("当前基线状态不可编辑")
		}
		if existingNodeID != nodeID {
			return platform.Bad("不允许原地更换目标节点，请为新节点创建新基线")
		}
		if err := manifestCheckNodeActive(ctx, tx, nodeID); err != nil {
			return err
		}
		if currentVersion != expectedVersion {
			return platform.Bad("基线版本已过时，请刷新后重试")
		}

		if *r.Revision != revision {
			return platform.Bad("请刷新并提交当前基线修订号")
		}
		if err := checkManifestWork(tx, manifestID, false); err != nil {
			return err
		}
		nextVersion := currentVersion + 1
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO manifest_versions (
				manifest_id, version, name, yaml_content, ops_intent, interval_sec,
				created_by, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, manifestID, nextVersion, name, yamlContent, opsIntent, intervalSec, actor, now); err != nil {
			return fmt.Errorf("写入基线新版本失败: %w", err)
		}

		res, err := tx.ExecContext(ctx, `
			UPDATE manifests
			SET name = ?, current_version = ?, updated_at = ?, revision=revision+1,
                status='Draft', schedule_status='Stopped', schedule_error=NULL,
                activation_request_id=NULL, activation_probe_id=NULL
			WHERE id = ? AND node_id = ? AND status IN ('Draft','Suspended') AND current_version = ? AND revision=?
		`, name, nextVersion, now, manifestID, existingNodeID, expectedVersion, revision)
		if err != nil {
			return fmt.Errorf("更新基线当前版本指针失败: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("校验基线更新影响行数失败: %w", err)
		}
		if affected != 1 {
			return platform.Bad("基线状态或版本已变化，请刷新后重试")
		}

		if err := platform.Audit(tx, actor, "", "SaveManifestDraft", "manifest", manifestID, "Succeeded", map[string]any{
			"node_id":      existingNodeID,
			"prev_version": expectedVersion,
			"version":      nextVersion,
			"interval_sec": intervalSec,
			"mode":         "update",
			"from":         status,
			"revision":     revision + 1,
		}); err != nil {
			return fmt.Errorf("写入基线草稿保存审计日志失败: %w", err)
		}

		detail = openapi.ManifestDetail{
			ManifestId:     manifestID,
			Version:        nextVersion,
			NodeId:         existingNodeID,
			Name:           name,
			Status:         "Draft",
			ScheduleStatus: "Stopped",
			Revision:       revision + 1,
			YamlContent:    yamlContent,
			IntervalSec:    intervalSec,
			OpsIntent:      opsIntent,
		}
		return nil
	})
	if err != nil {
		return openapi.ManifestDetail{}, err
	}
	return detail, nil
}

// ListManifestSummaries lists non-deleted manifests, optionally filtered by node_id.
func (s *Service) ListManifestSummaries(ctx context.Context, nodeID string) ([]openapi.ManifestSummary, error) {
	ctx = manifestNormalizeCtx(ctx)
	nodeID = strings.TrimSpace(nodeID)

	var (
		rows *sql.Rows
		err  error
	)
	if nodeID != "" {
		rows, err = s.DB.QueryContext(ctx, `
			SELECT id, current_version, revision, node_id, name, status, schedule_status, schedule_error
			FROM manifests
			WHERE status <> 'Deleted' AND node_id = ?
			ORDER BY updated_at DESC, created_at DESC, id ASC
		`, nodeID)
	} else {
		rows, err = s.DB.QueryContext(ctx, `
			SELECT id, current_version, revision, node_id, name, status, schedule_status, schedule_error
			FROM manifests
			WHERE status <> 'Deleted'
			ORDER BY updated_at DESC, created_at DESC, id ASC
		`)
	}
	if err != nil {
		return nil, fmt.Errorf("查询基线列表失败: %w", err)
	}
	defer rows.Close()

	items := make([]openapi.ManifestSummary, 0)
	for rows.Next() {
		var (
			item          openapi.ManifestSummary
			scheduleError sql.NullString
		)
		if err := rows.Scan(
			&item.ManifestId,
			&item.Version, &item.Revision,
			&item.NodeId,
			&item.Name,
			&item.Status,
			&item.ScheduleStatus,
			&scheduleError,
		); err != nil {
			return nil, fmt.Errorf("读取基线摘要记录失败: %w", err)
		}
		item.ScheduleError = manifestNullStringPtr(scheduleError)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历基线列表失败: %w", err)
	}
	return items, nil
}

// GetManifestDetail loads the current version content and schedule state of a manifest.
func (s *Service) GetManifestDetail(ctx context.Context, manifestID string) (openapi.ManifestDetail, error) {
	ctx = manifestNormalizeCtx(ctx)
	manifestID = strings.TrimSpace(manifestID)
	if manifestID == "" {
		return openapi.ManifestDetail{}, platform.Bad("manifest_id 不能为空")
	}

	var (
		detail        openapi.ManifestDetail
		scheduleError sql.NullString
	)
	err := s.DB.QueryRowContext(ctx, `
		SELECT m.id, m.current_version, m.revision, m.node_id, m.name, m.status, m.schedule_status, m.schedule_error,
		       mv.yaml_content, mv.interval_sec, mv.ops_intent
		FROM manifests m
		JOIN manifest_versions mv ON mv.manifest_id = m.id AND mv.version = m.current_version
		WHERE m.id = ? AND m.status<>'Deleted'
	`, manifestID).Scan(
		&detail.ManifestId,
		&detail.Version, &detail.Revision,
		&detail.NodeId,
		&detail.Name,
		&detail.Status,
		&detail.ScheduleStatus,
		&scheduleError,
		&detail.YamlContent,
		&detail.IntervalSec,
		&detail.OpsIntent,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return openapi.ManifestDetail{}, platform.NotFound("基线不存在")
	}
	if err != nil {
		return openapi.ManifestDetail{}, fmt.Errorf("查询基线详情失败: %w", err)
	}
	detail.ScheduleError = manifestNullStringPtr(scheduleError)
	return detail, nil
}

// EnsureManifestDryRunTarget verifies that a dry-run request targets an existing Draft manifest's current version on an active node.
func (s *Service) EnsureManifestDryRunTarget(ctx context.Context, r openapi.DryRunRequest) (string, error) {
	ctx = manifestNormalizeCtx(ctx)
	manifestID := strings.TrimSpace(r.ManifestId)
	if manifestID == "" {
		return "", platform.Bad("manifest_id 不能为空")
	}
	if r.Version < 1 {
		return "", platform.Bad("基线版本必须为大于 0 的整数")
	}

	var (
		status         string
		currentVersion int64
		removedAt      sql.NullInt64
		versionExists  int
	)
	err := s.DB.QueryRowContext(ctx, `
		SELECT m.status, m.current_version, n.removed_at,
		       EXISTS(SELECT 1 FROM manifest_versions mv WHERE mv.manifest_id = m.id AND mv.version = ?)
		FROM manifests m
		JOIN nodes n ON n.id = m.node_id
		WHERE m.id = ?
	`, r.Version, manifestID).Scan(&status, &currentVersion, &removedAt, &versionExists)
	if errors.Is(err, sql.ErrNoRows) {
		return "", platform.NotFound("基线不存在")
	}
	if err != nil {
		return "", fmt.Errorf("校验试运行目标基线失败: %w", err)
	}
	if removedAt.Valid {
		return "", platform.Bad("目标节点已移除，无法执行试运行")
	}
	if status != "Draft" {
		return "", platform.Bad("仅 Draft 草稿基线允许发起试运行")
	}
	if versionExists == 0 || currentVersion != r.Version {
		return "", platform.Bad("草稿版本已过时或不匹配，请先保存最新草稿后再试运行")
	}
	return manifestID, nil
}

// RecordManifestDryRunAudit writes a best-effort audit trail for a completed dry-run probe.
func (s *Service) RecordManifestDryRunAudit(ctx context.Context, actor, manifestID string, version int64, report openapi.DryRunReport) {
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(manifestNormalizeCtx(ctx)), 3*time.Second)
	defer cancel()

	actor = strings.TrimSpace(actor)
	_ = s.Tx(auditCtx, func(tx *sql.Tx) error {
		return platform.Audit(tx, actor, "", "DryRunManifest", "manifest", manifestID, report.Status, map[string]any{
			"node_id":  report.NodeId,
			"version":  version,
			"probe_id": report.ProbeId,
			"status":   report.Status,
		})
	})
}

// Only DryRun evidence can be selected for activation.
func (s *Service) GetManifestDryRunReport(ctx context.Context, probeID string) (openapi.DryRunReport, error) {
	d, err := s.manifestProbe(ctx, probeID)
	if err != nil {
		return openapi.DryRunReport{}, err
	}
	if d.Purpose != "DryRun" || d.FinishedAt == nil {
		return openapi.DryRunReport{}, platform.NotFound("试运行报告不存在")
	}
	return openapi.DryRunReport{
		ManifestId:   d.ManifestId,
		Version:      d.ManifestVersion,
		ProbeId:      d.ProbeId,
		NodeId:       d.NodeId,
		FinishedAt:   *d.FinishedAt,
		Observations: d.Observations,
		Status:       d.Status,
		ValidUntil:   d.ValidUntil,
		IsConverged:  d.IsConverged,
		Error:        d.Error,
	}, nil
}

// ActivateManifestVersion idempotently activates a Draft manifest using a valid DryRun report
// and enqueues RegisterSchedule atomically. Same-param retries always return the immutable initial receipt.
func (s *Service) ActivateManifestVersion(ctx context.Context, actor string, r openapi.ActivateManifestRequest) (openapi.ActivationResult, error) {
	ctx = manifestNormalizeCtx(ctx)
	requestID := strings.TrimSpace(r.RequestId)
	manifestID := strings.TrimSpace(r.ManifestId)
	probeID := strings.TrimSpace(r.ProbeId)
	version := r.Version
	actor = strings.TrimSpace(actor)

	if requestID == "" {
		return openapi.ActivationResult{}, platform.Bad("request_id 不能为空")
	}
	if manifestID == "" {
		return openapi.ActivationResult{}, platform.Bad("manifest_id 不能为空")
	}
	if probeID == "" {
		return openapi.ActivationResult{}, platform.Bad("probe_id 不能为空")
	}
	if version < 1 || r.Revision < 1 {
		return openapi.ActivationResult{}, platform.Bad("内容版本和修订号必须为正整数")
	}

	var receipt openapi.ActivationResult
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		op := manifestOperation{requestID: requestID, manifestID: manifestID, action: "activate", probeID: probeID, version: version, revision: r.Revision}
		if ok, err := op.replay(tx, &receipt); err != nil || ok {
			return err
		}

		// 2. First-time acceptance: verify manifest is Draft at matching version on an active, unblocked node.
		var (
			manifestNodeID  string
			manifestName    string
			manifestStatus  string
			revision        int64
			currentVersion  int64
			removedAt       sql.NullInt64
			hostKeyMismatch int
		)
		err := tx.QueryRowContext(ctx, `
			SELECT m.node_id, m.name, m.status, m.current_version, m.revision,n.removed_at, n.host_key_mismatch
			FROM manifests m
			JOIN nodes n ON n.id = m.node_id
			WHERE m.id = ?
		`, manifestID).Scan(
			&manifestNodeID,
			&manifestName,
			&manifestStatus,
			&currentVersion, &revision,
			&removedAt,
			&hostKeyMismatch,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return platform.NotFound("基线不存在")
		}
		if err != nil {
			return fmt.Errorf("查询待激活基线失败: %w", err)
		}

		if manifestStatus != "Draft" {
			if manifestStatus == "Active" {
				return platform.Bad("基线已激活，无法重复激活")
			}
			return platform.Bad("仅 Draft 草稿状态基线允许激活")
		}
		if currentVersion != version || r.Revision != revision {
			return platform.Bad("基线版本已过时，请使用最新草稿版本试运行后再激活")
		}
		if removedAt.Valid {
			return platform.Bad("目标节点已移除，无法激活基线")
		}
		if hostKeyMismatch != 0 {
			return platform.Bad("目标节点 SSH 主机指纹变化，已阻断远程操作，请核实后重新注册节点")
		}

		// 3. Verify dry-run probe belongs to the same node, manifest, and version, succeeded, and is not expired.
		var (
			probeManifestID  sql.NullString
			probeManifestVer sql.NullInt64
			probeNodeID      string
			probePurpose     string
			probeStatus      string
			probeValidUntil  sql.NullInt64
		)
		err = tx.QueryRowContext(ctx, `
			SELECT manifest_id, manifest_version, node_id, purpose, status, valid_until
			FROM probe_runs
			WHERE id = ?
		`, probeID).Scan(
			&probeManifestID,
			&probeManifestVer,
			&probeNodeID,
			&probePurpose,
			&probeStatus,
			&probeValidUntil,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return platform.Bad("试运行报告不存在，请先对当前草稿版本执行试运行")
		}
		if err != nil {
			return fmt.Errorf("查询试运行报告失败: %w", err)
		}

		if probePurpose != "DryRun" {
			return platform.Bad("仅试运行（DryRun）报告可用于激活基线")
		}
		if !probeManifestID.Valid || probeManifestID.String != manifestID ||
			!probeManifestVer.Valid || probeManifestVer.Int64 != version ||
			probeNodeID != manifestNodeID {
			return platform.Bad("试运行报告与当前节点或基线草稿版本不匹配，请重新试运行")
		}
		if probeStatus != "Succeeded" {
			return platform.Bad("试运行报告未采集成功，不能用于激活基线")
		}

		now := platform.Now()
		if !probeValidUntil.Valid || probeValidUntil.Int64 <= now {
			return platform.Bad("试运行报告已过期，请重新执行试运行后再激活")
		}

		// 4. Atomically transition manifest to Active + Pending schedule, enqueue RegisterSchedule, and audit.
		res, err := tx.ExecContext(ctx, `
			UPDATE manifests
			SET status = 'Active', revision=revision+1,
			    schedule_status = 'Pending',
			    schedule_error = NULL,
			    activation_request_id = ?,
			    activation_probe_id = ?,
			    updated_at = ?
			WHERE id = ? AND status = 'Draft' AND current_version = ? AND activation_request_id IS NULL AND revision=?
		`, requestID, probeID, now, manifestID, version, revision)
		if err != nil {
			return fmt.Errorf("激活基线更新状态失败: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("校验基线激活更新影响行数失败: %w", err)
		}
		if affected != 1 {
			return platform.Bad("基线状态或版本已变化，无法完成激活")
		}

		if err := registerManifestSchedule(tx, manifestID, revision+1); err != nil {
			return fmt.Errorf("登记周期探测调度任务失败: %w", err)
		}

		if err := platform.Audit(tx, actor, requestID, "ActivateManifest", "manifest", manifestID, "Succeeded", map[string]any{
			"node_id":  manifestNodeID,
			"version":  version,
			"probe_id": probeID,
			"revision": revision + 1,
		}); err != nil {
			return fmt.Errorf("写入基线激活审计日志失败: %w", err)
		}

		receipt = openapi.ActivationResult{
			ManifestId:     manifestID,
			Version:        version,
			Revision:       revision + 1,
			NodeId:         manifestNodeID,
			Name:           manifestName,
			Status:         "Active",
			ScheduleStatus: "Pending",
			ScheduleError:  nil,
			RequestId:      requestID,
			ProbeId:        probeID,
		}
		return op.record(tx, receipt)
	})
	if err != nil {
		return openapi.ActivationResult{}, err
	}
	return receipt, nil
}

// GetManifestActivation returns live scheduling for the current activation.
// Never present the status or version of a replacement as the old activation.
func (s *Service) GetManifestActivation(ctx context.Context, requestID string) (openapi.ActivationResult, error) {
	var result openapi.ActivationResult
	var raw, status, schedule string
	var rev int64
	var current, reason sql.NullString
	err := s.QueryRowContext(ctx, `SELECT o.receipt_json,m.activation_request_id,m.status,m.schedule_status,m.schedule_error,m.revision
   FROM manifest_operations o JOIN manifests m ON m.id=o.manifest_id
   WHERE o.request_id=? AND o.operation='activate'`, requestID).Scan(&raw, &current, &status, &schedule, &reason, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return result, platform.NotFound("未找到对应的基线激活记录")
	}
	if err != nil {
		return result, err
	}
	if err = json.Unmarshal([]byte(raw), &result); err != nil {
		return result, err
	}
	if current.String == requestID {
		result.Status, result.ScheduleStatus, result.ScheduleError, result.Revision = status, schedule, manifestNullStringPtr(reason), rev
	} else {
		result.Status, result.ScheduleStatus = "Suspended", "Stopped"
		if status == "Deleted" {
			result.Status = "Deleted"
		}
	}
	return result, nil
}

func manifestValidateInput(nodeID, name string, intervalSec int32, yamlContent string) []openapi.ValidationIssue {
	var issues []openapi.ValidationIssue

	if strings.TrimSpace(nodeID) == "" {
		issues = append(issues, openapi.ValidationIssue{
			Field:   manifestStrPtr("node_id"),
			Message: "目标节点标识不能为空",
		})
	}
	if strings.TrimSpace(name) == "" {
		issues = append(issues, openapi.ValidationIssue{
			Field:   manifestStrPtr("name"),
			Message: "基线名称不能为空",
		})
	}
	if intervalSec < 1 {
		issues = append(issues, openapi.ValidationIssue{
			Field:   manifestStrPtr("interval_sec"),
			Message: "探测周期必须为大于 0 的整数秒",
		})
	}

	if strings.TrimSpace(yamlContent) == "" {
		issues = append(issues, openapi.ValidationIssue{
			Field:   manifestStrPtr("yaml_content"),
			Message: "基线 YAML 内容不能为空",
		})
		return issues
	}

	rules, yamlIssues := ParseRules(yamlContent)
	if len(yamlIssues) > 0 {
		for _, iss := range yamlIssues {
			if iss.Line == nil && (iss.Field == nil || strings.TrimSpace(*iss.Field) == "") {
				iss.Field = manifestStrPtr("yaml_content")
			}
			if strings.TrimSpace(iss.Message) == "" {
				iss.Message = "YAML 规则校验失败"
			}
			issues = append(issues, iss)
		}
	} else if len(rules) == 0 {
		issues = append(issues, openapi.ValidationIssue{
			Field:   manifestStrPtr("rules"),
			Message: "基线至少需要声明一条有效规则",
		})
	}

	return issues
}

func manifestCheckNodeActive(ctx context.Context, tx *sql.Tx, nodeID string) error {
	var removedAt sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT removed_at FROM nodes WHERE id = ?`, nodeID).Scan(&removedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return platform.NotFound("目标节点不存在")
	}
	if err != nil {
		return fmt.Errorf("查询目标节点失败: %w", err)
	}
	if removedAt.Valid {
		return platform.Bad("目标节点已移除，无法保存基线")
	}
	return nil
}

func manifestDecodeObservations(evidenceJSON string) ([]openapi.RuleObservation, error) {
	if strings.TrimSpace(evidenceJSON) == "" {
		return make([]openapi.RuleObservation, 0), nil
	}
	var ev manifestStoredEvidence
	if err := json.Unmarshal([]byte(evidenceJSON), &ev); err != nil {
		return nil, err
	}
	out := make([]openapi.RuleObservation, 0, len(ev.Observations))
	for _, obs := range ev.Observations {
		out = append(out, openapi.RuleObservation{
			RuleKey:  obs.RuleKey,
			Expected: obs.Expected,
			Actual:   obs.Actual,
			Drifted:  obs.Drifted,
		})
	}
	return out, nil
}

func manifestStrPtr(v string) *string {
	return &v
}

func manifestNullStringPtr(ns sql.NullString) *string {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	s := ns.String
	return &s
}

func manifestNormalizeCtx(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

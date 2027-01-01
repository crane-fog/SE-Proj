package infra

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"simple-ops/internal/openapi"
	"simple-ops/internal/platform"
)

// request_id is shared across all four operations. Always replay before
// testing current state: retries can arrive after further state changes.
type manifestOperation struct {
	requestID, manifestID, action, probeID string
	version                                int64
	revision                               int64
}

func (o manifestOperation) replay(tx *sql.Tx, result any) (bool, error) {
	var id, action, probe, raw string
	var version int64
	var rev int64
	err := tx.QueryRow(`SELECT manifest_id,operation,version,expected_revision,coalesce(probe_id,''),receipt_json
 FROM manifest_operations WHERE request_id=?`, o.requestID).Scan(&id, &action, &version, &rev, &probe, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if o.manifestID != id || o.action != action || version != o.version || probe != o.probeID ||
		rev != o.revision {
		return false, platform.Bad("该请求标识已用于其他操作或参数，请刷新基线")
	}
	return true, json.Unmarshal([]byte(raw), result)
}

func (o manifestOperation) record(tx *sql.Tx, result any) error {
	_, err := tx.Exec(`INSERT INTO manifest_operations
 (request_id,manifest_id,operation,version,expected_revision,probe_id,receipt_json,created_at)
 VALUES(?,?,?,?,?,nullif(?,''),?,?)`, o.requestID, o.manifestID, o.action, o.version, o.revision, o.probeID, platform.JSON(result), platform.Now())
	return err
}

func registerManifestSchedule(tx *sql.Tx, id string, revision int64) error {
	return platform.Enqueue(tx, "RegisterSchedule", fmt.Sprintf("schedule:%s:%d", id, revision),
		map[string]any{"manifest_id": id, "revision": revision})
}

// A rule key may be reused by a later version. Do not orphan open incidents
// or allow an old plan to operate on a different rule definition.
func checkManifestWork(tx *sql.Tx, id string, allowOpen bool) error {
	var open, busy bool
	err := tx.QueryRow(`SELECT
 EXISTS(SELECT 1 FROM incidents WHERE manifest_id=? AND status<>'Resolved'),
 EXISTS(SELECT 1 FROM incidents i WHERE i.manifest_id=? AND
  (i.status='Executing' OR EXISTS(SELECT 1 FROM plans p JOIN executions e ON e.plan_id=p.id
   WHERE p.incident_id=i.id AND e.phase IN ('Queued','PreChecking','Running','Verifying','TimeoutUncertain','ManualReview'))))`, id, id).Scan(&open, &busy)
	if err != nil {
		return err
	}
	if busy {
		return platform.Bad("基线有关联修复正在执行或等待隔离核查，请先完成处置")
	}
	if !allowOpen && open {
		return platform.Bad("基线仍有关联故障未关闭，请先在故障事件中完成处置")
	}
	return nil
}

func (s *Service) PauseManifest(ctx context.Context, actor string, r openapi.ManifestActionRequest) (any, error) {
	return s.changeManifest(ctx, actor, "pause", r)
}
func (s *Service) ResumeManifest(ctx context.Context, actor string, r openapi.ManifestActionRequest) (any, error) {
	return s.changeManifest(ctx, actor, "resume", r)
}
func (s *Service) DeleteManifest(ctx context.Context, actor string, r openapi.ManifestActionRequest) (any, error) {
	return s.changeManifest(ctx, actor, "delete", r)
}

func (s *Service) changeManifest(ctx context.Context, actor, action string, r openapi.ManifestActionRequest) (openapi.ManifestSummary, error) {
	var m openapi.ManifestSummary
	if r.RequestId == "" || r.ManifestId == "" || r.Version < 1 || r.Revision < 1 {
		return m, platform.Bad("请提供有效的基线标识、版本、修订号及请求标识")
	}
	op := manifestOperation{requestID: r.RequestId, manifestID: r.ManifestId, action: action, version: r.Version, revision: r.Revision}
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		if ok, err := op.replay(tx, &m); err != nil || ok {
			return err
		}
		var blocked bool
		err := tx.QueryRow(`SELECT m.id,m.name,m.node_id,m.current_version,m.revision,m.status,
   n.removed_at IS NOT NULL OR n.host_key_mismatch<>0
   FROM manifests m JOIN nodes n ON n.id=m.node_id WHERE m.id=? AND m.status<>'Deleted'`, r.ManifestId).
			Scan(&m.ManifestId, &m.Name, &m.NodeId, &m.Version, &m.Revision, &m.Status, &blocked)
		if errors.Is(err, sql.ErrNoRows) {
			return platform.NotFound("基线不存在或已删除")
		}
		if err != nil {
			return err
		}
		if m.Version != r.Version || m.Revision != r.Revision {
			return platform.Bad("基线已变化，请刷新后重试")
		}
		previous := m.Status
		var audit string
		switch action {
		case "pause":
			if previous != "Active" {
				return platform.Bad("只能暂停已激活的基线")
			}
			m.Status, m.ScheduleStatus, audit = "Suspended", "Stopped", "PauseManifest"
		case "resume":
			if previous != "Suspended" {
				return platform.Bad("只能恢复已暂停且未修改的基线")
			}
			if blocked {
				return platform.Bad("节点已移除或主机指纹异常，无法恢复基线")
			}
			m.Status, m.ScheduleStatus, audit = "Active", "Pending", "ResumeManifest"
		case "delete":
			if previous != "Draft" && previous != "Suspended" {
				return platform.Bad("请先暂停基线再删除")
			}
			m.Status, m.ScheduleStatus, audit = "Deleted", "Stopped", "DeleteManifest"
		default:
			return platform.Bad("未知基线操作")
		}
		if err = checkManifestWork(tx, m.ManifestId, action != "delete"); err != nil {
			return err
		}
		res, err := tx.Exec(`UPDATE manifests SET status=?,schedule_status=?,schedule_error=NULL,
    revision=revision+1,updated_at=? WHERE id=? AND current_version=? AND revision=? AND status=?`,
			m.Status, m.ScheduleStatus, platform.Now(), m.ManifestId, m.Version, m.Revision, previous)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return platform.Bad("基线已变化，请刷新后重试")
		}
		m.Revision++
		if action == "resume" {
			if err = registerManifestSchedule(tx, m.ManifestId, m.Revision); err != nil {
				return err
			}
		}
		if err = op.record(tx, m); err != nil {
			return err
		}
		return platform.Audit(tx, actor, r.RequestId, audit, "manifest", m.ManifestId, "Succeeded", map[string]any{
			"from": previous, "to": m.Status, "version": m.Version, "revision": m.Revision,
		})
	})
	return m, err
}

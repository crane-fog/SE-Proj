package infra

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"simple-ops/internal/openapi"
	"simple-ops/internal/platform"
)

// Bind the keyset position to a list and its filters. A cursor is a position,
// never a source of authorization or SQL expressions.
type historyPosition struct {
	Scope string `json:"s"`
	Key   int64  `json:"k"`
	ID    string `json:"i,omitempty"`
}

func (p historyPosition) next(key int64, id string) *string {
	p.Key, p.ID = key, id
	encoded := base64.RawURLEncoding.EncodeToString([]byte(platform.JSON(p)))
	return &encoded
}

func historyParams(q url.Values, probes bool) (int, historyPosition, error) {
	var pos historyPosition
	allowed := map[string]bool{"manifest_id": true, "limit": true, "cursor": true, "version": probes, "purpose": probes, "status": probes, "is_converged": probes}
	filters := url.Values{}
	for k, values := range q {
		if !allowed[k] || len(values) != 1 || values[0] == "" {
			return 0, pos, platform.Bad("历史查询参数缺失、重复或不支持")
		}
		if k != "cursor" && k != "limit" {
			filters.Set(k, values[0])
		}
	}
	scope := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(probes, ":", filters.Encode()))))

	limit := 20
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > 100 {
			return 0, pos, platform.Bad("每页记录数须为 1 到 100 的整数")
		}
		limit = n
	}
	if cursor := q.Get("cursor"); cursor != "" {
		if len(cursor) > 256 {
			return 0, pos, platform.Bad("分页游标过长")
		}
		b, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(b, &pos) != nil || pos.Scope != scope || pos.Key < 1 ||
			(probes && (len(pos.ID) != 36 || uuid.Validate(pos.ID) != nil)) || (!probes && pos.ID != "") {
			return 0, pos, platform.Bad("分页游标无效或筛选条件已变化，请重新查询")
		}
	}
	pos.Scope = scope
	return limit, pos, nil
}

func (s *Service) historyExists(ctx context.Context, id string) error {
	var exists bool
	if err := s.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM manifests WHERE id=?)", id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return platform.NotFound("基线不存在")
	}
	return nil
}

func (s *Service) ListManifestProbes(ctx context.Context, q url.Values) (any, error) {
	limit, pos, err := historyParams(q, true)
	if err != nil {
		return nil, err
	}
	id := q.Get("manifest_id")
	args := []any{id}
	query := `SELECT id,manifest_id,manifest_version,node_id,purpose,status,is_converged,started_at,finished_at,
  coalesce(json_array_length(evidence_json,'$.observations'),0),
  (SELECT count(*) FROM json_each(evidence_json,'$.observations') WHERE json_extract(value,'$.drifted')=1)
  FROM probe_runs WHERE manifest_id=?`
	if q.Has("version") {
		v, err := strconv.ParseInt(q.Get("version"), 10, 64)
		if err != nil || v < 1 {
			return nil, platform.Bad("基线版本必须是正整数")
		}
		query += " AND manifest_version=?"
		args = append(args, v)
	}
	if v := q.Get("purpose"); v != "" {
		switch v {
		case "DryRun", "Periodic", "PreCheck", "Verify", "Manual":
		default:
			return nil, platform.Bad("未知探测类型")
		}
		query += " AND purpose=?"
		args = append(args, v)
	}
	if v := q.Get("status"); v != "" {
		switch v {
		case "Succeeded", "Failed", "Timeout":
		default:
			return nil, platform.Bad("未知探测状态")
		}
		query += " AND status=?"
		args = append(args, v)
	}
	if v := q.Get("is_converged"); v != "" {
		if v != "true" && v != "false" {
			return nil, platform.Bad("请使用 true 或 false 筛选收敛状态")
		}
		query += " AND is_converged=?"
		args = append(args, v == "true")
	}
	if pos.ID != "" {
		query += " AND (started_at,id)<(?,?)"
		args = append(args, pos.Key, pos.ID)
	}
	if err = s.historyExists(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.QueryContext(ctx, query+" ORDER BY started_at DESC,id DESC LIMIT ?", append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := openapi.ManifestProbePage{Items: make([]openapi.ManifestProbeSummary, 0, limit)}
	for rows.Next() {
		if len(page.Items) == limit {
			last := page.Items[limit-1]
			page.HasMore, page.NextCursor = true, pos.next(last.StartedAt, last.ProbeId)
			break
		}
		var item openapi.ManifestProbeSummary
		if err = rows.Scan(&item.ProbeId, &item.ManifestId, &item.ManifestVersion, &item.NodeId, &item.Purpose, &item.Status,
			&item.IsConverged, &item.StartedAt, &item.FinishedAt, &item.RuleCount, &item.DriftCount); err != nil {
			return nil, err
		}
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}

func (s *Service) ManifestProbeDetail(ctx context.Context, id string) (any, error) {
	return s.manifestProbe(ctx, id)
}

func (s *Service) manifestProbe(ctx context.Context, id string) (*openapi.ManifestProbeDetail, error) {
	var d openapi.ManifestProbeDetail
	var evidence string
	err := s.QueryRowContext(ctx, `SELECT p.id,p.manifest_id,p.manifest_version,p.node_id,p.purpose,p.status,
  p.is_converged,p.started_at,p.finished_at,p.valid_until,p.error,p.evidence_json,coalesce(v.name,'')
  FROM probe_runs p JOIN manifest_versions v ON v.manifest_id=p.manifest_id AND v.version=p.manifest_version
  WHERE p.id=?`, id).Scan(&d.ProbeId, &d.ManifestId, &d.ManifestVersion, &d.NodeId, &d.Purpose, &d.Status,
		&d.IsConverged, &d.StartedAt, &d.FinishedAt, &d.ValidUntil, &d.Error, &evidence, &d.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.NotFound("未找到基线探测记录")
	}
	if err != nil {
		return nil, err
	}
	d.Observations, err = manifestDecodeObservations(evidence)
	if err != nil {
		return nil, err
	}
	d.RuleCount = int32(len(d.Observations))
	for _, obs := range d.Observations {
		if obs.Drifted {
			d.DriftCount++
		}
	}
	return &d, nil
}

func (s *Service) ListManifestVersions(ctx context.Context, q url.Values) (any, error) {
	limit, pos, err := historyParams(q, false)
	if err != nil {
		return nil, err
	}
	id := q.Get("manifest_id")
	if err = s.historyExists(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.QueryContext(ctx, `SELECT manifest_id,version,coalesce(name,''),interval_sec,created_at FROM manifest_versions
 WHERE manifest_id=? AND (?=0 OR version<?) ORDER BY version DESC LIMIT ?`, id, pos.Key, pos.Key, limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := openapi.ManifestVersionPage{Items: make([]openapi.ManifestVersionSummary, 0, limit)}
	for rows.Next() {
		if len(page.Items) == limit {
			page.HasMore, page.NextCursor = true, pos.next(page.Items[limit-1].Version, "")
			break
		}
		var v openapi.ManifestVersionSummary
		if err = rows.Scan(&v.ManifestId, &v.Version, &v.Name, &v.IntervalSec, &v.CreatedAt); err != nil {
			return nil, err
		}
		page.Items = append(page.Items, v)
	}
	return page, rows.Err()
}

func (s *Service) ManifestVersionDetail(ctx context.Context, id string, version int64) (any, error) {
	var d openapi.ManifestVersionDetail
	err := s.QueryRowContext(ctx, `SELECT manifest_id,version,coalesce(name,''),interval_sec,created_at,yaml_content,ops_intent
 FROM manifest_versions WHERE manifest_id=? AND version=?`, id, version).
		Scan(&d.ManifestId, &d.Version, &d.Name, &d.IntervalSec, &d.CreatedAt, &d.YamlContent, &d.OpsIntent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.NotFound("基线版本不存在")
	}
	return d, err
}

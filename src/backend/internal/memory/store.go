package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"simple-ops/internal/openapi"
	"simple-ops/internal/platform"
	"simple-ops/internal/security"
)

const (
	defaultMaxCleanBytes = 65536
	maxChainDepth        = 64
)

type memoryRow struct {
	ID               string
	SourceIncidentID string
	DistillationKey  string
	Status           string
	SymptomKeywords  []string
	RootCause        string
	RemediationSteps []string
	ScopeTags        []string
	Decision         sql.NullString
	TargetMemoryID   sql.NullString
	SupersededBy     sql.NullString
	IsModified       bool
	Version          int64
	ConfirmedBy      sql.NullString
	ConfirmedAt      sql.NullInt64
	HitCount         int32
	LastVerifiedAt   sql.NullInt64
	CreatedAt        int64
	UpdatedAt        int64
}

func (m memoryRow) toActiveMemory() openapi.ActiveMemory {
	res := openapi.ActiveMemory{
		MemoryId:         m.ID,
		Version:          m.Version,
		SymptomKeywords:  nonNilSlice(m.SymptomKeywords),
		RootCause:        m.RootCause,
		RemediationSteps: nonNilSlice(m.RemediationSteps),
		ScopeTags:        nonNilSlice(m.ScopeTags),
		SourceIncidentId: m.SourceIncidentID,
		Status:           m.Status,
		HitCount:         m.HitCount,
	}
	if m.LastVerifiedAt.Valid {
		v := m.LastVerifiedAt.Int64
		res.LastVerifiedAt = &v
	}
	return res
}

type rowScanner interface {
	Scan(dest ...any) error
}

const memorySelectColumns = `id, source_incident_id, distillation_key, status,
	symptom_keywords_json, root_cause, remediation_steps_json, scope_tags_json,
	decision, target_memory_id, superseded_by, is_modified,
	version, confirmed_by, confirmed_at, hit_count, last_verified_at,
	created_at, updated_at`

func scanMemoryRow(sc rowScanner) (memoryRow, error) {
	var m memoryRow
	var keywordsJSON, stepsJSON, tagsJSON string
	var isModified int
	var hitCount int64

	err := sc.Scan(
		&m.ID,
		&m.SourceIncidentID,
		&m.DistillationKey,
		&m.Status,
		&keywordsJSON,
		&m.RootCause,
		&stepsJSON,
		&tagsJSON,
		&m.Decision,
		&m.TargetMemoryID,
		&m.SupersededBy,
		&isModified,
		&m.Version,
		&m.ConfirmedBy,
		&m.ConfirmedAt,
		&hitCount,
		&m.LastVerifiedAt,
		&m.CreatedAt,
		&m.UpdatedAt,
	)
	if err != nil {
		return memoryRow{}, err
	}

	m.SymptomKeywords, err = unmarshalStringArray(keywordsJSON)
	if err != nil {
		return memoryRow{}, fmt.Errorf("解析记忆症状关键词失败: %w", err)
	}
	m.RemediationSteps, err = unmarshalStringArray(stepsJSON)
	if err != nil {
		return memoryRow{}, fmt.Errorf("解析记忆修复步骤失败: %w", err)
	}
	m.ScopeTags, err = unmarshalStringArray(tagsJSON)
	if err != nil {
		return memoryRow{}, fmt.Errorf("解析记忆范围标签失败: %w", err)
	}
	m.IsModified = isModified != 0
	m.HitCount = int32(hitCount)
	return m, nil
}

func loadMemoryRowTx(ctx context.Context, tx *sql.Tx, id string) (memoryRow, error) {
	row := tx.QueryRowContext(ctx, `SELECT `+memorySelectColumns+` FROM memories WHERE id = ?`, id)
	return scanMemoryRow(row)
}

func (s *Service) policyCleaner(ctx context.Context) func(string) string {
	p, _ := s.Policy(ctx)
	return func(text string) string {
		return cleanWithPolicy(p, text)
	}
}

func cleanWithPolicy(p security.Policy, text string) string {
	if p.MaxBytes > 0 {
		return p.Clean(text)
	}
	return security.Redact(text, p.Rules, defaultMaxCleanBytes)
}

func nonNilSlice(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

func marshalStringArray(items []string) (string, error) {
	if items == nil {
		items = []string{}
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func unmarshalStringArray(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return []string{}, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	if out == nil {
		return []string{}, nil
	}
	return out, nil
}

func sanitizeStringList(items []string, fieldName string, minItems int, dedup bool, clean func(string) string) ([]string, error) {
	if items == nil {
		if minItems > 0 {
			return nil, platform.Bad(fmt.Sprintf("%s不能为空", fieldName))
		}
		return []string{}, nil
	}
	if len(items) < minItems {
		return nil, platform.Bad(fmt.Sprintf("%s至少需要 %d 项", fieldName, minItems))
	}

	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			return nil, platform.Bad(fmt.Sprintf("%s不能包含空项", fieldName))
		}
		if clean != nil {
			trimmed = strings.TrimSpace(clean(trimmed))
			if trimmed == "" {
				return nil, platform.Bad(fmt.Sprintf("%s脱敏后不能为空", fieldName))
			}
		}
		if dedup {
			key := strings.ToLower(trimmed)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
		}
		out = append(out, trimmed)
	}
	if len(out) < minItems {
		return nil, platform.Bad(fmt.Sprintf("%s至少需要 %d 项", fieldName, minItems))
	}
	return out, nil
}

func sanitizeRequiredText(val string, fieldName string, clean func(string) string) (string, error) {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return "", platform.Bad(fmt.Sprintf("%s不能为空", fieldName))
	}
	if clean != nil {
		trimmed = strings.TrimSpace(clean(trimmed))
		if trimmed == "" {
			return "", platform.Bad(fmt.Sprintf("%s脱敏后不能为空", fieldName))
		}
	}
	return trimmed, nil
}

func cleanActiveMemory(m openapi.ActiveMemory, clean func(string) string) openapi.ActiveMemory {
	if clean == nil {
		return m
	}
	m.RootCause = strings.TrimSpace(clean(m.RootCause))
	m.SymptomKeywords = cleanSliceBestEffort(m.SymptomKeywords, clean)
	m.RemediationSteps = cleanSliceBestEffort(m.RemediationSteps, clean)
	m.ScopeTags = cleanSliceBestEffort(m.ScopeTags, clean)
	return m
}

func cleanSliceBestEffort(items []string, clean func(string) string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		cleaned := strings.TrimSpace(clean(item))
		if cleaned != "" {
			out = append(out, cleaned)
		}
	}
	return out
}

func nullableActor(actor string) sql.NullString {
	trimmed := strings.TrimSpace(actor)
	if trimmed == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: trimmed, Valid: true}
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

type activeSuccessor struct {
	ID             string
	Version        int64
	HitCount       int32
	LastVerifiedAt int64
	UpdatedAt      int64
}

func (s *Service) resolveActiveSuccessor(ctx context.Context, startID string) (*activeSuccessor, error) {
	visited := make(map[string]struct{}, 8)
	curID := strings.TrimSpace(startID)
	for curID != "" && len(visited) < maxChainDepth {
		if _, seen := visited[curID]; seen {
			return nil, nil
		}
		visited[curID] = struct{}{}

		var id, status string
		var version int64
		var supersededBy sql.NullString
		var hitCount int64
		var lastVerified sql.NullInt64
		var updatedAt int64

		err := s.DB.QueryRowContext(ctx,
			`SELECT id, status, version, superseded_by, hit_count, last_verified_at, updated_at
			 FROM memories WHERE id = ?`,
			curID,
		).Scan(&id, &status, &version, &supersededBy, &hitCount, &lastVerified, &updatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}

		if status == string(openapi.ACTIVE) {
			return &activeSuccessor{
				ID:             id,
				Version:        version,
				HitCount:       int32(hitCount),
				LastVerifiedAt: lastVerified.Int64,
				UpdatedAt:      updatedAt,
			}, nil
		}
		if status == string(openapi.SUPERSEDED) && supersededBy.Valid && strings.TrimSpace(supersededBy.String) != "" {
			curID = strings.TrimSpace(supersededBy.String)
			continue
		}
		return nil, nil
	}
	return nil, nil
}

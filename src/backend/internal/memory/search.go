package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"simple-ops/internal/openapi"
	"simple-ops/internal/platform"
)

const maxSearchResults = 5

type scoredMemory struct {
	row   memoryRow
	score int
}

// Search retrieves Active memories matching the given keywords and snapshots hits
// into session_memories when sessionID is provided. Retrieval never mutates hit_count.
func (s *Service) Search(ctx context.Context, sessionID string, keywords []string) ([]openapi.ActiveMemory, error) {
	clean := s.policyCleaner(ctx)

	rows, err := s.loadActiveMemories(ctx)
	if err != nil {
		return nil, err
	}

	terms := normalizeKeywords(keywords)
	matched := rankActiveMemories(rows, terms, maxSearchResults)

	results := make([]openapi.ActiveMemory, 0, len(matched))
	for _, m := range matched {
		results = append(results, cleanActiveMemory(m.toActiveMemory(), clean))
	}

	sid := strings.TrimSpace(sessionID)
	if sid != "" && len(results) > 0 {
		if err := s.recordSessionMemorySnapshots(ctx, sid, results); err != nil {
			return nil, err
		}
	}

	return results, nil
}

// ListMemories lists or searches Active memories without altering hit_count.
func (s *Service) ListMemories(ctx context.Context, keyword string) (any, error) {
	rows, err := s.loadActiveMemories(ctx)
	if err != nil {
		return nil, err
	}

	terms := splitQueryKeywords(keyword)
	matched := rankActiveMemories(rows, terms, 0)

	items := make([]openapi.ActiveMemory, 0, len(matched))
	for _, m := range matched {
		items = append(items, m.toActiveMemory())
	}

	return map[string]any{"items": items}, nil
}

// MemoryDetail returns an Active memory by ID. Non-Active memories are hidden (404).
func (s *Service) MemoryDetail(ctx context.Context, id string) (any, error) {
	memoryID := strings.TrimSpace(id)
	if memoryID == "" {
		return nil, platform.Bad("缺少记忆 ID")
	}

	row := s.DB.QueryRowContext(ctx,
		`SELECT `+memorySelectColumns+` FROM memories WHERE id = ? AND status = ?`,
		memoryID, string(openapi.ACTIVE),
	)
	m, err := scanMemoryRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.NotFound("未找到有效记忆")
	}
	if err != nil {
		return nil, err
	}

	return m.toActiveMemory(), nil
}

func (s *Service) loadActiveMemories(ctx context.Context) ([]memoryRow, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+memorySelectColumns+`
		 FROM memories
		 WHERE status = ?
		 ORDER BY hit_count DESC, COALESCE(last_verified_at, updated_at) DESC, updated_at DESC, id ASC`,
		string(openapi.ACTIVE),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]memoryRow, 0)
	for rows.Next() {
		m, scanErr := scanMemoryRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) recordSessionMemorySnapshots(ctx context.Context, sessionID string, memories []openapi.ActiveMemory) error {
	now := platform.Now()
	snapshots := make([]string, len(memories))
	for i, m := range memories {
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		snapshots[i] = string(b)
	}

	return s.Tx(ctx, func(tx *sql.Tx) error {
		for i, m := range memories {
			_, err := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO session_memories (session_id, memory_id, memory_version, snapshot_json, created_at)
				 VALUES (?, ?, ?, ?, ?)`,
				sessionID, m.MemoryId, m.Version, snapshots[i], now,
			)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func splitQueryKeywords(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	parts := strings.FieldsFunc(trimmed, func(r rune) bool {
		return unicode.IsSpace(r) || r == ',' || r == '，' || r == ';' || r == '；'
	})
	return deduplicateLower(parts)
}

func normalizeKeywords(keywords []string) []string {
	if len(keywords) == 0 {
		return nil
	}
	expanded := make([]string, 0, len(keywords))
	for _, kw := range keywords {
		parts := strings.FieldsFunc(kw, func(r rune) bool {
			return unicode.IsSpace(r) || r == ',' || r == '，' || r == ';' || r == '；'
		})
		expanded = append(expanded, parts...)
	}
	return deduplicateLower(expanded)
}

func deduplicateLower(parts []string) []string {
	if len(parts) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		norm := strings.ToLower(strings.TrimSpace(p))
		if norm == "" {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}

func rankActiveMemories(rows []memoryRow, terms []string, limit int) []memoryRow {
	if len(terms) == 0 {
		if limit > 0 && len(rows) > limit {
			return rows[:limit]
		}
		return rows
	}

	scored := make([]scoredMemory, 0, len(rows))
	for _, r := range rows {
		sc := scoreMemory(r, terms)
		if sc > 0 {
			scored = append(scored, scoredMemory{row: r, score: sc})
		}
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].row.HitCount != scored[j].row.HitCount {
			return scored[i].row.HitCount > scored[j].row.HitCount
		}
		vi := effectiveVerifiedAt(scored[i].row)
		vj := effectiveVerifiedAt(scored[j].row)
		if vi != vj {
			return vi > vj
		}
		if scored[i].row.UpdatedAt != scored[j].row.UpdatedAt {
			return scored[i].row.UpdatedAt > scored[j].row.UpdatedAt
		}
		return scored[i].row.ID < scored[j].row.ID
	})

	n := len(scored)
	if limit > 0 && n > limit {
		n = limit
	}
	out := make([]memoryRow, n)
	for i := 0; i < n; i++ {
		out[i] = scored[i].row
	}
	return out
}

func effectiveVerifiedAt(m memoryRow) int64 {
	if m.LastVerifiedAt.Valid {
		return m.LastVerifiedAt.Int64
	}
	return m.UpdatedAt
}

func scoreMemory(m memoryRow, terms []string) int {
	if len(terms) == 0 {
		return 0
	}

	kwLower := make([]string, 0, len(m.SymptomKeywords))
	for _, k := range m.SymptomKeywords {
		if s := strings.ToLower(strings.TrimSpace(k)); s != "" {
			kwLower = append(kwLower, s)
		}
	}
	tagLower := make([]string, 0, len(m.ScopeTags))
	for _, t := range m.ScopeTags {
		if s := strings.ToLower(strings.TrimSpace(t)); s != "" {
			tagLower = append(tagLower, s)
		}
	}
	rootLower := strings.ToLower(strings.TrimSpace(m.RootCause))

	total := 0
	matchedTerms := 0
	for _, term := range terms {
		termSegs := splitSegments(term)
		best := 0

		for _, kw := range kwLower {
			if sc := matchTermScore(term, termSegs, kw); sc > best {
				best = sc
			}
		}
		for _, tag := range tagLower {
			if sc := matchTermScore(term, termSegs, tag); sc > best {
				best = sc
			}
		}
		if best == 0 && rootLower != "" && strings.Contains(rootLower, term) {
			best = 2
		}

		if best > 0 {
			total += best
			matchedTerms++
		}
	}

	if matchedTerms > 1 {
		total += (matchedTerms - 1) * 4
	}
	return total
}

func matchTermScore(term string, termSegs []string, candidate string) int {
	if candidate == term {
		return 10
	}
	if strings.Contains(candidate, term) {
		return 6
	}
	for _, seg := range termSegs {
		if seg == candidate {
			return 5
		}
	}
	if containsNonASCII(candidate) && utf8.RuneCountInString(candidate) >= 2 && strings.Contains(term, candidate) {
		return 4
	}
	return 0
}

func splitSegments(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func containsNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return true
		}
	}
	return false
}

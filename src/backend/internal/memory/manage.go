package memory

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"simple-ops/internal/openapi"
	"simple-ops/internal/platform"
)

const (
	decisionCreate  = "Create"
	decisionReuse   = "Reuse"
	decisionReplace = "Replace"

	outcomeCreated  = "Created"
	outcomeReused   = "Reused"
	outcomeReplaced = "Replaced"
)

type parsedConfirmRequest struct {
	MemoryID      string
	Version       int64
	Decision      string
	TargetID      string
	TargetVersion int64
}

// Drafts returns all PendingReview memory drafts along with traceable reference IDs
// and a recommended Active review_target (following superseded_by chains if needed).
func (s *Service) Drafts(ctx context.Context) (any, error) {
	draftRows, err := s.loadPendingDrafts(ctx)
	if err != nil {
		return nil, err
	}

	if len(draftRows) == 0 {
		return map[string]any{"items": []openapi.MemoryDraft{}}, nil
	}

	refsByDraft, err := s.loadPendingDraftReferences(ctx)
	if err != nil {
		return nil, err
	}

	items := make([]openapi.MemoryDraft, 0, len(draftRows))
	for _, m := range draftRows {
		refIDs := refsByDraft[m.ID]
		reviewTarget, err := s.pickReviewTarget(ctx, refIDs)
		if err != nil {
			return nil, err
		}

		draft := openapi.MemoryDraft{
			MemoryId:         m.ID,
			Version:          m.Version,
			SymptomKeywords:  nonNilSlice(m.SymptomKeywords),
			RootCause:        m.RootCause,
			RemediationSteps: nonNilSlice(m.RemediationSteps),
			ScopeTags:        nonNilSlice(m.ScopeTags),
			SourceIncidentId: m.SourceIncidentID,
			Status:           string(openapi.PENDING_REVIEW),
			IsModified:       m.IsModified,
			ReviewTarget:     reviewTarget,
		}
		if len(refIDs) > 0 {
			draft.ReferencedMemoryIds = refIDs
		}
		items = append(items, draft)
	}

	return map[string]any{"items": items}, nil
}

// Confirm applies Create, Reuse, or Replace on a PendingReview draft in a single transaction
// with optimistic locking and audit logging.
func (s *Service) Confirm(ctx context.Context, actor string, r openapi.ConfirmDraftRequest) (any, error) {
	req, err := validateConfirmRequest(r)
	if err != nil {
		return nil, err
	}

	clean := s.policyCleaner(ctx)

	var editedKeywords []string
	var hasEditedKeywords bool
	if r.SymptomKeywords != nil {
		editedKeywords, err = sanitizeStringList(r.SymptomKeywords, "症状关键词", 0, true, clean)
		if err != nil {
			return nil, err
		}
		hasEditedKeywords = true
	}

	var editedRootCause string
	var hasEditedRootCause bool
	if r.RootCause != nil {
		editedRootCause, err = sanitizeRequiredText(*r.RootCause, "根因摘要", clean)
		if err != nil {
			return nil, err
		}
		hasEditedRootCause = true
	}

	var editedSteps []string
	var hasEditedSteps bool
	if r.RemediationSteps != nil {
		editedSteps, err = sanitizeStringList(r.RemediationSteps, "修复步骤", 1, false, clean)
		if err != nil {
			return nil, err
		}
		hasEditedSteps = true
	}

	var editedTags []string
	var hasEditedTags bool
	if r.ScopeTags != nil {
		editedTags, err = sanitizeStringList(r.ScopeTags, "适用范围标签", 0, true, clean)
		if err != nil {
			return nil, err
		}
		hasEditedTags = true
	}

	var result openapi.MemoryConfirmation

	err = s.Tx(ctx, func(tx *sql.Tx) error {
		draft, txErr := loadMemoryRowTx(ctx, tx, req.MemoryID)
		if errors.Is(txErr, sql.ErrNoRows) {
			return platform.NotFound("未找到记忆草案")
		}
		if txErr != nil {
			return txErr
		}
		if draft.Status != string(openapi.PENDING_REVIEW) {
			return platform.Bad("该记忆草案已处理，不能重复确认")
		}
		if draft.Version != req.Version {
			return platform.Bad("记忆草案版本已变更，请刷新后重试")
		}

		now := platform.Now()
		actorCol := nullableActor(actor)

		switch req.Decision {
		case decisionCreate:
			finalKeywords, finalRootCause, finalSteps, finalTags, mergeErr := mergeDraftContent(
				draft,
				hasEditedKeywords, editedKeywords,
				hasEditedRootCause, editedRootCause,
				hasEditedSteps, editedSteps,
				hasEditedTags, editedTags,
				clean,
			)
			if mergeErr != nil {
				return mergeErr
			}

			kwJSON, mErr := marshalStringArray(finalKeywords)
			if mErr != nil {
				return mErr
			}
			stepsJSON, mErr := marshalStringArray(finalSteps)
			if mErr != nil {
				return mErr
			}
			tagsJSON, mErr := marshalStringArray(finalTags)
			if mErr != nil {
				return mErr
			}

			res, execErr := tx.ExecContext(ctx,
				`UPDATE memories
				 SET status = ?, symptom_keywords_json = ?, root_cause = ?, remediation_steps_json = ?, scope_tags_json = ?,
				     decision = ?, target_memory_id = NULL, confirmed_by = ?, confirmed_at = ?, last_verified_at = ?,
				     version = version + 1, updated_at = ?
				 WHERE id = ? AND status = ? AND version = ?`,
				string(openapi.ACTIVE), kwJSON, finalRootCause, stepsJSON, tagsJSON,
				decisionCreate, actorCol, now, now, now,
				draft.ID, string(openapi.PENDING_REVIEW), draft.Version,
			)
			if execErr != nil {
				return execErr
			}
			if affected, aErr := res.RowsAffected(); aErr != nil {
				return aErr
			} else if affected != 1 {
				return platform.Bad("记忆草案状态或版本冲突，请刷新后重试")
			}

			newVersion := draft.Version + 1
			if auditErr := platform.Audit(tx, actor, "", "ConfirmMemory", "memory", draft.ID, "Success", map[string]any{
				"decision":     decisionCreate,
				"outcome":      outcomeCreated,
				"from_version": draft.Version,
				"to_version":   newVersion,
			}); auditErr != nil {
				return auditErr
			}

			verifiedAt := now
			result = openapi.MemoryConfirmation{
				Outcome: outcomeCreated,
				Active: openapi.ActiveMemory{
					MemoryId:         draft.ID,
					Version:          newVersion,
					SymptomKeywords:  nonNilSlice(finalKeywords),
					RootCause:        finalRootCause,
					RemediationSteps: nonNilSlice(finalSteps),
					ScopeTags:        nonNilSlice(finalTags),
					SourceIncidentId: draft.SourceIncidentID,
					Status:           string(openapi.ACTIVE),
					HitCount:         draft.HitCount,
					LastVerifiedAt:   &verifiedAt,
				},
			}
			return nil

		case decisionReuse:
			target, tErr := loadMemoryRowTx(ctx, tx, req.TargetID)
			if errors.Is(tErr, sql.ErrNoRows) {
				return platform.NotFound("未找到指定的目标记忆")
			}
			if tErr != nil {
				return tErr
			}
			if target.Status != string(openapi.ACTIVE) {
				return platform.Bad("目标记忆已非有效状态，请重新核对或选择独立新增")
			}
			if target.Version != req.TargetVersion {
				return platform.Bad("目标记忆版本已变更，请刷新后重新核对")
			}

			resTarget, execErr := tx.ExecContext(ctx,
				`UPDATE memories
				 SET hit_count = hit_count + 1, last_verified_at = ?, version = version + 1, updated_at = ?
				 WHERE id = ? AND status = ? AND version = ?`,
				now, now,
				target.ID, string(openapi.ACTIVE), target.Version,
			)
			if execErr != nil {
				return execErr
			}
			if affected, aErr := resTarget.RowsAffected(); aErr != nil {
				return aErr
			} else if affected != 1 {
				return platform.Bad("目标记忆状态或版本冲突，请刷新后重新核对")
			}

			resDraft, execErr := tx.ExecContext(ctx,
				`UPDATE memories
				 SET status = ?, decision = ?, target_memory_id = ?, confirmed_by = ?, confirmed_at = ?,
				     version = version + 1, updated_at = ?
				 WHERE id = ? AND status = ? AND version = ?`,
				string(openapi.DISCARDED), decisionReuse, target.ID, actorCol, now, now,
				draft.ID, string(openapi.PENDING_REVIEW), draft.Version,
			)
			if execErr != nil {
				return execErr
			}
			if affected, aErr := resDraft.RowsAffected(); aErr != nil {
				return aErr
			} else if affected != 1 {
				return platform.Bad("记忆草案状态或版本冲突，请刷新后重试")
			}

			newTargetVersion := target.Version + 1
			newHitCount := target.HitCount + 1
			if auditErr := platform.Audit(tx, actor, "", "ConfirmMemory", "memory", draft.ID, "Success", map[string]any{
				"decision":            decisionReuse,
				"outcome":             outcomeReused,
				"draft_from_version":  draft.Version,
				"draft_to_version":    draft.Version + 1,
				"target_memory_id":    target.ID,
				"target_from_version": target.Version,
				"target_to_version":   newTargetVersion,
				"hit_count":           newHitCount,
			}); auditErr != nil {
				return auditErr
			}

			verifiedAt := now
			result = openapi.MemoryConfirmation{
				Outcome: outcomeReused,
				Active: openapi.ActiveMemory{
					MemoryId:         target.ID,
					Version:          newTargetVersion,
					SymptomKeywords:  nonNilSlice(target.SymptomKeywords),
					RootCause:        target.RootCause,
					RemediationSteps: nonNilSlice(target.RemediationSteps),
					ScopeTags:        nonNilSlice(target.ScopeTags),
					SourceIncidentId: target.SourceIncidentID,
					Status:           string(openapi.ACTIVE),
					HitCount:         newHitCount,
					LastVerifiedAt:   &verifiedAt,
				},
			}
			return nil

		case decisionReplace:
			finalKeywords, finalRootCause, finalSteps, finalTags, mergeErr := mergeDraftContent(
				draft,
				hasEditedKeywords, editedKeywords,
				hasEditedRootCause, editedRootCause,
				hasEditedSteps, editedSteps,
				hasEditedTags, editedTags,
				clean,
			)
			if mergeErr != nil {
				return mergeErr
			}

			target, tErr := loadMemoryRowTx(ctx, tx, req.TargetID)
			if errors.Is(tErr, sql.ErrNoRows) {
				return platform.NotFound("未找到指定的目标记忆")
			}
			if tErr != nil {
				return tErr
			}
			if target.Status != string(openapi.ACTIVE) {
				return platform.Bad("目标记忆已非有效状态，请重新核对或选择独立新增")
			}
			if target.Version != req.TargetVersion {
				return platform.Bad("目标记忆版本已变更，请刷新后重新核对")
			}

			kwJSON, mErr := marshalStringArray(finalKeywords)
			if mErr != nil {
				return mErr
			}
			stepsJSON, mErr := marshalStringArray(finalSteps)
			if mErr != nil {
				return mErr
			}
			tagsJSON, mErr := marshalStringArray(finalTags)
			if mErr != nil {
				return mErr
			}

			resTarget, execErr := tx.ExecContext(ctx,
				`UPDATE memories
				 SET status = ?, superseded_by = ?, version = version + 1, updated_at = ?
				 WHERE id = ? AND status = ? AND version = ?`,
				string(openapi.SUPERSEDED), draft.ID, now,
				target.ID, string(openapi.ACTIVE), target.Version,
			)
			if execErr != nil {
				return execErr
			}
			if affected, aErr := resTarget.RowsAffected(); aErr != nil {
				return aErr
			} else if affected != 1 {
				return platform.Bad("目标记忆状态或版本冲突，请刷新后重新核对")
			}

			resDraft, execErr := tx.ExecContext(ctx,
				`UPDATE memories
				 SET status = ?, symptom_keywords_json = ?, root_cause = ?, remediation_steps_json = ?, scope_tags_json = ?,
				     decision = ?, target_memory_id = ?, confirmed_by = ?, confirmed_at = ?, last_verified_at = ?,
				     version = version + 1, updated_at = ?
				 WHERE id = ? AND status = ? AND version = ?`,
				string(openapi.ACTIVE), kwJSON, finalRootCause, stepsJSON, tagsJSON,
				decisionReplace, target.ID, actorCol, now, now, now,
				draft.ID, string(openapi.PENDING_REVIEW), draft.Version,
			)
			if execErr != nil {
				return execErr
			}
			if affected, aErr := resDraft.RowsAffected(); aErr != nil {
				return aErr
			} else if affected != 1 {
				return platform.Bad("记忆草案状态或版本冲突，请刷新后重试")
			}

			newVersion := draft.Version + 1
			if auditErr := platform.Audit(tx, actor, "", "ConfirmMemory", "memory", draft.ID, "Success", map[string]any{
				"decision":            decisionReplace,
				"outcome":             outcomeReplaced,
				"from_version":        draft.Version,
				"to_version":          newVersion,
				"target_memory_id":    target.ID,
				"target_from_version": target.Version,
				"target_to_version":   target.Version + 1,
			}); auditErr != nil {
				return auditErr
			}

			verifiedAt := now
			result = openapi.MemoryConfirmation{
				Outcome: outcomeReplaced,
				Active: openapi.ActiveMemory{
					MemoryId:         draft.ID,
					Version:          newVersion,
					SymptomKeywords:  nonNilSlice(finalKeywords),
					RootCause:        finalRootCause,
					RemediationSteps: nonNilSlice(finalSteps),
					ScopeTags:        nonNilSlice(finalTags),
					SourceIncidentId: draft.SourceIncidentID,
					Status:           string(openapi.ACTIVE),
					HitCount:         draft.HitCount,
					LastVerifiedAt:   &verifiedAt,
				},
			}
			return nil
		default:
			return platform.Bad("无效的确认决策，仅支持 Create、Reuse 或 Replace")
		}
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Discard transitions a PendingReview draft to Discarded without affecting any existing Active memories.
func (s *Service) Discard(ctx context.Context, actor string, r openapi.ChangeMemoryRequest) (any, error) {
	memoryID := strings.TrimSpace(r.MemoryId)
	if memoryID == "" {
		return nil, platform.Bad("缺少记忆草案 ID")
	}
	if r.Version < 1 {
		return nil, platform.Bad("记忆版本号必须大于 0")
	}

	var resp openapi.MemoryStateChange

	err := s.Tx(ctx, func(tx *sql.Tx) error {
		draft, txErr := loadMemoryRowTx(ctx, tx, memoryID)
		if errors.Is(txErr, sql.ErrNoRows) {
			return platform.NotFound("未找到记忆草案")
		}
		if txErr != nil {
			return txErr
		}
		if draft.Status != string(openapi.PENDING_REVIEW) {
			return platform.Bad("仅待审阅状态的记忆草案允许丢弃")
		}
		if draft.Version != r.Version {
			return platform.Bad("记忆草案版本已变更，请刷新后重试")
		}

		now := platform.Now()
		res, execErr := tx.ExecContext(ctx,
			`UPDATE memories
			 SET status = ?, version = version + 1, updated_at = ?
			 WHERE id = ? AND status = ? AND version = ?`,
			string(openapi.DISCARDED), now,
			draft.ID, string(openapi.PENDING_REVIEW), draft.Version,
		)
		if execErr != nil {
			return execErr
		}
		if affected, aErr := res.RowsAffected(); aErr != nil {
			return aErr
		} else if affected != 1 {
			return platform.Bad("记忆草案状态或版本冲突，请刷新后重试")
		}

		newVersion := draft.Version + 1
		if auditErr := platform.Audit(tx, actor, "", "DiscardMemory", "memory", draft.ID, "Success", map[string]any{
			"from_version": draft.Version,
			"to_version":   newVersion,
			"status":       string(openapi.DISCARDED),
		}); auditErr != nil {
			return auditErr
		}

		resp = openapi.MemoryStateChange{
			MemoryId: draft.ID,
			Version:  newVersion,
			Status:   openapi.DISCARDED,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// Edit updates remediation_steps on an Active memory in place with optimistic locking.
func (s *Service) Edit(ctx context.Context, actor string, r openapi.EditActiveMemoryRequest) (any, error) {
	memoryID := strings.TrimSpace(r.MemoryId)
	if memoryID == "" {
		return nil, platform.Bad("缺少记忆 ID")
	}
	if r.Version < 1 {
		return nil, platform.Bad("记忆版本号必须大于 0")
	}
	if _, err := sanitizeStringList(r.RemediationSteps, "修复步骤", 1, false, nil); err != nil {
		return nil, err
	}

	clean := s.policyCleaner(ctx)
	cleanedSteps, err := sanitizeStringList(r.RemediationSteps, "修复步骤", 1, false, clean)
	if err != nil {
		return nil, err
	}
	stepsJSON, err := marshalStringArray(cleanedSteps)
	if err != nil {
		return nil, err
	}

	var updated openapi.ActiveMemory

	err = s.Tx(ctx, func(tx *sql.Tx) error {
		cur, txErr := loadMemoryRowTx(ctx, tx, memoryID)
		if errors.Is(txErr, sql.ErrNoRows) {
			return platform.NotFound("未找到记忆条目")
		}
		if txErr != nil {
			return txErr
		}
		if cur.Status != string(openapi.ACTIVE) {
			return platform.Bad("仅有效状态的记忆允许编辑")
		}
		if cur.Version != r.Version {
			return platform.Bad("记忆版本已变更，请刷新后重试")
		}

		now := platform.Now()
		res, execErr := tx.ExecContext(ctx,
			`UPDATE memories
			 SET remediation_steps_json = ?, version = version + 1, updated_at = ?
			 WHERE id = ? AND status = ? AND version = ?`,
			stepsJSON, now,
			cur.ID, string(openapi.ACTIVE), cur.Version,
		)
		if execErr != nil {
			return execErr
		}
		if affected, aErr := res.RowsAffected(); aErr != nil {
			return aErr
		} else if affected != 1 {
			return platform.Bad("记忆状态或版本冲突，请刷新后重试")
		}

		newVersion := cur.Version + 1
		if auditErr := platform.Audit(tx, actor, "", "EditMemory", "memory", cur.ID, "Success", map[string]any{
			"from_version": cur.Version,
			"to_version":   newVersion,
			"step_count":   len(cleanedSteps),
		}); auditErr != nil {
			return auditErr
		}

		cur.RemediationSteps = cleanedSteps
		cur.Version = newVersion
		updated = cur.toActiveMemory()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// Archive transitions an Active memory to Archived with optimistic locking so it leaves daily retrieval.
func (s *Service) Archive(ctx context.Context, actor string, r openapi.ChangeMemoryRequest) (any, error) {
	memoryID := strings.TrimSpace(r.MemoryId)
	if memoryID == "" {
		return nil, platform.Bad("缺少记忆 ID")
	}
	if r.Version < 1 {
		return nil, platform.Bad("记忆版本号必须大于 0")
	}

	var resp openapi.MemoryStateChange

	err := s.Tx(ctx, func(tx *sql.Tx) error {
		cur, txErr := loadMemoryRowTx(ctx, tx, memoryID)
		if errors.Is(txErr, sql.ErrNoRows) {
			return platform.NotFound("未找到记忆条目")
		}
		if txErr != nil {
			return txErr
		}
		if cur.Status != string(openapi.ACTIVE) {
			return platform.Bad("仅有效状态的记忆允许归档")
		}
		if cur.Version != r.Version {
			return platform.Bad("记忆版本已变更，请刷新后重试")
		}

		now := platform.Now()
		res, execErr := tx.ExecContext(ctx,
			`UPDATE memories
			 SET status = ?, version = version + 1, updated_at = ?
			 WHERE id = ? AND status = ? AND version = ?`,
			string(openapi.ARCHIVED), now,
			cur.ID, string(openapi.ACTIVE), cur.Version,
		)
		if execErr != nil {
			return execErr
		}
		if affected, aErr := res.RowsAffected(); aErr != nil {
			return aErr
		} else if affected != 1 {
			return platform.Bad("记忆状态或版本冲突，请刷新后重试")
		}

		newVersion := cur.Version + 1
		if auditErr := platform.Audit(tx, actor, "", "ArchiveMemory", "memory", cur.ID, "Success", map[string]any{
			"from_version": cur.Version,
			"to_version":   newVersion,
			"status":       string(openapi.ARCHIVED),
		}); auditErr != nil {
			return auditErr
		}

		resp = openapi.MemoryStateChange{
			MemoryId: cur.ID,
			Version:  newVersion,
			Status:   openapi.ARCHIVED,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func (s *Service) loadPendingDrafts(ctx context.Context) ([]memoryRow, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+memorySelectColumns+`
		 FROM memories
		 WHERE status = ?
		 ORDER BY created_at DESC, id ASC`,
		string(openapi.PENDING_REVIEW),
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

func (s *Service) loadPendingDraftReferences(ctx context.Context) (map[string][]string, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT mr.memory_id, mr.referenced_memory_id
		 FROM memory_references mr
		 JOIN memories m ON m.id = mr.memory_id
		 WHERE m.status = ?
		 ORDER BY mr.memory_id ASC, mr.referenced_memory_id ASC`,
		string(openapi.PENDING_REVIEW),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string][]string)
	for rows.Next() {
		var draftID, refID string
		if scanErr := rows.Scan(&draftID, &refID); scanErr != nil {
			return nil, scanErr
		}
		out[draftID] = append(out[draftID], refID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) pickReviewTarget(ctx context.Context, refIDs []string) (*openapi.MemoryVersion, error) {
	if len(refIDs) == 0 {
		return nil, nil
	}

	var best *activeSuccessor
	seenTargets := make(map[string]struct{}, len(refIDs))
	for _, refID := range refIDs {
		cand, err := s.resolveActiveSuccessor(ctx, refID)
		if err != nil {
			return nil, err
		}
		if cand == nil {
			continue
		}
		if _, dup := seenTargets[cand.ID]; dup {
			continue
		}
		seenTargets[cand.ID] = struct{}{}

		if best == nil || isBetterTarget(cand, best) {
			best = cand
		}
	}

	if best == nil {
		return nil, nil
	}
	return &openapi.MemoryVersion{
		MemoryId: best.ID,
		Version:  best.Version,
	}, nil
}

func isBetterTarget(a, b *activeSuccessor) bool {
	if a.HitCount != b.HitCount {
		return a.HitCount > b.HitCount
	}
	if a.LastVerifiedAt != b.LastVerifiedAt {
		return a.LastVerifiedAt > b.LastVerifiedAt
	}
	if a.UpdatedAt != b.UpdatedAt {
		return a.UpdatedAt > b.UpdatedAt
	}
	return a.ID < b.ID
}

func validateConfirmRequest(r openapi.ConfirmDraftRequest) (parsedConfirmRequest, error) {
	memoryID := strings.TrimSpace(r.MemoryId)
	if memoryID == "" {
		return parsedConfirmRequest{}, platform.Bad("缺少记忆草案 ID")
	}
	if r.Version < 1 {
		return parsedConfirmRequest{}, platform.Bad("记忆版本号必须大于 0")
	}

	decision := decisionCreate
	if r.Decision != nil && strings.TrimSpace(*r.Decision) != "" {
		decision = strings.TrimSpace(*r.Decision)
	}

	out := parsedConfirmRequest{
		MemoryID: memoryID,
		Version:  r.Version,
		Decision: decision,
	}

	switch decision {
	case decisionCreate:
		if r.ReviewedMemoryId != nil || r.ReviewedMemoryVersion != nil {
			return parsedConfirmRequest{}, platform.Bad("独立新增记忆时不得传入目标记忆参数")
		}
	case decisionReuse, decisionReplace:
		if r.ReviewedMemoryId == nil || strings.TrimSpace(*r.ReviewedMemoryId) == "" ||
			r.ReviewedMemoryVersion == nil || *r.ReviewedMemoryVersion < 1 {
			return parsedConfirmRequest{}, platform.Bad("复用或替代记忆时必须同时提交目标记忆 ID 和有效版本号")
		}
		targetID := strings.TrimSpace(*r.ReviewedMemoryId)
		if targetID == memoryID {
			return parsedConfirmRequest{}, platform.Bad("目标记忆不能与当前草案相同")
		}
		out.TargetID = targetID
		out.TargetVersion = *r.ReviewedMemoryVersion
	default:
		return parsedConfirmRequest{}, platform.Bad("无效的确认决策，仅支持 Create、Reuse 或 Replace")
	}

	if r.SymptomKeywords != nil {
		if _, err := sanitizeStringList(r.SymptomKeywords, "症状关键词", 0, true, nil); err != nil {
			return parsedConfirmRequest{}, err
		}
	}
	if r.RootCause != nil {
		if _, err := sanitizeRequiredText(*r.RootCause, "根因摘要", nil); err != nil {
			return parsedConfirmRequest{}, err
		}
	}
	if r.RemediationSteps != nil {
		if _, err := sanitizeStringList(r.RemediationSteps, "修复步骤", 1, false, nil); err != nil {
			return parsedConfirmRequest{}, err
		}
	}
	if r.ScopeTags != nil {
		if _, err := sanitizeStringList(r.ScopeTags, "适用范围标签", 0, true, nil); err != nil {
			return parsedConfirmRequest{}, err
		}
	}

	return out, nil
}

func mergeDraftContent(
	draft memoryRow,
	hasKeywords bool, editedKeywords []string,
	hasRootCause bool, editedRootCause string,
	hasSteps bool, editedSteps []string,
	hasTags bool, editedTags []string,
	clean func(string) string,
) (keywords []string, rootCause string, steps []string, tags []string, err error) {
	if hasKeywords {
		keywords = editedKeywords
	} else {
		keywords, err = sanitizeStringList(draft.SymptomKeywords, "症状关键词", 0, true, clean)
		if err != nil {
			return nil, "", nil, nil, err
		}
	}

	if hasRootCause {
		rootCause = editedRootCause
	} else {
		rootCause, err = sanitizeRequiredText(draft.RootCause, "根因摘要", clean)
		if err != nil {
			return nil, "", nil, nil, err
		}
	}

	if hasSteps {
		steps = editedSteps
	} else {
		steps, err = sanitizeStringList(draft.RemediationSteps, "修复步骤", 1, false, clean)
		if err != nil {
			return nil, "", nil, nil, err
		}
	}

	if hasTags {
		tags = editedTags
	} else {
		tags, err = sanitizeStringList(draft.ScopeTags, "适用范围标签", 0, true, clean)
		if err != nil {
			return nil, "", nil, nil, err
		}
	}

	return keywords, rootCause, steps, tags, nil
}

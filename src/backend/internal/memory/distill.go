package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"simple-ops/internal/openapi"
	"simple-ops/internal/platform"
)

const (
	minDistillTimeout     = 30 * time.Second
	maxDistillTimeout     = 90 * time.Second
	maxDistillSteps       = 20
	maxDistillMemories    = 10
	maxDistillYAMLBytes   = 4096
	maxDistillProbeBytes  = 4096
	maxDistillFieldBytes  = 1024
	maxDistillPromptBytes = 24576
)

const distillSystemPrompt = `你是运维长期记忆蒸馏助手。根据提供的已脱敏故障事件、诊断轨迹摘要、检索命中的历史记忆和已验证修复步骤，提炼一条精炼、可复用的结构化记忆草案。
严格要求：
1. 仅输出一个合法的 JSON 对象，禁止输出任何解释、前后缀、思考过程或代码块标记。
2. JSON 对象必须严格符合以下字段结构，不允许出现未定义字段：
{
  "symptom_keywords": ["小写标准化症状关键词1", "关键词2"],
  "root_cause": "精炼且已脱敏的根因摘要",
  "remediation_steps": ["已验证的可执行修复步骤1", "步骤2"],
  "scope_tags": ["适用范围标签1", "标签2"],
  "referenced_memory_ids": ["仅限输入 retrieved_memories 中实际参考的 memory_id，未参考则为空数组"]
}
3. symptom_keywords 必须为非空字符串数组（1到12项），root_cause 必须为非空字符串，remediation_steps 必须为非空字符串数组且忠实于已验证修复步骤，scope_tags 必须为字符串数组。
4. 严禁包含任何原始密钥、密码、Token、私钥或内部推理过程。`

type distillIncidentInput struct {
	IncidentID        string                     `json:"incident_id"`
	Source            string                     `json:"source"`
	NodeName          string                     `json:"node_name"`
	NodeHost          string                     `json:"node_host,omitempty"`
	ManifestName      string                     `json:"manifest_name,omitempty"`
	RuleKey           string                     `json:"rule_key,omitempty"`
	OpsIntent         string                     `json:"ops_intent,omitempty"`
	ManifestYAML      string                     `json:"manifest_yaml,omitempty"`
	InitialMessage    string                     `json:"initial_message,omitempty"`
	CloseReason       string                     `json:"close_reason,omitempty"`
	LatestObservation *distillProbeInput         `json:"latest_observation,omitempty"`
	DiagnosisSummary  []string                   `json:"diagnosis_summary,omitempty"`
	StepSummaries     []distillStepInput         `json:"step_summaries,omitempty"`
	VerifiedSteps     []string                   `json:"verified_steps"`
	ActionResults     []distillActionResultInput `json:"action_results,omitempty"`
	ManualEvidence    string                     `json:"manual_evidence,omitempty"`
	RetrievedMemories []distillRefMemoryInput    `json:"retrieved_memories,omitempty"`
	IsModified        bool                       `json:"is_modified"`
}

type distillProbeInput struct {
	Status       string `json:"status"`
	IsConverged  *bool  `json:"is_converged,omitempty"`
	EvidenceJSON string `json:"evidence_json,omitempty"`
	Error        string `json:"error,omitempty"`
}

type distillStepInput struct {
	StepNo      int32               `json:"step_no"`
	Completion  string              `json:"completion,omitempty"`
	Observation string              `json:"observation,omitempty"`
	ToolOutputs []distillToolOutput `json:"tool_outputs,omitempty"`
}

type distillToolOutput struct {
	ToolName string `json:"tool_name"`
	Output   string `json:"output,omitempty"`
}

type distillActionResultInput struct {
	SeqNo       int32  `json:"seq_no"`
	Description string `json:"description,omitempty"`
	Command     string `json:"command,omitempty"`
	Status      string `json:"status,omitempty"`
	ExitCode    *int32 `json:"exit_code,omitempty"`
	Output      string `json:"output,omitempty"`
}

type distillRefMemoryInput struct {
	MemoryID        string   `json:"memory_id"`
	RootCause       string   `json:"root_cause"`
	SymptomKeywords []string `json:"symptom_keywords,omitempty"`
	ScopeTags       []string `json:"scope_tags,omitempty"`
}

type distillResponseSchema struct {
	SymptomKeywords     []string `json:"symptom_keywords"`
	RootCause           *string  `json:"root_cause"`
	RemediationSteps    []string `json:"remediation_steps"`
	ScopeTags           []string `json:"scope_tags"`
	ReferencedMemoryIDs []string `json:"referenced_memory_ids,omitempty"`
	IsModified          *bool    `json:"is_modified,omitempty"`
}

type parsedDistillDraft struct {
	SymptomKeywords     []string
	RootCause           string
	RemediationSteps    []string
	ScopeTags           []string
	ReferencedMemoryIDs []string
	HasExplicitRefs     bool
}

// Distill builds a redacted summary of a resolved incident and its verified steps,
// invokes the configured diagnosis LLM in JSON mode outside any DB transaction,
// enforces response schema validity, and idempotently persists a PendingReview draft.
func (s *Service) Distill(ctx context.Context, incidentID, key string, steps []string) error {
	incID := strings.TrimSpace(incidentID)
	distillKey := strings.TrimSpace(key)
	if incID == "" {
		return platform.Bad("缺少故障事件 ID")
	}
	if distillKey == "" {
		return platform.Bad("缺少记忆蒸馏去重键")
	}

	exists, err := s.distillationExists(ctx, distillKey)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}

	policy, err := s.Policy(ctx)
	if err != nil {
		return fmt.Errorf("模型策略未配置，无法执行记忆蒸馏: %w", err)
	}
	if strings.TrimSpace(policy.Endpoint) == "" || strings.TrimSpace(policy.Diagnosis) == "" {
		return errors.New("模型端点或诊断模型未配置，无法执行记忆蒸馏")
	}

	clean := func(text string) string {
		return cleanWithPolicy(policy, text)
	}

	input, isModified, traceableIDs, traceableSet, err := s.buildDistillContext(ctx, incID, distillKey, steps, clean)
	if err != nil {
		return err
	}

	messages, err := buildDistillMessages(input, clean)
	if err != nil {
		return err
	}

	llmCtx, cancel := context.WithTimeout(ctx, distillTimeout(policy.TimeoutSec))
	defer cancel()

	reply, err := s.Complete(llmCtx, policy.Endpoint, policy.Key, policy.Diagnosis, messages, nil, true)
	if err != nil {
		return fmt.Errorf("记忆蒸馏模型调用失败: %w", err)
	}

	draft, err := parseDistillResponse(reply.Content, clean)
	if err != nil {
		return err
	}

	finalRefs := filterTraceableReferences(draft.ReferencedMemoryIDs, draft.HasExplicitRefs, traceableIDs, traceableSet)

	kwJSON, err := marshalStringArray(draft.SymptomKeywords)
	if err != nil {
		return err
	}
	stepsJSON, err := marshalStringArray(draft.RemediationSteps)
	if err != nil {
		return err
	}
	tagsJSON, err := marshalStringArray(draft.ScopeTags)
	if err != nil {
		return err
	}

	return s.Tx(ctx, func(tx *sql.Tx) error {
		var existingID string
		dupErr := tx.QueryRowContext(ctx, `SELECT id FROM memories WHERE distillation_key = ?`, distillKey).Scan(&existingID)
		if dupErr == nil {
			return nil
		}
		if !errors.Is(dupErr, sql.ErrNoRows) {
			return dupErr
		}

		var status string
		if incErr := tx.QueryRowContext(ctx, `SELECT status FROM incidents WHERE id = ?`, incID).Scan(&status); errors.Is(incErr, sql.ErrNoRows) {
			return platform.NotFound("未找到故障事件")
		} else if incErr != nil {
			return incErr
		}
		if status != "Resolved" {
			return platform.Bad("仅已解决的故障事件允许生成记忆草案")
		}

		draftID := platform.ID()
		now := platform.Now()

		_, execErr := tx.ExecContext(ctx,
			`INSERT INTO memories (
				id, source_incident_id, distillation_key, status,
				symptom_keywords_json, root_cause, remediation_steps_json, scope_tags_json,
				decision, target_memory_id, superseded_by, is_modified,
				version, confirmed_by, confirmed_at, hit_count, last_verified_at,
				created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, NULL, ?, 1, NULL, NULL, 0, NULL, ?, ?)`,
			draftID, incID, distillKey, string(openapi.PENDING_REVIEW),
			kwJSON, draft.RootCause, stepsJSON, tagsJSON,
			boolToInt(isModified), now, now,
		)
		if execErr != nil {
			return execErr
		}

		for _, refID := range finalRefs {
			if refID == "" || refID == draftID {
				continue
			}
			if _, refErr := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO memory_references (memory_id, referenced_memory_id) VALUES (?, ?)`,
				draftID, refID,
			); refErr != nil {
				return refErr
			}
		}

		return platform.Audit(tx, "", "", "DistillMemory", "memory", draftID, "Success", map[string]any{
			"incident_id":      incID,
			"distillation_key": distillKey,
			"is_modified":      isModified,
			"reference_count":  len(finalRefs),
		})
	})
}

func (s *Service) distillationExists(ctx context.Context, key string) (bool, error) {
	var id string
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM memories WHERE distillation_key = ?`, key).Scan(&id)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return false, err
}

func (s *Service) buildDistillContext(
	ctx context.Context,
	incidentID string,
	distillKey string,
	steps []string,
	clean func(string) string,
) (distillIncidentInput, bool, []string, map[string]struct{}, error) {
	var input distillIncidentInput
	input.IncidentID = incidentID

	var nodeName, nodeHost, source, status string
	var manifestID, ruleKey, initialMsg, latestProbeID, closeReason sql.NullString

	err := s.DB.QueryRowContext(ctx,
		`SELECT i.source, i.manifest_id, i.rule_key, i.initial_message, i.status, i.latest_probe_id, i.close_reason,
		        n.name, n.host
		 FROM incidents i
		 JOIN nodes n ON n.id = i.node_id
		 WHERE i.id = ?`,
		incidentID,
	).Scan(&source, &manifestID, &ruleKey, &initialMsg, &status, &latestProbeID, &closeReason, &nodeName, &nodeHost)
	if errors.Is(err, sql.ErrNoRows) {
		return distillIncidentInput{}, false, nil, nil, platform.NotFound("未找到故障事件")
	}
	if err != nil {
		return distillIncidentInput{}, false, nil, nil, err
	}
	if status != "Resolved" {
		return distillIncidentInput{}, false, nil, nil, platform.Bad("仅已解决的故障事件允许执行记忆蒸馏")
	}

	input.Source = source
	input.NodeName = cleanBounded(clean, nodeName, maxDistillFieldBytes)
	input.NodeHost = cleanBounded(clean, nodeHost, maxDistillFieldBytes)
	if ruleKey.Valid {
		input.RuleKey = cleanBounded(clean, ruleKey.String, maxDistillFieldBytes)
	}
	if initialMsg.Valid {
		input.InitialMessage = cleanBounded(clean, initialMsg.String, maxDistillFieldBytes)
	}
	if closeReason.Valid {
		input.CloseReason = cleanBounded(clean, closeReason.String, maxDistillFieldBytes)
	}

	if manifestID.Valid && strings.TrimSpace(manifestID.String) != "" {
		var mName, opsIntent, yamlContent string
		mErr := s.DB.QueryRowContext(ctx,
			// Distillation may run after a later version has been saved.
			`SELECT coalesce(mv.name,''), mv.ops_intent, mv.yaml_content
			 FROM probe_runs p
			 JOIN manifest_versions mv ON mv.manifest_id=p.manifest_id AND mv.version=p.manifest_version
			 WHERE p.id=? AND p.manifest_id=?`,
			latestProbeID.String, manifestID.String,
		).Scan(&mName, &opsIntent, &yamlContent)
		if mErr == nil {
			input.ManifestName = cleanBounded(clean, mName, maxDistillFieldBytes)
			input.OpsIntent = cleanBounded(clean, opsIntent, maxDistillFieldBytes)
			input.ManifestYAML = cleanBounded(clean, yamlContent, maxDistillYAMLBytes)
		} else if !errors.Is(mErr, sql.ErrNoRows) {
			return distillIncidentInput{}, false, nil, nil, mErr
		}
	}

	if latestProbeID.Valid && strings.TrimSpace(latestProbeID.String) != "" {
		var pStatus, evidenceJSON string
		var isConv sql.NullInt64
		var pErrText sql.NullString
		pErr := s.DB.QueryRowContext(ctx,
			`SELECT status, is_converged, evidence_json, error FROM probe_runs WHERE id = ?`,
			latestProbeID.String,
		).Scan(&pStatus, &isConv, &evidenceJSON, &pErrText)
		if pErr == nil {
			probe := &distillProbeInput{
				Status:       pStatus,
				EvidenceJSON: cleanBounded(clean, evidenceJSON, maxDistillProbeBytes),
			}
			if isConv.Valid {
				v := isConv.Int64 != 0
				probe.IsConverged = &v
			}
			if pErrText.Valid {
				probe.Error = cleanBounded(clean, pErrText.String, maxDistillFieldBytes)
			}
			input.LatestObservation = probe
		} else if !errors.Is(pErr, sql.ErrNoRows) {
			return distillIncidentInput{}, false, nil, nil, pErr
		}
	}

	diagSummaries, err := s.loadRedactedSessionSummaries(ctx, incidentID, clean)
	if err != nil {
		return distillIncidentInput{}, false, nil, nil, err
	}
	input.DiagnosisSummary = diagSummaries

	stepSummaries, err := s.loadRedactedDiagnosticSteps(ctx, incidentID, clean)
	if err != nil {
		return distillIncidentInput{}, false, nil, nil, err
	}
	input.StepSummaries = stepSummaries

	verifiedSteps := cleanNonEmptySteps(steps, clean)
	isModified, planSummary, actionResults, manualEvidence, fallbackSteps, err := s.loadResolutionSource(ctx, incidentID, distillKey, clean)
	if err != nil {
		return distillIncidentInput{}, false, nil, nil, err
	}
	if planSummary != "" {
		input.DiagnosisSummary = appendUniqueString(input.DiagnosisSummary, planSummary)
	}
	input.ActionResults = actionResults
	input.ManualEvidence = manualEvidence
	input.IsModified = isModified

	if len(verifiedSteps) == 0 {
		verifiedSteps = fallbackSteps
	}
	if len(verifiedSteps) == 0 {
		return distillIncidentInput{}, false, nil, nil, platform.Bad("缺少已验证的修复步骤，无法执行记忆蒸馏")
	}
	input.VerifiedSteps = verifiedSteps

	retrievedMems, traceableIDs, traceableSet, err := s.loadTraceableSessionMemories(ctx, incidentID, clean)
	if err != nil {
		return distillIncidentInput{}, false, nil, nil, err
	}
	input.RetrievedMemories = retrievedMems

	return input, isModified, traceableIDs, traceableSet, nil
}

func (s *Service) loadRedactedSessionSummaries(ctx context.Context, incidentID string, clean func(string) string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT root_cause, constraints_text
		 FROM diagnosis_sessions
		 WHERE incident_id = ?
		 ORDER BY created_at ASC, id ASC`,
		incidentID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var summaries []string
	for rows.Next() {
		var rc, constraints sql.NullString
		if scanErr := rows.Scan(&rc, &constraints); scanErr != nil {
			return nil, scanErr
		}
		if rc.Valid {
			if c := cleanBounded(clean, rc.String, maxDistillFieldBytes); c != "" {
				summaries = appendUniqueString(summaries, c)
			}
		}
		if constraints.Valid {
			if c := cleanBounded(clean, constraints.String, maxDistillFieldBytes); c != "" {
				summaries = appendUniqueString(summaries, "约束: "+c)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return summaries, nil
}

func (s *Service) loadRedactedDiagnosticSteps(ctx context.Context, incidentID string, clean func(string) string) ([]distillStepInput, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT st.step_no, st.completion, st.tool_calls_json, st.redacted_observation
		 FROM diagnostic_steps st
		 JOIN diagnosis_sessions ds ON ds.id = st.session_id
		 WHERE ds.incident_id = ?
		 ORDER BY ds.created_at ASC, ds.id ASC, st.step_no ASC`,
		incidentID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	steps := make([]distillStepInput, 0)
	for rows.Next() {
		var stepNo int64
		var completion, obs sql.NullString
		var toolCallsJSON string
		if scanErr := rows.Scan(&stepNo, &completion, &toolCallsJSON, &obs); scanErr != nil {
			return nil, scanErr
		}

		item := distillStepInput{
			StepNo: int32(stepNo),
		}
		if completion.Valid {
			item.Completion = cleanBounded(clean, completion.String, maxDistillFieldBytes)
		}
		if obs.Valid {
			item.Observation = cleanBounded(clean, obs.String, maxDistillFieldBytes)
		}

		if strings.TrimSpace(toolCallsJSON) != "" && toolCallsJSON != "[]" {
			var calls []openapi.DiagnosticToolCall
			if uErr := json.Unmarshal([]byte(toolCallsJSON), &calls); uErr == nil {
				for _, tc := range calls {
					to := distillToolOutput{
						ToolName: strings.TrimSpace(tc.ToolName),
					}
					if tc.RedactedOutput != nil {
						to.Output = cleanBounded(clean, *tc.RedactedOutput, maxDistillFieldBytes)
					}
					if to.ToolName != "" || to.Output != "" {
						item.ToolOutputs = append(item.ToolOutputs, to)
					}
				}
			}
		}

		if item.Completion != "" || item.Observation != "" || len(item.ToolOutputs) > 0 {
			steps = append(steps, item)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(steps) > maxDistillSteps {
		steps = steps[len(steps)-maxDistillSteps:]
	}
	return steps, nil
}

func (s *Service) loadResolutionSource(
	ctx context.Context,
	incidentID string,
	distillKey string,
	clean func(string) string,
) (isModified bool, planRootCause string, actionResults []distillActionResultInput, manualEvidence string, fallbackSteps []string, err error) {
	switch {
	case strings.HasPrefix(distillKey, "auto:"):
		execID := strings.TrimSpace(strings.TrimPrefix(distillKey, "auto:"))
		if execID == "" {
			return false, "", nil, "", nil, nil
		}
		var planID, rootCause string
		var mod int
		qErr := s.DB.QueryRowContext(ctx,
			`SELECT p.id, p.root_cause, p.is_modified
			 FROM executions e
			 JOIN plans p ON p.id = e.plan_id
			 WHERE e.id = ? AND p.incident_id = ?`,
			execID, incidentID,
		).Scan(&planID, &rootCause, &mod)
		if errors.Is(qErr, sql.ErrNoRows) {
			return false, "", nil, "", nil, nil
		}
		if qErr != nil {
			return false, "", nil, "", nil, qErr
		}
		isModified = mod != 0
		planRootCause = cleanBounded(clean, rootCause, maxDistillFieldBytes)

		actionResults, fallbackSteps, err = s.loadExecutionActions(ctx, execID, planID, clean)
		return isModified, planRootCause, actionResults, "", fallbackSteps, err

	case strings.HasPrefix(distillKey, "manual:"):
		reviewID := strings.TrimSpace(strings.TrimPrefix(distillKey, "manual:"))
		if reviewID == "" {
			return false, "", nil, "", nil, nil
		}
		var execID sql.NullString
		var evidence, repairStepsJSON string
		qErr := s.DB.QueryRowContext(ctx,
			`SELECT execution_id, evidence, repair_steps_json
			 FROM manual_reviews
			 WHERE id = ? AND incident_id = ?`,
			reviewID, incidentID,
		).Scan(&execID, &evidence, &repairStepsJSON)
		if errors.Is(qErr, sql.ErrNoRows) {
			return false, "", nil, "", nil, nil
		}
		if qErr != nil {
			return false, "", nil, "", nil, qErr
		}

		manualEvidence = cleanBounded(clean, evidence, maxDistillFieldBytes)
		if rawSteps, uErr := unmarshalStringArray(repairStepsJSON); uErr == nil {
			fallbackSteps = cleanNonEmptySteps(rawSteps, clean)
		}

		if execID.Valid && strings.TrimSpace(execID.String) != "" {
			var planID, rootCause string
			var mod int
			pErr := s.DB.QueryRowContext(ctx,
				`SELECT p.id, p.root_cause, p.is_modified
				 FROM executions e
				 JOIN plans p ON p.id = e.plan_id
				 WHERE e.id = ? AND p.incident_id = ?`,
				execID.String, incidentID,
			).Scan(&planID, &rootCause, &mod)
			if pErr == nil {
				isModified = mod != 0
				planRootCause = cleanBounded(clean, rootCause, maxDistillFieldBytes)
				actionResults, _, err = s.loadExecutionActions(ctx, execID.String, planID, clean)
				if err != nil {
					return false, "", nil, "", nil, err
				}
			} else if !errors.Is(pErr, sql.ErrNoRows) {
				return false, "", nil, "", nil, pErr
			}
		}
		return isModified, planRootCause, actionResults, manualEvidence, fallbackSteps, nil

	default:
		var rootCause string
		var mod int
		qErr := s.DB.QueryRowContext(ctx,
			`SELECT root_cause, is_modified
			 FROM plans
			 WHERE incident_id = ? AND status = 'Approved'
			 ORDER BY version DESC
			 LIMIT 1`,
			incidentID,
		).Scan(&rootCause, &mod)
		if qErr == nil {
			return mod != 0, cleanBounded(clean, rootCause, maxDistillFieldBytes), nil, "", nil, nil
		}
		if errors.Is(qErr, sql.ErrNoRows) {
			return false, "", nil, "", nil, nil
		}
		return false, "", nil, "", nil, qErr
	}
}

func (s *Service) loadExecutionActions(ctx context.Context, execID, planID string, clean func(string) string) ([]distillActionResultInput, []string, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT pa.seq_no, pa.description, pa.command, ar.status, ar.exit_code, ar.redacted_output
		 FROM plan_actions pa
		 LEFT JOIN action_results ar
		   ON ar.execution_id = ? AND ar.plan_id = pa.plan_id AND ar.seq_no = pa.seq_no
		 WHERE pa.plan_id = ?
		 ORDER BY pa.seq_no ASC`,
		execID, planID,
	)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var results []distillActionResultInput
	var fallback []string
	for rows.Next() {
		var seqNo int64
		var desc, cmd string
		var arStatus, arOutput sql.NullString
		var exitCode sql.NullInt64
		if scanErr := rows.Scan(&seqNo, &desc, &cmd, &arStatus, &exitCode, &arOutput); scanErr != nil {
			return nil, nil, scanErr
		}
		cleanDesc := cleanBounded(clean, desc, maxDistillFieldBytes)
		cleanCmd := cleanBounded(clean, cmd, maxDistillFieldBytes)
		item := distillActionResultInput{
			SeqNo:       int32(seqNo),
			Description: cleanDesc,
			Command:     cleanCmd,
		}
		if arStatus.Valid {
			item.Status = arStatus.String
		}
		if exitCode.Valid {
			v := int32(exitCode.Int64)
			item.ExitCode = &v
		}
		if arOutput.Valid {
			item.Output = cleanBounded(clean, arOutput.String, maxDistillFieldBytes)
		}
		results = append(results, item)

		if cleanDesc != "" && cleanCmd != "" {
			fallback = append(fallback, cleanDesc+": "+cleanCmd)
		} else if cleanCmd != "" {
			fallback = append(fallback, cleanCmd)
		} else if cleanDesc != "" {
			fallback = append(fallback, cleanDesc)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return results, fallback, nil
}

func (s *Service) loadTraceableSessionMemories(
	ctx context.Context,
	incidentID string,
	clean func(string) string,
) ([]distillRefMemoryInput, []string, map[string]struct{}, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT sm.memory_id, sm.snapshot_json
		 FROM session_memories sm
		 JOIN diagnosis_sessions ds ON ds.id = sm.session_id
		 WHERE ds.incident_id = ?
		 ORDER BY sm.created_at ASC, sm.memory_id ASC`,
		incidentID,
	)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()

	traceableIDs := make([]string, 0)
	traceableSet := make(map[string]struct{})
	retrieved := make([]distillRefMemoryInput, 0)

	for rows.Next() {
		var memID, snapJSON string
		if scanErr := rows.Scan(&memID, &snapJSON); scanErr != nil {
			return nil, nil, nil, scanErr
		}
		memID = strings.TrimSpace(memID)
		if memID == "" {
			continue
		}
		if _, dup := traceableSet[memID]; dup {
			continue
		}
		traceableSet[memID] = struct{}{}
		traceableIDs = append(traceableIDs, memID)

		if len(retrieved) >= maxDistillMemories {
			continue
		}

		ref := distillRefMemoryInput{MemoryID: memID}
		var snap struct {
			RootCause       string   `json:"root_cause"`
			SymptomKeywords []string `json:"symptom_keywords"`
			ScopeTags       []string `json:"scope_tags"`
		}
		if uErr := json.Unmarshal([]byte(snapJSON), &snap); uErr == nil {
			ref.RootCause = cleanBounded(clean, snap.RootCause, maxDistillFieldBytes)
			ref.SymptomKeywords = cleanNonEmptySteps(snap.SymptomKeywords, clean)
			ref.ScopeTags = cleanNonEmptySteps(snap.ScopeTags, clean)
		}
		retrieved = append(retrieved, ref)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, err
	}
	return retrieved, traceableIDs, traceableSet, nil
}

func buildDistillMessages(input distillIncidentInput, clean func(string) string) ([]platform.Message, error) {
	payloadBytes, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	userContent := string(payloadBytes)
	if clean != nil {
		userContent = clean(userContent)
	}
	userContent = truncateUTF8(userContent, maxDistillPromptBytes)

	return []platform.Message{
		{
			Role:    "system",
			Content: distillSystemPrompt,
		},
		{
			Role:    "user",
			Content: "请基于以下已脱敏的故障与修复上下文，输出符合要求的 JSON 记忆草案：\n" + userContent,
		},
	}, nil
}

func parseDistillResponse(raw string, clean func(string) string) (parsedDistillDraft, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return parsedDistillDraft{}, errors.New("记忆蒸馏返回内容为空")
	}
	if trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return parsedDistillDraft{}, errors.New("记忆蒸馏返回内容不是合法的 JSON 对象")
	}

	var parsed distillResponseSchema
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil {
		return parsedDistillDraft{}, fmt.Errorf("记忆蒸馏 JSON 结构校验失败: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return parsedDistillDraft{}, errors.New("记忆蒸馏返回包含多余内容")
	}

	if parsed.RootCause == nil {
		return parsedDistillDraft{}, errors.New("记忆蒸馏 JSON 缺少必填字段 root_cause")
	}
	rootCause, err := sanitizeRequiredText(*parsed.RootCause, "根因摘要", clean)
	if err != nil {
		return parsedDistillDraft{}, fmt.Errorf("记忆蒸馏 root_cause 无效: %w", err)
	}

	if parsed.SymptomKeywords == nil {
		return parsedDistillDraft{}, errors.New("记忆蒸馏 JSON 缺少必填字段 symptom_keywords")
	}
	keywords, err := sanitizeStringList(parsed.SymptomKeywords, "症状关键词", 1, true, clean)
	if err != nil {
		return parsedDistillDraft{}, fmt.Errorf("记忆蒸馏 symptom_keywords 无效: %w", err)
	}

	if parsed.RemediationSteps == nil {
		return parsedDistillDraft{}, errors.New("记忆蒸馏 JSON 缺少必填字段 remediation_steps")
	}
	steps, err := sanitizeStringList(parsed.RemediationSteps, "修复步骤", 1, false, clean)
	if err != nil {
		return parsedDistillDraft{}, fmt.Errorf("记忆蒸馏 remediation_steps 无效: %w", err)
	}

	if parsed.ScopeTags == nil {
		return parsedDistillDraft{}, errors.New("记忆蒸馏 JSON 缺少必填字段 scope_tags")
	}
	tags, err := sanitizeStringList(parsed.ScopeTags, "适用范围标签", 0, true, clean)
	if err != nil {
		return parsedDistillDraft{}, fmt.Errorf("记忆蒸馏 scope_tags 无效: %w", err)
	}

	hasExplicitRefs := parsed.ReferencedMemoryIDs != nil
	var refIDs []string
	if hasExplicitRefs {
		refIDs, err = sanitizeStringList(parsed.ReferencedMemoryIDs, "引用记忆 ID", 0, true, nil)
		if err != nil {
			return parsedDistillDraft{}, fmt.Errorf("记忆蒸馏 referenced_memory_ids 无效: %w", err)
		}
	}

	return parsedDistillDraft{
		SymptomKeywords:     keywords,
		RootCause:           rootCause,
		RemediationSteps:    steps,
		ScopeTags:           tags,
		ReferencedMemoryIDs: refIDs,
		HasExplicitRefs:     hasExplicitRefs,
	}, nil
}

func filterTraceableReferences(
	modelRefs []string,
	hasExplicitRefs bool,
	traceableIDs []string,
	traceableSet map[string]struct{},
) []string {
	if len(traceableIDs) == 0 {
		return nil
	}
	if !hasExplicitRefs {
		out := make([]string, len(traceableIDs))
		copy(out, traceableIDs)
		return out
	}
	if len(modelRefs) == 0 {
		return nil
	}
	out := make([]string, 0, len(modelRefs))
	seen := make(map[string]struct{}, len(modelRefs))
	for _, id := range modelRefs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		if _, ok := traceableSet[trimmed]; !ok {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func distillTimeout(timeoutSec int) time.Duration {
	if timeoutSec <= 0 {
		return minDistillTimeout
	}
	d := time.Duration(timeoutSec) * time.Second
	if d < minDistillTimeout {
		return minDistillTimeout
	}
	if d > maxDistillTimeout {
		return maxDistillTimeout
	}
	return d
}

func cleanBounded(clean func(string) string, text string, maxBytes int) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	if clean != nil {
		trimmed = strings.TrimSpace(clean(trimmed))
	}
	return truncateUTF8(trimmed, maxBytes)
}

func cleanNonEmptySteps(items []string, clean func(string) string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		c := cleanBounded(clean, item, maxDistillFieldBytes)
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

func appendUniqueString(list []string, val string) []string {
	for _, existing := range list {
		if existing == val {
			return list
		}
	}
	return append(list, val)
}

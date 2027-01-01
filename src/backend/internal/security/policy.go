package security

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"

	"simple-ops/internal/infra"
	"simple-ops/internal/openapi"
	"simple-ops/internal/platform"
)

type Service struct{ *infra.Service }
type Policy struct {
	Endpoint, Key, Diagnosis, Reviewer            string
	MaxTurns, MaxConcurrent, TimeoutSec, MaxBytes int
	Rules                                         []string
}

var ErrUnconfigured = errors.New("尚未配置模型，请先在设置中保存模型和密钥")

func (p Policy) Clean(text string) string {
	if p.Key != "" {
		text = strings.ReplaceAll(text, p.Key, "[REDACTED_SECRET]")
	}
	return Redact(text, p.Rules, p.MaxBytes)
}
func defaults() Policy {
	return Policy{MaxTurns: 8, MaxConcurrent: 3, TimeoutSec: 30, MaxBytes: 65536, Rules: []string{}}
}

type reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) loadPolicy(ctx context.Context, q reader) (Policy, int64, string, error) {
	p := defaults()
	var blob []byte
	var raw, cid string
	var version int64
	err := q.QueryRowContext(ctx, `SELECT endpoint_url,diagnosis_model,reviewer_model,max_turns,max_concurrent_diag,ssh_timeout_sec,max_output_bytes,redaction_rules_json,version,credential_id,ciphertext
 FROM llm_policies p JOIN credentials c ON p.credential_id=c.id AND c.kind='LLM' WHERE p.id=1`).Scan(&p.Endpoint, &p.Diagnosis, &p.Reviewer, &p.MaxTurns, &p.MaxConcurrent, &p.TimeoutSec, &p.MaxBytes, &raw, &version, &cid, &blob)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrUnconfigured
	}
	if err != nil {
		return p, 0, "", err
	}
	if err = json.Unmarshal([]byte(raw), &p.Rules); err != nil {
		return p, 0, "", err
	}
	key, err := s.Unseal(blob)
	p.Key = string(key)
	return p, version, cid, err
}
func (s *Service) Policy(ctx context.Context) (Policy, error) {
	p, _, _, err := s.loadPolicy(ctx, s.DB)
	return p, err
}
func (p Policy) public(version int64) openapi.ConfiguredSettings {
	return openapi.ConfiguredSettings{Configured: true, Version: version, EndpointUrl: p.Endpoint, DiagnosisModel: p.Diagnosis, ReviewerModel: p.Reviewer, MaxTurns: int32(p.MaxTurns), MaxConcurrentDiag: int32(p.MaxConcurrent), SshTimeoutSec: int32(p.TimeoutSec), MaxOutputBytes: int32(p.MaxBytes), RedactionRules: p.Rules}
}
func (s *Service) Settings(ctx context.Context) (any, error) {
	p, v, _, err := s.loadPolicy(ctx, s.DB)
	if errors.Is(err, ErrUnconfigured) {
		return map[string]bool{"configured": false}, nil
	}
	if err != nil {
		return nil, err
	}
	return p.public(v), nil
}
func (p Policy) validate() error {
	u, err := url.Parse(p.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return platform.Bad("模型端点必须是无凭据和查询参数的完整 URL")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())) {
		return platform.Bad("请使用 HTTPS 模型端点，本机可用 HTTP")
	}
	if p.Diagnosis == "" || p.Reviewer == "" || p.Key == "" || strings.ContainsAny(p.Key, "\r\n") {
		return platform.Bad("模型名称和 API Key 不能为空")
	}
	if p.MaxTurns < 1 || p.MaxTurns > 100 || p.MaxConcurrent < 1 || p.MaxConcurrent > 64 || p.TimeoutSec < 1 || p.TimeoutSec > 600 || p.MaxBytes < 1 || p.MaxBytes > 1048576 {
		return platform.Bad("轮数须为 1–100，并发数 1–64，超时 1–600 秒，输出上限 1–1048576 字节")
	}
	if len(p.Rules) > 64 {
		return platform.Bad("自定义脱敏规则最多 64 条")
	}
	for _, rule := range p.Rules {
		if strings.TrimSpace(rule) == "" || len(rule) > 1024 {
			return platform.Bad("脱敏正则不可为空且不超过 1024 字节")
		}
		r, e := regexp.Compile(rule)
		if e != nil || r.MatchString("") {
			return platform.Bad("脱敏规则必须是有效且不匹配空串的 RE2 正则表达式")
		}
	}
	return nil
}
func (s *Service) SaveSettings(ctx context.Context, actor string, r openapi.SaveModelSettings) (any, error) {
	var saved openapi.ConfiguredSettings
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		p, v, cid, err := s.loadPolicy(ctx, tx)
		if err != nil && !errors.Is(err, ErrUnconfigured) {
			return err
		}
		if (v == 0 && r.Version != nil) || (v > 0 && (r.Version == nil || v != *r.Version)) {
			return platform.Bad("模型配置版本已变化，请刷新后再保存")
		}
		next := strings.TrimRight(strings.TrimSpace(r.EndpointUrl), "/")
		if next != p.Endpoint && r.ApiKey == nil {
			return platform.Bad("首次配置或切换端点时请重新提供 API Key")
		}
		p.Endpoint = next
		p.Diagnosis = strings.TrimSpace(r.DiagnosisModel)
		p.Reviewer = strings.TrimSpace(r.ReviewerModel)
		if r.ApiKey != nil {
			p.Key = strings.TrimSpace(*r.ApiKey)
		}
		if r.MaxTurns != nil {
			p.MaxTurns = int(*r.MaxTurns)
		}
		if r.MaxConcurrentDiag != nil {
			p.MaxConcurrent = int(*r.MaxConcurrentDiag)
		}
		if r.SshTimeoutSec != nil {
			p.TimeoutSec = int(*r.SshTimeoutSec)
		}
		if r.MaxOutputBytes != nil {
			p.MaxBytes = int(*r.MaxOutputBytes)
		}
		if r.RedactionRules != nil {
			p.Rules = r.RedactionRules
		}
		if err = p.validate(); err != nil {
			return err
		}
		now := platform.Now()
		if cid == "" {
			cid = platform.ID()
		}
		if r.ApiKey != nil {
			enc, e := s.Seal([]byte(p.Key))
			if e != nil {
				return e
			}
			if _, e = tx.Exec(`INSERT INTO credentials(id,kind,ciphertext,key_version,created_at,updated_at) VALUES(?,'LLM',?,1,?,?) ON CONFLICT(id) DO UPDATE SET ciphertext=excluded.ciphertext,updated_at=excluded.updated_at`, cid, enc, now, now); e != nil {
				return e
			}
		}
		_, err = tx.Exec(`INSERT INTO llm_policies(id,endpoint_url,credential_id,diagnosis_model,reviewer_model,max_turns,max_concurrent_diag,ssh_timeout_sec,max_output_bytes,redaction_rules_json,version,updated_by,updated_at)
   VALUES(1,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET endpoint_url=excluded.endpoint_url,credential_id=excluded.credential_id,diagnosis_model=excluded.diagnosis_model,reviewer_model=excluded.reviewer_model,max_turns=excluded.max_turns,max_concurrent_diag=excluded.max_concurrent_diag,ssh_timeout_sec=excluded.ssh_timeout_sec,max_output_bytes=excluded.max_output_bytes,redaction_rules_json=excluded.redaction_rules_json,version=excluded.version,updated_by=excluded.updated_by,updated_at=excluded.updated_at`,
			p.Endpoint, cid, p.Diagnosis, p.Reviewer, p.MaxTurns, p.MaxConcurrent, p.TimeoutSec, p.MaxBytes, platform.JSON(p.Rules), v+1, actor, now)
		if err != nil {
			return err
		}
		saved = p.public(v + 1)
		return platform.Audit(tx, actor, "", "SaveModel", "Policy", "1", "Success", map[string]any{"version": v + 1, "key_changed": r.ApiKey != nil})
	})
	return saved, err
}

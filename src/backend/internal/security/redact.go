package security

import (
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	redactedPlaceholder = "[REDACTED_SECRET]"
	truncationSuffix    = "...[TRUNCATED]"
	maxCustomRegexCache = 256
)

var (
	customRegexMu    sync.RWMutex
	customRegexCache = make(map[string]*regexp.Regexp)

	// Multiline PEM / PGP / PuTTY private key blocks.
	rePEMPrivateKeyFull = regexp.MustCompile(
		`(?s)-----BEGIN [A-Z0-9 -]*PRIVATE KEY(?: BLOCK)?-----.*?-----END [A-Z0-9 -]*PRIVATE KEY(?: BLOCK)?-----`,
	)
	rePEMPrivateKeyTruncated = regexp.MustCompile(
		`(?m)^-----BEGIN [A-Z0-9 -]*PRIVATE KEY(?: BLOCK)?-----[ \t]*\r?\n(?:[A-Za-z0-9+/=:\-, \t]+\r?\n?)*`,
	)
	rePuTTYPrivateKey = regexp.MustCompile(
		`(?s)PuTTY-User-Key-File-\d+:.*?Private-MAC:\s*[0-9a-fA-F]+`,
	)

	// HTTP auth & API key headers.
	reAuthHeaderWithScheme = regexp.MustCompile(
		`(?i)\b((?:Proxy-)?Authorization\s*:\s*(?:Bearer|Basic|Token|ApiKey|Api-Key|OAuth|Negotiate|Mutual)\s+)([^\s'",;\r\n]+)`,
	)
	reAuthHeaderStructured = regexp.MustCompile(
		`(?i)\b((?:Proxy-)?Authorization\s*:\s*(?:Digest|AWS4-HMAC-SHA256)\s+)([^\r\n'"]+)`,
	)
	reAuthHeaderRaw = regexp.MustCompile(
		`(?i)\b((?:Proxy-)?Authorization\s*:\s*)([^\s'",;\r\n]+)`,
	)
	reStandaloneBearer = regexp.MustCompile(
		`(?i)\b(Bearer\s+)([A-Za-z0-9._~+/=-]{8,})`,
	)
	reAPIKeyHeader = regexp.MustCompile(
		`(?i)\b((?:X-Api-Key|X-Auth-Token|X-Access-Token|X-Secret-Key|X-Vault-Token|Api-Key)\s*:\s*)([^\s'",;\r\n]+)`,
	)

	// URLs containing embedded user:password@ or :password@.
	reURLCredentials = regexp.MustCompile(
		`(?i)\b([a-z][a-z0-9+.-]*://[^/\s:@'"` + "`" + `?#]*:)([^/\s@'"` + "`" + `?#]+)(@)`,
	)

	// Standalone high-confidence provider secrets, JWTs and crypt(3)/bcrypt hashes.
	standaloneSecretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\bsk-(?:proj-|svcacct-|admin-|ant-)?[A-Za-z0-9_-]{20,}\b`),
		regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}\b`),
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`),
		regexp.MustCompile(`\b(?:AKIA|ASIA|ABIA|ACCA)[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`),
		regexp.MustCompile(`\bxox[baprs]-[0-9A-Za-z-]{10,}\b`),
		regexp.MustCompile(`\b(?:sk|rk)_(?:live|test)_[0-9A-Za-z]{16,}\b`),
		regexp.MustCompile(`\bhf_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bnpm_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bpypi-[A-Za-z0-9_-]{20,}\b`),
		regexp.MustCompile(`\bdckr_pat_[A-Za-z0-9_-]{20,}\b`),
		regexp.MustCompile(`\b(?:hvs|hvb|hvr)\.[A-Za-z0-9_-]{20,}\b`),
		regexp.MustCompile(`\bLTAI[A-Za-z0-9]{12,24}\b`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`),
		regexp.MustCompile(`\$[156y]\$(?:rounds=\d+\$)?[A-Za-z0-9./]{4,}\$[A-Za-z0-9./]{22,}`),
		regexp.MustCompile(`\$2[aby]\$\d{2}\$[A-Za-z0-9./]{53}`),
	}

	// Structured JSON key-value strings: "key": "value".
	reJSONKeyValue = regexp.MustCompile(
		`("([A-Za-z0-9_.-]{2,64})"\s*:\s*")((?:\\.|[^"\\])+)(")`,
	)

	// Quoted key-value pairs in ENV/YAML/INI/CLI: key="value" or key: 'value'.
	reDoubleQuotedKV = regexp.MustCompile(
		`((?:^|[\s,&?;({\["'])(?:--?)?([A-Za-z][A-Za-z0-9_.-]{1,63})\s*[:=]\s*")((?:\\.|[^"\\\r\n])+)(")`,
	)
	reSingleQuotedKV = regexp.MustCompile(
		`((?:^|[\s,&?;({\["'])(?:--?)?([A-Za-z][A-Za-z0-9_.-]{1,63})\s*[:=]\s*')([^'\r\n]+)(')`,
	)

	// Unquoted key-value pairs in ENV/YAML/INI/query/CLI: key=value or key: value.
	reUnquotedKV = regexp.MustCompile(
		`((?:^|[\s,&?;({\["'])(?:--?)?([A-Za-z][A-Za-z0-9_.-]{1,63})\s*[:=]\s*)([^\s'"` + "`" + `,;&)\]}#\r\n]+)`,
	)

	// CLI space-separated secret flags: --password secret, --api-key "secret", etc.
	reCLISecretFlag = regexp.MustCompile(
		`(?i)((?:^|\s)--(?:password|passwd|passphrase|api[-_]?key|access[-_]?key|secret[-_]?key|client[-_]?secret|private[-_]?key|auth[-_]?token|access[-_]?token|refresh[-_]?token|token|secret)\s+)("(?:\\.|[^"\\\r\n])+"|'[^'\r\n]+'|[^\s'"` + "`" + `;|&\r\n]+)`,
	)
	reCurlUserPass = regexp.MustCompile(
		`(?i)((?:^|\s)(?:-u|--user)(?:\s+|=)["']?[^:\s'"` + "`" + `\r\n]+:)([^'"\s` + "`" + `;|&\r\n]+)`,
	)
	reRedisPass = regexp.MustCompile(
		`(?i)\b(redis-cli\b[^\r\n;|&]*?\s(?:-a|--pass)\s+)("(?:\\.|[^"\\\r\n])+"|'[^'\r\n]+'|[^\s;|&\r\n]+)`,
	)
	reSSHPass = regexp.MustCompile(
		`(?i)\b(sshpass\b[^\r\n;|&]*?\s-p\s*)("(?:\\.|[^"\\\r\n])+"|'[^'\r\n]+'|[^\s;|&\r\n]+)`,
	)
	reMySQLAttachedPass = regexp.MustCompile(
		`(?i)\b((?:mysql|mysqldump|mariadb)\b[^\r\n;|&]*?\s-p)([^\s;|&\r\n-]+)`,
	)

	// YAML block scalar header line: "  private_key: |" or "- secret: >-".
	reYAMLBlockHeader = regexp.MustCompile(
		`^([ \t]*(?:-[ \t]+)?)([A-Za-z][A-Za-z0-9_.-]{1,63})([ \t]*:[ \t]*)[|>][+-]?\d*[ \t]*(?:#[^\r\n]*)?$`,
	)

	// Multiline quoted ENV/assignment header line: export API_SECRET="line1
	reMultilineQuotedAssignStart = regexp.MustCompile(
		`^([ \t]*(?:export[ \t]+)?([A-Za-z][A-Za-z0-9_.-]{1,63})[ \t]*=[ \t]*)(["'])(.*)$`,
	)

	// Cookie header sensitive fields.
	reSensitiveCookieKV = regexp.MustCompile(
		`(?i)\b((?:session_id|sessionid|jsessionid|phpsessid|connect\.sid|auth_token|csrf_token|access_token|refresh_token|sid)\s*=\s*)([^;\s'",}\r\n]+)`,
	)
)

// Redact masks secrets matching custom regex rules and built-in secret patterns
// with [REDACTED_SECRET], then bounds the output to at most maxBytes valid UTF-8 bytes
// when maxBytes > 0.
func Redact(text string, rules []string, maxBytes int) string {
	if text == "" {
		return ""
	}

	out := applyCustomRules(text, rules)
	out = applyBuiltinRedaction(out)
	if maxBytes > 0 {
		out = truncateUTF8Bytes(out, maxBytes)
	}
	return out
}

type byteSpan struct {
	start int
	end   int
}

func compileCustomRule(pattern string) *regexp.Regexp {
	customRegexMu.RLock()
	re, ok := customRegexCache[pattern]
	customRegexMu.RUnlock()
	if ok {
		return re
	}

	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return nil
	}

	customRegexMu.Lock()
	if len(customRegexCache) >= maxCustomRegexCache {
		clear(customRegexCache)
	}
	customRegexCache[pattern] = compiled
	customRegexMu.Unlock()
	return compiled
}

func applyCustomRules(text string, rules []string) string {
	if len(rules) == 0 {
		return text
	}

	var spans []byteSpan
	for _, raw := range rules {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		re := compileCustomRule(raw)
		if re == nil {
			continue
		}
		locs := re.FindAllStringIndex(text, -1)
		for _, loc := range locs {
			if loc[0] < loc[1] {
				spans = append(spans, byteSpan{start: loc[0], end: loc[1]})
			}
		}
	}
	if len(spans) == 0 {
		return text
	}

	sort.Slice(spans, func(i, j int) bool {
		if spans[i].start != spans[j].start {
			return spans[i].start < spans[j].start
		}
		return spans[i].end > spans[j].end
	})

	merged := make([]byteSpan, 0, len(spans))
	cur := spans[0]
	for _, s := range spans[1:] {
		if s.start <= cur.end {
			if s.end > cur.end {
				cur.end = s.end
			}
		} else {
			merged = append(merged, cur)
			cur = s
		}
	}
	merged = append(merged, cur)

	var b strings.Builder
	b.Grow(len(text))
	pos := 0
	for _, s := range merged {
		b.WriteString(text[pos:s.start])
		b.WriteString(redactedPlaceholder)
		pos = s.end
	}
	b.WriteString(text[pos:])
	return b.String()
}

func applyBuiltinRedaction(text string) string {
	out := text

	// 1. Multiline PEM / PGP / PuTTY private keys (complete first, then truncated).
	out = rePEMPrivateKeyFull.ReplaceAllString(out, redactedPlaceholder)
	out = rePEMPrivateKeyTruncated.ReplaceAllString(out, redactedPlaceholder)
	out = rePuTTYPrivateKey.ReplaceAllString(out, redactedPlaceholder)

	// 2. Multiline YAML block scalars and multiline quoted ENV assignments for sensitive keys.
	out = redactYAMLBlockScalars(out)
	out = redactMultilineQuotedAssignments(out)

	// 3. HTTP Authorization / API Key headers & Bearer tokens.
	out = replaceSubmatchValue(out, reAuthHeaderWithScheme, 1, 2, func(val string) bool {
		return strings.TrimSpace(val) != redactedPlaceholder
	})
	out = replaceSubmatchValue(out, reAuthHeaderStructured, 1, 2, func(val string) bool {
		return strings.TrimSpace(val) != redactedPlaceholder
	})
	out = replaceSubmatchValue(out, reAuthHeaderRaw, 1, 2, func(val string) bool {
		v := strings.TrimSpace(val)
		if v == "" || v == redactedPlaceholder {
			return false
		}
		switch strings.ToLower(v) {
		case "bearer", "basic", "token", "apikey", "api-key", "digest", "aws4-hmac-sha256", "oauth", "negotiate", "mutual":
			return false
		default:
			return true
		}
	})
	out = replaceSubmatchValue(out, reStandaloneBearer, 1, 2, func(val string) bool {
		return val != redactedPlaceholder
	})
	out = replaceSubmatchValue(out, reAPIKeyHeader, 1, 2, func(val string) bool {
		return val != redactedPlaceholder
	})

	// 4. URLs with embedded credentials.
	out = reURLCredentials.ReplaceAllStringFunc(out, func(m string) string {
		parts := reURLCredentials.FindStringSubmatch(m)
		if len(parts) != 4 || parts[2] == redactedPlaceholder {
			return m
		}
		return parts[1] + redactedPlaceholder + parts[3]
	})

	// 5. CLI space-separated secret flags and DB/SSH client credential flags.
	out = replaceCLIValue(out, reCLISecretFlag)
	out = replaceCLIValue(out, reRedisPass)
	out = replaceCLIValue(out, reSSHPass)
	out = replaceSubmatchValue(out, reCurlUserPass, 1, 2, func(val string) bool {
		return val != redactedPlaceholder
	})
	out = replaceSubmatchValue(out, reMySQLAttachedPass, 1, 2, func(val string) bool {
		return val != redactedPlaceholder
	})

	// 6. Structured JSON key-value fields.
	out = replaceSensitiveKV(out, reJSONKeyValue, 1, 2, 3, 4)

	// 7. Quoted and unquoted ENV / YAML / INI / query-string key-value fields.
	out = replaceSensitiveKV(out, reDoubleQuotedKV, 1, 2, 3, 4)
	out = replaceSensitiveKV(out, reSingleQuotedKV, 1, 2, 3, 4)
	out = replaceSensitiveKV(out, reUnquotedKV, 1, 2, 3, -1)

	// 8. Cookie session/token values.
	out = replaceSubmatchValue(out, reSensitiveCookieKV, 1, 2, func(val string) bool {
		return val != redactedPlaceholder
	})

	// 9. Standalone provider API keys, JWTs, and password hashes.
	for _, re := range standaloneSecretPatterns {
		out = re.ReplaceAllString(out, redactedPlaceholder)
	}

	return out
}

func replaceSubmatchValue(text string, re *regexp.Regexp, prefixIdx, valIdx int, shouldRedact func(string) bool) string {
	return re.ReplaceAllStringFunc(text, func(m string) string {
		sub := re.FindStringSubmatch(m)
		if len(sub) <= valIdx || len(sub) <= prefixIdx {
			return m
		}
		if !shouldRedact(sub[valIdx]) {
			return m
		}
		return sub[prefixIdx] + redactedPlaceholder
	})
}

func replaceCLIValue(text string, re *regexp.Regexp) string {
	return re.ReplaceAllStringFunc(text, func(m string) string {
		sub := re.FindStringSubmatch(m)
		if len(sub) < 3 {
			return m
		}
		val := sub[2]
		if val == redactedPlaceholder || val == `"`+redactedPlaceholder+`"` || val == `'`+redactedPlaceholder+`'` {
			return m
		}
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			q := val[:1]
			return sub[1] + q + redactedPlaceholder + q
		}
		return sub[1] + redactedPlaceholder
	})
}

func replaceSensitiveKV(text string, re *regexp.Regexp, prefixIdx, keyIdx, valIdx, suffixIdx int) string {
	return re.ReplaceAllStringFunc(text, func(m string) string {
		sub := re.FindStringSubmatch(m)
		if len(sub) <= valIdx {
			return m
		}
		key := sub[keyIdx]
		val := sub[valIdx]
		if !isSensitiveKey(key) {
			return m
		}
		if !shouldRedactKVValue(val) {
			return m
		}
		suffix := ""
		if suffixIdx >= 0 && suffixIdx < len(sub) {
			suffix = sub[suffixIdx]
		}
		return sub[prefixIdx] + redactedPlaceholder + suffix
	})
}

func shouldRedactKVValue(val string) bool {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" || trimmed == redactedPlaceholder {
		return false
	}
	switch strings.ToLower(trimmed) {
	case "true", "false", "null", "nil", "none", "undefined", "yes", "no", "[]", "{}":
		return false
	}
	return true
}

func isSensitiveKey(raw string) bool {
	k := strings.ToLower(strings.TrimSpace(raw))
	k = strings.ReplaceAll(k, "-", "_")
	k = strings.ReplaceAll(k, ".", "_")
	if k == "" {
		return false
	}

	// Explicit sensitive keys that end with otherwise-excluded suffixes like _id.
	switch k {
	case "aws_access_key_id", "access_key_id", "api_key_id", "session_id", "jsessionid", "phpsessid":
		return true
	}

	// Known non-secret operational / domain identifiers.
	switch k {
	case "fencing_token", "rule_key", "dedup_key", "distillation_key",
		"foreign_keys", "host_key_mismatch", "host_key_fingerprint",
		"key_version", "credential_id", "public_key", "pubkey", "ssh_public_key",
		"authorized_keys", "max_tokens", "prompt_tokens", "completion_tokens",
		"total_tokens", "token_count", "token_type", "token_uri", "token_url",
		"token_endpoint", "authorization", "proxy_authorization":
		return false
	}

	nonSecretPrefixes := []string{
		"has_", "is_", "allow_", "enable_", "require_", "use_",
		"max_", "min_", "num_", "total_", "prompt_", "completion_",
	}
	for _, p := range nonSecretPrefixes {
		if strings.HasPrefix(k, p) {
			return false
		}
	}

	nonSecretSuffixes := []string{
		"_id", "_ids", "_count", "_version", "_type", "_url", "_uri",
		"_endpoint", "_path", "_file", "_dir", "_name", "_names",
		"_field", "_header", "_mode", "_status", "_state", "_enabled",
		"_disabled", "_required", "_mismatch", "_fingerprint", "_length",
		"_timeout", "_ttl", "_expiry", "_expires", "_at", "_time",
		"_algo", "_algorithm", "_format", "_policy", "_label", "_labels",
	}
	for _, s := range nonSecretSuffixes {
		if strings.HasSuffix(k, s) {
			return false
		}
	}

	switch k {
	case "password", "passwd", "passphrase", "pwd", "pass",
		"secret", "token", "apikey", "api_key", "credential", "credentials",
		"pgpassword", "mysql_pwd", "redis_pass", "db_pass", "smtp_pass":
		return true
	}

	sensitiveSubstrings := []string{
		"password", "passwd", "passphrase", "secret",
		"api_key", "apikey", "access_key", "private_key",
		"signing_key", "master_key", "encryption_key", "decryption_key",
		"auth_key", "client_key", "ssh_key", "app_key", "service_key",
		"license_key", "session_key", "jwt_key", "hmac_key", "aes_key",
		"tls_key", "ssl_key", "webhook_key", "consumer_key",
		"auth_token", "access_token", "refresh_token", "session_token",
		"api_token", "csrf_token", "id_token", "oauth_token", "bot_token",
		"bearer_token", "credential",
	}
	for _, sub := range sensitiveSubstrings {
		if strings.Contains(k, sub) {
			return true
		}
	}

	sensitiveSuffixes := []string{"_pwd", "_pass", "_token", "_secret", "_apikey"}
	for _, s := range sensitiveSuffixes {
		if strings.HasSuffix(k, s) {
			return true
		}
	}

	return false
}

func redactYAMLBlockScalars(text string) string {
	if !strings.Contains(text, "\n") {
		return text
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))

	for i := 0; i < len(lines); {
		rawLine := lines[i]
		trimmedCR := strings.TrimSuffix(rawLine, "\r")
		cr := ""
		if len(trimmedCR) < len(rawLine) {
			cr = "\r"
		}

		m := reYAMLBlockHeader.FindStringSubmatch(trimmedCR)
		if m != nil && isSensitiveKey(m[2]) {
			baseIndent := indentWidth(m[1])
			j := i + 1
			consumed := false
			for j < len(lines) {
				next := strings.TrimSuffix(lines[j], "\r")
				if strings.TrimSpace(next) == "" {
					j++
					continue
				}
				if indentWidth(next) > baseIndent {
					consumed = true
					j++
					continue
				}
				break
			}
			if consumed {
				// Preserve trailing blank lines that appeared after the scalar block.
				lastContent := j - 1
				for lastContent > i && strings.TrimSpace(strings.TrimSuffix(lines[lastContent], "\r")) == "" {
					lastContent--
				}
				out = append(out, m[1]+m[2]+m[3]+redactedPlaceholder+cr)
				i = lastContent + 1
				continue
			}
		}

		out = append(out, rawLine)
		i++
	}

	return strings.Join(out, "\n")
}

func redactMultilineQuotedAssignments(text string) string {
	if !strings.Contains(text, "\n") {
		return text
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))

	for i := 0; i < len(lines); {
		rawLine := lines[i]
		trimmedCR := strings.TrimSuffix(rawLine, "\r")
		cr := ""
		if len(trimmedCR) < len(rawLine) {
			cr = "\r"
		}

		m := reMultilineQuotedAssignStart.FindStringSubmatch(trimmedCR)
		if m != nil && isSensitiveKey(m[2]) {
			quote := m[3][0]
			rest := m[4]
			// Only handle lines where the opening quote is NOT closed on the same line.
			if !hasUnescapedQuote(rest, quote) {
				j := i + 1
				closedAt := -1
				for j < len(lines) {
					next := strings.TrimSuffix(lines[j], "\r")
					if idx := indexUnescapedQuote(next, quote); idx >= 0 {
						closedAt = j
						trailing := next[idx+1:]
						out = append(out, m[1]+string(quote)+redactedPlaceholder+string(quote)+trailing+cr)
						break
					}
					j++
				}
				if closedAt >= 0 {
					i = closedAt + 1
					continue
				}
			}
		}

		out = append(out, rawLine)
		i++
	}

	return strings.Join(out, "\n")
}

func hasUnescapedQuote(s string, quote byte) bool {
	return indexUnescapedQuote(s, quote) >= 0
}

func indexUnescapedQuote(s string, quote byte) int {
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if quote == '"' && c == '\\' {
			escaped = true
			continue
		}
		if c == quote {
			return i
		}
	}
	return -1
}

func indentWidth(s string) int {
	w := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ':
			w++
		case '\t':
			w += 2
		default:
			return w
		}
	}
	return w
}

// truncateUTF8Bytes bounds s to at most maxBytes bytes without splitting any valid UTF-8 rune.
func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	if maxBytes <= len(truncationSuffix) {
		return cutUTF8(s, maxBytes)
	}
	return cutUTF8(s, maxBytes-len(truncationSuffix)) + truncationSuffix
}

func cutUTF8(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(s) <= limit {
		return s
	}
	if utf8.RuneStart(s[limit]) {
		return s[:limit]
	}
	i := limit - 1
	for i > 0 && !utf8.RuneStart(s[i]) && limit-i < utf8.UTFMax {
		i--
	}
	if !utf8.RuneStart(s[i]) {
		return s[:limit]
	}
	_, size := utf8.DecodeRuneInString(s[i:])
	if i+size <= limit {
		return s[:limit]
	}
	return s[:i]
}

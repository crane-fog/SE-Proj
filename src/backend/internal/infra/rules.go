package infra

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"simple-ops/internal/openapi"
)

const (
	RuleTypeSystemd  = "systemd"
	RuleTypeDocker   = "docker"
	RuleTypePort     = "port"
	RuleTypeCert     = "cert"
	RuleTypeResource = "resource"

	maxRulesPerManifest = 256
)

var (
	ruleKeyRegexp       = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)
	systemdUnitRegexp   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@:-]{0,254}$`)
	dockerNameRegexp    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	hostnameRegexp      = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)
	certFilePathRegexp  = regexp.MustCompile(`^/[a-zA-Z0-9_.@/+:-]+$`)
	mountPathRegexp     = regexp.MustCompile(`^/[a-zA-Z0-9_.@/+:-]*$`)
	numericPortRegexp   = regexp.MustCompile(`^[1-9][0-9]{0,4}$`)
	yamlErrorLineRegexp = regexp.MustCompile(`line\s+(\d+):`)

	validSystemdStates = map[string]struct{}{
		"active":       {},
		"inactive":     {},
		"failed":       {},
		"activating":   {},
		"deactivating": {},
		"reloading":    {},
		"maintenance":  {},
	}

	validDockerStatuses = map[string]struct{}{
		"created":    {},
		"restarting": {},
		"running":    {},
		"removing":   {},
		"paused":     {},
		"exited":     {},
		"dead":       {},
	}

	allowedFieldsByType = map[string]map[string]struct{}{
		RuleTypeSystemd: {
			"type":           {},
			"key":            {},
			"unit":           {},
			"expected_state": {},
		},
		RuleTypeDocker: {
			"type":            {},
			"key":             {},
			"container":       {},
			"expected_status": {},
			"require_healthy": {},
		},
		RuleTypePort: {
			"type":     {},
			"key":      {},
			"host":     {},
			"port":     {},
			"protocol": {},
		},
		RuleTypeCert: {
			"type":               {},
			"key":                {},
			"target":             {},
			"min_days_remaining": {},
		},
		RuleTypeResource: {
			"type":             {},
			"key":              {},
			"disk_mount":       {},
			"max_disk_percent": {},
			"max_mem_percent":  {},
		},
	}
)

// Rule 表示经过严格校验后的单条声明式基线规则。
type Rule struct {
	Type    string `json:"type"`
	Key     string `json:"key"`
	RuleKey string `json:"rule_key"`

	// systemd 规则字段
	Unit          string `json:"unit,omitempty"`
	ExpectedState string `json:"expected_state,omitempty"`

	// docker 规则字段
	Container      string `json:"container,omitempty"`
	ExpectedStatus string `json:"expected_status,omitempty"`
	RequireHealthy bool   `json:"require_healthy,omitempty"`

	// port 规则字段
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	Protocol string `json:"protocol,omitempty"`

	// cert 规则字段
	Target           string `json:"target,omitempty"`
	MinDaysRemaining int    `json:"min_days_remaining,omitempty"`

	// resource 规则字段
	DiskMount      string   `json:"disk_mount,omitempty"`
	MaxDiskPercent *float64 `json:"max_disk_percent,omitempty"`
	MaxMemPercent  *float64 `json:"max_mem_percent,omitempty"`
}

type ruleFieldEntry struct {
	keyNode *yaml.Node
	valNode *yaml.Node
}

// ParseRules 严格解析并校验基线 YAML，成功时 issues 为 nil。
func ParseRules(raw string) ([]Rule, []openapi.ValidationIssue) {
	if strings.TrimSpace(raw) == "" {
		return nil, []openapi.ValidationIssue{
			newRuleIssue(1, "rules", "基线 YAML 内容不能为空"),
		}
	}

	var doc yaml.Node
	dec := yaml.NewDecoder(strings.NewReader(raw))
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, []openapi.ValidationIssue{
				newRuleIssue(1, "rules", "基线 YAML 内容不能为空"),
			}
		}
		line := extractYAMLErrorLine(err)
		return nil, []openapi.ValidationIssue{
			newRuleIssue(line, "", "YAML 语法错误: "+err.Error()),
		}
	}

	// 拒绝包含多个 YAML 文档的输入。
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		if err != nil {
			line := extractYAMLErrorLine(err)
			return nil, []openapi.ValidationIssue{
				newRuleIssue(line, "", "YAML 语法错误: "+err.Error()),
			}
		}
		line := extra.Line
		if len(extra.Content) > 0 && extra.Content[0].Line > 0 {
			line = extra.Content[0].Line
		}
		if line <= 0 {
			line = 1
		}
		return nil, []openapi.ValidationIssue{
			newRuleIssue(line, "rules", "基线 YAML 仅允许包含单个文档"),
		}
	}

	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, []openapi.ValidationIssue{
			newRuleIssue(1, "rules", "基线 YAML 内容不能为空"),
		}
	}

	root, aliasErr := resolveYAMLAlias(doc.Content[0])
	if aliasErr != nil {
		return nil, []openapi.ValidationIssue{
			newRuleIssue(yamlNodeLine(doc.Content[0], 1), "rules", aliasErr.Error()),
		}
	}
	if root.Kind != yaml.MappingNode {
		return nil, []openapi.ValidationIssue{
			newRuleIssue(yamlNodeLine(root, 1), "rules", "基线 YAML 根节点必须为对象，且仅包含 rules 字段"),
		}
	}

	var issues []openapi.ValidationIssue
	var rulesNode *yaml.Node
	seenTopKeys := make(map[string]struct{}, len(root.Content)/2)

	for i := 0; i+1 < len(root.Content); i += 2 {
		kNode := root.Content[i]
		vNode := root.Content[i+1]

		if kNode.Kind != yaml.ScalarNode || kNode.Tag != "!!str" {
			issues = append(issues, newRuleIssue(yamlNodeLine(kNode, 1), "", "顶层字段名必须为字符串"))
			continue
		}
		keyName := kNode.Value
		if _, dup := seenTopKeys[keyName]; dup {
			issues = append(issues, newRuleIssue(yamlNodeLine(kNode, 1), keyName, fmt.Sprintf("存在重复的顶层字段 %q", keyName)))
			continue
		}
		seenTopKeys[keyName] = struct{}{}

		if keyName != "rules" {
			issues = append(issues, newRuleIssue(yamlNodeLine(kNode, 1), keyName, fmt.Sprintf("禁止未知顶层字段 %q，基线 YAML 仅允许包含 rules 数组", keyName)))
			continue
		}
		rulesNode = vNode
	}

	if rulesNode == nil {
		issues = append(issues, newRuleIssue(yamlNodeLine(root, 1), "rules", "缺少必填顶层字段 rules"))
		return nil, issues
	}

	rulesSeq, err := resolveYAMLAlias(rulesNode)
	if err != nil {
		issues = append(issues, newRuleIssue(yamlNodeLine(rulesNode, 1), "rules", err.Error()))
		return nil, issues
	}
	if rulesSeq.Kind != yaml.SequenceNode {
		issues = append(issues, newRuleIssue(yamlNodeLine(rulesNode, 1), "rules", "rules 必须为规则数组"))
		return nil, issues
	}
	if len(rulesSeq.Content) == 0 {
		issues = append(issues, newRuleIssue(yamlNodeLine(rulesNode, 1), "rules", "rules 至少需要包含一条规则"))
		return nil, issues
	}
	if len(rulesSeq.Content) > maxRulesPerManifest {
		issues = append(issues, newRuleIssue(yamlNodeLine(rulesNode, 1), "rules", fmt.Sprintf("规则数量不能超过 %d 条", maxRulesPerManifest)))
		return nil, issues
	}

	rules := make([]Rule, 0, len(rulesSeq.Content))
	seenRuleKeys := make(map[string]int, len(rulesSeq.Content))

	for idx, rawItem := range rulesSeq.Content {
		prefix := fmt.Sprintf("rules[%d]", idx)
		itemLine := yamlNodeLine(rawItem, yamlNodeLine(rulesNode, 1))
		item, err := resolveYAMLAlias(rawItem)
		if err != nil {
			issues = append(issues, newRuleIssue(itemLine, prefix, err.Error()))
			continue
		}
		if item.Kind != yaml.MappingNode {
			issues = append(issues, newRuleIssue(itemLine, prefix, "规则条目必须为映射对象"))
			continue
		}

		rule, ruleIssues := parseRuleMapping(item, itemLine, prefix, seenRuleKeys)
		if len(ruleIssues) > 0 {
			issues = append(issues, ruleIssues...)
			continue
		}
		rules = append(rules, rule)
	}

	if len(issues) > 0 {
		return nil, issues
	}
	return rules, nil
}

func parseRuleMapping(item *yaml.Node, itemLine int, prefix string, seenKeys map[string]int) (Rule, []openapi.ValidationIssue) {
	var issues []openapi.ValidationIssue
	fields := make(map[string]ruleFieldEntry, len(item.Content)/2)

	for i := 0; i+1 < len(item.Content); i += 2 {
		kNode := item.Content[i]
		vNode := item.Content[i+1]

		if kNode.Kind != yaml.ScalarNode || kNode.Tag != "!!str" {
			issues = append(issues, newRuleIssue(yamlNodeLine(kNode, itemLine), prefix, "规则字段名必须为字符串"))
			continue
		}
		name := kNode.Value
		if _, dup := fields[name]; dup {
			issues = append(issues, newRuleIssue(yamlNodeLine(kNode, itemLine), prefix+"."+name, fmt.Sprintf("规则中存在重复字段 %q", name)))
			continue
		}
		fields[name] = ruleFieldEntry{keyNode: kNode, valNode: vNode}
	}

	var rule Rule

	// 校验 key（必填、正则、全局唯一）
	if keyEntry, ok := fields["key"]; !ok {
		issues = append(issues, newRuleIssue(itemLine, prefix+".key", "缺少必填字段 key"))
	} else {
		keyVal, err := decodeStrictString(keyEntry.valNode)
		if err != nil {
			issues = append(issues, newRuleIssue(yamlNodeLine(keyEntry.valNode, itemLine), prefix+".key", "key "+err.Error()))
		} else if !ruleKeyRegexp.MatchString(keyVal) {
			issues = append(issues, newRuleIssue(yamlNodeLine(keyEntry.valNode, itemLine), prefix+".key", "key 必须匹配 ^[a-zA-Z0-9_.-]{1,64}$"))
		} else if prevLine, exists := seenKeys[keyVal]; exists {
			issues = append(issues, newRuleIssue(yamlNodeLine(keyEntry.valNode, itemLine), prefix+".key", fmt.Sprintf("规则 key %q 重复（首次定义于第 %d 行）", keyVal, prevLine)))
		} else {
			seenKeys[keyVal] = yamlNodeLine(keyEntry.valNode, itemLine)
			rule.Key = keyVal
		}
	}

	// 校验 type（必填、枚举）
	typeEntry, hasType := fields["type"]
	if !hasType {
		issues = append(issues, newRuleIssue(itemLine, prefix+".type", "缺少必填字段 type"))
		return Rule{}, issues
	}
	ruleType, err := decodeStrictString(typeEntry.valNode)
	if err != nil {
		issues = append(issues, newRuleIssue(yamlNodeLine(typeEntry.valNode, itemLine), prefix+".type", "type "+err.Error()))
		return Rule{}, issues
	}
	allowedFields, supported := allowedFieldsByType[ruleType]
	if !supported {
		issues = append(issues, newRuleIssue(yamlNodeLine(typeEntry.valNode, itemLine), prefix+".type", fmt.Sprintf("不支持的规则类型 %q，允许值: systemd、docker、port、cert、resource", ruleType)))
		return Rule{}, issues
	}
	rule.Type = ruleType
	if rule.Key != "" {
		rule.RuleKey = rule.Type + ":" + rule.Key
	}

	// 按规则原始顺序检查是否存在禁止的额外字段，保证错误信息顺序稳定且不重复报告。
	reportedUnknown := make(map[string]struct{})
	for i := 0; i+1 < len(item.Content); i += 2 {
		kNode := item.Content[i]
		if kNode.Kind != yaml.ScalarNode || kNode.Tag != "!!str" {
			continue
		}
		name := kNode.Value
		if _, ok := allowedFields[name]; !ok {
			if _, seen := reportedUnknown[name]; seen {
				continue
			}
			reportedUnknown[name] = struct{}{}
			issues = append(issues, newRuleIssue(yamlNodeLine(kNode, itemLine), prefix+"."+name, fmt.Sprintf("%s 规则禁止额外字段 %q", ruleType, name)))
		}
	}

	switch ruleType {
	case RuleTypeSystemd:
		parseSystemdRule(&rule, fields, itemLine, prefix, &issues)
	case RuleTypeDocker:
		parseDockerRule(&rule, fields, itemLine, prefix, &issues)
	case RuleTypePort:
		parsePortRule(&rule, fields, itemLine, prefix, &issues)
	case RuleTypeCert:
		parseCertRule(&rule, fields, itemLine, prefix, &issues)
	case RuleTypeResource:
		parseResourceRule(&rule, fields, itemLine, prefix, &issues)
	}

	if len(issues) > 0 {
		return Rule{}, issues
	}
	return rule, nil
}

func parseSystemdRule(rule *Rule, fields map[string]ruleFieldEntry, itemLine int, prefix string, issues *[]openapi.ValidationIssue) {
	if entry, ok := fields["unit"]; !ok {
		*issues = append(*issues, newRuleIssue(itemLine, prefix+".unit", "systemd 规则缺少必填字段 unit"))
	} else {
		val, err := decodeStrictString(entry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".unit", "unit "+err.Error()))
		} else if !IsValidSystemdUnit(val) {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".unit", "unit 格式不合法，仅允许以字母或数字开头且包含字母、数字及 _.@:-，且不能包含 .."))
		} else {
			rule.Unit = val
		}
	}

	if entry, ok := fields["expected_state"]; !ok {
		*issues = append(*issues, newRuleIssue(itemLine, prefix+".expected_state", "systemd 规则缺少必填字段 expected_state"))
	} else {
		val, err := decodeStrictString(entry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".expected_state", "expected_state "+err.Error()))
		} else if _, valid := validSystemdStates[val]; !valid {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".expected_state", fmt.Sprintf("expected_state %q 不合法，允许值: active、inactive、failed、activating、deactivating、reloading、maintenance", val)))
		} else {
			rule.ExpectedState = val
		}
	}
}

func parseDockerRule(rule *Rule, fields map[string]ruleFieldEntry, itemLine int, prefix string, issues *[]openapi.ValidationIssue) {
	if entry, ok := fields["container"]; !ok {
		*issues = append(*issues, newRuleIssue(itemLine, prefix+".container", "docker 规则缺少必填字段 container"))
	} else {
		val, err := decodeStrictString(entry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".container", "container "+err.Error()))
		} else if !IsValidDockerContainer(val) {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".container", "container 名称不合法，须以字母或数字开头且仅包含字母、数字及 _.-"))
		} else {
			rule.Container = val
		}
	}

	if entry, ok := fields["expected_status"]; !ok {
		*issues = append(*issues, newRuleIssue(itemLine, prefix+".expected_status", "docker 规则缺少必填字段 expected_status"))
	} else {
		val, err := decodeStrictString(entry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".expected_status", "expected_status "+err.Error()))
		} else if _, valid := validDockerStatuses[val]; !valid {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".expected_status", fmt.Sprintf("expected_status %q 不合法，允许值: created、restarting、running、removing、paused、exited、dead", val)))
		} else {
			rule.ExpectedStatus = val
		}
	}

	if entry, ok := fields["require_healthy"]; ok {
		val, err := decodeStrictBool(entry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".require_healthy", "require_healthy "+err.Error()))
		} else {
			rule.RequireHealthy = val
		}
	}
}

func parsePortRule(rule *Rule, fields map[string]ruleFieldEntry, itemLine int, prefix string, issues *[]openapi.ValidationIssue) {
	rule.Host = "127.0.0.1"
	if entry, ok := fields["host"]; ok {
		val, err := decodeStrictString(entry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".host", "host "+err.Error()))
		} else if !IsValidHost(val) {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".host", "host 必须为合法的 IP 地址或主机名"))
		} else {
			rule.Host = val
		}
	}

	if entry, ok := fields["port"]; !ok {
		*issues = append(*issues, newRuleIssue(itemLine, prefix+".port", "port 规则缺少必填字段 port"))
	} else {
		val, err := decodeStrictInt(entry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".port", "port "+err.Error()))
		} else if val < 1 || val > 65535 {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".port", "port 必须在 1 到 65535 之间"))
		} else {
			rule.Port = val
		}
	}

	rule.Protocol = "tcp"
	if entry, ok := fields["protocol"]; ok {
		val, err := decodeStrictString(entry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".protocol", "protocol "+err.Error()))
		} else if val != "tcp" {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".protocol", fmt.Sprintf("protocol %q 不受支持，目前仅支持 tcp", val)))
		} else {
			rule.Protocol = val
		}
	}
}

func parseCertRule(rule *Rule, fields map[string]ruleFieldEntry, itemLine int, prefix string, issues *[]openapi.ValidationIssue) {
	if entry, ok := fields["target"]; !ok {
		*issues = append(*issues, newRuleIssue(itemLine, prefix+".target", "cert 规则缺少必填字段 target"))
	} else {
		val, err := decodeStrictString(entry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".target", "target "+err.Error()))
		} else if !IsValidCertTarget(val) {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".target", "target 必须为合法的绝对证书文件路径（以 / 开头，不含 ..）或 host:port"))
		} else {
			rule.Target = val
		}
	}

	if entry, ok := fields["min_days_remaining"]; !ok {
		*issues = append(*issues, newRuleIssue(itemLine, prefix+".min_days_remaining", "cert 规则缺少必填字段 min_days_remaining"))
	} else {
		val, err := decodeStrictInt(entry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".min_days_remaining", "min_days_remaining "+err.Error()))
		} else if val < 0 {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(entry.valNode, itemLine), prefix+".min_days_remaining", "min_days_remaining 不能小于 0"))
		} else {
			rule.MinDaysRemaining = val
		}
	}
}

func parseResourceRule(rule *Rule, fields map[string]ruleFieldEntry, itemLine int, prefix string, issues *[]openapi.ValidationIssue) {
	mountEntry, hasMount := fields["disk_mount"]
	maxDiskEntry, hasMaxDisk := fields["max_disk_percent"]
	maxMemEntry, hasMaxMem := fields["max_mem_percent"]

	if !hasMount && !hasMaxDisk && !hasMaxMem {
		*issues = append(*issues, newRuleIssue(itemLine, prefix, "resource 规则至少需要配置磁盘阈值（disk_mount 与 max_disk_percent）或内存阈值（max_mem_percent）"))
		return
	}

	if hasMount && !hasMaxDisk {
		*issues = append(*issues, newRuleIssue(yamlNodeLine(mountEntry.keyNode, itemLine), prefix+".max_disk_percent", "配置 disk_mount 时必须同时提供 max_disk_percent"))
	}
	if hasMaxDisk && !hasMount {
		*issues = append(*issues, newRuleIssue(yamlNodeLine(maxDiskEntry.keyNode, itemLine), prefix+".disk_mount", "配置 max_disk_percent 时必须同时提供 disk_mount"))
	}

	if hasMount {
		val, err := decodeStrictString(mountEntry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(mountEntry.valNode, itemLine), prefix+".disk_mount", "disk_mount "+err.Error()))
		} else if !IsValidMountPath(val) {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(mountEntry.valNode, itemLine), prefix+".disk_mount", "disk_mount 必须为合法的绝对挂载路径（以 / 开头，不含 .. 或非法字符）"))
		} else {
			rule.DiskMount = val
		}
	}

	if hasMaxDisk {
		val, err := decodeStrictNumber(maxDiskEntry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(maxDiskEntry.valNode, itemLine), prefix+".max_disk_percent", "max_disk_percent "+err.Error()))
		} else if val <= 0 || val > 100 {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(maxDiskEntry.valNode, itemLine), prefix+".max_disk_percent", "max_disk_percent 必须大于 0 且不超过 100"))
		} else {
			v := val
			rule.MaxDiskPercent = &v
		}
	}

	if hasMaxMem {
		val, err := decodeStrictNumber(maxMemEntry.valNode)
		if err != nil {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(maxMemEntry.valNode, itemLine), prefix+".max_mem_percent", "max_mem_percent "+err.Error()))
		} else if val <= 0 || val > 100 {
			*issues = append(*issues, newRuleIssue(yamlNodeLine(maxMemEntry.valNode, itemLine), prefix+".max_mem_percent", "max_mem_percent 必须大于 0 且不超过 100"))
		} else {
			v := val
			rule.MaxMemPercent = &v
		}
	}
}

// ValidateParams 对单条规则执行防注入与参数合法性二次校验，供探针执行层复用。
func (r Rule) ValidateParams() error {
	if !ruleKeyRegexp.MatchString(r.Key) {
		return fmt.Errorf("规则 key %q 不合法", r.Key)
	}
	if r.RuleKey != r.Type+":"+r.Key {
		return fmt.Errorf("规则 rule_key %q 与 type:key 不一致", r.RuleKey)
	}
	switch r.Type {
	case RuleTypeSystemd:
		if !IsValidSystemdUnit(r.Unit) {
			return fmt.Errorf("规则 %s 的 unit 参数不安全", r.RuleKey)
		}
		if _, ok := validSystemdStates[r.ExpectedState]; !ok {
			return fmt.Errorf("规则 %s 的 expected_state 参数不合法", r.RuleKey)
		}
	case RuleTypeDocker:
		if !IsValidDockerContainer(r.Container) {
			return fmt.Errorf("规则 %s 的 container 参数不安全", r.RuleKey)
		}
		if _, ok := validDockerStatuses[r.ExpectedStatus]; !ok {
			return fmt.Errorf("规则 %s 的 expected_status 参数不合法", r.RuleKey)
		}
	case RuleTypePort:
		if !IsValidHost(r.Host) {
			return fmt.Errorf("规则 %s 的 host 参数不安全", r.RuleKey)
		}
		if r.Port < 1 || r.Port > 65535 {
			return fmt.Errorf("规则 %s 的 port 超出范围", r.RuleKey)
		}
		if r.Protocol != "tcp" {
			return fmt.Errorf("规则 %s 的 protocol 不受支持", r.RuleKey)
		}
	case RuleTypeCert:
		if !IsValidCertTarget(r.Target) {
			return fmt.Errorf("规则 %s 的 target 参数不安全", r.RuleKey)
		}
		if r.MinDaysRemaining < 0 {
			return fmt.Errorf("规则 %s 的 min_days_remaining 不能小于 0", r.RuleKey)
		}
	case RuleTypeResource:
		hasDisk := r.DiskMount != "" || r.MaxDiskPercent != nil
		hasMem := r.MaxMemPercent != nil
		if !hasDisk && !hasMem {
			return fmt.Errorf("规则 %s 未配置任何资源阈值", r.RuleKey)
		}
		if hasDisk {
			if r.DiskMount == "" || r.MaxDiskPercent == nil {
				return fmt.Errorf("规则 %s 的磁盘挂载点与阈值必须成对配置", r.RuleKey)
			}
			if !IsValidMountPath(r.DiskMount) {
				return fmt.Errorf("规则 %s 的 disk_mount 参数不安全", r.RuleKey)
			}
			if math.IsNaN(*r.MaxDiskPercent) || math.IsInf(*r.MaxDiskPercent, 0) || *r.MaxDiskPercent <= 0 || *r.MaxDiskPercent > 100 {
				return fmt.Errorf("规则 %s 的 max_disk_percent 参数不合法", r.RuleKey)
			}
		}
		if hasMem {
			if math.IsNaN(*r.MaxMemPercent) || math.IsInf(*r.MaxMemPercent, 0) || *r.MaxMemPercent <= 0 || *r.MaxMemPercent > 100 {
				return fmt.Errorf("规则 %s 的 max_mem_percent 参数不合法", r.RuleKey)
			}
		}
	default:
		return fmt.Errorf("不支持的规则类型 %q", r.Type)
	}
	return nil
}

// IsValidSystemdUnit 校验 systemd unit 名称白名单，杜绝参数注入与 Shell 元字符。
func IsValidSystemdUnit(unit string) bool {
	if !systemdUnitRegexp.MatchString(unit) {
		return false
	}
	return !strings.Contains(unit, "..")
}

// IsValidDockerContainer 校验 Docker 容器名或容器 ID 合法性。
func IsValidDockerContainer(name string) bool {
	return dockerNameRegexp.MatchString(name)
}

// IsValidHost 校验 IP 地址（IPv4/IPv6）或 RFC 1123 主机名。
func IsValidHost(host string) bool {
	if host == "" || len(host) > 253 || strings.HasPrefix(host, "-") {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	return hostnameRegexp.MatchString(host)
}

// IsValidCertTarget 校验本地证书绝对路径或 host:port 端点。
func IsValidCertTarget(target string) bool {
	if target == "" || len(target) > 512 {
		return false
	}
	if strings.HasPrefix(target, "/") {
		if strings.HasSuffix(target, "/") || strings.Contains(target, "//") {
			return false
		}
		if !certFilePathRegexp.MatchString(target) {
			return false
		}
		return !hasRelativePathSegment(target)
	}
	host, portStr, err := net.SplitHostPort(target)
	if err != nil {
		return false
	}
	if !IsValidHost(host) {
		return false
	}
	if !numericPortRegexp.MatchString(portStr) {
		return false
	}
	port, err := strconv.Atoi(portStr)
	return err == nil && port >= 1 && port <= 65535
}

// IsValidMountPath 校验 Linux 绝对挂载路径，禁止路径穿越与 Shell 元字符。
func IsValidMountPath(mount string) bool {
	if mount == "" || len(mount) > 256 || !strings.HasPrefix(mount, "/") {
		return false
	}
	if mount == "/" {
		return true
	}
	if strings.Contains(mount, "//") || strings.HasSuffix(mount, "/") {
		return false
	}
	if !mountPathRegexp.MatchString(mount) {
		return false
	}
	return !hasRelativePathSegment(mount)
}

func hasRelativePathSegment(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

func resolveYAMLAlias(n *yaml.Node) (*yaml.Node, error) {
	if n == nil {
		return nil, errors.New("YAML 节点为空")
	}
	cur := n
	visited := make(map[*yaml.Node]struct{})
	for cur.Kind == yaml.AliasNode {
		if cur.Alias == nil {
			return nil, errors.New("无效的 YAML 别名引用")
		}
		if _, seen := visited[cur]; seen {
			return nil, errors.New("检测到循环 YAML 别名引用")
		}
		visited[cur] = struct{}{}
		cur = cur.Alias
	}
	return cur, nil
}

func decodeStrictString(n *yaml.Node) (string, error) {
	resolved, err := resolveYAMLAlias(n)
	if err != nil {
		return "", err
	}
	if resolved.Kind != yaml.ScalarNode || resolved.Tag != "!!str" {
		return "", errors.New("必须为非空字符串")
	}
	if resolved.Value == "" {
		return "", errors.New("不能为空字符串")
	}
	return resolved.Value, nil
}

func decodeStrictBool(n *yaml.Node) (bool, error) {
	resolved, err := resolveYAMLAlias(n)
	if err != nil {
		return false, err
	}
	if resolved.Kind != yaml.ScalarNode || resolved.Tag != "!!bool" {
		return false, errors.New("必须为布尔值（true 或 false）")
	}
	var v bool
	if err := resolved.Decode(&v); err != nil {
		return false, errors.New("必须为布尔值（true 或 false）")
	}
	return v, nil
}

func decodeStrictInt(n *yaml.Node) (int, error) {
	resolved, err := resolveYAMLAlias(n)
	if err != nil {
		return 0, err
	}
	if resolved.Kind != yaml.ScalarNode || resolved.Tag != "!!int" {
		return 0, errors.New("必须为整数")
	}
	var v int
	if err := resolved.Decode(&v); err != nil {
		return 0, errors.New("必须为有效整数")
	}
	return v, nil
}

func decodeStrictNumber(n *yaml.Node) (float64, error) {
	resolved, err := resolveYAMLAlias(n)
	if err != nil {
		return 0, err
	}
	if resolved.Kind != yaml.ScalarNode || (resolved.Tag != "!!int" && resolved.Tag != "!!float") {
		return 0, errors.New("必须为数值")
	}
	var v float64
	if err := resolved.Decode(&v); err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, errors.New("必须为有限数值")
	}
	return v, nil
}

func yamlNodeLine(n *yaml.Node, fallback int) int {
	if n != nil && n.Line > 0 {
		return n.Line
	}
	if fallback > 0 {
		return fallback
	}
	return 1
}

func extractYAMLErrorLine(err error) int {
	if err == nil {
		return 1
	}
	matches := yamlErrorLineRegexp.FindStringSubmatch(err.Error())
	if len(matches) == 2 {
		if line, convErr := strconv.Atoi(matches[1]); convErr == nil && line >= 1 {
			return line
		}
	}
	return 1
}

func newRuleIssue(line int, field, message string) openapi.ValidationIssue {
	issue := openapi.ValidationIssue{
		Message: message,
	}
	if line >= 1 {
		issue.Line = openapi.PtrInt32(int32(line))
	}
	if field != "" {
		issue.Field = openapi.PtrString(field)
	}
	if issue.Line == nil && issue.Field == nil {
		issue.Line = openapi.PtrInt32(1)
	}
	return issue
}

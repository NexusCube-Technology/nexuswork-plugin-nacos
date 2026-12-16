package nacos

import (
	"bufio"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const redactedPlaceholder = "[REDACTED]"

// 匹配连接串中形如 ://user:password@host 的密码段
var dsnPasswordRe = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^:/@\s]+:)([^@\s]+)(@)`)

// sensitiveKeySubstrings 敏感配置键关键词（大小写不敏感匹配）
var sensitiveKeySubstrings = []string{
	"password",
	"passwd",
	"secret",
	"accesskey",
	"access_key",
	"secretkey",
	"secret_key",
	"privatekey",
	"private_key",
	"apikey",
	"api_key",
	"credential",
	"auth_token",
	"authtoken",
	"bearertoken",
	"bearer_token",
	"signingkey",
	"signing_key",
	"encryptionkey",
	"encryption_key",
	"dsn",
	"connectionstring",
	"connection_string",
}

// nonSensitiveSuffixes 排除明显为非敏感数值/布尔阈值的键（如 password_min_length、token_ttl）
var nonSensitiveSuffixes = []string{
	"ttl",
	"timeout",
	"expire",
	"expires",
	"length",
	"count",
	"limit",
	"enable",
	"enabled",
	"header",
	"prefix",
	"mode",
	"type",
	"format",
	"algorithm",
}

// DiffEntry 单个配置键的环境差异项（所有展示值均已完成脱敏）
type DiffEntry struct {
	Key        string `json:"key"`
	ChangeType string `json:"changeType"` // added | modified | removed
	BaseValue  string `json:"baseValue"`
	TargetVal  string `json:"targetValue"`
}

// DiffReport 两份配置的结构化键级对比报告
type DiffReport struct {
	BaseKeyCount   int         `json:"baseKeyCount"`
	TargetKeyCount int         `json:"targetKeyCount"`
	Added          []DiffEntry `json:"added"`
	Modified       []DiffEntry `json:"modified"`
	Removed        []DiffEntry `json:"removed"`
}

// HasChanges 是否存在任何键值差异
func (r DiffReport) HasChanges() bool {
	return len(r.Added) > 0 || len(r.Modified) > 0 || len(r.Removed) > 0
}

// DetectFormat 结合文件名扩展名、Nacos Config-Type 与正文特征推断配置格式
func DetectFormat(dataID, configType, content string) string {
	ct := strings.ToLower(strings.TrimSpace(configType))
	switch ct {
	case "yaml", "yml":
		return "yaml"
	case "json":
		return "json"
	case "properties":
		return "properties"
	}

	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(dataID)))
	switch ext {
	case ".yaml", ".yml":
		return "yaml"
	case ".json":
		return "json"
	case ".properties", ".ini", ".env":
		return "properties"
	}

	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var js any
		if json.Unmarshal([]byte(trimmed), &js) == nil {
			return "json"
		}
	}
	if strings.Contains(trimmed, ":") && !strings.Contains(trimmed, "=") {
		return "yaml"
	}
	if strings.Contains(trimmed, "=") {
		return "properties"
	}
	return "text"
}

// ValidateSyntax 校验 YAML / JSON 语法合法性（Properties 与纯文本仅校验非空）
func ValidateSyntax(format, content string) error {
	if strings.TrimSpace(content) == "" {
		return fmt.Errorf("配置正文不能为空")
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "yaml", "yml":
		var node yaml.Node
		if err := yaml.Unmarshal([]byte(content), &node); err != nil {
			return fmt.Errorf("YAML 语法校验失败：%w", err)
		}
	case "json":
		var v any
		if err := json.Unmarshal([]byte(content), &v); err != nil {
			return fmt.Errorf("JSON 语法校验失败：%w", err)
		}
	}
	return nil
}

// IsSensitiveKey 判断给定配置键路径是否指向敏感凭据字段
func IsSensitiveKey(keyPath string) bool {
	segments := strings.Split(strings.ToLower(strings.TrimSpace(keyPath)), ".")
	leaf := segments[len(segments)-1]
	// 去掉数组索引后缀如 [0]
	if idx := strings.Index(leaf, "["); idx >= 0 {
		leaf = leaf[:idx]
	}
	if leaf == "" {
		return false
	}
	for _, suf := range nonSensitiveSuffixes {
		if strings.HasSuffix(leaf, "_"+suf) || strings.HasSuffix(leaf, "-"+suf) || strings.HasSuffix(leaf, suf) && leaf != suf {
			if !strings.HasSuffix(leaf, "secret") && !strings.HasSuffix(leaf, "password") {
				return false
			}
		}
	}
	if leaf == "pwd" || leaf == "token" || leaf == "ak" || leaf == "sk" || leaf == "secret" || leaf == "password" {
		return true
	}
	for _, kw := range sensitiveKeySubstrings {
		if strings.Contains(leaf, kw) {
			return true
		}
	}
	return false
}

// RedactScalarValue 对单个标量值按所属键与 DSN 模式进行安全脱敏
func RedactScalarValue(keyPath, val string) string {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return val
	}
	// 若值本身是带密码段的连接串（如 postgres://user:pass@host/db），优先仅脱敏密码段以保留 host/db 便于排障
	if dsnPasswordRe.MatchString(val) {
		return dsnPasswordRe.ReplaceAllString(val, "${1}"+redactedPlaceholder+"${3}")
	}
	if IsSensitiveKey(keyPath) {
		return redactedPlaceholder
	}
	return val
}

// FlattenKeys 将 YAML / JSON / Properties 配置展平为确定性点号键值映射（用于 Diff 与先增后删检查）
func FlattenKeys(format, content string) (map[string]string, error) {
	out := make(map[string]string)
	if strings.TrimSpace(content) == "" {
		return out, nil
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "yaml", "yml":
		var raw any
		if err := yaml.Unmarshal([]byte(content), &raw); err != nil {
			return nil, fmt.Errorf("解析 YAML 失败：%w", err)
		}
		flattenAny("", raw, out)
		return out, nil
	case "json":
		var raw any
		if err := json.Unmarshal([]byte(content), &raw); err != nil {
			return nil, fmt.Errorf("解析 JSON 失败：%w", err)
		}
		flattenAny("", raw, out)
		return out, nil
	case "properties":
		scanner := bufio.NewScanner(strings.NewReader(content))
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
				continue
			}
			k, v, ok := splitPropertyLine(line)
			if ok && k != "" {
				out[k] = v
			}
		}
		return out, nil
	default:
		out["__raw__"] = content
		return out, nil
	}
}

func flattenAny(prefix string, v any, out map[string]string) {
	switch val := v.(type) {
	case map[string]any:
		if len(val) == 0 && prefix != "" {
			out[prefix] = "{}"
			return
		}
		for k, sub := range val {
			next := k
			if prefix != "" {
				next = prefix + "." + k
			}
			flattenAny(next, sub, out)
		}
	case map[any]any:
		for rawK, sub := range val {
			k := fmt.Sprint(rawK)
			next := k
			if prefix != "" {
				next = prefix + "." + k
			}
			flattenAny(next, sub, out)
		}
	case []any:
		if len(val) == 0 && prefix != "" {
			out[prefix] = "[]"
			return
		}
		for idx, sub := range val {
			next := fmt.Sprintf("%s[%d]", prefix, idx)
			flattenAny(next, sub, out)
		}
	case nil:
		if prefix != "" {
			out[prefix] = ""
		}
	default:
		if prefix != "" {
			out[prefix] = fmt.Sprint(val)
		}
	}
}

// RedactContent 返回经过敏感字段脱敏后的配置文本（保留原始格式结构，供前端卡片、大盘与 AI Prompt 安全展示）
func RedactContent(format, content string) string {
	if strings.TrimSpace(content) == "" {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "yaml", "yml":
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(content), &doc); err == nil && len(doc.Content) > 0 {
			redactYAMLNode("", &doc)
			if b, err := yaml.Marshal(&doc); err == nil {
				return strings.TrimRight(string(b), "\n")
			}
		}
		return redactLineBased(content)
	case "json":
		var raw any
		if err := json.Unmarshal([]byte(content), &raw); err == nil {
			redacted := redactJSONValue("", raw)
			if b, err := json.MarshalIndent(redacted, "", "  "); err == nil {
				return string(b)
			}
		}
		return redactLineBased(content)
	case "properties":
		return redactPropertiesContent(content)
	default:
		return redactLineBased(content)
	}
}

func redactYAMLNode(parentPath string, node *yaml.Node) {
	if node == nil {
		return
	}
	switch node.Kind {
	case yaml.DocumentNode:
		for _, ch := range node.Content {
			redactYAMLNode(parentPath, ch)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			kNode := node.Content[i]
			vNode := node.Content[i+1]
			path := kNode.Value
			if parentPath != "" {
				path = parentPath + "." + kNode.Value
			}
			if vNode.Kind == yaml.ScalarNode {
				vNode.Value = RedactScalarValue(path, vNode.Value)
			} else {
				redactYAMLNode(path, vNode)
			}
		}
	case yaml.SequenceNode:
		for idx, ch := range node.Content {
			path := parentPath + "[" + strconv.Itoa(idx) + "]"
			if ch.Kind == yaml.ScalarNode {
				ch.Value = RedactScalarValue(path, ch.Value)
			} else {
				redactYAMLNode(path, ch)
			}
		}
	}
}

func redactJSONValue(path string, v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, sub := range val {
			next := k
			if path != "" {
				next = path + "." + k
			}
			out[k] = redactJSONValue(next, sub)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, sub := range val {
			out[i] = redactJSONValue(path+"["+strconv.Itoa(i)+"]", sub)
		}
		return out
	case string:
		return RedactScalarValue(path, val)
	default:
		if path != "" && IsSensitiveKey(path) && val != nil {
			return redactedPlaceholder
		}
		return val
	}
}

func redactPropertiesContent(content string) string {
	lines := strings.Split(content, "\n")
	for i, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "!") {
			continue
		}
		sepIdx := strings.IndexAny(rawLine, "=:")
		if sepIdx <= 0 {
			continue
		}
		key := strings.TrimSpace(rawLine[:sepIdx])
		val := rawLine[sepIdx+1:]
		redacted := RedactScalarValue(key, strings.TrimSpace(val))
		if redacted != strings.TrimSpace(val) {
			lines[i] = rawLine[:sepIdx+1] + " " + redacted
		}
	}
	return strings.Join(lines, "\n")
}

func redactLineBased(content string) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		lines[i] = dsnPasswordRe.ReplaceAllString(line, "${1}"+redactedPlaceholder+"${3}")
	}
	return strings.Join(lines, "\n")
}

func splitPropertyLine(line string) (string, string, bool) {
	idx := strings.IndexAny(line, "=:")
	if idx <= 0 {
		return "", "", false
	}
	return strings.TrimSpace(line[:idx]), strings.TrimSpace(line[idx+1:]), true
}

// DiffConfigs 对两份配置（base 为基准如 DEV 或旧版，target 为目标如 PROD 或新版）执行结构化键级对比并自动脱敏
func DiffConfigs(baseFormat, baseContent, targetFormat, targetContent string) (DiffReport, error) {
	baseMap, err := FlattenKeys(baseFormat, baseContent)
	if err != nil {
		return DiffReport{}, fmt.Errorf("解析基准配置失败：%w", err)
	}
	targetMap, err := FlattenKeys(targetFormat, targetContent)
	if err != nil {
		return DiffReport{}, fmt.Errorf("解析目标配置失败：%w", err)
	}

	report := DiffReport{
		BaseKeyCount:   len(baseMap),
		TargetKeyCount: len(targetMap),
		Added:          []DiffEntry{},
		Modified:       []DiffEntry{},
		Removed:        []DiffEntry{},
	}

	allKeys := make(map[string]struct{}, len(baseMap)+len(targetMap))
	for k := range baseMap {
		allKeys[k] = struct{}{}
	}
	for k := range targetMap {
		allKeys[k] = struct{}{}
	}
	sortedKeys := make([]string, 0, len(allKeys))
	for k := range allKeys {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Strings(sortedKeys)

	for _, k := range sortedKeys {
		bVal, inBase := baseMap[k]
		tVal, inTarget := targetMap[k]
		switch {
		case !inBase && inTarget:
			report.Added = append(report.Added, DiffEntry{
				Key:        k,
				ChangeType: "added",
				TargetVal:  truncatePreview(RedactScalarValue(k, tVal), 120),
			})
		case inBase && !inTarget:
			report.Removed = append(report.Removed, DiffEntry{
				Key:        k,
				ChangeType: "removed",
				BaseValue:  truncatePreview(RedactScalarValue(k, bVal), 120),
			})
		case bVal != tVal:
			report.Modified = append(report.Modified, DiffEntry{
				Key:        k,
				ChangeType: "modified",
				BaseValue:  truncatePreview(RedactScalarValue(k, bVal), 120),
				TargetVal:  truncatePreview(RedactScalarValue(k, tVal), 120),
			})
		}
	}
	return report, nil
}

func truncatePreview(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "…"
}

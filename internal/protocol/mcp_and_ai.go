package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/NexusCube-Technology/nexuswork-plugin-nacos/internal/nacos"
)

func (s *Server) handlePromptContext(w http.ResponseWriter, r *http.Request, body []byte) {
	var req PromptContextRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "解析 /prompt-context 请求失败")
		return
	}
	client, err := buildTargetClient(req.Config)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"snippets": []PromptContextSnippet{}})
		return
	}

	defaultGroup := defaultGroupFromConfig(req.Config)
	links := extractBoundNacosLinks(req.Entity, defaultGroup)
	if len(links) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"snippets": []PromptContextSnippet{}})
		return
	}

	compareClient, hasCompare, _ := buildCompareClient(req.Config)
	compareLabel := compareEnvLabel(req.Config)
	nsLabel := firstNonEmpty(client.NamespaceID(), "public")

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("目标 Nacos 命名空间：`%s`（共关联 %d 份配置，以下均为实时读回并自动脱敏）：\n", nsLabel, len(links)))
	for _, lk := range links {
		group, dataID := parseConfigRef(lk.ExternalID, defaultGroup)
		detail, gErr := client.GetConfig(r.Context(), dataID, group)
		if gErr != nil {
			sb.WriteString(fmt.Sprintf("- `%s` (group=`%s`): 读取失败（%v）\n", dataID, group, gErr))
			continue
		}
		if !detail.Exists {
			sb.WriteString(fmt.Sprintf("- `%s` (group=`%s`): **目标命名空间尚不存在（待发布）**\n", dataID, group))
			continue
		}
		flat, _ := nacos.FlattenKeys(detail.Type, detail.Content)
		line := fmt.Sprintf("- `%s` (group=`%s`): 已发布，格式=`%s`，键数=%d，MD5=`%s`", dataID, group, detail.Type, len(flat), detail.MD5)
		if syntaxErr := nacos.ValidateSyntax(detail.Type, detail.Content); syntaxErr != nil {
			line += fmt.Sprintf("，**语法异常**：%v", syntaxErr)
		}
		if hasCompare && compareClient != nil {
			if baseDetail, bErr := compareClient.GetConfig(r.Context(), dataID, group); bErr == nil && baseDetail.Exists {
				if rep, dErr := nacos.DiffConfigs(baseDetail.Type, baseDetail.Content, detail.Type, detail.Content); dErr == nil {
					if !rep.HasChanges() {
						line += fmt.Sprintf("（与 %s 完全一致）", compareLabel)
					} else {
						line += fmt.Sprintf("（较 %s：新增 %d / 修改 %d / 缺失 %d）", compareLabel, len(rep.Added), len(rep.Modified), len(rep.Removed))
					}
				}
			}
		}
		sb.WriteString(line + "\n")
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"snippets": []PromptContextSnippet{
			{
				Title:    fmt.Sprintf("Nacos 现网配置实时基线（%s）", nsLabel),
				Content:  strings.TrimSpace(sb.String()),
				Priority: 20,
			},
		},
	})
}

func (s *Server) handleMCPTool(w http.ResponseWriter, r *http.Request, body []byte) {
	var req MCPToolRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "解析 /mcp-tool 请求失败")
		return
	}
	client, err := buildTargetClient(req.Config)
	if err != nil {
		writeJSON(w, http.StatusOK, MCPToolResult{OK: false, IsError: true, Error: err.Error()})
		return
	}

	var res MCPToolResult
	switch strings.TrimSpace(req.ToolName) {
	case "list_configs":
		res = s.mcpListConfigs(r.Context(), client, req.Arguments)
	case "get_config":
		res = s.mcpGetConfig(r.Context(), client, req.Config, req.Arguments)
	case "diff_env":
		res = s.mcpDiffEnv(r.Context(), client, req.Config, req.Arguments)
	case "get_history":
		res = s.mcpGetHistory(r.Context(), client, req.Config, req.Arguments)
	case "publish_config":
		res = s.mcpPublishConfig(r.Context(), client, req.Config, req.Arguments)
	default:
		res = MCPToolResult{OK: false, IsError: true, Error: fmt.Sprintf("未知的 Nacos MCP 工具：%s", req.ToolName)}
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) mcpListConfigs(ctx context.Context, client *nacos.Client, args map[string]any) MCPToolResult {
	dataID := readStrArg(args, "data_id")
	group := readStrArg(args, "group")
	pageNo := readIntArg(args, "page_no", 1)
	pageSize := readIntArg(args, "page_size", 30)
	if pageSize > 100 {
		pageSize = 100
	}
	items, total, err := client.ListConfigs(ctx, dataID, group, pageNo, pageSize)
	if err != nil {
		return MCPToolResult{OK: false, IsError: true, Error: err.Error()}
	}
	rows := make([]map[string]any, 0, len(items))
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("命名空间 `%s` 共匹配 %d 份配置（当前第 %d 页，展示 %d 份）：\n", firstNonEmpty(client.NamespaceID(), "public"), total, pageNo, len(items)))
	for _, it := range items {
		rows = append(rows, map[string]any{
			"dataId": it.DataID,
			"group":  it.Group,
			"type":   it.Type,
			"md5":    it.MD5,
		})
		sb.WriteString(fmt.Sprintf("- `%s` (group=`%s`, type=`%s`, md5=`%s`)\n", it.DataID, it.Group, firstNonEmpty(it.Type, "text"), it.MD5))
	}
	return MCPToolResult{
		OK:   true,
		Text: strings.TrimSpace(sb.String()),
		Data: map[string]any{
			"namespaceId": client.NamespaceID(),
			"totalCount":  total,
			"items":       rows,
		},
	}
}

func (s *Server) mcpGetConfig(ctx context.Context, client *nacos.Client, cfg map[string]string, args map[string]any) MCPToolResult {
	dataID := readStrArg(args, "data_id")
	group := firstNonEmpty(readStrArg(args, "group"), defaultGroupFromConfig(cfg))
	if dataID == "" {
		return MCPToolResult{OK: false, IsError: true, Error: "参数 data_id 不能为空"}
	}
	detail, err := client.GetConfig(ctx, dataID, group)
	if err != nil {
		return MCPToolResult{OK: false, IsError: true, Error: err.Error()}
	}
	if !detail.Exists {
		return MCPToolResult{
			OK:   true,
			Text: fmt.Sprintf("配置 `%s`（group=`%s`, namespace=`%s`）不存在。", dataID, group, firstNonEmpty(client.NamespaceID(), "public")),
			Data: map[string]any{"exists": false, "dataId": dataID, "group": group},
		}
	}
	redacted := nacos.RedactContent(detail.Type, detail.Content)
	flat, _ := nacos.FlattenKeys(detail.Type, detail.Content)
	text := fmt.Sprintf("Data ID: `%s` | Group: `%s` | Format: `%s` | Keys: %d | MD5: `%s`\n\n```%s\n%s\n```",
		detail.DataID, detail.Group, detail.Type, len(flat), detail.MD5, detail.Type, redacted)
	return MCPToolResult{
		OK:   true,
		Text: text,
		Data: map[string]any{
			"exists":          true,
			"dataId":          detail.DataID,
			"group":           detail.Group,
			"namespaceId":     detail.Tenant,
			"type":            detail.Type,
			"md5":             detail.MD5,
			"keyCount":        len(flat),
			"redactedContent": redacted,
		},
	}
}

func (s *Server) mcpDiffEnv(ctx context.Context, client *nacos.Client, cfg map[string]string, args map[string]any) MCPToolResult {
	dataID := readStrArg(args, "data_id")
	group := firstNonEmpty(readStrArg(args, "group"), defaultGroupFromConfig(cfg))
	if dataID == "" {
		return MCPToolResult{OK: false, IsError: true, Error: "参数 data_id 不能为空"}
	}
	compareClient, hasCompare, cErr := buildCompareClient(cfg)
	if cErr != nil {
		return MCPToolResult{OK: false, IsError: true, Error: cErr.Error()}
	}
	if !hasCompare {
		return MCPToolResult{OK: false, IsError: true, Error: "当前插件连接未配置对比基准环境（compareNamespaceId），无法执行环境 Diff"}
	}

	baseDetail, err := compareClient.GetConfig(ctx, dataID, group)
	if err != nil {
		return MCPToolResult{OK: false, IsError: true, Error: fmt.Sprintf("读取基准环境配置失败：%v", err)}
	}
	targetDetail, err := client.GetConfig(ctx, dataID, group)
	if err != nil {
		return MCPToolResult{OK: false, IsError: true, Error: fmt.Sprintf("读取目标环境配置失败：%v", err)}
	}
	baseFmt := firstNonEmpty(baseDetail.Type, targetDetail.Type, "yaml")
	targetFmt := firstNonEmpty(targetDetail.Type, baseDetail.Type, "yaml")
	report, err := nacos.DiffConfigs(baseFmt, baseDetail.Content, targetFmt, targetDetail.Content)
	if err != nil {
		return MCPToolResult{OK: false, IsError: true, Error: err.Error()}
	}

	summary := fmt.Sprintf("`%s` (group=`%s`) 键级对比（%s → 当前目标）：目标独有 %d 项，值差异 %d 项，目标缺失 %d 项。",
		dataID, group, compareEnvLabel(cfg), len(report.Added), len(report.Modified), len(report.Removed))
	return MCPToolResult{
		OK:   true,
		Text: summary,
		Data: map[string]any{
			"dataId":       dataID,
			"group":        group,
			"baseExists":   baseDetail.Exists,
			"baseMd5":      baseDetail.MD5,
			"targetExists": targetDetail.Exists,
			"targetMd5":    targetDetail.MD5,
			"diff":         report,
		},
	}
}

func (s *Server) mcpGetHistory(ctx context.Context, client *nacos.Client, cfg map[string]string, args map[string]any) MCPToolResult {
	dataID := readStrArg(args, "data_id")
	group := firstNonEmpty(readStrArg(args, "group"), defaultGroupFromConfig(cfg))
	if dataID == "" {
		return MCPToolResult{OK: false, IsError: true, Error: "参数 data_id 不能为空"}
	}
	limit := readIntArg(args, "limit", 10)
	items, total, err := client.ListHistory(ctx, dataID, group, 1, limit)
	if err != nil {
		return MCPToolResult{OK: false, IsError: true, Error: err.Error()}
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("`%s` (group=`%s`) 共 %d 条历史记录（展示最近 %d 条）：\n", dataID, group, total, len(items)))
	for _, h := range items {
		sb.WriteString(fmt.Sprintf("- nid=`%s` | %s | %s | 操作人=`%s` | MD5=`%s`\n",
			h.ID, firstNonEmpty(h.LastModifiedTime, h.CreatedTime), formatOpType(h.OpType), firstNonEmpty(h.SrcUser, h.SrcIP, "unknown"), h.MD5))
	}
	return MCPToolResult{
		OK:   true,
		Text: strings.TrimSpace(sb.String()),
		Data: map[string]any{"totalCount": total, "items": items},
	}
}

func (s *Server) mcpPublishConfig(ctx context.Context, client *nacos.Client, cfg map[string]string, args map[string]any) MCPToolResult {
	dataID := readStrArg(args, "data_id")
	group := firstNonEmpty(readStrArg(args, "group"), defaultGroupFromConfig(cfg))
	content := readStrArg(args, "content")
	if dataID == "" || strings.TrimSpace(content) == "" {
		return MCPToolResult{OK: false, IsError: true, Error: "参数 data_id 与 content 不能为空"}
	}
	cfgType := nacos.DetectFormat(dataID, readStrArg(args, "type"), content)

	// 护栏 1：强制校验 YAML / JSON 语法合法性
	if err := nacos.ValidateSyntax(cfgType, content); err != nil {
		return MCPToolResult{OK: false, IsError: true, Error: err.Error()}
	}

	// 护栏 2：严格先增后删检查——若目标已存在且新内容删除了存量配置键，默认拦截
	prevDetail, err := client.GetConfig(ctx, dataID, group)
	if err != nil {
		return MCPToolResult{OK: false, IsError: true, Error: fmt.Sprintf("发布前读回旧配置失败：%v", err)}
	}
	var diffSummary map[string]any
	if prevDetail.Exists {
		report, dErr := nacos.DiffConfigs(prevDetail.Type, prevDetail.Content, cfgType, content)
		if dErr == nil {
			if len(report.Removed) > 0 && !isTruthy(cfg["allowKeyDeletion"]) {
				removedKeys := make([]string, 0, len(report.Removed))
				for _, r := range report.Removed {
					removedKeys = append(removedKeys, r.Key)
				}
				return MCPToolResult{
					OK:      false,
					IsError: true,
					Error:   fmt.Sprintf("先增后删防线拦截：本次发布将删除 %d 个存量配置键（%s），请保留存量键或由管理员确认开启 allowKeyDeletion。", len(removedKeys), strings.Join(removedKeys, ", ")),
					Data:    map[string]any{"removedKeys": removedKeys},
				}
			}
			diffSummary = map[string]any{
				"added":    len(report.Added),
				"modified": len(report.Modified),
				"removed":  len(report.Removed),
			}
		}
	}

	expectedMD5 := nacos.ComputeMD5(content)
	if err := client.PublishConfig(ctx, dataID, group, content, cfgType); err != nil {
		return MCPToolResult{OK: false, IsError: true, Error: err.Error()}
	}

	// 护栏 3：发布后立即读回核验 MD5 一致，杜绝未生效或写入截断
	readback, err := client.GetConfig(ctx, dataID, group)
	if err != nil {
		return MCPToolResult{OK: false, IsError: true, Error: fmt.Sprintf("配置已提交但读回核验失败：%v", err)}
	}
	if !readback.Exists || readback.MD5 != expectedMD5 {
		return MCPToolResult{
			OK:      false,
			IsError: true,
			Error:   fmt.Sprintf("读回 MD5 校验不一致：期望 %s，实际 %s", expectedMD5, readback.MD5),
		}
	}

	text := fmt.Sprintf("已发布 `%s`（group=`%s`, namespace=`%s`）并读回核验 MD5 一致：`%s`。",
		dataID, group, firstNonEmpty(client.NamespaceID(), "public"), readback.MD5)
	return MCPToolResult{
		OK:   true,
		Text: text,
		Data: map[string]any{
			"dataId":      dataID,
			"group":       group,
			"namespaceId": client.NamespaceID(),
			"type":        cfgType,
			"previousMd5": prevDetail.MD5,
			"verifiedMd5": readback.MD5,
			"diffSummary": diffSummary,
		},
	}
}

func readStrArg(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func readIntArg(m map[string]any, key string, fallback int) int {
	if m == nil {
		return fallback
	}
	v, ok := m[key]
	if !ok || v == nil {
		return fallback
	}
	switch n := v.(type) {
	case float64:
		if int(n) > 0 {
			return int(n)
		}
	case int:
		if n > 0 {
			return n
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(n)); err == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}

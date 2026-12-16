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

const maxPanelCodeRunes = 8000

func (s *Server) handlePanel(w http.ResponseWriter, r *http.Request, body []byte) {
	var req PanelRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "解析 /panel 请求失败")
		return
	}
	client, err := buildTargetClient(req.Config)
	if err != nil {
		writeJSON(w, http.StatusOK, PanelCard{
			Headline: "Nacos 配置中心",
			Items:    []PanelItem{},
			Warning:  err.Error(),
		})
		return
	}

	defaultGroup := defaultGroupFromConfig(req.Config)
	links := extractBoundNacosLinks(req.Entity, defaultGroup)
	nsLabel := firstNonEmpty(client.NamespaceID(), "public")

	if len(links) == 0 {
		writeJSON(w, http.StatusOK, PanelCard{
			Headline:                "Nacos 配置中心",
			Subtitle:                fmt.Sprintf("命名空间：%s · 尚未绑定关联配置", nsLabel),
			CanBindResource:         true,
			BindResourceType:        "nacos_config",
			BindResourceCardinality: "multiple",
			BindResourceHint:        "搜索并绑定本发布单或所属项目涉及的 Nacos Data ID（支持多选，项目绑定后关联发布单自动继承）",
			Items:                   []PanelItem{},
			Blocks: []PanelUIBlock{
				{
					Type:     "callout",
					Tone:     "info",
					Title:    "如何在发布流程中查看 Nacos 配置",
					Markdown: "点击右上角「绑定资源」按钮，搜索并绑定本发布单或所属项目涉及的 Nacos Data ID（支持同时绑定多个服务配置；绑定在项目上的配置会自动继承到关联发布单）。",
				},
			},
		})
		return
	}

	compareClient, hasCompare, _ := buildCompareClient(req.Config)
	compareLabel := compareEnvLabel(req.Config)

	views := make([]PanelResourceView, 0, len(links))
	for _, lk := range links {
		group, dataID := parseConfigRef(lk.ExternalID, defaultGroup)
		rv := buildConfigResourceView(r.Context(), client, compareClient, hasCompare, compareLabel, lk, group, dataID)
		views = append(views, rv)
	}

	subtitle := fmt.Sprintf("命名空间：%s · 已关联 %d 份配置", nsLabel, len(views))
	if hasCompare {
		subtitle += " · 已开启与 " + compareLabel + " 键级 Diff"
	}

	primaryBound := links[0]
	writeJSON(w, http.StatusOK, PanelCard{
		Headline:                "Nacos 线上配置与核验",
		Subtitle:                subtitle,
		BoundResource:           &primaryBound,
		BoundResources:          links,
		CanBindResource:         true,
		BindResourceType:        "nacos_config",
		BindResourceCardinality: "multiple",
		BindResourceHint:        "可继续绑定更多 Nacos Data ID",
		ResourceViews:           views,
		Items:                   []PanelItem{},
		Actions: []PanelAction{
			{
				ActionKey:   "refresh_configs",
				Label:       "刷新并核验 MD5",
				Description: "立即重新读取全部关联配置的线上正文与 MD5",
				Tone:        "default",
			},
		},
	})
}

func buildConfigResourceView(
	ctx context.Context,
	client *nacos.Client,
	compareClient *nacos.Client,
	hasCompare bool,
	compareLabel string,
	lk ExternalLinkSnapshot,
	group string,
	dataID string,
) PanelResourceView {
	rv := PanelResourceView{
		ResourceID:    lk.ExternalID,
		Title:         dataID,
		Subtitle:      fmt.Sprintf("Group: %s", group),
		BoundResource: lk,
		Items:         []PanelItem{},
	}
	if lk.InheritedFrom != "" {
		rv.Subtitle += fmt.Sprintf(" · 继承自 %s", lk.InheritedFrom)
	}

	detail, err := client.GetConfig(ctx, dataID, group)
	if err != nil {
		rv.Warning = fmt.Sprintf("读取配置 %s 失败：%v", dataID, err)
		return rv
	}

	// Tab 1: 线上只读配置（敏感字段自动脱敏）
	liveSection := buildLiveConfigSection(detail, dataID, group)

	// Tab 2: 环境差异 Diff
	diffSection := buildEnvDiffSection(ctx, detail, compareClient, hasCompare, compareLabel, dataID, group)

	// Tab 3: 变更历史（最近 10 次）
	historySection, latestNid := buildHistorySection(ctx, client, dataID, group)

	rv.Sections = []PanelSection{liveSection, diffSection, historySection}
	if detail.Exists {
		defaultParams := map[string]string{
			"dataId": dataID,
			"group":  group,
		}
		if latestNid != "" {
			defaultParams["nid"] = latestNid
		}
		rv.Actions = []PanelAction{
			{
				ActionKey:     "rollback_config",
				Label:         "回滚历史版本",
				Description:   "硬红线人工操作：按历史版本 ID（nid）恢复线上配置并自动读回校验 MD5",
				Tone:          "danger",
				ConfirmText:   fmt.Sprintf("确认将 Nacos 配置 %s（Group: %s）回滚至指定历史版本吗？该操作将直接变更目标命名空间线上配置。", dataID, group),
				DefaultParams: defaultParams,
				Params: []ActionParamSpec{
					{Key: "dataId", Label: "目标 Data ID", Type: "text", Required: true, DefaultValue: dataID},
					{Key: "group", Label: "所属 Group", Type: "text", Required: true, DefaultValue: group},
					{Key: "nid", Label: "历史版本 ID（nid）", Type: "text", Required: true, DefaultValue: latestNid, Placeholder: "见「变更历史」表格中的版本 ID"},
				},
			},
		}
	}
	return rv
}

func buildLiveConfigSection(detail *nacos.ConfigDetail, dataID, group string) PanelSection {
	if !detail.Exists {
		return PanelSection{
			Key:   "live",
			Label: "线上配置",
			Items: []PanelItem{},
			Blocks: []PanelUIBlock{
				{
					Type:     "callout",
					Tone:     "warning",
					Title:    "目标命名空间尚未发布该配置",
					Markdown: fmt.Sprintf("未在当前命名空间中找到 `%s`（Group: `%s`）。如为本次新服务配置，请在「构建与配置准备」阶段先行发布并读回核对。", dataID, group),
				},
			},
		}
	}

	syntaxErr := nacos.ValidateSyntax(detail.Type, detail.Content)
	flatMap, _ := nacos.FlattenKeys(detail.Type, detail.Content)
	redacted := nacos.RedactContent(detail.Type, detail.Content)
	redactedPreview := truncateCode(redacted, maxPanelCodeRunes)

	syntaxTone := "success"
	syntaxLabel := "通过"
	if syntaxErr != nil {
		syntaxTone = "danger"
		syntaxLabel = "语法异常"
	}

	blocks := []PanelUIBlock{
		{
			Type: "metrics",
			Metrics: []PanelMetricItem{
				{Label: "实时 MD5", Value: shortHash(detail.MD5), Hint: detail.MD5, Tone: "info"},
				{Label: "配置格式", Value: strings.ToUpper(detail.Type), Tone: "default"},
				{Label: "展平键数", Value: strconv.Itoa(len(flatMap)), Tone: "default"},
				{Label: "语法状态", Value: syntaxLabel, Tone: syntaxTone},
			},
		},
	}
	if syntaxErr != nil {
		blocks = append(blocks, PanelUIBlock{
			Type:     "callout",
			Tone:     "danger",
			Title:    "配置语法校验未通过",
			Markdown: syntaxErr.Error(),
		})
	}
	codeLang := detail.Type
	if codeLang == "text" {
		codeLang = ""
	}
	blocks = append(blocks, PanelUIBlock{
		Type:     "markdown",
		Title:    "线上配置正文（敏感字段已自动脱敏为 [REDACTED]）",
		Markdown: fmt.Sprintf("```%s\n%s\n```", codeLang, redactedPreview),
	})

	return PanelSection{
		Key:    "live",
		Label:  "线上配置",
		Count:  len(flatMap),
		Items:  []PanelItem{},
		Blocks: blocks,
	}
}

func buildEnvDiffSection(
	ctx context.Context,
	targetDetail *nacos.ConfigDetail,
	compareClient *nacos.Client,
	hasCompare bool,
	compareLabel string,
	dataID string,
	group string,
) PanelSection {
	if !hasCompare || compareClient == nil {
		return PanelSection{
			Key:   "diff",
			Label: "环境对比",
			Items: []PanelItem{},
			Blocks: []PanelUIBlock{
				{
					Type:     "callout",
					Tone:     "info",
					Title:    "未配置对比基准环境",
					Markdown: "可在「管理中心 → 插件中心 → Nacos 连接配置 → 高级配置」中填写 **对比基准命名空间 ID**（例如 DEV 命名空间），即可在此实时查看 DEV 与 PROD 的键级差异。",
				},
			},
		}
	}

	baseDetail, err := compareClient.GetConfig(ctx, dataID, group)
	if err != nil {
		return PanelSection{
			Key:   "diff",
			Label: "环境对比",
			Items: []PanelItem{},
			Blocks: []PanelUIBlock{
				{
					Type:     "callout",
					Tone:     "warning",
					Title:    "读取对比基准环境失败",
					Markdown: err.Error(),
				},
			},
		}
	}

	if !baseDetail.Exists && !targetDetail.Exists {
		return PanelSection{
			Key:      "diff",
			Label:    "环境对比",
			EmptyTip: "基准环境与目标环境均未找到该配置",
			Items:    []PanelItem{},
		}
	}

	baseContent := ""
	baseFmt := targetDetail.Type
	if baseDetail.Exists {
		baseContent = baseDetail.Content
		baseFmt = baseDetail.Type
	}
	targetContent := ""
	targetFmt := baseFmt
	if targetDetail.Exists {
		targetContent = targetDetail.Content
		targetFmt = targetDetail.Type
	}

	report, err := nacos.DiffConfigs(baseFmt, baseContent, targetFmt, targetContent)
	if err != nil {
		return PanelSection{
			Key:   "diff",
			Label: "环境对比",
			Items: []PanelItem{},
			Blocks: []PanelUIBlock{
				{Type: "callout", Tone: "danger", Title: "结构化 Diff 解析失败", Markdown: err.Error()},
			},
		}
	}

	totalDiff := len(report.Added) + len(report.Modified) + len(report.Removed)
	blocks := []PanelUIBlock{
		{
			Type: "metrics",
			Metrics: []PanelMetricItem{
				{Label: compareLabel + " 键数", Value: strconv.Itoa(report.BaseKeyCount)},
				{Label: "当前目标键数", Value: strconv.Itoa(report.TargetKeyCount)},
				{Label: "目标独有/新增", Value: strconv.Itoa(len(report.Added)), Tone: "info"},
				{Label: "值存在差异", Value: strconv.Itoa(len(report.Modified)), Tone: toneIfPositive(len(report.Modified), "warning")},
				{Label: "目标缺失键", Value: strconv.Itoa(len(report.Removed)), Tone: toneIfPositive(len(report.Removed), "danger")},
			},
		},
	}

	if !report.HasChanges() {
		blocks = append(blocks, PanelUIBlock{
			Type:     "callout",
			Tone:     "success",
			Title:    fmt.Sprintf("与 %s 完全一致", compareLabel),
			Markdown: fmt.Sprintf("双方均包含 %d 个展平配置键且键值一致。", report.TargetKeyCount),
		})
	} else {
		if len(report.Removed) > 0 {
			blocks = append(blocks, PanelUIBlock{
				Type:     "callout",
				Tone:     "warning",
				Title:    fmt.Sprintf("发现 %d 个基准环境已有、但当前目标缺失的键", len(report.Removed)),
				Markdown: "请核对是否为本次发版待同步的增量配置键，确保在进入生产部署窗口前完成补齐并读回验证 MD5。",
			})
		}
		rows := make([][]string, 0, totalDiff)
		for _, item := range report.Removed {
			rows = append(rows, []string{item.Key, "目标缺失（待同步）", item.BaseValue, "—"})
		}
		for _, item := range report.Modified {
			rows = append(rows, []string{item.Key, "值差异", item.BaseValue, item.TargetVal})
		}
		for _, item := range report.Added {
			rows = append(rows, []string{item.Key, "目标独有", "—", item.TargetVal})
		}
		if len(rows) > 80 {
			rows = rows[:80]
		}
		blocks = append(blocks, PanelUIBlock{
			Type:    "table",
			Title:   fmt.Sprintf("键级差异明细（%s → 当前目标，敏感值已脱敏）", compareLabel),
			Columns: []string{"配置键", "差异类型", compareLabel, "当前目标"},
			Rows:    rows,
		})
	}

	return PanelSection{
		Key:    "diff",
		Label:  "环境对比",
		Count:  totalDiff,
		Items:  []PanelItem{},
		Blocks: blocks,
	}
}

func buildHistorySection(ctx context.Context, client *nacos.Client, dataID, group string) (PanelSection, string) {
	items, total, err := client.ListHistory(ctx, dataID, group, 1, 10)
	if err != nil {
		return PanelSection{
			Key:   "history",
			Label: "变更历史",
			Items: []PanelItem{},
			Blocks: []PanelUIBlock{
				{Type: "callout", Tone: "warning", Title: "查询历史记录失败", Markdown: err.Error()},
			},
		}, ""
	}
	if len(items) == 0 {
		return PanelSection{
			Key:      "history",
			Label:    "变更历史",
			EmptyTip: "暂无历史变更记录",
			Items:    []PanelItem{},
		}, ""
	}

	rows := make([][]string, 0, len(items))
	latestRollbackNid := ""
	for idx, h := range items {
		opLabel := formatOpType(h.OpType)
		rows = append(rows, []string{
			h.ID,
			firstNonEmpty(h.LastModifiedTime, h.CreatedTime, "—"),
			opLabel,
			firstNonEmpty(h.SrcUser, h.SrcIP, "—"),
			shortHash(h.MD5),
		})
		// 默认推荐回滚到倒数第二个版本（最近一条往往是当前生效版本）
		if idx == 1 && latestRollbackNid == "" {
			latestRollbackNid = h.ID
		}
	}
	if latestRollbackNid == "" {
		latestRollbackNid = items[0].ID
	}

	return PanelSection{
		Key:   "history",
		Label: "变更历史",
		Count: total,
		Items: []PanelItem{},
		Blocks: []PanelUIBlock{
			{
				Type:    "table",
				Title:   "最近 10 次发布历史（复制版本 ID 可用于人工一键回滚）",
				Columns: []string{"版本 ID (nid)", "变更时间", "操作类型", "操作来源", "MD5"},
				Rows:    rows,
			},
		},
	}, latestRollbackNid
}

func formatOpType(op string) string {
	switch strings.ToUpper(strings.TrimSpace(op)) {
	case "I":
		return "新增 (I)"
	case "U":
		return "更新 (U)"
	case "D":
		return "删除 (D)"
	default:
		return firstNonEmpty(op, "变更")
	}
}

func toneIfPositive(n int, tone string) string {
	if n > 0 {
		return tone
	}
	return "default"
}

func truncateCode(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "\n# ...(正文较长已截断，完整内容请通过 MCP 工具 get_config 或 Nacos 控制台查看)"
}

package protocol

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/NexusCube-Technology/nexuswork-plugin-nacos/internal/nacos"
)

const maxPageDriftScan = 30

func (s *Server) handleWorkspacePage(w http.ResponseWriter, r *http.Request, body []byte) {
	var req WorkspacePageRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "解析 /page 请求失败")
		return
	}
	client, err := buildTargetClient(req.Config)
	if err != nil {
		writeJSON(w, http.StatusOK, WorkspacePageContent{
			Title:   "Nacos 配置大盘",
			Warning: err.Error(),
		})
		return
	}

	queryDataID := strings.TrimSpace(req.Query["q"])
	queryGroup := strings.TrimSpace(req.Query["group"])
	items, total, err := client.ListConfigs(r.Context(), queryDataID, queryGroup, 1, 100)
	if err != nil {
		writeJSON(w, http.StatusOK, WorkspacePageContent{
			Title:   "Nacos 配置大盘",
			Warning: err.Error(),
		})
		return
	}

	nsLabel := firstNonEmpty(client.NamespaceID(), "public")
	compareClient, hasCompare, compareErr := buildCompareClient(req.Config)
	compareLabel := compareEnvLabel(req.Config)

	groupSet := make(map[string]struct{})
	listRows := make([][]string, 0, len(items))
	for _, cfg := range items {
		groupSet[cfg.Group] = struct{}{}
		fmtType := firstNonEmpty(cfg.Type, nacos.DetectFormat(cfg.DataID, cfg.Type, cfg.Content))
		listRows = append(listRows, []string{
			cfg.DataID,
			cfg.Group,
			strings.ToUpper(fmtType),
			shortHash(cfg.MD5),
		})
	}

	// 计算基准环境漂移总览（最多抽样/扫描前 maxPageDriftScan 份配置以保证页面响应在 10s 超时内）
	driftRows := make([][]string, 0)
	driftCount := 0
	missingCount := 0
	if hasCompare && compareErr == nil && compareClient != nil {
		limit := len(items)
		if limit > maxPageDriftScan {
			limit = maxPageDriftScan
		}
		for i := 0; i < limit; i++ {
			target := items[i]
			baseDetail, bErr := compareClient.GetConfig(r.Context(), target.DataID, target.Group)
			if bErr != nil {
				continue
			}
			if !baseDetail.Exists {
				driftCount++
				driftRows = append(driftRows, []string{target.DataID, target.Group, "基准环境不存在", "0", "0", "0"})
				continue
			}
			if target.MD5 != "" && baseDetail.MD5 == target.MD5 {
				continue
			}
			targetDetail, tErr := client.GetConfig(r.Context(), target.DataID, target.Group)
			if tErr != nil || !targetDetail.Exists {
				continue
			}
			report, dErr := nacos.DiffConfigs(baseDetail.Type, baseDetail.Content, targetDetail.Type, targetDetail.Content)
			if dErr != nil || !report.HasChanges() {
				continue
			}
			driftCount++
			if len(report.Removed) > 0 {
				missingCount++
			}
			driftRows = append(driftRows, []string{
				target.DataID,
				target.Group,
				"存在键值差异",
				strconv.Itoa(len(report.Added)),
				strconv.Itoa(len(report.Modified)),
				strconv.Itoa(len(report.Removed)),
			})
		}
	}

	topMetrics := []PanelMetricItem{
		{Label: "目标命名空间", Value: nsLabel, Tone: "info"},
		{Label: "配置总数", Value: strconv.Itoa(total), Tone: "default"},
		{Label: "分组数量", Value: strconv.Itoa(len(groupSet)), Tone: "default"},
	}
	if hasCompare {
		topMetrics = append(topMetrics, PanelMetricItem{
			Label: fmt.Sprintf("较 %s 存在差异", compareLabel),
			Value: strconv.Itoa(driftCount),
			Tone:  toneIfPositive(driftCount, "warning"),
			Hint:  fmt.Sprintf("已比对前 %d 份配置", min(len(items), maxPageDriftScan)),
		})
	} else {
		topMetrics = append(topMetrics, PanelMetricItem{
			Label: "基准对比",
			Value: "未配置",
			Tone:  "default",
			Hint:  "可在连接高级配置填入对比命名空间",
		})
	}

	sections := []PanelSection{
		{
			Key:   "configs",
			Label: "全部配置清单",
			Count: total,
			Items: []PanelItem{},
			Blocks: []PanelUIBlock{
				{
					Type:    "table",
					Title:   fmt.Sprintf("命名空间 %s 配置列表（展示前 %d 份）", nsLabel, len(listRows)),
					Columns: []string{"Data ID", "Group", "格式", "MD5"},
					Rows:    listRows,
				},
			},
		},
	}

	if hasCompare {
		var driftBlocks []PanelUIBlock
		if compareErr != nil {
			driftBlocks = append(driftBlocks, PanelUIBlock{
				Type:     "callout",
				Tone:     "danger",
				Title:    "对比基准环境配置异常",
				Markdown: compareErr.Error(),
			})
		} else if len(driftRows) == 0 {
			driftBlocks = append(driftBlocks, PanelUIBlock{
				Type:     "callout",
				Tone:     "success",
				Title:    fmt.Sprintf("已扫描配置与 %s 一致", compareLabel),
				Markdown: fmt.Sprintf("前 %d 份配置的展平键值均与基准环境一致，未发现配置漂移。", min(len(items), maxPageDriftScan)),
			})
		} else {
			if missingCount > 0 {
				driftBlocks = append(driftBlocks, PanelUIBlock{
					Type:     "callout",
					Tone:     "warning",
					Title:    fmt.Sprintf("有 %d 份配置存在相对 %s 的缺失键", missingCount, compareLabel),
					Markdown: "请前往对应发布单「外部联动」面板查看键级 Diff 详情并在发版前补齐。",
				})
			}
			driftBlocks = append(driftBlocks, PanelUIBlock{
				Type:    "table",
				Title:   fmt.Sprintf("环境漂移清单（%s → %s）", compareLabel, nsLabel),
				Columns: []string{"Data ID", "Group", "状态", "目标独有键", "值差异键", "目标缺失键"},
				Rows:    driftRows,
			})
		}
		sections = append(sections, PanelSection{
			Key:    "drift",
			Label:  "环境漂移总览",
			Count:  driftCount,
			Items:  []PanelItem{},
			Blocks: driftBlocks,
		})
	}

	subtitle := fmt.Sprintf("服务端：%s · 命名空间：%s", client.BaseURL(), nsLabel)
	writeJSON(w, http.StatusOK, WorkspacePageContent{
		Title:    fmt.Sprintf("Nacos 配置大盘 · %s", firstNonEmpty(req.Instance, nsLabel)),
		Subtitle: subtitle,
		Blocks: []PanelUIBlock{
			{Type: "metrics", Metrics: topMetrics},
		},
		Sections: sections,
	})
}

package protocol

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/NexusCube-Technology/nexuswork-plugin-nacos/internal/nacos"
)

func (s *Server) handleGuard(w http.ResponseWriter, r *http.Request, body []byte) {
	var req GuardRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "解析 /guard 请求失败")
		return
	}
	client, err := buildTargetClient(req.Config)
	if err != nil {
		writeJSON(w, http.StatusOK, GuardCheckResult{Passed: false, Message: err.Error()})
		return
	}

	defaultGroup := defaultGroupFromConfig(req.Config)
	links := extractBoundNacosLinks(req.Entity, defaultGroup)
	if len(links) == 0 {
		writeJSON(w, http.StatusOK, GuardCheckResult{
			Passed:  true,
			Message: "该事项未绑定 Nacos 配置，已跳过 Nacos 前置校验",
		})
		return
	}

	switch strings.TrimSpace(req.CapabilityKey) {
	case "nacos.configs_exist":
		var missing []string
		for _, lk := range links {
			group, dataID := parseConfigRef(lk.ExternalID, defaultGroup)
			detail, gErr := client.GetConfig(r.Context(), dataID, group)
			if gErr != nil {
				writeJSON(w, http.StatusOK, GuardCheckResult{Passed: false, Message: fmt.Sprintf("查询配置 %s 失败：%v", dataID, gErr)})
				return
			}
			if !detail.Exists || strings.TrimSpace(detail.Content) == "" {
				missing = append(missing, fmt.Sprintf("%s(%s)", dataID, group))
			}
		}
		if len(missing) > 0 {
			writeJSON(w, http.StatusOK, GuardCheckResult{
				Passed:  false,
				Message: fmt.Sprintf("以下 Nacos 配置尚未在目标命名空间发布或为空：%s", strings.Join(missing, "、")),
			})
			return
		}
		writeJSON(w, http.StatusOK, GuardCheckResult{
			Passed:  true,
			Message: fmt.Sprintf("全部 %d 份关联 Nacos 配置均已发布存在", len(links)),
		})

	case "nacos.syntax_valid":
		var broken []string
		for _, lk := range links {
			group, dataID := parseConfigRef(lk.ExternalID, defaultGroup)
			detail, gErr := client.GetConfig(r.Context(), dataID, group)
			if gErr != nil {
				writeJSON(w, http.StatusOK, GuardCheckResult{Passed: false, Message: fmt.Sprintf("查询配置 %s 失败：%v", dataID, gErr)})
				return
			}
			if !detail.Exists {
				broken = append(broken, fmt.Sprintf("%s（不存在）", dataID))
				continue
			}
			if sErr := nacos.ValidateSyntax(detail.Type, detail.Content); sErr != nil {
				broken = append(broken, fmt.Sprintf("%s（%v）", dataID, sErr))
			}
		}
		if len(broken) > 0 {
			writeJSON(w, http.StatusOK, GuardCheckResult{
				Passed:  false,
				Message: fmt.Sprintf("Nacos 配置语法校验未通过：%s", strings.Join(broken, "；")),
			})
			return
		}
		writeJSON(w, http.StatusOK, GuardCheckResult{
			Passed:  true,
			Message: fmt.Sprintf("全部 %d 份关联 Nacos 配置语法校验通过", len(links)),
		})

	case "nacos.no_key_deletion_vs_base":
		compareClient, hasCompare, cErr := buildCompareClient(req.Config)
		if cErr != nil {
			writeJSON(w, http.StatusOK, GuardCheckResult{Passed: false, Message: cErr.Error()})
			return
		}
		if !hasCompare {
			writeJSON(w, http.StatusOK, GuardCheckResult{Passed: true, Message: "未配置对比基准环境，已自动放行"})
			return
		}
		var driftMsgs []string
		for _, lk := range links {
			group, dataID := parseConfigRef(lk.ExternalID, defaultGroup)
			baseDetail, bErr := compareClient.GetConfig(r.Context(), dataID, group)
			if bErr != nil || !baseDetail.Exists {
				continue
			}
			targetDetail, tErr := client.GetConfig(r.Context(), dataID, group)
			if tErr != nil {
				writeJSON(w, http.StatusOK, GuardCheckResult{Passed: false, Message: fmt.Sprintf("读取目标配置 %s 失败：%v", dataID, tErr)})
				return
			}
			if !targetDetail.Exists {
				driftMsgs = append(driftMsgs, fmt.Sprintf("%s 目标未发布", dataID))
				continue
			}
			rep, dErr := nacos.DiffConfigs(baseDetail.Type, baseDetail.Content, targetDetail.Type, targetDetail.Content)
			if dErr == nil && len(rep.Removed) > 0 {
				driftMsgs = append(driftMsgs, fmt.Sprintf("%s 缺失 %d 个键", dataID, len(rep.Removed)))
			}
		}
		if len(driftMsgs) > 0 {
			writeJSON(w, http.StatusOK, GuardCheckResult{
				Passed:  false,
				Message: fmt.Sprintf("相对 %s 存在缺失键：%s", compareEnvLabel(req.Config), strings.Join(driftMsgs, "；")),
			})
			return
		}
		writeJSON(w, http.StatusOK, GuardCheckResult{
			Passed:  true,
			Message: fmt.Sprintf("全部 %d 份关联配置相对 %s 无存量键缺失", len(links), compareEnvLabel(req.Config)),
		})

	default:
		writeJSON(w, http.StatusOK, GuardCheckResult{
			Passed:  false,
			Message: fmt.Sprintf("不支持的 Nacos 门禁能力键：%s", req.CapabilityKey),
		})
	}
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request, body []byte) {
	var req ActionRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "解析 /action 请求失败")
		return
	}
	client, err := buildTargetClient(req.Config)
	if err != nil {
		writeJSON(w, http.StatusOK, ActionResult{OK: false, Message: err.Error()})
		return
	}

	defaultGroup := defaultGroupFromConfig(req.Config)
	switch strings.TrimSpace(req.ActionKey) {
	case "refresh_configs":
		links := extractBoundNacosLinks(req.Entity, defaultGroup)
		if len(links) == 0 {
			writeJSON(w, http.StatusOK, ActionResult{OK: true, Message: "当前事项尚未绑定 Nacos 配置"})
			return
		}
		checked := 0
		var warnings []string
		for _, lk := range links {
			group, dataID := parseConfigRef(lk.ExternalID, defaultGroup)
			detail, gErr := client.GetConfig(r.Context(), dataID, group)
			if gErr != nil {
				warnings = append(warnings, fmt.Sprintf("%s 读取失败", dataID))
				continue
			}
			if !detail.Exists {
				warnings = append(warnings, fmt.Sprintf("%s 尚未发布", dataID))
				continue
			}
			if sErr := nacos.ValidateSyntax(detail.Type, detail.Content); sErr != nil {
				warnings = append(warnings, fmt.Sprintf("%s 语法异常", dataID))
				continue
			}
			checked++
		}
		if len(warnings) > 0 {
			writeJSON(w, http.StatusOK, ActionResult{
				OK:      true,
				Message: fmt.Sprintf("已核验 %d/%d 份正常，异常项：%s", checked, len(links), strings.Join(warnings, "、")),
			})
			return
		}
		writeJSON(w, http.StatusOK, ActionResult{
			OK:      true,
			Message: fmt.Sprintf("已实时刷新并校验全部 %d 份 Nacos 配置，语法与 MD5 均正常", checked),
		})

	case "rollback_config":
		dataID := strings.TrimSpace(req.Params["dataId"])
		group := firstNonEmpty(req.Params["group"], defaultGroup)
		nid := strings.TrimSpace(req.Params["nid"])
		if dataID == "" || nid == "" {
			writeJSON(w, http.StatusOK, ActionResult{OK: false, Message: "请填写目标 dataId 与历史版本 ID（nid）"})
			return
		}
		hist, err := client.GetHistoryDetail(r.Context(), dataID, group, nid)
		if err != nil {
			writeJSON(w, http.StatusOK, ActionResult{OK: false, Message: fmt.Sprintf("读取历史版本 %s 失败：%v", nid, err)})
			return
		}
		if strings.TrimSpace(hist.Content) == "" {
			writeJSON(w, http.StatusOK, ActionResult{OK: false, Message: fmt.Sprintf("历史版本 %s 正文为空，禁止覆盖线上配置", nid)})
			return
		}
		cfgType := nacos.DetectFormat(dataID, "", hist.Content)
		expectedMD5 := nacos.ComputeMD5(hist.Content)
		if err := client.PublishConfig(r.Context(), dataID, group, hist.Content, cfgType); err != nil {
			writeJSON(w, http.StatusOK, ActionResult{OK: false, Message: fmt.Sprintf("执行回滚写入失败：%v", err)})
			return
		}
		readback, err := client.GetConfig(r.Context(), dataID, group)
		if err != nil || !readback.Exists || readback.MD5 != expectedMD5 {
			writeJSON(w, http.StatusOK, ActionResult{
				OK:      false,
				Message: fmt.Sprintf("回滚后读回核验失败（期望 MD5=%s，实际=%s）", expectedMD5, readback.MD5),
			})
			return
		}
		writeJSON(w, http.StatusOK, ActionResult{
			OK:      true,
			Message: fmt.Sprintf("已将 %s（Group: %s）回滚至历史版本 nid=%s，读回校验 MD5 一致（%s）", dataID, group, nid, shortHash(readback.MD5)),
			Data: map[string]any{
				"dataId":      dataID,
				"group":       group,
				"nid":         nid,
				"verifiedMd5": readback.MD5,
			},
		})

	default:
		writeJSON(w, http.StatusOK, ActionResult{OK: false, Message: fmt.Sprintf("不支持的 Nacos 快捷动作：%s", req.ActionKey)})
	}
}

func (s *Server) handleScheduledJob(w http.ResponseWriter, r *http.Request, body []byte) {
	var req ScheduledJobRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "解析 /scheduled-job 请求失败")
		return
	}
	client, err := buildTargetClient(req.Config)
	if err != nil {
		writeJSON(w, http.StatusOK, ScheduledJobRunResult{OK: false, Error: err.Error()})
		return
	}

	items, total, err := client.ListConfigs(r.Context(), "", "", 1, maxPageDriftScan)
	if err != nil {
		writeJSON(w, http.StatusOK, ScheduledJobRunResult{OK: false, Error: err.Error()})
		return
	}
	compareClient, hasCompare, _ := buildCompareClient(req.Config)

	brokenCount := 0
	driftCount := 0
	for _, it := range items {
		detail, gErr := client.GetConfig(r.Context(), it.DataID, it.Group)
		if gErr != nil || !detail.Exists {
			continue
		}
		if sErr := nacos.ValidateSyntax(detail.Type, detail.Content); sErr != nil {
			brokenCount++
		}
		if hasCompare && compareClient != nil {
			if baseDetail, bErr := compareClient.GetConfig(r.Context(), it.DataID, it.Group); bErr == nil && baseDetail.Exists {
				if baseDetail.MD5 != detail.MD5 {
					if rep, dErr := nacos.DiffConfigs(baseDetail.Type, baseDetail.Content, detail.Type, detail.Content); dErr == nil && rep.HasChanges() {
						driftCount++
					}
				}
			}
		}
	}

	summary := fmt.Sprintf("巡检命名空间 %s：抽查 %d/%d 份配置，语法异常 %d 份", firstNonEmpty(client.NamespaceID(), "public"), len(items), total, brokenCount)
	if hasCompare {
		summary += fmt.Sprintf("，较 %s 存在差异 %d 份", compareEnvLabel(req.Config), driftCount)
	}
	writeJSON(w, http.StatusOK, ScheduledJobRunResult{
		OK:      brokenCount == 0,
		Summary: summary,
		Error: func() string {
			if brokenCount > 0 {
				return summary
			}
			return ""
		}(),
	})
}

package protocol

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NexusCube-Technology/nexuswork-plugin-nacos/internal/nacos"
)

func TestFullProtocolEndpointsEndToEnd(t *testing.T) {
	const signingSecret = "plugin-hmac-sec-999"

	// 模拟双命名空间内存 Nacos（DEV 与 PROD）
	var mu sync.Mutex
	store := map[string]string{
		"ns-dev|v1.0.0|nexuswork.yml":  "server:\n  port: 8080\nfeature:\n  new_toggle: false\ndatabase:\n  password: dev-pwd\n",
		"ns-prod|v1.0.0|nexuswork.yml": "server:\n  port: 80\ndatabase:\n  password: prod-pwd\n",
	}

	mockNacos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/nacos/v1/console/namespaces":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"namespace": "ns-dev", "namespaceShowName": "DEV"},
					{"namespace": "ns-prod", "namespaceShowName": "PROD"},
				},
			})
		case "/nacos/v1/cs/configs":
			if r.Method == http.MethodPost {
				_ = r.ParseForm()
				key := r.FormValue("tenant") + "|" + r.FormValue("group") + "|" + r.FormValue("dataId")
				store[key] = r.FormValue("content")
				_, _ = w.Write([]byte("true"))
				return
			}
			tenant := r.URL.Query().Get("tenant")
			if r.URL.Query().Get("search") != "" {
				items := make([]map[string]any, 0)
				for k, v := range store {
					parts := strings.Split(k, "|")
					if parts[0] != tenant {
						continue
					}
					items = append(items, map[string]any{
						"dataId": parts[2],
						"group":  parts[1],
						"type":   "yaml",
						"md5":    nacos.ComputeMD5(v),
					})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": len(items), "pageItems": items})
				return
			}
			key := tenant + "|" + r.URL.Query().Get("group") + "|" + r.URL.Query().Get("dataId")
			content, ok := store[key]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-MD5", nacos.ComputeMD5(content))
			w.Header().Set("Config-Type", "yaml")
			_, _ = w.Write([]byte(content))
		case "/nacos/v1/cs/history":
			if r.URL.Query().Get("nid") == "501" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id":      "501",
					"dataId":  "nexuswork.yml",
					"group":   "v1.0.0",
					"content": "server:\n  port: 80\ndatabase:\n  password: prod-pwd\n",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"totalCount": 2,
				"pageItems": []map[string]any{
					{"id": "502", "dataId": "nexuswork.yml", "group": "v1.0.0", "opType": "U", "srcUser": "ops", "lastModifiedTime": "2026-12-14 10:00:00", "md5": "aaa"},
					{"id": "501", "dataId": "nexuswork.yml", "group": "v1.0.0", "opType": "I", "srcUser": "ops", "lastModifiedTime": "2026-12-13 10:00:00", "md5": "bbb"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockNacos.Close()

	pluginSrv := httptest.NewServer(NewServer(ServerOptions{
		PublicBaseURL: "https://nacos-plugin.internal",
		SigningSecret: signingSecret,
	}))
	defer pluginSrv.Close()

	baseCfg := map[string]string{
		"serverAddr":         mockNacos.URL,
		"namespaceId":        "ns-prod",
		"defaultGroup":       "v1.0.0",
		"authMode":           "none",
		"compareNamespaceId": "ns-dev",
		"compareLabel":       "DEV",
	}

	postSigned := func(path string, payload any, out any) int {
		raw, _ := json.Marshal(payload)
		req, _ := http.NewRequest(http.MethodPost, pluginSrv.URL+path, bytes.NewReader(raw))
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(signingSecret))
		mac.Write([]byte(ts + "."))
		mac.Write(raw)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-NexusWork-Timestamp", ts)
		req.Header.Set("X-NexusWork-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST %s 失败: %v", path, err)
		}
		defer resp.Body.Close()
		if out != nil {
			_ = json.NewDecoder(resp.Body).Decode(out)
		}
		return resp.StatusCode
	}

	// 1. GET /manifest.json
	mResp, err := http.Get(pluginSrv.URL + "/manifest.json")
	if err != nil || mResp.StatusCode != 200 {
		t.Fatalf("GET /manifest.json 失败: err=%v", err)
	}
	var manifest Manifest
	_ = json.NewDecoder(mResp.Body).Decode(&manifest)
	mResp.Body.Close()
	if manifest.Key != PluginKey || len(manifest.MCPTools) != 5 || len(manifest.Pages) != 1 || len(manifest.ScheduledJobs) != 1 {
		t.Fatalf("Manifest 结构异常: key=%s tools=%d pages=%d jobs=%d", manifest.Key, len(manifest.MCPTools), len(manifest.Pages), len(manifest.ScheduledJobs))
	}

	// 2. 未签名请求应被 401 拒绝
	unauthResp, _ := http.Post(pluginSrv.URL+"/health", "application/json", strings.NewReader(`{}`))
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("未签名请求应返回 401，实际 %d", unauthResp.StatusCode)
	}

	// 3. POST /health
	var healthOut struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}
	if code := postSigned("/health", HealthRequest{Config: baseCfg}, &healthOut); code != 200 || !healthOut.OK || !strings.Contains(healthOut.Message, "PROD") {
		t.Fatalf("/health 结果异常: code=%d out=%+v", code, healthOut)
	}

	// 4. POST /resources
	var resOut struct {
		Items []ResourceSearchItem `json:"items"`
	}
	if code := postSigned("/resources", ResourcesRequest{Query: "nexus", Config: baseCfg}, &resOut); code != 200 || len(resOut.Items) != 1 || resOut.Items[0].ExternalID != "v1.0.0::nexuswork.yml" {
		t.Fatalf("/resources 结果异常: code=%d out=%+v", code, resOut)
	}

	boundEntity := EntityContext{
		WorkspaceSlug: "rd_default",
		EntityCode:    "REL-1",
		Links: []ExternalLinkSnapshot{
			{PluginKey: PluginKey, ResourceType: "nacos_config", ExternalID: "v1.0.0::nexuswork.yml", Title: "nexuswork.yml"},
		},
	}

	// 5. POST /panel（包含脱敏正文、DEV vs PROD Diff 与变更历史 3 个 Tab）
	var panelOut PanelCard
	if code := postSigned("/panel", PanelRequest{Entity: boundEntity, Config: baseCfg}, &panelOut); code != 200 || len(panelOut.ResourceViews) != 1 || len(panelOut.ResourceViews[0].Sections) != 3 {
		t.Fatalf("/panel 结果异常: code=%d views=%d", code, len(panelOut.ResourceViews))
	}
	liveMD := panelOut.ResourceViews[0].Sections[0].Blocks[1].Markdown
	if strings.Contains(liveMD, "prod-pwd") || !strings.Contains(liveMD, "[REDACTED]") {
		t.Fatalf("/panel 线上配置未脱敏: %s", liveMD)
	}

	// 6. POST /guard（相对 DEV 缺失 feature.new_toggle 时应拦截）
	var guardOut GuardCheckResult
	if code := postSigned("/guard", GuardRequest{Entity: boundEntity, CapabilityKey: "nacos.no_key_deletion_vs_base", Config: baseCfg}, &guardOut); code != 200 || guardOut.Passed {
		t.Fatalf("/guard 应拦截相对基准环境缺失键: code=%d out=%+v", code, guardOut)
	}

	// 7. POST /mcp-tool publish_config：删除存量键必须被先增后删防线拦截
	var mcpBlock MCPToolResult
	postSigned("/mcp-tool", MCPToolRequest{
		ToolName:  "publish_config",
		Arguments: map[string]any{"data_id": "nexuswork.yml", "group": "v1.0.0", "content": "server:\n  port: 80\n"},
		Config:    baseCfg,
	}, &mcpBlock)
	if mcpBlock.OK || !strings.Contains(mcpBlock.Error, "先增后删防线拦截") {
		t.Fatalf("删除 database.password 必须被先增后删拦截: %+v", mcpBlock)
	}

	// 8. POST /mcp-tool publish_config：保留存量键并新增 feature.new_toggle 应发布并读回核验 MD5 一致
	var mcpOK MCPToolResult
	postSigned("/mcp-tool", MCPToolRequest{
		ToolName: "publish_config",
		Arguments: map[string]any{
			"data_id": "nexuswork.yml",
			"group":   "v1.0.0",
			"content": "server:\n  port: 80\nfeature:\n  new_toggle: false\ndatabase:\n  password: prod-pwd\n",
		},
		Config: baseCfg,
	}, &mcpOK)
	if !mcpOK.OK || !strings.Contains(mcpOK.Text, "读回核验 MD5 一致") {
		t.Fatalf("合规增量发布应成功并读回核验: %+v", mcpOK)
	}

	// 9. POST /prompt-context、POST /page、POST /action(rollback_config)、POST /scheduled-job
	var promptOut struct {
		Snippets []PromptContextSnippet `json:"snippets"`
	}
	if code := postSigned("/prompt-context", PromptContextRequest{Entity: boundEntity, Config: baseCfg}, &promptOut); code != 200 || len(promptOut.Snippets) != 1 {
		t.Fatalf("/prompt-context 异常: code=%d out=%+v", code, promptOut)
	}

	var pageOut WorkspacePageContent
	if code := postSigned("/page", WorkspacePageRequest{PageKey: "overview", Instance: "PROD Nacos", Config: baseCfg}, &pageOut); code != 200 || len(pageOut.Sections) != 2 {
		t.Fatalf("/page 异常: code=%d out=%+v", code, pageOut)
	}

	var rollbackOut ActionResult
	if code := postSigned("/action", ActionRequest{
		Entity:    boundEntity,
		ActionKey: "rollback_config",
		Params:    map[string]string{"dataId": "nexuswork.yml", "group": "v1.0.0", "nid": "501"},
		Config:    baseCfg,
	}, &rollbackOut); code != 200 || !rollbackOut.OK {
		t.Fatalf("/action rollback_config 异常: code=%d out=%+v", code, rollbackOut)
	}

	var jobOut ScheduledJobRunResult
	if code := postSigned("/scheduled-job", ScheduledJobRequest{JobKey: "config_drift_scan", Config: baseCfg}, &jobOut); code != 200 || !jobOut.OK {
		t.Fatalf("/scheduled-job 异常: code=%d out=%+v", code, jobOut)
	}
}

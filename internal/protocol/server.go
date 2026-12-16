package protocol

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/NexusCube-Technology/nexuswork-plugin-nacos/internal/nacos"
)

const maxInboundBodyBytes = 4 * 1024 * 1024

// ServerOptions 远程 HTTP 插件服务配置
type ServerOptions struct {
	PublicBaseURL string // 对外暴露给 NexusWork 的根地址（写入 /manifest.json 的 endpointUrl）
	SigningSecret string // 可选全局 HMAC-SHA256 签名密钥（若配置则强制校验所有 POST 请求签名）
}

// Server 实现 NexusWork HTTP Plugin Protocol v1 的全部切面路由
type Server struct {
	opts ServerOptions
	mux  *http.ServeMux
}

// NewServer 创建并挂载全部协议端点
func NewServer(opts ServerOptions) *Server {
	s := &Server{
		opts: opts,
		mux:  http.NewServeMux(),
	}
	s.mux.HandleFunc("GET /manifest.json", s.handleManifest)
	s.mux.HandleFunc("GET /health", s.handleLiveness)
	s.mux.HandleFunc("GET /healthz", s.handleLiveness)
	s.mux.HandleFunc("POST /health", s.wrapSigned(s.handleHealth))
	s.mux.HandleFunc("POST /resources", s.wrapSigned(s.handleResources))
	s.mux.HandleFunc("POST /panel", s.wrapSigned(s.handlePanel))
	s.mux.HandleFunc("POST /action", s.wrapSigned(s.handleAction))
	s.mux.HandleFunc("POST /guard", s.wrapSigned(s.handleGuard))
	s.mux.HandleFunc("POST /prompt-context", s.wrapSigned(s.handlePromptContext))
	s.mux.HandleFunc("POST /mcp-tool", s.wrapSigned(s.handleMCPTool))
	s.mux.HandleFunc("POST /page", s.wrapSigned(s.handleWorkspacePage))
	s.mux.HandleFunc("POST /scheduled-job", s.wrapSigned(s.handleScheduledJob))
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleLiveness(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "plugin": PluginKey, "version": PluginVersion})
}

func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	ep := strings.TrimRight(strings.TrimSpace(s.opts.PublicBaseURL), "/")
	if ep == "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		if r.Host != "" {
			ep = scheme + "://" + r.Host
		}
	}
	writeJSON(w, http.StatusOK, BuildManifest(ep))
}

func (s *Server) wrapSigned(next func(http.ResponseWriter, *http.Request, []byte)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxInboundBodyBytes))
		if err != nil {
			writeError(w, http.StatusBadRequest, "读取请求体失败")
			return
		}
		if sec := strings.TrimSpace(s.opts.SigningSecret); sec != "" {
			if err := verifyHMACSignature(sec, r.Header.Get("X-NexusWork-Timestamp"), body, r.Header.Get("X-NexusWork-Signature")); err != nil {
				writeError(w, http.StatusUnauthorized, err.Error())
				return
			}
		}
		next(w, r, body)
	}
}

func verifyHMACSignature(secret, tsHeader string, rawBody []byte, sigHeader string) error {
	ts, err := strconv.ParseInt(strings.TrimSpace(tsHeader), 10, 64)
	if err != nil {
		return fmt.Errorf("缺少或非法的 X-NexusWork-Timestamp 请求头")
	}
	if math.Abs(float64(time.Now().Unix()-ts)) > 300 {
		return fmt.Errorf("请求时间戳已过期（超过 300 秒）")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(tsHeader + "."))
	mac.Write(rawBody)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(strings.TrimSpace(sigHeader))) {
		return fmt.Errorf("X-NexusWork-Signature 签名校验失败")
	}
	return nil
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request, body []byte) {
	var req HealthRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "解析 /health 请求失败")
		return
	}
	client, err := buildTargetClient(req.Config)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	info, err := client.HealthCheck(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	msg := fmt.Sprintf("Nacos 连通正常（命名空间：%s，共 %d 份配置）", info.NamespaceName, info.ConfigCount)

	// 若配置了对比基准环境，一并探测基准连通性以便管理员及时发现配置错误
	if baseClient, hasCompare, cErr := buildCompareClient(req.Config); cErr != nil {
		msg += fmt.Sprintf("；对比基准配置异常：%v", cErr)
	} else if hasCompare {
		if bInfo, bErr := baseClient.HealthCheck(r.Context()); bErr != nil {
			msg += fmt.Sprintf("；对比基准连通失败：%v", bErr)
		} else {
			msg += fmt.Sprintf("；对比基准 %s 连通正常（%d 份配置）", compareEnvLabel(req.Config), bInfo.ConfigCount)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

func (s *Server) handleResources(w http.ResponseWriter, r *http.Request, body []byte) {
	var req ResourcesRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "解析 /resources 请求失败")
		return
	}
	client, err := buildTargetClient(req.Config)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	list, _, err := client.ListConfigs(r.Context(), req.Query, "", 1, 50)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	items := make([]ResourceSearchItem, 0, len(list))
	for _, cfg := range list {
		extID := encodeConfigRef(cfg.Group, cfg.DataID)
		shortMD5 := shortHash(cfg.MD5)
		subtitle := fmt.Sprintf("Group: %s · 格式: %s", cfg.Group, firstNonEmpty(cfg.Type, nacos.DetectFormat(cfg.DataID, cfg.Type, cfg.Content)))
		if shortMD5 != "" {
			subtitle += " · MD5: " + shortMD5
		}
		items = append(items, ResourceSearchItem{
			ResourceType: "nacos_config",
			ExternalID:   extID,
			Title:        cfg.DataID,
			Subtitle:     subtitle,
			Metadata: map[string]string{
				"dataId":      cfg.DataID,
				"group":       cfg.Group,
				"namespaceId": client.NamespaceID(),
			},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ---------- 配置解析与辅助函数 ----------

func buildTargetClient(cfg map[string]string) (*nacos.Client, error) {
	return nacos.NewClient(nacos.ClientOptions{
		ServerAddr:  cfg["serverAddr"],
		NamespaceID: cfg["namespaceId"],
		AuthMode:    cfg["authMode"],
		Username:    cfg["username"],
		Password:    cfg["password"],
		BearerToken: cfg["bearerToken"],
		AccessKey:   cfg["accessKey"],
		SecretKey:   cfg["secretKey"],
		Timeout:     8 * time.Second,
	})
}

func buildCompareClient(cfg map[string]string) (*nacos.Client, bool, error) {
	cmpAddr := strings.TrimSpace(cfg["compareServerAddr"])
	cmpNS := strings.TrimSpace(cfg["compareNamespaceId"])
	if cmpAddr == "" && cmpNS == "" {
		return nil, false, nil
	}
	if cmpAddr == "" {
		cmpAddr = strings.TrimSpace(cfg["serverAddr"])
	}
	if cmpAddr == strings.TrimSpace(cfg["serverAddr"]) && cmpNS == strings.TrimSpace(cfg["namespaceId"]) {
		return nil, false, nil
	}
	c, err := nacos.NewClient(nacos.ClientOptions{
		ServerAddr:  cmpAddr,
		NamespaceID: cmpNS,
		AuthMode:    cfg["authMode"],
		Username:    cfg["username"],
		Password:    cfg["password"],
		BearerToken: cfg["bearerToken"],
		AccessKey:   cfg["accessKey"],
		SecretKey:   cfg["secretKey"],
		Timeout:     8 * time.Second,
	})
	return c, true, err
}

func defaultGroupFromConfig(cfg map[string]string) string {
	if g := strings.TrimSpace(cfg["defaultGroup"]); g != "" {
		return g
	}
	return "DEFAULT_GROUP"
}

func compareEnvLabel(cfg map[string]string) string {
	if lbl := strings.TrimSpace(cfg["compareLabel"]); lbl != "" {
		return lbl
	}
	return "基准环境(DEV)"
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes", "on":
		return true
	default:
		return false
	}
}

func encodeConfigRef(group, dataID string) string {
	g := strings.TrimSpace(group)
	if g == "" {
		g = "DEFAULT_GROUP"
	}
	return g + "::" + strings.TrimSpace(dataID)
}

func parseConfigRef(externalID, fallbackGroup string) (group string, dataID string) {
	raw := strings.TrimSpace(externalID)
	if idx := strings.Index(raw, "::"); idx > 0 {
		return strings.TrimSpace(raw[:idx]), strings.TrimSpace(raw[idx+2:])
	}
	if fallbackGroup == "" {
		fallbackGroup = "DEFAULT_GROUP"
	}
	return fallbackGroup, raw
}

func extractBoundNacosLinks(ent EntityContext, fallbackGroup string) []ExternalLinkSnapshot {
	all := make([]ExternalLinkSnapshot, 0, len(ent.Links)+len(ent.DirectLinks)+len(ent.InheritedLinks))
	all = append(all, ent.DirectLinks...)
	all = append(all, ent.InheritedLinks...)
	all = append(all, ent.Links...)

	out := make([]ExternalLinkSnapshot, 0, len(all))
	seen := make(map[string]struct{})
	for _, lk := range all {
		if lk.PluginKey != "" && lk.PluginKey != PluginKey && lk.ResourceType != "nacos_config" {
			continue
		}
		metaGroup := lk.Metadata["group"]
		if metaGroup == "" && lk.Meta != nil {
			if g, ok := lk.Meta["group"].(string); ok {
				metaGroup = g
			}
		}
		g, d := parseConfigRef(lk.ExternalID, firstNonEmpty(metaGroup, fallbackGroup))
		if d == "" {
			continue
		}
		key := encodeConfigRef(g, d)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		lk.ExternalID = key
		if lk.Title == "" {
			lk.Title = d
		}
		out = append(out, lk)
	}
	return out
}

func shortHash(h string) string {
	s := strings.TrimSpace(h)
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

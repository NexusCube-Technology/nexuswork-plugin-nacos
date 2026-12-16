package nacos

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	AuthModeNone             = "none"
	AuthModeUsernamePassword = "username_password"
	AuthModeBearerToken      = "bearer_token"
	AuthModeAliyunMSEAKSK    = "aliyun_mse_aksk"

	maxResponseBytes = 4 * 1024 * 1024
)

// ClientOptions Nacos 客户端连接参数（兼容开源 Nacos 1.x/2.x 与阿里云 MSE Nacos）
type ClientOptions struct {
	ServerAddr  string
	NamespaceID string
	AuthMode    string // none | username_password | bearer_token | aliyun_mse_aksk
	Username    string
	Password    string
	BearerToken string
	AccessKey   string
	SecretKey   string
	Timeout     time.Duration
}

// ConfigSummary Nacos 列表项摘要
type ConfigSummary struct {
	ID      string `json:"id"`
	DataID  string `json:"dataId"`
	Group   string `json:"group"`
	Tenant  string `json:"tenant"`
	AppName string `json:"appName"`
	Type    string `json:"type"`
	MD5     string `json:"md5"`
	Content string `json:"content"`
}

// ConfigDetail 单份配置完整详情
type ConfigDetail struct {
	DataID  string
	Group   string
	Tenant  string
	Type    string
	MD5     string
	Content string
	Exists  bool
}

// HistoryItem Nacos 配置历史变更条目
type HistoryItem struct {
	ID               string `json:"id"`
	DataID           string `json:"dataId"`
	Group            string `json:"group"`
	Tenant           string `json:"tenant"`
	MD5              string `json:"md5"`
	OpType           string `json:"opType"`
	SrcUser          string `json:"srcUser"`
	SrcIP            string `json:"srcIp"`
	CreatedTime      string `json:"createdTime"`
	LastModifiedTime string `json:"lastModifiedTime"`
	Content          string `json:"content,omitempty"`
}

// HealthInfo Nacos 连通探活摘要
type HealthInfo struct {
	ServerBaseURL string
	NamespaceID   string
	NamespaceName string
	ConfigCount   int
}

type cachedToken struct {
	value     string
	expiresAt time.Time
}

var (
	tokenCacheMu sync.RWMutex
	tokenCache   = make(map[string]cachedToken)
)

// Client 面向 Nacos OpenAPI v1 的轻量通用 HTTP 客户端
type Client struct {
	opts       ClientOptions
	baseURL    string
	httpClient *http.Client
}

// NormalizeServerURL 统一规范化 Nacos 服务根地址，确保以 /nacos 结尾且不重复叠加
func NormalizeServerURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("Nacos 服务地址（serverAddr）不能为空")
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("无效的 Nacos 服务地址：%q", raw)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path == "" {
		u.Path = "/nacos"
	} else if !strings.HasSuffix(u.Path, "/nacos") {
		u.Path += "/nacos"
	}
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

// NewClient 基于连接参数创建 Nacos 客户端
func NewClient(opts ClientOptions) (*Client, error) {
	base, err := NormalizeServerURL(opts.ServerAddr)
	if err != nil {
		return nil, err
	}
	mode := strings.ToLower(strings.TrimSpace(opts.AuthMode))
	if mode == "" {
		mode = AuthModeNone
	}
	switch mode {
	case AuthModeNone, AuthModeUsernamePassword, AuthModeBearerToken, AuthModeAliyunMSEAKSK:
	default:
		return nil, fmt.Errorf("不支持的 Nacos 鉴权模式：%q", opts.AuthMode)
	}
	opts.AuthMode = mode
	opts.NamespaceID = strings.TrimSpace(opts.NamespaceID)
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	return &Client{
		opts:       opts,
		baseURL:    base,
		httpClient: &http.Client{Timeout: timeout},
	}, nil
}

// BaseURL 返回规范化后的 Nacos 服务根地址
func (c *Client) BaseURL() string {
	return c.baseURL
}

// NamespaceID 返回目标命名空间 ID（空表示 public）
func (c *Client) NamespaceID() string {
	return c.opts.NamespaceID
}

// HealthCheck 校验 Nacos 连通性、鉴权可用性并统计目标命名空间配置数
func (c *Client) HealthCheck(ctx context.Context) (*HealthInfo, error) {
	page, total, err := c.ListConfigs(ctx, "", "", 1, 1)
	if err != nil {
		return nil, err
	}
	_ = page
	info := &HealthInfo{
		ServerBaseURL: c.baseURL,
		NamespaceID:   c.opts.NamespaceID,
		NamespaceName: c.opts.NamespaceID,
		ConfigCount:   total,
	}
	if info.NamespaceName == "" {
		info.NamespaceName = "public"
	}
	// 尝试读取命名空间展示名称（部分托管 MSE 或低权限账号可能未开放 console 接口，失败静默降级）
	if nsName, err := c.lookupNamespaceName(ctx); err == nil && nsName != "" {
		info.NamespaceName = nsName
	}
	return info, nil
}

func (c *Client) lookupNamespaceName(ctx context.Context) (string, error) {
	body, _, err := c.doRequest(ctx, http.MethodGet, "/v1/console/namespaces", nil, nil, "")
	if err != nil {
		return "", err
	}
	var resp struct {
		Data []struct {
			Namespace         string `json:"namespace"`
			NamespaceShowName string `json:"namespaceShowName"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", err
	}
	for _, item := range resp.Data {
		if item.Namespace == c.opts.NamespaceID {
			return strings.TrimSpace(item.NamespaceShowName), nil
		}
	}
	return "", nil
}

// ListConfigs 列出或按关键词模糊检索目标命名空间下的配置分页列表
func (c *Client) ListConfigs(
	ctx context.Context,
	dataIDPattern string,
	groupPattern string,
	pageNo int,
	pageSize int,
) ([]ConfigSummary, int, error) {
	if pageNo <= 0 {
		pageNo = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 50
	}
	q := url.Values{}
	q.Set("pageNo", strconv.Itoa(pageNo))
	q.Set("pageSize", strconv.Itoa(pageSize))
	if c.opts.NamespaceID != "" {
		q.Set("tenant", c.opts.NamespaceID)
	}

	dPat := strings.TrimSpace(dataIDPattern)
	gPat := strings.TrimSpace(groupPattern)
	if dPat != "" || gPat != "" {
		q.Set("search", "blur")
		if dPat != "" {
			q.Set("dataId", wrapBlurPattern(dPat))
		} else {
			q.Set("dataId", "")
		}
		if gPat != "" {
			q.Set("group", wrapBlurPattern(gPat))
		} else {
			q.Set("group", "")
		}
	} else {
		q.Set("search", "accurate")
		q.Set("dataId", "")
		q.Set("group", "")
	}

	body, _, err := c.doRequest(ctx, http.MethodGet, "/v1/cs/configs", q, nil, gPat)
	if err != nil {
		return nil, 0, err
	}
	var resp struct {
		TotalCount int             `json:"totalCount"`
		PageItems  []ConfigSummary `json:"pageItems"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, 0, fmt.Errorf("解析 Nacos 配置列表响应失败：%w", err)
	}
	for i := range resp.PageItems {
		if resp.PageItems[i].MD5 == "" && resp.PageItems[i].Content != "" {
			resp.PageItems[i].MD5 = ComputeMD5(resp.PageItems[i].Content)
		}
	}
	return resp.PageItems, resp.TotalCount, nil
}

// GetConfig 读取指定 dataId + group 的完整配置正文与 MD5（不存在时 Exists=false 且不返回错误）
func (c *Client) GetConfig(ctx context.Context, dataID, group string) (*ConfigDetail, error) {
	dataID = strings.TrimSpace(dataID)
	group = strings.TrimSpace(group)
	if dataID == "" {
		return nil, fmt.Errorf("dataId 不能为空")
	}
	if group == "" {
		group = "DEFAULT_GROUP"
	}

	q := url.Values{}
	q.Set("dataId", dataID)
	q.Set("group", group)
	if c.opts.NamespaceID != "" {
		q.Set("tenant", c.opts.NamespaceID)
	}

	body, headers, err := c.doRequestAllow404(ctx, http.MethodGet, "/v1/cs/configs", q, nil, group)
	if err != nil {
		return nil, err
	}
	if headers == nil {
		return &ConfigDetail{
			DataID: dataID,
			Group:  group,
			Tenant: c.opts.NamespaceID,
			Exists: false,
		}, nil
	}
	content := string(body)
	md5Val := strings.TrimSpace(headers.Get("Content-MD5"))
	if md5Val == "" {
		md5Val = ComputeMD5(content)
	}
	cfgType := DetectFormat(dataID, headers.Get("Config-Type"), content)
	return &ConfigDetail{
		DataID:  dataID,
		Group:   group,
		Tenant:  c.opts.NamespaceID,
		Type:    cfgType,
		MD5:     md5Val,
		Content: content,
		Exists:  true,
	}, nil
}

// PublishConfig 向目标命名空间发布或更新配置
func (c *Client) PublishConfig(ctx context.Context, dataID, group, content, cfgType string) error {
	dataID = strings.TrimSpace(dataID)
	group = strings.TrimSpace(group)
	if dataID == "" {
		return fmt.Errorf("dataId 不能为空")
	}
	if group == "" {
		group = "DEFAULT_GROUP"
	}
	form := url.Values{}
	form.Set("dataId", dataID)
	form.Set("group", group)
	form.Set("content", content)
	if c.opts.NamespaceID != "" {
		form.Set("tenant", c.opts.NamespaceID)
	}
	if t := strings.TrimSpace(cfgType); t != "" {
		form.Set("type", t)
	}

	body, _, err := c.doRequest(ctx, http.MethodPost, "/v1/cs/configs", nil, form, group)
	if err != nil {
		return err
	}
	trimmed := strings.TrimSpace(strings.ToLower(string(body)))
	if trimmed != "true" && !strings.Contains(trimmed, `"data":true`) {
		return fmt.Errorf("Nacos 返回发布未成功：%s", strings.TrimSpace(string(body)))
	}
	return nil
}

// ListHistory 查询指定配置的历史变更列表
func (c *Client) ListHistory(ctx context.Context, dataID, group string, pageNo, pageSize int) ([]HistoryItem, int, error) {
	dataID = strings.TrimSpace(dataID)
	group = strings.TrimSpace(group)
	if group == "" {
		group = "DEFAULT_GROUP"
	}
	if pageNo <= 0 {
		pageNo = 1
	}
	if pageSize <= 0 || pageSize > 50 {
		pageSize = 10
	}
	q := url.Values{}
	q.Set("search", "accurate")
	q.Set("dataId", dataID)
	q.Set("group", group)
	q.Set("pageNo", strconv.Itoa(pageNo))
	q.Set("pageSize", strconv.Itoa(pageSize))
	if c.opts.NamespaceID != "" {
		q.Set("tenant", c.opts.NamespaceID)
	}

	body, _, err := c.doRequest(ctx, http.MethodGet, "/v1/cs/history", q, nil, group)
	if err != nil {
		return nil, 0, err
	}
	var resp struct {
		TotalCount int           `json:"totalCount"`
		PageItems  []HistoryItem `json:"pageItems"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, 0, fmt.Errorf("解析 Nacos 历史记录失败：%w", err)
	}
	return resp.PageItems, resp.TotalCount, nil
}

// GetHistoryDetail 读取指定历史版本（nid）的配置详情，用于回滚前预览与一键恢复
func (c *Client) GetHistoryDetail(ctx context.Context, dataID, group, nid string) (*HistoryItem, error) {
	dataID = strings.TrimSpace(dataID)
	group = strings.TrimSpace(group)
	nid = strings.TrimSpace(nid)
	if dataID == "" || nid == "" {
		return nil, fmt.Errorf("dataId 与历史版本 ID（nid）不能为空")
	}
	if group == "" {
		group = "DEFAULT_GROUP"
	}
	q := url.Values{}
	q.Set("dataId", dataID)
	q.Set("group", group)
	q.Set("nid", nid)
	if c.opts.NamespaceID != "" {
		q.Set("tenant", c.opts.NamespaceID)
	}

	body, _, err := c.doRequest(ctx, http.MethodGet, "/v1/cs/history", q, nil, group)
	if err != nil {
		return nil, err
	}
	var item HistoryItem
	if err := json.Unmarshal(body, &item); err != nil {
		return nil, fmt.Errorf("解析 Nacos 历史版本详情失败：%w", err)
	}
	if item.MD5 == "" && item.Content != "" {
		item.MD5 = ComputeMD5(item.Content)
	}
	return &item, nil
}

func (c *Client) doRequest(
	ctx context.Context,
	method string,
	apiPath string,
	query url.Values,
	form url.Values,
	signGroup string,
) ([]byte, http.Header, error) {
	body, headers, err := c.doRequestInternal(ctx, method, apiPath, query, form, signGroup, false)
	if err != nil {
		return nil, nil, err
	}
	return body, headers, nil
}

func (c *Client) doRequestAllow404(
	ctx context.Context,
	method string,
	apiPath string,
	query url.Values,
	form url.Values,
	signGroup string,
) ([]byte, http.Header, error) {
	return c.doRequestInternal(ctx, method, apiPath, query, form, signGroup, true)
}

func (c *Client) doRequestInternal(
	ctx context.Context,
	method string,
	apiPath string,
	query url.Values,
	form url.Values,
	signGroup string,
	allow404 bool,
) ([]byte, http.Header, error) {
	q := url.Values{}
	for k, vals := range query {
		for _, v := range vals {
			q.Add(k, v)
		}
	}

	var accessToken string
	if c.opts.AuthMode == AuthModeUsernamePassword {
		tok, err := c.getOrRefreshAccessToken(ctx, false)
		if err != nil {
			return nil, nil, err
		}
		accessToken = tok
		q.Set("accessToken", accessToken)
	}

	respBytes, headers, status, err := c.executeHTTP(ctx, method, apiPath, q, form, signGroup, accessToken)
	if err != nil {
		return nil, nil, err
	}

	// 若用户名密码 Token 过期返回 401/403，自动刷新 Token 重试一次
	if c.opts.AuthMode == AuthModeUsernamePassword && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		if tok, rErr := c.getOrRefreshAccessToken(ctx, true); rErr == nil && tok != "" {
			q.Set("accessToken", tok)
			respBytes, headers, status, err = c.executeHTTP(ctx, method, apiPath, q, form, signGroup, tok)
			if err != nil {
				return nil, nil, err
			}
		}
	}

	if allow404 && status == http.StatusNotFound {
		return nil, nil, nil
	}
	if status < 200 || status >= 300 {
		msg := strings.TrimSpace(string(respBytes))
		if len(msg) > 280 {
			msg = msg[:280] + "..."
		}
		return nil, nil, fmt.Errorf("Nacos 接口 %s 返回 HTTP %d：%s", apiPath, status, msg)
	}
	return respBytes, headers, nil
}

func (c *Client) executeHTTP(
	ctx context.Context,
	method string,
	apiPath string,
	query url.Values,
	form url.Values,
	signGroup string,
	accessToken string,
) ([]byte, http.Header, int, error) {
	targetURL := c.baseURL + apiPath
	if encoded := query.Encode(); encoded != "" {
		targetURL += "?" + encoded
	}

	var bodyReader io.Reader
	if form != nil {
		bodyReader = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return nil, nil, 0, err
	}
	req.Header.Set("User-Agent", "NexusWork-Nacos-Plugin/1.0")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	}

	switch c.opts.AuthMode {
	case AuthModeUsernamePassword:
		if accessToken != "" {
			req.Header.Set("accessToken", accessToken)
		}
	case AuthModeBearerToken:
		if tok := strings.TrimSpace(c.opts.BearerToken); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	case AuthModeAliyunMSEAKSK:
		c.signAliyunMSE(req, signGroup)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("请求 Nacos(%s) 失败：%w", apiPath, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, nil, resp.StatusCode, fmt.Errorf("读取 Nacos 响应失败：%w", err)
	}
	return respBytes, resp.Header, resp.StatusCode, nil
}

// signAliyunMSE 实现阿里云 MSE Nacos 标准 Spas HMAC-SHA1 请求签名
func (c *Client) signAliyunMSE(req *http.Request, group string) {
	ak := strings.TrimSpace(c.opts.AccessKey)
	sk := strings.TrimSpace(c.opts.SecretKey)
	if ak == "" || sk == "" {
		return
	}
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	var signStr string
	switch {
	case c.opts.NamespaceID != "" && group != "":
		signStr = c.opts.NamespaceID + "+" + group + "+" + ts
	case c.opts.NamespaceID != "":
		signStr = c.opts.NamespaceID + "+" + ts
	case group != "":
		signStr = group + "+" + ts
	default:
		signStr = ts
	}
	mac := hmac.New(sha1.New, []byte(sk))
	mac.Write([]byte(signStr))
	sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	req.Header.Set("Spas-AccessKey", ak)
	req.Header.Set("Spas-Signature", sig)
	req.Header.Set("timeStamp", ts)
}

func (c *Client) getOrRefreshAccessToken(ctx context.Context, forceRefresh bool) (string, error) {
	user := strings.TrimSpace(c.opts.Username)
	pass := c.opts.Password
	if user == "" || pass == "" {
		return "", fmt.Errorf("已选择 username_password 鉴权模式，但未配置 Nacos 用户名或密码")
	}
	cacheKey := c.baseURL + "|" + user + "|" + ComputeMD5(pass)
	if !forceRefresh {
		tokenCacheMu.RLock()
		hit, ok := tokenCache[cacheKey]
		tokenCacheMu.RUnlock()
		if ok && time.Now().Before(hit.expiresAt) {
			return hit.value, nil
		}
	}

	// 先尝试 Nacos 2.x 推荐端点 /v1/auth/login，再兼容 1.x /v1/auth/users/login
	endpoints := []string{"/v1/auth/login", "/v1/auth/users/login"}
	var lastErr error
	for _, ep := range endpoints {
		form := url.Values{}
		form.Set("username", user)
		form.Set("password", pass)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+ep, strings.NewReader(form.Encode()))
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("Nacos 登录(%s) 失败 HTTP %d: %s", ep, resp.StatusCode, strings.TrimSpace(string(raw)))
			continue
		}
		var loginResp struct {
			AccessToken string `json:"accessToken"`
			TokenTTL    int64  `json:"tokenTtl"`
		}
		if err := json.Unmarshal(raw, &loginResp); err != nil || strings.TrimSpace(loginResp.AccessToken) == "" {
			lastErr = fmt.Errorf("Nacos 登录响应未包含有效 accessToken")
			continue
		}
		ttl := time.Duration(loginResp.TokenTTL) * time.Second
		if ttl <= 60*time.Second {
			ttl = 10 * time.Minute
		} else {
			ttl -= 30 * time.Second
		}
		tokenCacheMu.Lock()
		tokenCache[cacheKey] = cachedToken{
			value:     loginResp.AccessToken,
			expiresAt: time.Now().Add(ttl),
		}
		tokenCacheMu.Unlock()
		return loginResp.AccessToken, nil
	}
	return "", lastErr
}

// ComputeMD5 计算标准小写十六进制 MD5（与 Nacos Content-MD5 算法一致）
func ComputeMD5(content string) string {
	sum := md5.Sum([]byte(content))
	return hex.EncodeToString(sum[:])
}

func wrapBlurPattern(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "*") {
		return s
	}
	return "*" + s + "*"
}

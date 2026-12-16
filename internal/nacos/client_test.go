package nacos

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeServerURL(t *testing.T) {
	cases := map[string]string{
		"http://mse-xxx.mse.aliyuncs.com:8848":       "http://mse-xxx.mse.aliyuncs.com:8848/nacos",
		"http://mse-xxx.mse.aliyuncs.com:8848/nacos": "http://mse-xxx.mse.aliyuncs.com:8848/nacos",
		"https://nacos.internal/nacos/":              "https://nacos.internal/nacos",
		"127.0.0.1:8848":                             "http://127.0.0.1:8848/nacos",
	}
	for in, want := range cases {
		got, err := NormalizeServerURL(in)
		if err != nil || got != want {
			t.Fatalf("NormalizeServerURL(%q) = %q, err=%v; want %q", in, got, err, want)
		}
	}
	if _, err := NormalizeServerURL("   "); err == nil {
		t.Fatal("空地址应返回错误")
	}
}

func TestClientAuthModesAndCRUD(t *testing.T) {
	var (
		gotLogin     bool
		gotBearer    string
		gotSpasAK    string
		gotSpasSig   string
		publishedVal string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b := r.Header.Get("Authorization"); b != "" {
			gotBearer = b
		}
		if ak := r.Header.Get("Spas-AccessKey"); ak != "" {
			gotSpasAK = ak
			gotSpasSig = r.Header.Get("Spas-Signature")
		}
		switch r.URL.Path {
		case "/nacos/v1/auth/login":
			gotLogin = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"accessToken": "tok-abc-123",
				"tokenTtl":    18000,
			})
		case "/nacos/v1/console/namespaces":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"namespace": "ns-dev", "namespaceShowName": "DEV 开发环境"},
				},
			})
		case "/nacos/v1/cs/configs":
			if r.Method == http.MethodPost {
				_ = r.ParseForm()
				publishedVal = r.FormValue("content")
				_, _ = w.Write([]byte("true"))
				return
			}
			if r.URL.Query().Get("search") != "" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"totalCount": 1,
					"pageItems": []map[string]any{
						{"id": "1", "dataId": "nexuswork.yml", "group": "v1.0.0", "type": "yaml", "md5": ComputeMD5("port: 8080\n")},
					},
				})
				return
			}
			if r.URL.Query().Get("dataId") == "missing.yml" {
				http.NotFound(w, r)
				return
			}
			content := "port: 8080\n"
			if publishedVal != "" {
				content = publishedVal
			}
			w.Header().Set("Content-MD5", ComputeMD5(content))
			w.Header().Set("Config-Type", "yaml")
			_, _ = w.Write([]byte(content))
		case "/nacos/v1/cs/history":
			if r.URL.Query().Get("nid") == "101" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id":      "101",
					"dataId":  "nexuswork.yml",
					"group":   "v1.0.0",
					"content": "port: 8080\n",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"totalCount": 1,
				"pageItems": []map[string]any{
					{"id": "101", "dataId": "nexuswork.yml", "group": "v1.0.0", "opType": "U", "srcUser": "admin", "md5": ComputeMD5("port: 8080\n")},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. 无鉴权模式（企业内网默认）
	cNone, err := NewClient(ClientOptions{ServerAddr: srv.URL, NamespaceID: "ns-dev", AuthMode: AuthModeNone})
	if err != nil {
		t.Fatalf("创建无鉴权客户端失败: %v", err)
	}
	info, err := cNone.HealthCheck(context.Background())
	if err != nil || info.NamespaceName != "DEV 开发环境" || info.ConfigCount != 1 {
		t.Fatalf("HealthCheck 异常: info=%+v err=%v", info, err)
	}
	missing, err := cNone.GetConfig(context.Background(), "missing.yml", "v1.0.0")
	if err != nil || missing.Exists {
		t.Fatalf("不存在的配置应返回 Exists=false 且无错误: %+v err=%v", missing, err)
	}

	// 2. 用户名密码模式（登录换取并缓存 Token）
	cUser, err := NewClient(ClientOptions{
		ServerAddr:  srv.URL,
		NamespaceID: "ns-dev",
		AuthMode:    AuthModeUsernamePassword,
		Username:    "nacos",
		Password:    "secret",
	})
	if err != nil {
		t.Fatalf("创建账号密码客户端失败: %v", err)
	}
	if err := cUser.PublishConfig(context.Background(), "nexuswork.yml", "v1.0.0", "port: 9090\n", "yaml"); err != nil {
		t.Fatalf("PublishConfig 失败: %v", err)
	}
	if !gotLogin || publishedVal != "port: 9090\n" {
		t.Fatalf("未触发登录或发布内容不匹配: gotLogin=%v val=%q", gotLogin, publishedVal)
	}

	// 3. Bearer Token 模式
	cBearer, _ := NewClient(ClientOptions{
		ServerAddr:  srv.URL,
		NamespaceID: "ns-dev",
		AuthMode:    AuthModeBearerToken,
		BearerToken: "my-bearer",
	})
	if _, err := cBearer.GetConfig(context.Background(), "nexuswork.yml", "v1.0.0"); err != nil {
		t.Fatalf("Bearer 读取失败: %v", err)
	}
	if gotBearer != "Bearer my-bearer" {
		t.Fatalf("Bearer 头未透传: %q", gotBearer)
	}

	// 4. 阿里云 MSE AK/SK 模式
	cMSE, _ := NewClient(ClientOptions{
		ServerAddr:  srv.URL,
		NamespaceID: "ns-dev",
		AuthMode:    AuthModeAliyunMSEAKSK,
		AccessKey:   "LTAI-test-ak",
		SecretKey:   "sec-key-123",
	})
	hist, err := cMSE.GetHistoryDetail(context.Background(), "nexuswork.yml", "v1.0.0", "101")
	if err != nil || !strings.Contains(hist.Content, "8080") {
		t.Fatalf("GetHistoryDetail 异常: %+v err=%v", hist, err)
	}
	if gotSpasAK != "LTAI-test-ak" || gotSpasSig == "" {
		t.Fatalf("阿里云 MSE Spas 签名头异常: ak=%q sig=%q", gotSpasAK, gotSpasSig)
	}
}

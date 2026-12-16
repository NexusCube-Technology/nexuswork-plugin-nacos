package protocol

import "strings"

const (
	PluginKey     = "nacos_config"
	PluginVersion = "1.1.0"
)

// BuildManifest 构造符合 NexusWork HTTP Plugin Protocol v1 的完整插件清单
func BuildManifest(endpointURL string) Manifest {
	ep := strings.TrimRight(strings.TrimSpace(endpointURL), "/")
	if ep == "" {
		ep = "http://nexuswork-plugin-nacos:8080"
	}
	return Manifest{
		Key:           PluginKey,
		DisplayName:   "Nacos 配置中心协同",
		Category:      "registry",
		CategoryLabel: "制品与配置中心",
		Description:   "在发布工作流与独立大盘中安全查看脱敏 Nacos 配置、DEV/PROD 键级 Diff、变更历史与 MD5 核验，并提供只读/受控写 MCP 工具、流转门禁与定时漂移巡检。",
		Author:        "NexusWork Official",
		Version:       PluginVersion,
		HomepageURL:   "https://github.com/NexusCube-Technology/nexuswork-plugin-nacos",
		EndpointURL:   ep,
		Runtime: &RuntimeSpec{
			Type:        "container",
			Image:       "ghcr.io/nexuscube-technology/nexuswork-plugin-nacos:" + PluginVersion,
			Port:        8080,
			HealthPath:  "/healthz",
			CPULimit:    "200m",
			MemoryLimit: "256Mi",
		},
		Tags:          []string{"Nacos", "MSE", "配置中心", "发布门禁", "MCP"},
		Traits: []string{
			"entity_panel",
			"action",
			"guard",
			"prompt_context",
			"mcp_tool",
			"workspace_page",
			"scheduled_job",
		},
		SupportsMultiInstance: true,
		ReadmeMarkdown: strings.TrimSpace(`
## Nacos 配置中心协同插件

兼容 **开源 Nacos 1.x / 2.x** 与 **阿里云 MSE Nacos**，支持无鉴权、用户名密码、Bearer Token 与阿里云 MSE AK/SK 四种通用鉴权模式。

### 核心能力
1. **发布单内直接看配置**：在项目或发布单「外部联动」绑定涉及的 Nacos Data ID（项目级绑定自动向下继承至发布单），卡片内支持多配置切换、敏感字段自动脱敏、MD5 校验、DEV/PROD 键级 Diff 与最近 10 次变更历史。
2. **工作空间独立配置大盘**：在左侧「扩展视图 → Nacos 配置」浏览命名空间全部配置，并汇总与基准环境的漂移总表。
3. **AI 智能体专属 MCP 工具**：默认开放 4 个只读工具（list / get / diff / history）；可选按实例授权 ` + "`publish_config`" + `，内置 YAML/JSON 语法校验、**先增后删**存量键防误删检查与发布后自动读回核验 MD5。
4. **工作流门禁与一键回滚**：支持在发布单流转边挂载配置存在性与语法校验门禁；生产异常时支持在卡片内由人工二次确认一键回滚历史版本。

### 快速接入
1. 填写 **Nacos 服务地址**（如 ` + "`http://mse-xxx.mse.aliyuncs.com:8848/nacos`" + `）与 **命名空间 ID**（留空即 ` + "`public`" + `）；
2. 若内网 Nacos 未开启鉴权，保持鉴权模式为默认的「无鉴权」即可点击「测试」；
3. 如需在发布单直接对比 DEV 与 PROD 差异，展开「高级配置」填写对比基准环境的 Nacos 地址与命名空间 ID。
`),
		ConfigSchema: []ConfigFieldSpec{
			{
				Key:         "serverAddr",
				Label:       "Nacos 服务地址",
				Type:        "url",
				Required:    true,
				Placeholder: "http://mse-xxx-nacos-ans.mse.aliyuncs.com:8848/nacos",
				HelpText:    "支持开源 Nacos 1.x/2.x 与阿里云 MSE Nacos 地址（可省略末尾 /nacos）",
			},
			{
				Key:         "namespaceId",
				Label:       "命名空间 ID（Tenant）",
				Type:        "text",
				Placeholder: "留空默认为 public 命名空间",
				HelpText:    "如 a477ddb6-8c95-4f87-8542-b5421e5a48d3",
			},
			{
				Key:          "defaultGroup",
				Label:        "默认分组（Group）",
				Type:         "text",
				DefaultValue: "DEFAULT_GROUP",
				Placeholder:  "DEFAULT_GROUP 或 v1.0.0",
			},
			{
				Key:          "authMode",
				Label:        "鉴权模式",
				Type:         "select",
				Advanced:     true,
				DefaultValue: "none",
				HelpText:     "默认无鉴权；按实际部署开启用户名密码、Bearer Token 或阿里云 MSE AK/SK",
				Options: []ConfigFieldOption{
					{Value: "none", Label: "无鉴权（内网直连）"},
					{Value: "username_password", Label: "用户名密码（Nacos Auth）"},
					{Value: "bearer_token", Label: "Bearer Token（代理网关）"},
					{Value: "aliyun_mse_aksk", Label: "阿里云 MSE AK/SK（Spas 签名）"},
				},
			},
			{
				Key:         "username",
				Label:       "Nacos 用户名",
				Type:        "text",
				Advanced:    true,
				Placeholder: "authMode=username_password 时填写",
			},
			{
				Key:      "password",
				Label:    "Nacos 密码",
				Type:     "password",
				Secret:   true,
				Advanced: true,
			},
			{
				Key:      "bearerToken",
				Label:    "代理 Bearer Token",
				Type:     "password",
				Secret:   true,
				Advanced: true,
				HelpText: "authMode=bearer_token 时填写",
			},
			{
				Key:      "accessKey",
				Label:    "阿里云 MSE AccessKey",
				Type:     "text",
				Advanced: true,
				HelpText: "authMode=aliyun_mse_aksk 时填写",
			},
			{
				Key:      "secretKey",
				Label:    "阿里云 MSE SecretKey",
				Type:     "password",
				Secret:   true,
				Advanced: true,
			},
			{
				Key:         "compareServerAddr",
				Label:       "对比基准 Nacos 地址（可选）",
				Type:        "url",
				Advanced:    true,
				Placeholder: "留空则复用当前 Nacos 地址做跨命名空间对比",
				HelpText:    "配合「对比基准命名空间 ID」开启发布单内 DEV vs PROD 键级 Diff",
			},
			{
				Key:         "compareNamespaceId",
				Label:       "对比基准命名空间 ID（可选）",
				Type:        "text",
				Advanced:    true,
				Placeholder: "例如 DEV 命名空间 ID",
				HelpText:    "填写后，卡片与独立大盘自动计算基准环境与当前环境的键级差异",
			},
			{
				Key:          "compareLabel",
				Label:        "对比基准环境名称",
				Type:         "text",
				Advanced:     true,
				DefaultValue: "基准环境(DEV)",
			},
			{
				Key:          "allowAgentPublishConfig",
				Label:        "允许智能体通过 MCP 发布 Nacos 配置",
				Type:         "boolean",
				Advanced:     true,
				DefaultValue: "false",
				HelpText:     "默认关闭。开启后，智能体仅在实体处于 Agent 节点时可通过 publish_config 发布配置（强制语法校验 + 先增后删 + 读回核对 MD5）",
			},
			{
				Key:          "allowKeyDeletion",
				Label:        "允许智能体发布时删除存量配置键",
				Type:         "boolean",
				Advanced:     true,
				DefaultValue: "false",
				HelpText:     "默认关闭（严格遵守「先增后删」原则，阻断任何删除已有键的发布写入）",
			},
			{
				Key:      "signingSecret",
				Label:    "插件通信签名密钥（可选）",
				Type:     "password",
				Secret:   true,
				Advanced: true,
				HelpText: "与插件服务环境变量 SIGNING_SECRET 保持一致以启用双向 HMAC-SHA256 验签",
			},
		},
		GuardChecks: []GuardCheckSpec{
			{
				CapabilityKey: "nacos.configs_exist",
				DisplayName:   "关联 Nacos 配置均已发布存在",
				Description:   "校验发布单（含继承自项目）绑定的全部 Nacos Data ID 在当前目标命名空间中均已存在且非空",
			},
			{
				CapabilityKey: "nacos.syntax_valid",
				DisplayName:   "关联 Nacos 配置语法校验通过",
				Description:   "校验关联的 YAML/JSON 配置正文无语法错误",
			},
			{
				CapabilityKey: "nacos.no_key_deletion_vs_base",
				DisplayName:   "相对基准环境无存量键缺失",
				Description:   "当配置了对比基准环境时，校验目标命名空间不存在相对基准环境缺失的配置键",
			},
		},
		Actions: []ActionSpec{
			{
				ActionKey:   "refresh_configs",
				DisplayName: "刷新并核验 MD5",
				Description: "实时读取全部绑定 Nacos 配置正文并核验语法与 MD5",
				Danger:      false,
			},
			{
				ActionKey:   "rollback_config",
				DisplayName: "回滚至指定历史版本",
				Description: "按历史版本 ID（nid）恢复线上配置并自动读回校验 MD5（硬红线，仅允许人工在 Web 端确认）",
				Danger:      true,
				Params: []ActionParamSpec{
					{Key: "dataId", Label: "目标 Data ID", Type: "text", Required: true, Placeholder: "nexuswork.yml"},
					{Key: "group", Label: "所属 Group", Type: "text", Required: true, Placeholder: "v1.0.0"},
					{Key: "nid", Label: "历史版本 ID（nid）", Type: "text", Required: true, Placeholder: "从「变更历史」Tab 复制版本号"},
				},
			},
		},
		MCPTools: []MCPToolSpec{
			{
				Name:        "list_configs",
				Description: "列出或按关键词模糊检索目标 Nacos 命名空间中的 Data ID、Group 与实时 MD5",
				ReadOnly:    true,
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"data_id":   map[string]any{"type": "string", "description": "Data ID 模糊关键词（可选）"},
						"group":     map[string]any{"type": "string", "description": "分组名称模糊关键词（可选）"},
						"page_no":   map[string]any{"type": "integer", "description": "页码，默认 1"},
						"page_size": map[string]any{"type": "integer", "description": "每页数量，默认 30，最大 100"},
					},
				},
			},
			{
				Name:        "get_config",
				Description: "读取指定 Nacos 配置的脱敏正文、格式类型、展平键数与实时 MD5",
				ReadOnly:    true,
				InputSchema: map[string]any{
					"type":     "object",
					"required": []string{"data_id"},
					"properties": map[string]any{
						"data_id": map[string]any{"type": "string", "description": "目标 Data ID，如 nexuswork.yml"},
						"group":   map[string]any{"type": "string", "description": "所属 Group，缺省使用连接默认分组"},
					},
				},
			},
			{
				Name:        "diff_env",
				Description: "将当前命名空间配置与基准环境（如 DEV）进行结构化键级 Diff，精准标出新增、修改与缺失键",
				ReadOnly:    true,
				InputSchema: map[string]any{
					"type":     "object",
					"required": []string{"data_id"},
					"properties": map[string]any{
						"data_id": map[string]any{"type": "string", "description": "目标 Data ID"},
						"group":   map[string]any{"type": "string", "description": "所属 Group，缺省使用默认分组"},
					},
				},
			},
			{
				Name:        "get_history",
				Description: "查询指定 Nacos 配置的最近历史变更记录（版本 ID、时间、操作类型、操作人与 MD5）",
				ReadOnly:    true,
				InputSchema: map[string]any{
					"type":     "object",
					"required": []string{"data_id"},
					"properties": map[string]any{
						"data_id": map[string]any{"type": "string", "description": "目标 Data ID"},
						"group":   map[string]any{"type": "string", "description": "所属 Group，缺省使用默认分组"},
						"limit":   map[string]any{"type": "integer", "description": "返回条数，默认 10"},
					},
				},
			},
			{
				Name:                "publish_config",
				Description:         "向目标 Nacos 命名空间发布配置（强制校验 YAML/JSON 语法、默认阻断删除存量键，发布后自动读回核验 MD5 一致）",
				EntityScoped:        true,
				ReadOnly:            false,
				Danger:              true,
				AllowAgentConfigKey: "allowAgentPublishConfig",
				InputSchema: map[string]any{
					"type":     "object",
					"required": []string{"data_id", "content"},
					"properties": map[string]any{
						"data_id": map[string]any{"type": "string", "description": "目标 Data ID"},
						"group":   map[string]any{"type": "string", "description": "所属 Group，缺省使用默认分组"},
						"type":    map[string]any{"type": "string", "description": "配置格式 yaml / json / properties / text（可选，自动识别）"},
						"content": map[string]any{"type": "string", "description": "完整配置正文"},
					},
				},
			},
		},
		Pages: []WorkspacePageSpec{
			{
				PageKey:     "overview",
				Label:       "Nacos 配置",
				Description: "浏览当前工作空间 Nacos 命名空间配置清单与基准环境键级漂移总览",
				Icon:        "database",
				Order:       25,
			},
		},
		ScheduledJobs: []ScheduledJobSpec{
			{
				JobKey:          "config_drift_scan",
				DisplayName:     "配置语法与漂移巡检",
				Description:     "定时扫描命名空间内配置语法健康度及相对基准环境的差异数量",
				IntervalSeconds: 600,
			},
		},
	}
}

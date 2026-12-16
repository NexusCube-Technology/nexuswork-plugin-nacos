# Nacos 配置中心协同插件（`nacos_config`）

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

兼容 **开源 Nacos 1.x / 2.x** 与 **阿里云 MSE Nacos** 的 NexusWork 官方独立远程 HTTP 插件（遵循 NexusWork HTTP Plugin Protocol v1）。

## 一、核心能力一览

| 插件切面 | 落地功能 |
| :--- | :--- |
| **`entity_panel`** | 发布单 / 项目详情内直接查看关联的 Nacos 配置（多配置胶囊切换）：线上脱敏配置 + 实时 MD5 + 语法状态 + DEV/PROD 键级 Diff + 最近 10 次变更历史 |
| **`workspace_page`** | 工作空间左侧「扩展视图 → Nacos 配置」独立大盘，浏览命名空间全部配置与相对基准环境的漂移总表 |
| **`mcp_tool`** | 暴露 4 个只读工具（`list_configs` / `get_config` / `diff_env` / `get_history`）+ 1 个受控写工具（`publish_config`，强制语法校验 + **先增后删**存量键防误删 + 自动读回核验 MD5） |
| **`prompt_context`** | 智能体认领发布单时，自动将关联 Nacos 配置的现网 MD5、语法健康度与环境差异摘要注入 5 层指令 |
| **`guard`** | 3 条工作流流转硬门禁：`nacos.configs_exist` / `nacos.syntax_valid` / `nacos.no_key_deletion_vs_base` |
| **`action`** | 「刷新并核验 MD5」与「回滚至指定历史版本」（硬红线仅人工在 Web 端二次确认） |
| **`scheduled_job`** | 每 10 分钟托管巡检命名空间配置语法健康度与相对基准环境的漂移数量 |

## 二、通用鉴权支持

连接配置中「鉴权模式（`authMode`）」默认 **`none`（无鉴权）**，并同时支持：
- `none`：内网免鉴权直连（开箱即用）；
- `username_password`：标准 Nacos 账号密码（自动兼容 2.x `/v1/auth/login` 与 1.x `/v1/auth/users/login`，内置内存 Token 缓存与 401/403 自动续期）；
- `bearer_token`：通过前置网关或自研代理的 Bearer Token；
- `aliyun_mse_aksk`：阿里云 MSE 开启 RAM 鉴权时的 Spas HMAC-SHA1 签名认证。

## 三、敏感信息自动脱敏与安全防线

- 所有面向前端页面、Prompt 注入和只读 MCP 工具的配置正文均自动识别敏感键（`password`/`secret`/`token`/`accessKey`/`privateKey` 等）及连接串内嵌密码（`postgres://user:[REDACTED]@host/db`）并安全脱敏，保留键名与真实 MD5；
- `publish_config` 默认关闭，须由管理员在连接配置中开启「允许智能体通过 MCP 发布 Nacos 配置」，且仅在实体处于 Agent 处理节点时放行；
- 发布写入默认遵循 **先增后删**，若检测到新配置删除了存量配置键会自动拦截拒绝。

## 四、在 NexusWork 中安装使用

### 方式 1：从开源社区插件市场一键容器部署（推荐）
1. 进入 NexusWork 管理中心 → **插件中心 → 插件市场**（平台已内置订阅 `NexusWork 开源社区市场`）；
2. 搜索 **「Nacos 配置中心协同」** 并点击 **「安装」**，平台容器运行时将自动拉取 `ghcr.io/nexuscube-technology/nexuswork-plugin-nacos:1.1.0` 并完成探活接入；
3. 安装后切换到 **「已安装」** 添加连接实例，填写 Nacos 服务地址与命名空间 ID，点击 **「测试」** 即可使用。

### 方式 2：自行运行容器或二进制（离线/自建场景）
```bash
# 运行预构建公开镜像（docker 或 podman 均可）
podman run -d --name nexuswork-plugin-nacos \
  -p 8080:8080 \
  -e PUBLIC_BASE_URL=http://<你的可访问地址>:8080 \
  ghcr.io/nexuscube-technology/nexuswork-plugin-nacos:1.1.0
```
随后在 NexusWork 插件中心点击 **「从 URL 安装插件」**，填入 `http://<你的可访问地址>:8080/manifest.json` 即可接入。也可参考 [deploy/kubernetes.yaml](deploy/kubernetes.yaml) 部署至 Kubernetes 集群。

## 五、本地开发与验证

```bash
# 静态检查与竞态单元测试
make vet
make test

# 本地启动（默认监听 :8080）
PORT=8080 PUBLIC_BASE_URL=http://127.0.0.1:8080 go run ./cmd/nacos-plugin

# 本地构建容器镜像
make container-build
```

## 六、开源协议

本项目基于 [Apache License 2.0](LICENSE) 开源。

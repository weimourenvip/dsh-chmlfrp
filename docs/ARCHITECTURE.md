# 架构（v0.2.0 · MCP）

## 组件

核心程序（Go 单文件）即全部功能：

- **frpc 管理**：内嵌 ChmlFrp 官方 frpc（按平台），启动/停止/重启/日志/守护
- **MCP 服务**：`POST /mcp`（Streamable HTTP，JSON-RPC 2.0）
- **SSO**：`sso.json`（核心数据目录），自动刷新
- **终端交互**：见 README

没有任何外部插件或运行依赖；只需一个二进制。

## MCP HTTP 协议

- 端点：`POST /mcp`，`Content-Type: application/json`，`Accept: application/json, text/event-stream`（服务端只返回 JSON，不使用 SSE）
- 鉴权头：`Authorization: Bearer <token>` 或 `X-Chmlfrp-Core-Token: <token>`（也接受 `?token=`）
- token：`chmlfrp-data/auth.json` 的 `renew_token`，重启不变；终端 `revoke` 重置
- 支持 JSON-RPC 方法：`initialize`、`notifications/initialized`（通知返回 202）、`ping`、`tools/list`、`tools/call`、`resources/list`（空）、`prompts/list`（空）
- 协议版本：`2025-06-18` / `2025-03-26` / `2024-11-05`（跟随客户端请求）
- 无状态：不要求 `Mcp-Session-Id`
- 错误：未鉴权 401；解析错误 -32700；非法请求 -32600；未知方法 -32601；工具执行失败用 `result.isError = true` + 文本

`initialize` 返回 `serverInfo: {name: "chmlfrp-core", version}`、`capabilities.tools`、`instructions`。

## 工具

见 README 表格。核心内部通过 `Core.CallTool(name, args)` 分发到各实现：

- 账号类（需要 SSO）：`tunnels`、`config`、`create`、`update`、`delete`、以及 `start`（args/config 模式）
- 本地类（无需 SSO）：`status`、`instances`、`stop`、`restart`、`logs`、`run`
- SSO：`sso_status`、`sso_login`、`sso_refresh`、`sso_logout`

启动隧道：
- `args` 模式：用 `/userinfo` 取 `usertoken`，执行 `frpc -u <usertoken> -p <ids> [--protocol quic]`
- `config` 模式：`GET /tunnel_config` 拿配置写 `frpc.ini`/`frpc.toml`，执行 `frpc -c <file>`
- `auto`：先 `args`，失败回退 `config`
- `run` / `command`：解析粘贴的官方一键启动命令/参数（不经过 shell），直接执行，无需登录

## SSO

`chmlfrp-data/sso.json`（0600）：

```
{
  "access_token": "...",
  "refresh_token": "...",
  "expires_at": 1700000000000,
  "username": "...",
  "userid": "...",
  "email": "...",
  "updated_at": 1700000000
}
```

- 登录：解析回调 URL（hash/query 中的 access_token/refresh_token/expires_at）→ 用 access_token 调 `/userinfo` 校验 → 写 `sso.json`
- 刷新：过期前 60 秒或 API 返回鉴权错误时自动调用 `/sso/refresh`（官方失败形态 `{success:false,message}` 已处理），写回新令牌
- 登出：调 `/sso/logout` 后删除 `sso.json`
- 所有 ChmlFrp API 请求由核心发起，token 不逐请求传递

## 数据目录

```
chmlfrp-data/                  可执行文件旁，或用 --data-dir 指定
├─ auth.json                  {"renew_token": "...", "created_at": ...}   (0600)
├─ sso.json                   SSO 登录态                                 (0600)
├─ auth.json / sso.json 写入用临时文件+rename，权限 0600
├─ bin/frpc(.exe)             内嵌 frpc 解出（sha256 比对，一致则跳过）
└─ instances/<key>/
   ├─ instance.json
   ├─ frpc.log
   └─ frpc.ini / frpc.toml   config 模式生成的配置
```

## 代码结构

```
core/
  cmd/chmlfrp/              main.go 控制台/交互、端口冲突、console_windows.go、port_*.go
  internal/core/
    config.go               Options、数据目录、auth.json/token
    chml.go                 ChmlFrp API v2 客户端（userinfo/tunnel/tunnel_config/create/update/delete/node/sso refresh/logout）
    sso.go                  sso.json、回调解析、自动刷新、WithSSO
    mcp.go                  /mcp HTTP + JSON-RPC 分发
    tools.go                MCP 工具定义与实现
    frpc.go                 frpc 进程管理（instances）
    start.go                启动模式（auto/args/config/raw）
    cmdline.go              命令解析（不经过 shell）
    proc_unix.go / proc_windows.go、materialize.go、embedded/
scripts/                    fetch_frpc.py（构建时拉取并内嵌 frpc）、build_core.py
.github/workflows/          ci.yml、release.yml（12 平台构建）
legacy/v0.1.2-plugin/       旧版 DSH 插件源码（仅存档）
```

## 声明

旧版 v0.1.2 使用 DSH 插件（Host + Client）；v0.2.0 起插件移除，改为核心自带 MCP HTTP 服务。旧插件文件保留在 `legacy/v0.1.2-plugin/` 并对应 tag `v0.1.2`。

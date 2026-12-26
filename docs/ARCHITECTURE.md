# 架构与接口

## 组件职责

| 组件 | 负责 | 不负责 |
|---|---|---|
| `core`（Go，单文件） | frpc 下载/内嵌/启停/日志、本地 HTTP API（`0.0.0.0:19600`）、session/renew 令牌 | SSO 登录、保存 SSO token、Web UI、开机自启 |
| `plugin`（DSH bundle） | ChmlFrp SSO（`ctx.credentials`）、AI 工具、插件页 / 同一 bridge 路由 | frpc 进程、frpc 配置（由 core 管） |
| frpc（ChmlFrp 官方） | 真正建立隧道 | — |

核心不反向依赖 DSH；插件只通过核心的 HTTP API 通信。

## 令牌与认证

1. 核心首次运行生成 `renew`（32 字节 hex，写入 `data/auth.json`，0600），每次启动生成临时 `session`。
2. 核心启动时打印：`http://<ip>:19600/?token=<session>&renew=<renew>`。
3. 插件「测试连接」：`GET /api/ping` → `POST /api/auth/renew {renew_token}` 得 session → `GET /api/status` 校验。
4. 插件保存 `{url, renew, session}` 到 credentials（`dsh-chmlfrp/core`）；之后每个请求带 `X-Chmlfrp-Core-Token: <session>`。
5. 核心重启后 session 失效（401）→ 插件用 renew 自动换取新 session 并更新凭据记录。
6. 终端 `revoke` 重置两者；也可通过 `POST /api/auth/revoke`（需当前有效令牌）。

SSO：只在插件内。`/sso/authorize?return_url=https://example.com/` → 用户粘贴回调 URL → 解析 `access_token` / `refresh_token` / `expires_at` → 调用官方 `/userinfo` 校验 → 保存 `dsh-chmlfrp/sso`。访问 ChmlFrp API 时插件把 access token 放在请求头 `X-Chmlfrp-Token` 传给核心，核心按次使用、不落盘。过期由插件调 `/sso/refresh` 自动续期。

## 核心 HTTP API

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/ping` | 公共探活；返回版本、服务名、`token_valid` |
| POST | `/api/auth/renew` | body `{renew_token}` → `{session_token}` |
| POST | `/api/auth/revoke` | 重置 session 与 renew |
| GET | `/api/status` | 版本/端口/数据目录/实例列表 |
| GET | `/api/instances` | 本地 frpc 实例（含已脱敏的参数/pid/运行状态） |
| POST | `/api/start` | body 见下 |
| POST | `/api/stop` | `{key}` 或 `{key:"all"}` |
| POST | `/api/restart` | `{key}` |
| GET | `/api/logs?key=&lines=` | 实例日志尾部 |
| GET | `/api/tunnels` | 官方 `/tunnel`（需 `X-Chmlfrp-Token`） |
| GET | `/api/nodes` | 节点列表 + 节点状态 |
| GET | `/api/tunnel_config?node=&tunnel_names=` | 生成配置（需 `X-Chmlfrp-Token`） |
| POST | `/api/tunnels/create` | 官方创建隧道 |
| POST | `/api/tunnels/update` | 官方修改隧道 |
| POST | `/api/tunnels/delete` | 官方删除隧道（`{id}`） |

`/api/start` body：

```json
{
  "mode": "auto",            // auto | args | config | raw
  "ids": "123,456",          // -u/-p 或 config 模式需要的隧道 ID
  "usertoken": "可选：直接给 usertoken",
  "node": "可选：config 模式的节点名",
  "names": ["可选：隧道名"],
  "protocol": "可选：quic",
  "command": "可选：官方一键启动命令/参数（raw 转发）",
  "key": "可选：实例 key"
}
```

- `args`：`/userinfo` 取 `usertoken`（用请求头 access token）→ `frpc -u <usertoken> -p <ids>`。
- `config`：`/tunnel_config` 拿配置（按节点分组）→ 写 `frpc.ini`/`frpc.toml` → `frpc -c <file>`。
- `auto`：先 `args`；若进程 0.9 秒内退出且有 access token，则自动回退 `config`。
- `command`：解析用户粘贴的命令（去 `chmod +x frpc &&`/`nohup` 等前缀），以 argv 形式直接转发给 frpc，**不经过 shell**；无需登录。

## 插件 Host 路由 / 工具

- 同源 Fetch 路由：`/api/chmlfrp/bridge`（GET/POST，JSON `{op: ...}`）
  - `state`、`core_test`、`core_save`、`core_clear`、`sso_callback`、`sso_refresh`、`sso_logout`、`tunnels`、`instances`、`start`、`stop`、`restart`、`logs`
- 工具：见 README 列表。所有工具返回值均为对象，输出通过 `output.render` 转成文本。

## 数据目录

```
chmlfrp-data/
├─ auth.json                  {renew_token, created_at} (0600)
├─ bin/frpc(.exe)             内嵌 frpc 解出（sha256 比对）
└─ instances/<key>/
   ├─ instance.json           元数据
   ├─ frpc.log                日志
   └─ frpc.ini / frpc.toml    config 模式写出的配置
```

## 常见问题

- **端口被占用**：交互终端会提示 换端口 / 结束占用进程并重试 / 退出；非交互模式直接退出（退出码 2），请用 `--port`。
- **核心重启后插件仍可用**：renew token 不变，插件自动续 session。若核心数据目录被删或执行了 `revoke`，需重新粘贴新地址。
- **SSO 过期**：插件自动用 refresh_token 续期；续期失败会提示重新 SSO 登录。
- **一键启动报 already exist**：同一隧道已被其他客户端占用，先停掉另一端。

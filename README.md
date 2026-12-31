# chmlfrp-MCP（ChmlFrp Core · MCP）

ChmlFrp 隧道管理的**独立核心程序**：单文件（Go），内嵌 ChmlFrp 官方 frpc，内置 **MCP（Model Context Protocol）HTTP 服务**。
不再依赖 DSH 插件，任何支持 MCP 的客户端（DSH、Claude Desktop、Cursor 等）都可以直接连接。

> 第三方开源项目，与 ChmlFrp 官方无隶属关系；使用 ChmlFrp 服务请遵守其条款。

## 特性

- 单文件、绿色运行：Windows / Linux 全平台（ChmlFrp 支持的所有架构），内嵌 frpc，无需另外安装
- 内置 MCP HTTP 服务（Streamable HTTP / JSON-RPC 2.0），启动时打印可直接粘贴的 MCP 配置
- MCP 工具：隧道列表、节点、启动/停止/重启、日志、生成配置、创建/修改/删除隧道、转发官方一键启动命令
- SSO 登录（access/refresh token 存于核心数据目录 `sso.json`），自动续期
- 无需登录即可用官方一键启动参数（`frpc -u <token> -p <ids>`）启动隧道
- 无插件依赖；旧版 DSH 插件归档在 `legacy/v0.1.2-plugin/`（对应 tag `v0.1.2`）

## 快速开始

1. 从 GitHub Release 下载当前平台的 `chmlfrp-<os>-<arch>`（Windows 为 `.exe`，Linux 为 `.tar.gz`）并运行。
2. 终端会打印 **MCP 端点 + 鉴权 token + 可直接粘贴的 MCP 配置**。
3. 把配置填入你的 MCP 客户端（URL + `Authorization: Bearer <token>`）。
4. SSO 登录：让 AI 调用 `chmlfrp_sso_login`（不传参数会返回授权链接；在浏览器登录 ChmlFrp 后，把回跳的完整地址作为 `url` 再传一次即可），或在终端输入 `sso` 按提示操作。
5. 之后即可让 AI 调用 `chmlfrp_*` 工具管理隧道。

## 启动时打印的 MCP 配置（示例）

```
====================================================================
  ChmlFrp Core v0.2.0 已启动  (PID 12345)
  监听:     http://0.0.0.0:19600
  数据目录: D:\chmlfrp\chmlfrp-data
  frpc:     D:\chmlfrp\chmlfrp-data\bin\frpc.exe
--------------------------------------------------------------------
  MCP HTTP 端点（Streamable HTTP, JSON-RPC 2.0）:
    本地:   http://127.0.0.1:19600/mcp
    远程:   http://192.168.1.10:19600/mcp
  鉴权头（任一）:
    Authorization: Bearer <token>
    X-Chmlfrp-Core-Token: <token>
--------------------------------------------------------------------
  可直接粘贴给 MCP 客户端的配置（本地）:
  {
    "mcpServers": {
      "chmlfrp": {
        "type": "http",
        "url": "http://127.0.0.1:19600/mcp",
        "headers": { "Authorization": "Bearer <token>" }
      }
    }
  }
====================================================================
```

- token 是持久的（保存在 `chmlfrp-data/auth.json`，重启不变）；终端 `revoke` 可重置，重置后需把新配置更新到客户端。
- 远程/局域网使用时把配置中的 `url` 换成对应 IP 地址即可（token 不变）；核心默认监听 `0.0.0.0:19600`（明文 HTTP）。

## MCP 工具

| 工具 | 作用 |
|---|---|
| `chmlfrp_status` | 核心版本、SSO 登录状态、本地 frpc 实例 |
| `chmlfrp_tunnels` | 当前账号隧道列表 + 本地实例（需 SSO） |
| `chmlfrp_nodes` | 节点列表 + 节点状态 |
| `chmlfrp_start` | 启动隧道（ids 逗号分隔；mode auto/args/config；也支持传 command 一键启动命令） |
| `chmlfrp_stop` | 停止本地实例（key 或 all=true） |
| `chmlfrp_restart` | 重启本地实例（key） |
| `chmlfrp_logs` | 查看本地实例日志尾部（key, lines） |
| `chmlfrp_instances` | 本地 frpc 实例列表（参数已脱敏） |
| `chmlfrp_config` | 生成节点配置内容（node, names） |
| `chmlfrp_create` | 创建隧道（需要 SSO） |
| `chmlfrp_update` | 修改隧道（需要 SSO） |
| `chmlfrp_delete` | 删除隧道（不可恢复，需要 SSO） |
| `chmlfrp_run` | 转发官方一键启动命令/参数，无需登录 |
| `chmlfrp_sso_status` | SSO 登录状态 |
| `chmlfrp_sso_login` | SSO 登录：不传 url 返回授权链接；传回调 URL 完成登录并保存 `sso.json` |
| `chmlfrp_sso_refresh` | 用 refresh_token 刷新 SSO 令牌 |
| `chmlfrp_sso_logout` | 退出 SSO 登录并删除 `sso.json` |

## SSO 登录流程

1. 调 `chmlfrp_sso_login`（不传参数）→ 返回 `authorize_url`：`https://cf-v2.uapis.cn/sso/authorize?return_url=https://example.com/`
2. 在浏览器打开并登录 ChmlFrp；登录后浏览器跳转到类似 `https://example.com/#access_token=...&refresh_token=...&expires_at=...` 的地址。
3. 复制整条地址，再调用 `chmlfrp_sso_login { "url": "<整条地址>" }` → 核心校验并保存到 `chmlfrp-data/sso.json`。
4. 令牌过期时核心会自动用 refresh_token 刷新；`chmlfrp_sso_logout` 退出。

终端同样可以：`sso`（看状态/授权链接）、`sso <回调完整地址>`、`sso status`、`sso refresh`、`sso logout`。

## 终端命令与启动参数

- 直接粘贴官方一键启动代码（如 `frpc -u <token> -p 123,456`）或 frpc 参数（如 `-c frpc.ini`）
- `sso` / `sso <URL>` / `sso status` / `sso refresh` / `sso logout`
- `list` / `log <key>` / `stop <key|all>` / `restart <key>` / `revoke` / `help` / `quit`
- 启动参数：`--port 19600`、`--bind 0.0.0.0`、`--data-dir <路径>`、`--frpc <路径>`、`--api-base <URL>`、`--non-interactive`、`--silent`、`--keep-frpc`
- 可选子命令：`chmlfrp exec -- <frpc 参数>` 直接内嵌 frpc 运行（前台）

## 数据目录

默认在可执行文件旁边的 `chmlfrp-data/`（不可写时回退到用户目录），可用 `--data-dir` 指定：

```
chmlfrp-data/
├─ auth.json               MCP token（持久，Bearer 鉴权用）
├─ sso.json                SSO 状态（access/refresh token、用户名、到期时间）
├─ bin/frpc(.exe)          内嵌 frpc 解出（sha256 校验）
└─ instances/<key>/        frpc.log / instance.json / frpc.ini
```

## 构建

需要 Go 1.23+、Python 3。

```sh
python3 scripts/fetch_frpc.py --os linux --arch amd64   # 下载 ChmlFrp 官方 frpc 并内嵌
python3 scripts/build_core.py --os linux --arch amd64  # 交叉编译到 dist/
```

推送 tag（如 `v0.2.0`）会触发 GitHub Actions 构建全部 12 个平台核心 + `SHA256SUMS.txt` 并发布 Release。

## 安全说明

- 核心默认监听 **0.0.0.0:19600**，**明文 HTTP**；MCP token 与 `sso.json` 中的 refresh_token 等同控制/账号凭据，请勿泄露，建议仅在可信网络或 VPN 中使用。
- token 泄露后可在终端 `revoke` 重置（MCP 配置需要同步更新）。
- `chmlfrp_delete` 不可恢复；MCP 客户端侧可按需开启工具确认/审批。
- 建议把核心程序与数据目录放在专用文件夹（不要放桌面/下载），`sso.json` 权限为 0600。

## 常见问题

- Windows 双击后窗口一闪而过或提示数据目录 `Access is denied`：多为安全软件（如 360 安全卫士）拦截写文件，请将 `chmlfrp.exe` 加入信任/白名单，或用 `--data-dir` 指向可写目录；启动失败会弹窗显示错误。
- 端口 19600 被占用：交互模式提示换端口/结束占用进程/退出；脚本模式用 `--port`。
- 中文显示：v0.1.2 起 Windows 控制台已设置 UTF-8。

## 旧版

`legacy/v0.1.2-plugin/`：v0.1.2 的 DSH 插件源码（package.json / index.js / client.js 等），不再随新版本维护；对应 tag `v0.1.2` 仍可安装使用。

## 许可证

MIT

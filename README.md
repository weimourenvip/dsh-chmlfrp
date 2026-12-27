# dsh-chmlfrp

在 DSH（DeepSeek Harness）里通过 AI 工具管理 [ChmlFrp](https://www.chmlfrp.cn/) 隧道。

项目由两部分组成，**彻底分离**：

- **核心程序 `chmlfrp`**：单文件（Go），内嵌 ChmlFrp 官方 frpc；负责 frpc 启停/日志/本地 HTTP API。不保存 SSO 登录态。
- **DSH 插件 `dsh-chmlfrp`**：只做桥接——ChmlFrp SSO 登录（令牌仅存 DSH 凭据）、AI 工具（`chmlfrp_*`）、插件页里的连接/登录面板。

> 第三方开源项目，非 ChmlFrp 官方产品。使用 ChmlFrp 服务时请遵守其条款。

## 架构

```
           DSH（用户 + AI）
                │
   ┌────────────▼─────────────┐
   │ DSH 插件 dsh-chmlfrp      │
   │ · SSO 登录（存 credentials）│
   │ · 工具：隧道查询/创建/修改/删除/启停/日志 │
   │ · 插件页：连接核心 + 登录 + 隧道/实例 │
   └────────────┬─────────────┘
                │ 本地/远程 HTTP（session token → renew token）
   ┌────────────▼─────────────┐
   │ 核心程序 chmlfrp（单文件）  │
   │ · 监听 0.0.0.0:19600      │
   │ · 内嵌 ChmlFrp frpc       │
   │ · 启停/日志/一键启动参数转发 │
   │ · 不存 SSO token          │
   └────────────┬─────────────┘
                ▼
        ChmlFrp API v2 + frpc
```

### 两个令牌

- **session token**：每次核心程序启动随机生成，用来认证 API 请求，重启即失效。
- **renew token**：首次运行生成并持久化在核心数据目录（`auth.json`，0600），插件保存它；
  session 失效（核心重启/轮换）时插件自动用 renew token 换取新 session，无需反复粘贴地址。
- 核心终端打印的连接地址包含两者（`http://<IP>:19600/?token=<session>&renew=<renew>`），
  插件里粘贴一次即可。

## 功能（v0.1）

- ChmlFrp 官方 SSO 登录（access/refresh token 仅存插件凭据 `ctx.credentials`，支持自动刷新/登出）
- AI 工具：`chmlfrp_tunnels`、`chmlfrp_nodes`、`chmlfrp_status`、`chmlfrp_start`、`chmlfrp_stop`、`chmlfrp_restart`、`chmlfrp_logs`、`chmlfrp_instances`、`chmlfrp_config`、`chmlfrp_create`、`chmlfrp_update`、`chmlfrp_delete`、`chmlfrp_run`
- 两种启动方式都支持：
  - `args`（一键参数）：`frpc -u <usertoken> -p <id1,id2> [--protocol quic]`
  - `config`（配置文件）：`/tunnel_config` → 写 ini/toml → `frpc -c`
  - 默认 `auto`：先 `args`，失败自动回落 `config`
- 官方一键启动命令直接转发（`chmlfrp_run` 或插件页/终端输入 `-u ... -p ...`、`frpc -c ...`），**不需要 SSO 登录**（暂不解析 `chmlfrp://` 深链）
- 插件页（DSH → 插件 → dsh-chmlfrp）：核心连接（测试/保存/断开）、SSO 登录/刷新/登出、隧道列表 + 启动、本地实例停止/重启/日志
- 终端交互模式：打印连接地址后可粘贴官方启动参数，支持 `list`/`stop`/`restart`/`log`/`revoke`/`help`/`quit`
- 端口固定 19600；冲突时（交互模式）可选换端口 / 结束占用进程重试 / 退出

## 安装

### 1. 核心程序

从 Release 下载对应平台文件（或自行构建）：

- Windows：`chmlfrp-windows-amd64.exe`（按架构选）
- Linux：`chmlfrp-linux-<arch>.tar.gz`

> 也可以在插件页面「核心程序」栏点【下载核心程序】按钮，由浏览器按当前系统自动下载对应文件（见下文插件安装后的使用步骤）。

Windows（PowerShell，x64）：

```powershell
Invoke-WebRequest "https://github.com/weimourenvip/dsh-chmlfrp/releases/latest/download/chmlfrp-windows-amd64.exe" -OutFile "$env:USERPROFILE\Downloads\chmlfrp.exe"
& "$env:USERPROFILE\Downloads\chmlfrp.exe"
```

Linux（x64）：

```bash
curl -fL https://github.com/weimourenvip/dsh-chmlfrp/releases/latest/download/chmlfrp-linux-amd64.tar.gz | tar -xz -C /tmp
chmod +x /tmp/chmlfrp && /tmp/chmlfrp
```

其他架构把文件名里的 `amd64` 换成对应 arch（Windows：`386/amd64/arm64`；Linux：`386/amd64/arm/arm64/mips/mipsle/mips64/mips64le/riscv64`）。

放到任意目录直接运行即可（绿色单文件，无安装程序）：

```
$ ./chmlfrp            # Windows 双击 chmlfrp.exe
  ChmlFrp Core v0.1.2 已启动
  连接地址: http://127.0.0.1:19600/?token=...&renew=...
  远程:     http://<你的IP>:19600/?token=...&renew=...
  >
```

数据目录默认在可执行文件旁的 `chmlfrp-data/`（不可写时回退到用户数据目录），可用 `--data-dir` 指定。
常用参数：`--port 19600`、`--bind 0.0.0.0`、`--frpc <路径>`、`--non-interactive`、`--keep-frpc`。

### 2. DSH 插件

本仓库根目录就是 DSH 插件 bundle（`package.json` + `cordis.patch.yml` + `index.js` + `client.js`），三种方式任选：

**方式一（推荐，GitHub 地址）**：DSH Web → **Plugins → Add plugin**，填：

```
https://github.com/weimourenvip/dsh-chmlfrp
```

或命令行：

```sh
dsh plugin --profile <你的profile> add github:weimourenvip/dsh-chmlfrp
```

**方式二（tgz）**：从 Release 下载 `dsh-chmlfrp-<版本>.tgz`，Add plugin 里填该 tgz 的绝对路径；或 `dsh plugin ... add ./dsh-chmlfrp-<版本>.tgz`。

**方式三（本地目录）**：克隆本仓库后，填仓库根目录的绝对路径。

## 使用

1. 运行核心程序，复制终端打印的**连接地址**（含 token 与 renew）。
2. DSH → 插件 → **dsh-chmlfrp** 页面 → 在「核心程序」粘贴地址 → **测试连接** → **保存并连接**。
3. 「账号（ChmlFrp SSO）」→ 打开授权页 → 登录后把浏览器跳回来的整条地址（含 `#access_token=...`）粘贴回来 → **提交并登录**。
4. 之后在页面里看隧道/实例，或直接让 AI 调用 `chmlfrp_*` 工具。

> 页面入口：DSH Plugins 页 → 打开本 bundle 的详情页 → 配置区（`plugins.bundle.config`）。

## 从源码构建

需要 Go 1.23+、Python 3（仅拉取 frpc）、Node 20+（仅打包插件）。

```sh
# 1) 拉取 ChmlFrp 官方 frpc 并内嵌（下载到 core/internal/embedded/bin/，会覆盖仓库里的占位文件；请勿提交生成的二进制）
python3 scripts/fetch_frpc.py --os linux --arch amd64

# 2) 构建核心（或直接 python3 scripts/build_core.py --os linux --arch amd64）
cd core
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../dist/chmlfrp ./cmd/chmlfrp
cd ..

# 3) 打包插件
npm pack --pack-destination dist
```

Go 交叉编译支持列表见 `scripts/fetch_frpc.py`（与 ChmlFrp 下载中心平台一致）：
Linux `amd64, 386, arm, arm64, mips, mipsle, mips64, mips64le, riscv64`；Windows `amd64, 386, arm64`。

推送 tag（如 `v0.1.2`）会触发 GitHub Actions 构建全部平台核心 + 插件 tgz + `SHA256SUMS` 并发布 Release。

## 安全说明

- 核心默认监听 **0.0.0.0:19600**，**明文 HTTP**——方便局域网/远程控制，但请自行确保网络可信（防火墙/VPN/TLS 反代）。
- 连接地址里的 session / renew token 等同于控制权，**不要公开或提交到仓库**；泄露后可在核心终端执行 `revoke` 重置。
- 插件会把 SSO 的 access/refresh token 存在 DSH 的 credentials 存储里，不落明文配置文件；核心不保存 SSO token。
- 核心的 API 仅用 `Authorization/X-Chmlfrp-Core-Token` 鉴权，返回的实例参数中令牌已脱敏。
- 请在可信网络中使用；AI 的删除等破坏性操作请自行确认。

## 数据目录

- 核心：`chmlfrp-data/`（exe 旁）或 `--data-dir` 指定
  - `auth.json`：renew token（0600）
  - `bin/frpc[.exe]`：内嵌 frpc 解出（校验 sha256，避免重复写）
  - `instances/<key>/{frpc.log,instance.json}` 及 `-c` 配置文件
- 插件：DSH credentials 的 `dsh-chmlfrp/core`（核心地址/令牌）与 `dsh-chmlfrp/sso`

## 目录结构

```
package.json              ┐
cordis.patch.yml          │ DSH 插件 bundle（Host + Client）
index.js / client.js      │ —— 位于仓库根目录，可直接用 GitHub 地址安装
icon.svg / locale/        ┘
core/                     Go 核心程序（单文件，内嵌 frpc）
scripts/                  fetch_frpc.py / build_core.py
docs/                     架构说明（ARCHITECTURE.md）+ 插件详情（DETAIL.md）
.github/workflows/        CI + Release
```

## 已知限制

- 无独立 Web UI（核心只有终端 + HTTP API）。
- 无安装程序、无开机自启（可由智能体/用户自行设置）。
- 仅支持 ChmlFrp 这一家。
- 一键启动仅支持官方命令行参数/启动代码（暂不支持 `chmlfrp://` 深链）。
- 正式登录仅 SSO，不提供账号密码登录。

## 常见问题

- **Windows 双击后窗口一闪而过、或提示数据目录 Access is denied**：多为安全软件（如 360 安全卫士）拦截了未知程序的写文件操作。请把 `chmlfrp.exe` 加入信任/白名单后重试，或使用 `--data-dir <可写目录>` 指定数据目录。程序在启动失败时会弹窗显示具体错误。
- **中文显示乱码**：v0.1.2 起已在 Windows 控制台设置 UTF-8（65001）。
- **端口 19600 被占用**：交互界面会提示换端口 / 结束占用进程重试 / 退出；脚本模式可用 `--port`。

## 许可证

MIT

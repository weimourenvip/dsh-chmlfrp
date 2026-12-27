# dsh-chmlfrp

在 DSH 中通过 ChmlFrp SSO 登录并管理隧道的第三方开源插件（与 ChmlFrp 官方无隶属关系）。

## 组成

- **本插件（dsh-chmlfrp）**：保存 ChmlFrp SSO 凭据（access/refresh token，存于 DSH credentials），注册 13 个 `chmlfrp_*` 工具，提供连接与登录页面。
- **核心程序（chmlfrp）**：独立进程，内嵌 ChmlFrp 官方 frpc，负责 frpc 的启停、日志与本地 HTTP API。**不包含在本插件内，需要单独获取并运行。**
- 两者通过核心程序在终端输出的连接地址通信。该地址包含 session token（每次核心启动重新生成，重启后失效）与 renew token（持久保存，用于自动续期）。

## 前置条件

- DSH >= 0.3.0-rc.5
- 已获取并运行核心程序（见下节）
- 拥有 ChmlFrp 账号（创建隧道需完成实名认证）

## 获取并运行核心程序

最简单的方式：在插件页面「核心程序」栏点击【下载核心程序】按钮（按当前系统自动选择对应文件），浏览器会开始下载；下载后运行它，终端会打印连接地址。

也可手动从 GitHub Release 下载：`chmlfrp-windows-<arch>.exe` 或 `chmlfrp-linux-<arch>.tar.gz`。
可用 arch：Windows `386/amd64/arm64`；Linux `386/amd64/arm/arm64/mips/mipsle/mips64/mips64le/riscv64`。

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

（其他架构把文件名里的 `amd64` 换成对应 arch 即可。）

## 使用步骤

1. 启动核心程序，复制终端打印的连接地址。
2. 本页「核心程序」→ 粘贴地址 → 测试连接 → 保存并连接。
3. 「账号（ChmlFrp SSO）」→ 打开授权页 → 登录后把浏览器回跳的完整地址粘贴回来 → 提交并登录。
4. 之后可通过本页或 `chmlfrp_*` 工具查看/创建/修改/删除/启动/停止隧道。

## 数据与权限

- SSO 凭据保存在 DSH credentials；核心程序不保存 SSO token。
- 核心程序默认监听 `0.0.0.0:19600`，使用明文 HTTP + 令牌鉴权；连接地址等同于控制凭据，请勿公开。
- `chmlfrp_delete` 会删除隧道且不可恢复；`chmlfrp_start` 等操作会启动本机 frpc 进程。

## 限制与注意事项（v0.1.2）

- 仅支持 ChmlFrp；仅支持 SSO 登录（不提供账号密码登录）。
- 一键启动支持官方命令行参数（`-u/-p`、`-c`）转发；不解析 `chmlfrp://` 深链。
- 核心程序无 Web UI、无安装程序、无开机自启。
- 核心程序收到退出信号时默认停止本进程启动的 frpc（`--keep-frpc` 可保留）。
- Windows 若双击后窗口一闪而过 / 提示数据目录 Access is denied：多为安全软件（360 等）拦截，请加入信任/白名单，或用 `--data-dir` 指定可写目录；v0.1.2 起启动失败会弹窗显示错误。
- 工具调用遵循 DSH 的权限与审批设置。

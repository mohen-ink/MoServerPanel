# MoServerPanel

面向个人服务器的**单文件、低占用、跨平台**轻量级管理面板。Windows 与 Linux 分别构建原生可执行文件，目标机无需安装开发环境或 Docker。

## 核心功能

* **单文件分发**：Go 后端内嵌 React 前端静态资源；Windows 版内嵌官方 Nginx，Linux 版使用系统 Nginx，不携带 Windows Nginx 资源。
* **端口通行（系统防火墙）**：
  * 可视化增删改、启停面板托管的入站端口规则（支持 TCP/UDP、端口段、来源 IP/CIDR 白名单与备注），以 `MoServerPanel` 分组及 `MSP-` 前缀安全隔离。
  * 实时扫描本机监听端口与对应进程（支持一键放行），并支持查看系统已有入站规则。
* **Nginx 反向代理与 SSL 证书**：
  * 托管面板独立 Nginx 实例的启停、开机自启与运行日志查看，不接管 Linux 发行版的 nginx.service。
  * 可视化配置 HTTP/HTTPS 反向代理、WebSocket 透传、真实 IP 请求头、强制 301 跳 HTTPS 与自定义指令；每次应用前自动执行 `nginx -t` 校验，失败自动回滚。
  * 支持手动上传 PEM 证书以及 **Let's Encrypt (ACME)** 自动签发（HTTP-01 / Cloudflare DNS-01 / 阿里云 DNS-01）与到期前 30 天自动续期。
* **内置 SSH / SFTP 服务（仅 Windows）**：
  * 纯密码登录、独立账号体系（无需修改 Windows 系统密码），基于 Windows ConPTY 与 `pkg/sftp`，兼容 Xshell / Tabby / FinalShell / WinSCP / OpenSSH。
  * 内置防爆破 IP 自动封禁、活跃连接实时查看与一键断开。
* **系统概览与网页终端**：
  * 实时 CPU / 内存 / 磁盘 / 网络速率监控。
  * 内置基于 `xterm.js` + ConPTY 的浏览器网页终端（支持 PowerShell / CMD）。
  * 现代 WebUI，支持浅色 / 深色 / 跟随系统三种主题及移动端响应式布局。

---

## 平台支持

| 平台 | 已提供能力 | 当前限制 |
| --- | --- | --- |
| Windows 10/11、Server 2019/2022/2025 AMD64 | Defender 防火墙、RDP、内置 SSH/SFTP、PowerShell/CMD、内嵌 Nginx、证书和事件审计 | 保留 `%ProgramData%\MoServerPanel` 及旧 JSON 格式；本机仅验证 Windows 11 |
| Debian 12/13、Ubuntu 22.04/24.04 AMD64 | systemd、监控、原生 Nginx、证书、系统防火墙、可选 fail2ban、系统 OpenSSH 共存 | 开发版，待 Linux 原生验证。无 RDP、内置 SSH/SFTP、Windows 审计或网页终端 |
| Linux ARM64 | 与 AMD64 共用 Linux 实现 | 暂仅交叉编译，未运行验证 |

Linux 默认监听 `127.0.0.1:8900`，安装时选择“所有网卡”即可监听 `0.0.0.0`。默认数据目录为 `/var/lib/mo-server-panel`，可用 `--data-dir` 或 `MSP_DATA_DIR` 指定。

## 快速开始

### 1. 下载运行

前往本仓库的 [GitHub Releases](https://github.com/mohen-ink/MoServerPanel/releases) 页面下载对应平台产物（可对照 `SHA256SUMS.txt` 校验）：`mo-server-panel.exe`、`mo-server-panel-linux-amd64` 或 `mo-server-panel-linux-arm64`。

> **权限提示**：修改 Windows 防火墙规则及监听 80/443 低端口需要**管理员权限**，建议以管理员身份运行或直接注册为 Windows 系统服务。

```powershell
# 前台运行（默认监听 0.0.0.0:8900，默认数据目录为 C:\ProgramData\MoServerPanel）
.\mo-server-panel.exe

# 自定义监听端口与数据目录
.\mo-server-panel.exe --port 8900 --data-dir D:\MoServerPanel\data

# 注册为开机自启 Windows 系统服务（需管理员 PowerShell）
.\mo-server-panel.exe service install --port 8900

# 服务管理
.\mo-server-panel.exe service status
.\mo-server-panel.exe service start
.\mo-server-panel.exe service stop
.\mo-server-panel.exe service uninstall

# 忘记面板密码时在服务器本地重置
.\mo-server-panel.exe reset-password --password YourNewPassword123

# 从 GitHub Releases 检查并自动更新（支持 --check 仅检查）
.\mo-server-panel.exe update
```

首次启动后访问 `http://<服务器IP>:8900`，按引导完成管理员账号初始化即可使用。

### 2. 命令行参数与环境变量

| 参数 / 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `--addr` | `0.0.0.0` | 覆盖面板监听地址 |
| `--port` | `8900` | 覆盖面板监听端口 |
| `--data-dir` | `%ProgramData%\MoServerPanel` | 指定数据目录路径（最高优先级） |
| `MSP_DATA_DIR` | — | 通过环境变量指定数据目录（次于 `--data-dir`） |

### 3. 数据目录结构

默认数据统一保存在 `C:\ProgramData\MoServerPanel`（程序与数据分离，移动或替换 `mo-server-panel.exe` 不会丢失配置，且避免中文路径导致的 Nginx 兼容问题）：

```text
C:\ProgramData\MoServerPanel\
├── store\                  # 面板配置、反代站点、防火墙规则及证书元数据
├── certs\                  # SSL/TLS 证书与私钥文件
├── acme-accounts\          # Let's Encrypt ACME 账户信息
├── acme-webroot\           # ACME HTTP-01 验证目录
├── nginx\                  # 自动解压的内嵌 Nginx 程序、配置与日志
└── ssh_host_ed25519_key    # 内置 SSH 服务主机私钥
```

---

## 从源码构建与发版

### 本地构建

本机需安装 **Go（1.26+）** 与 **Node.js（推荐 22）**。只构建 Windows 时运行：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1
```

跨平台一次构建（前端只构建一次）：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build-all.ps1
```

多平台产物位于 `release/`。构建 Windows 时自动获取并嵌入官方 Windows Nginx；Linux 二进制不嵌入 Windows Nginx。

### Linux 安装

从 `v0.2.1` 起支持一键安装。使用 `v0.2.0` 时请参考[旧版安装流程](https://github.com/mohen-ink/MoServerPanel/blob/v0.2.0/README.md#linux-安装)。

根据登录方式选择以下一条命令安装最新正式版。脚本根据主机架构下载 AMD64 或 ARM64 程序。安装时检查程序版本及安装命令支持情况，不下载或验证哈希文件。请使用可信来源。

```bash
# root 直接登录
curl -fsSL https://github.com/mohen-ink/MoServerPanel/releases/latest/download/install-linux.sh | bash

# 普通用户登录
curl -fsSL https://github.com/mohen-ink/MoServerPanel/releases/latest/download/install-linux.sh | sudo bash
```

面板沿用登录账号运行。直接用 root 安装就以 root 运行，通过 sudo 安装则使用原登录账号。

首次安装时输入端口，选择“仅本机”或“所有网卡”，再设置 `admin` 密码。密码留空按回车即可随机生成。安装结束后，终端显示面板地址、账号和密码，打开面板即可登录。

**离线安装**时，将同一版本的 `install-linux.sh` 和对应架构的二进制放在同一目录，也可将程序路径作为脚本的第一个参数传入。下面的命令以普通用户为例，root 可省略 `sudo`。

```bash
sudo bash install-linux.sh
sudo mo-server-panel service status
sudo journalctl -u mo-server-panel.service -n 100 --no-pager
```

无人值守安装示例为 `sudo MSP_NONINTERACTIVE=1 MSP_ADDR=127.0.0.1 MSP_PORT=9000 bash install-linux.sh`。首次安装会随机生成密码。重装会重启服务，保留原账号、密码和监听设置。

1. 直接运行二进制文件时，首次打开面板即可在网页设置管理员账号和密码。
2. `/etc/mo-server-panel/data-dir` 记录数据目录。systemd 限制面板进程的写入范围和系统权限。防火墙、fail2ban 和网页升级通过仅运行账号可读写的本机 Unix socket 按需调用控制服务。
3. `sudo mo-server-panel service start|stop|restart|status` 管理面板。系统服务安装方式支持网页更新；受限服务独立从 GitHub 重新检查最新版本，要求平台匹配、SHA256 和版本自检，保留 `.old`，服务启动检查失败时尝试恢复。前台运行请使用 `mo-server-panel update --check` 和 `mo-server-panel update`，更新后自行重启。不要同时启动多次升级。
4. Debian 和 Ubuntu 用户可在「Nginx 反代」点击「一键安装」。已有 Nginx 时直接复用程序。全新安装时，脚本会停用本次软件包安装创建的默认服务，启动面板独立实例。HTTP-01 需要对应域名能访问面板实例的 80 端口。
5. 卸载使用 `sudo bash uninstall-linux.sh` 并确认。默认保留数据、面板创建的安全规则和 fail2ban 配置，不删除系统账号。需要移除规则时先在面板内删除相应规则、禁用专属 jail。nftables 和 iptables 运行时规则依靠面板启动恢复，不写系统全局持久化文件。

### Linux 网络与安全

- `GET /api/system/capabilities` 提供平台和功能标记。端口通行优先使用已启用的 UFW 或 firewalld（默认区域），否则识别现有 iptables INPUT 规则、nftables 或 iptables。两个前端同时启用、权限不足或无法可靠检测时，不提供写入。安装组件后请稍候刷新页面。不会自动开启系统防火墙或修改默认策略。
- 「端口规则」的状态按协议和端口匹配本机监听进程。悬停可查看进程和 PID。「启用」开关控制防火墙规则。
- iptables 和 ip6tables 的 INPUT 链中，普通 TCP/UDP 端口规则（ACCEPT、DROP）可直接编辑、启停和删除。修改作用于当前运行规则，持久化沿用系统原有方式。复杂匹配和自定义链跳转在「其他系统规则」中查看。
- 「入侵防护」支持一键安装并启动 fail2ban、分别设置面板和 SSH 防护策略、维护 IP 白名单、按来源解封。封禁时长默认 `0`（永久），正整数表示秒数。保存已启用的面板防护策略时，同步更新面板登录封禁时长。SSH 策略写入 `/etc/fail2ban/jail.d/zz-mo-server-panel-sshd.local`，面板策略写入 `/etc/fail2ban/jail.d/mo-server-panel.local`。
- 面板只记录真实 TCP 对端的认证失败，不信任请求头；SSH 隧道及本机代理不会提供远端客户端地址。fail2ban、面板应用层限流、手动防火墙封禁彼此独立，不会通过同步清空其他来源的封禁。保留系统 OpenSSH 原配置。

### GitHub Actions 自动构建发布

仓库已配置 [.github/workflows/release.yml](.github/workflows/release.yml)：

推送分支（包括 `main`）或创建、更新 PR 均不会触发此工作流。

工作流运行时，Windows 构建一次前端并生成三个二进制。Ubuntu 22.04/24.04 测试 systemd、隔离网络命名空间中的 nftables 和安装卸载。Debian 12/13 容器限制为 2 CPU、2 GiB，执行 Go 测试、前台运行和 30 秒主进程 RSS/CPU 采样。容器测试不能替代完整的 VPS 验收。

* **推送版本 Tag 自动发版**：仅推送 `v*` 标签且所有测试作业通过后发布三个二进制、两个 Linux 脚本和 `SHA256SUMS.txt`。
* **手动触发测试构建**：在 GitHub 仓库的 **Actions → Build & Release → Run workflow** 中运行构建和测试，可下载构建产物，不会发布版本。

```powershell
git tag v0.1.0
git push origin v0.1.0
```

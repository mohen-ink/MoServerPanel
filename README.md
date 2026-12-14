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
  * 网页终端基于 `xterm.js`。Windows 通过 ConPTY 支持 PowerShell / CMD。Linux 面板以 `root` 运行时，通过 PTY 提供 `root` 终端（Bash / sh）。
  * 现代 WebUI，支持浅色 / 深色 / 跟随系统三种主题及移动端响应式布局。

---

## 平台支持

| 平台 | 已提供能力 | 说明 |
| --- | --- | --- |
| Windows 10/11、Server 2019/2022/2025（AMD64） | Defender 防火墙、RDP、内置 SSH/SFTP、网页终端（PowerShell / CMD）、内嵌 Nginx、SSL 证书、入侵防护与安全审计 | 默认数据目录 `%ProgramData%\MoServerPanel` |
| Debian 12/13、Ubuntu 22.04/24.04（AMD64 / ARM64） | systemd 服务、系统监控、Root 网页终端（Bash / sh）、系统 Nginx、SSL 证书、端口通行、Fail2Ban 入侵防护 | 默认数据目录 `/var/lib/mo-server-panel`，与系统 OpenSSH 共存 |

Linux 默认监听 `127.0.0.1:8900`，安装时选择“所有网卡”即可监听 `0.0.0.0`，数据目录可通过 `--data-dir` 或 `MSP_DATA_DIR` 指定。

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

## 多机联邦管理（Fleet）

主控和节点共用同一个面板程序。只需给主控提供一个公网入口，建议用 Nginx 反代 HTTPS。节点主动连接主控，默认的纯受管模式不监听本机面板端口，无需开放任何公网入站端口，也不用设置本机面板密码。

1. 在主控的「面板设置 → 多机联邦」中启用多机主控模式，填好节点可访问的对外地址并保存。使用 Nginx 时，展开卡片中的参考配置，转发 WebSocket 连接。
2. 打开「多机总览 → 添加节点」，填写节点名称，生成一键命令。接入码一次有效，10 分钟后过期。
3. 在目标机用 Linux 终端或管理员 PowerShell 运行对应命令。已安装支持 Fleet 的版本可选择「已安装面板」。节点上线后点击「立即管理」。

也可以在节点上使用命令行（Windows 请用 `.\mo-server-panel.exe`）：

```bash
mo-server-panel fleet join --hub https://panel.example.com --token-stdin --managed-only  # 从标准输入读取接入码
mo-server-panel fleet status  # 查看模式、主控地址和节点 ID
mo-server-panel fleet leave   # 退出联邦，恢复单机模式
```

执行 `join` 或 `leave` 后重启面板服务。使用自定义数据目录时，各子命令需指定相同的 `--data-dir`。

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

根据登录方式执行以下命令即可一键安装最新正式版（自动识别 AMD64 / ARM64）：

```bash
# root 直接登录
curl -fsSL https://github.com/mohen-ink/MoServerPanel/releases/latest/download/install-linux.sh | bash

# 普通用户登录
curl -fsSL https://github.com/mohen-ink/MoServerPanel/releases/latest/download/install-linux.sh | sudo bash
```

面板以单一 `root` systemd 服务（`mo-server-panel.service`）运行；从旧版本升级覆盖安装时会自动清理遗留的 `mo-server-panel-control.socket` 与 `mo-server-panel-control@.service`。

首次安装按提示设置端口、监听地址与 `admin` 密码（留空回车自动生成随机密码），安装完成后终端会直接输出访问地址与登录凭证。

**离线安装**：将同版本的 `install-linux.sh` 与对应架构二进制放在同一目录运行即可（也可将二进制路径作为第一个参数传入）：

```bash
sudo bash install-linux.sh
sudo mo-server-panel service status
sudo journalctl -u mo-server-panel.service -n 100 --no-pager
```

**无人值守安装**：`sudo MSP_NONINTERACTIVE=1 MSP_ADDR=127.0.0.1 MSP_PORT=9000 bash install-linux.sh`（首次安装自动生成随机密码；重复执行时保留原账号、密码和监听设置）。

- **服务与更新**：使用 `sudo mo-server-panel service start|stop|restart|status` 管理服务；systemd 安装方式支持在网页端一键更新（自动复用面板代理设置，校验 ELF 与 SHA256，保留 `.old` 备份供失败回滚）；命令行可执行 `mo-server-panel update` 检查或升级。
- **一键安装组件**：Debian / Ubuntu 可在「Nginx 反代」和「入侵防护」页面一键安装 Nginx 与 Fail2Ban。Nginx 运行为面板独立实例，不接管发行版默认配置。
- **卸载**：执行 `sudo bash uninstall-linux.sh`，默认保留数据目录、已有防火墙规则与 Fail2Ban 配置。

### Linux 端口通行与入侵防护

- **端口通行**：自动识别并接入宿主机当前防火墙（UFW、firewalld、iptables / ip6tables、nftables），支持按监听进程查看端口状态；`iptables` / `ip6tables` 的 INPUT 链普通端口规则可直接编辑、启停和删除。
- **入侵防护**：基于 Fail2Ban 分别管理面板登录和 SSH 防护策略（支持永久封禁、常用时长预设与白名单），策略写入 `/etc/fail2ban/jail.d/mo-server-panel.local` 和 `/etc/fail2ban/jail.d/zz-mo-server-panel-sshd.local`，同时保持系统 OpenSSH 配置不变。

### GitHub Actions 自动构建发布

仓库已配置 [.github/workflows/release.yml](.github/workflows/release.yml)，负责 Windows / Linux（AMD64 & ARM64）三端自动构建与发布：

* **推送版本 Tag 自动发版**：推送 `v*` 标签后自动打包并发布三个二进制、Linux 安装/卸载脚本与 `SHA256SUMS.txt`。
* **手动触发构建**：在 GitHub 仓库 **Actions → Build & Release → Run workflow** 中可手动触发构建并下载产物（不会发布 Release）。

```powershell
git tag v0.1.0
git push origin v0.1.0
```

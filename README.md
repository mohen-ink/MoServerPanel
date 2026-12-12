# MoServerPanel

面向个人服务器的**单文件、低占用、跨平台**轻量级管理面板。Windows 与 Linux 分别构建原生可执行文件，目标机无需安装开发环境或 Docker。

## 核心功能

* **单文件分发**：Go 后端内嵌 React 前端静态资源；Windows 版内嵌官方 Nginx，Linux 版使用系统 Nginx，不携带 Windows Nginx 资源。
* **端口通行（Windows 防火墙）**：
  * 可视化增删改、启停面板托管的入站端口规则（支持 TCP/UDP、端口段、来源 IP/CIDR 白名单与备注），以 `MoServerPanel` 分组及 `MSP-` 前缀安全隔离。
  * 实时扫描本机监听端口与对应进程（支持一键放行），并支持查看系统已有入站规则。
* **Nginx 反向代理与 SSL 证书**：
  * 全权托管内嵌 Nginx 启停、开机自启与运行日志查看。
  * 可视化配置 HTTP/HTTPS 反向代理、WebSocket 透传、真实 IP 请求头、强制 301 跳 HTTPS 与自定义指令；每次应用前自动执行 `nginx -t` 校验，失败自动回滚。
  * 支持手动上传 PEM 证书以及 **Let's Encrypt (ACME)** 自动签发（HTTP-01 / Cloudflare DNS-01 / 阿里云 DNS-01）与到期前 30 天自动续期。
* **内置 SSH / SFTP 服务**：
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
| Windows AMD64 | 保留 Windows 防火墙、RDP、内置 SSH/SFTP、网页终端、Windows Nginx、证书及安全审计 | 原有 Windows 功能继续使用原数据目录 `%ProgramData%\\MoServerPanel` |
| Linux AMD64 | systemd 面板服务、系统监控、Linux PTY 网页终端、原生 Nginx 配置管理基础、证书/ACME 代码路径 | 暂无防火墙/RDP/Fail2Ban/内置 SSH；Nginx、证书部署及安装升级流程尚需 Debian/Ubuntu 实机验收 |
| Linux ARM64 | 可交叉构建和分发 | 尚未运行时验证 |

Linux 新配置默认监听 `127.0.0.1:8900`。首次配置后如需远程访问，请通过 SSH 隧道或在确认网络防护后自行改为公网监听地址。Linux 默认数据目录为 `/var/lib/mo-server-panel`，可继续用 `--data-dir` 或 `MSP_DATA_DIR` 覆盖。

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

本机需安装 **Go（1.26+）** 与 **Node.js（20+）**。构建所有目标时运行：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1
```

跨平台一次构建（前端只构建一次）：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build-all.ps1
```

多平台产物位于 `release/`。构建 Windows 时自动获取并嵌入官方 Windows Nginx；Linux 二进制不嵌入 Windows Nginx。

### Linux 安装

在 Debian/Ubuntu 目标机以 root 安装，脚本可重复执行并保留数据：

```bash
sudo bash scripts/install-linux.sh release/mo-server-panel-linux-amd64
```

管理服务使用 `mo-server-panel service status|start|stop|uninstall`。卸载程序可运行 `sudo bash scripts/uninstall-linux.sh`；该脚本保留 `/var/lib/mo-server-panel` 用户数据。

### GitHub Actions 自动构建发布

仓库已配置 [.github/workflows/release.yml](.github/workflows/release.yml)：

* **推送版本 Tag 自动发版**：推送以 `v` 开头的标签（如 `v0.1.0`，含 `-` 的如 `v0.1.0-beta.1` 会自动标记为 Pre-release）时，自动在 `windows-latest` 上完成前端编译、内嵌 Nginx 下载、Go 单文件构建、单元测试与 SHA256 校验，并创建 GitHub Release 上传 `mo-server-panel.exe` 和 `SHA256SUMS.txt`。
* **手动触发测试构建**：也可在 GitHub 仓库的 **Actions → Build & Release → Run workflow** 中手动触发构建并下载 Artifact。

```powershell
git tag v0.1.0
git push origin v0.1.0
```

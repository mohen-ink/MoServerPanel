# Changelog

本项目遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 规范，版本号遵循 [语义化版本 (SemVer)](https://semver.org/lang/zh-CN/)。

## [Unreleased]

## [0.2.8] - 2026-12-14

### Added
- **多机一键批量更新（支持全选与勾选）**：多机总览新增「批量更新」弹窗，自动检查最新版本并标注可更新节点，支持全选可更新/全选在线/逐台勾选；执行时优先并行更新所选被管节点并等待重连，最后再更新主控本机，避免中断远程隧道，并支持失败节点一键重试。

### Changed
- **Linux 入侵防护（Fail2Ban）后端真分页与缓存提速**：新增 `GET /api/system/fail2ban/bans` 服务端分页检索接口与 `GET /api/system/fail2ban?summary=1` 轻量摘要模式；为 Fail2Ban 状态读取加入 5 秒并发去重缓存（写操作即时失效）及 60 秒 SSH 策略缓存，前端首屏不再等待 `journalctl` 攻击日志即可秒开（旧版远程节点自动降级兼容）。

## [0.2.7] - 2026-12-14

### Added
- **SSL 证书异步实时进度**：证书申请与续期接入 `internal/jobs` 异步任务引擎，实时展示阶段百分比与 `lego` 验证日志流，刷新页面或切换菜单自动恢复任务进度；同时支持复用面板网络代理配置。
- **Docker 单容器编辑与安全重建**：容器列表支持直接编辑镜像、端口映射、目录/命名卷挂载、环境变量、网络、重启策略与启动命令并重建容器（先备份重命名原容器再重建，创建或启动失败自动回滚）。
- **入侵防护分页展示**：Linux 与 Windows 封禁名单及攻击日志列表统一加入分页与每页条数切换，解决数千条封禁记录全量渲染卡顿问题。

### Changed
- **DNS 账号明文回显**：点击编辑已有 DNS 账号时明文回显已保存的 API Token / AccessKey 并提供一键复制按钮，表格列表仍保留脱敏摘要。

### Fixed
- **Linux `iptables` 子链展开与智能插位**：自动展开展示 `INPUT` 中跳转的自定义子链（如 `1PANEL_BASIC*`）端口规则并支持直接编辑/启停；新增放行规则自动插入至兜底 `DROP` / `*_AFTER` 链之前，避免在默认拒绝策略下规则不生效。

## [0.2.6] - 2026-12-14

### Added
- **Nginx 静态网站支持**：站点新建/编辑新增「静态网站」模式，支持配置根目录、默认首页文件、SPA 路由回退（`try_files ... =404`）、敏感隐藏文件拦截（保留 `/.well-known/` 例外）及附加自定义指令局部反代，并加入 Linux 目录权限只读诊断与 Fleet 跨版本能力兼容。
- **Linux 轻量 Docker 与 Compose 管理（支持多机联邦 Fleet）**：
  - **容器与镜像运维**：基于标准库直连 `/var/run/docker.sock`（零新增第三方依赖），提供按需 5 秒后台 stats 缓存、容器启停/重启/删除、实时尾部日志、单容器创建（默认绑定 `127.0.0.1`）、镜像拉取与悬空清理。
  - **容器终端（Exec）**：抽取通用 PTY `StartCommand` 与前端 `TerminalView` 组件，支持容器内 `/bin/sh` / `/bin/bash` 交互终端，并纳入 Fleet 登出/节点吊销自动断连。
  - **Compose 编排管理**：自动发现机器上已有外部编排与 `/opt/moserverpanel/apps/` 托管项目，支持新建、只读查看与显式接管编辑（保存前 CLI 校验与自动备份）、异步 `up` / `pull + up` / `restart` / `down` 与实时日志追踪。
  - **一键安装与 `daemon.json` 配置**：Debian/Ubuntu（`amd64`/`arm64`）支持官方源/阿里云/清华源与直连/面板代理/自定义代理一键安装 Docker CE + Compose 插件（复用全局安装锁与异步任务日志）；新增「镜像源与代理」分页无损管理 `/etc/docker/daemon.json`（保留未知字段、`dockerd --validate` 校验及重启失败自动回滚）。
- **通用内存异步任务引擎（`internal/jobs`）**：统一承载镜像拉取、Compose 部署与 Docker 安装等长耗时操作，支持资源互斥、增量日志轮询与任务取消。

### Fixed
- 修复 Linux 以 root 运行面板时 `acme-webroot` 位于 `0700` 私有数据目录下可能导致 Nginx worker 访问 HTTP-01 验证文件返回 403 的隐患，改为使用 `/run/mo-server-panel-acme`。
- 修复 Nginx 全量重建配置时单个站点渲染失败可能误删原配置文件的问题。

## [0.2.5] - 2026-12-14

### Added
- **Linux 入侵防护（Fail2Ban）全面升级，对齐 Windows 版 UI/UX 体验**：
  - **后端能力补齐**：解析 `fail2ban-client status <jail>` 统计指标与 `get <jail> banip --with-time` 封禁/到期时间（兼容旧版降级）；新增手动封禁（`POST /api/system/fail2ban/ban`）、全部解封（`POST /api/system/fail2ban/unban-all`，同步清理面板内存限流）、白名单增删联动解封（`POST/DELETE /api/system/fail2ban/whitelist`，双 jail 失败自动回滚）与近 24 小时攻击日志/趋势/排行接口（`GET /api/system/fail2ban/events`，合并 systemd journal 与 `/var/log/fail2ban.log` 并去重）。
  - **前端界面统一**：重构 Linux 入侵防护页面为与 Windows 版一致的 4 张 KPI 概览卡 + 4 个 Tab 分区（封禁与黑名单、攻击日志与统计、白名单管理、防护策略），支持搜索与来源筛选、尝试用户名关联展示、24 小时认证失败趋势图、Top 8 攻击 IP / 爆破用户名排行、一键加白、手动封禁、全部解封与本地应急解封命令提示。

### Fixed
- 修复 `/fleet/install.ps1` 因 UTF-8 BOM 导致 Windows PowerShell 5.1 执行 `irm ... | iex` 报 `function` 无法识别的问题。

## [0.2.4] - 2026-12-14

### Added
- **单入口多机联邦管理（Fleet）**：主控与被管节点共用同一单文件程序，支持 `standalone` / `hub` / `agent` 三种运行模式，单机用户零破坏升级。
  - **反向安全隧道与鉴权边界**：基于 `coder/websocket` + `hashicorp/yamux` 由节点主动外连主控（完整复用面板网络代理配置），通过隧道专属内部 HTTP Server 与私有 Context 建立信任，纯受管节点（`managedOnly`）零公网端口暴露、免设本机管理员密码并自动禁用本机登录与初始化入口。
  - **全功能反向代理与网页终端透传**：主控支持通过 `/api/nodes/{id}/proxy/...` 透传目标节点全部业务 API 与 `xterm.js` 网页终端（兼容 Linux PTY 与 Windows ConPTY），登出或吊销节点时立即断开活跃远程会话，且隔离主控与节点 Cookie。
  - **多机总览大屏与跨平台节点切换**：新增「多机总览」页面（KPI 环形概览卡、实时刷新时间戳、全网速率、节点搜索与排序、响应式列表/卡片、一键直达终端与重命名/吊销/删除），侧边栏新增节点切换器并自动按目标节点平台能力切换 Linux / Windows 专属导航菜单。
  - **网页一键部署与 CLI 接入**：主控内置 `/fleet/install.sh` 与 `/fleet/install.ps1` 一键安装脚本（含旧版检测、SHA-256 校验及先接入后启服务），「添加节点」弹窗生成 Linux / Windows / 已安装面板三种一次性接入命令并自动检测上线；新增 `fleet join / leave / status` 子命令。

### Changed
- 面板设置页（本机视角）新增「多机联邦」开关卡片，支持运行期即时启停主控模式、配置主控对外地址，并附带可折叠的 Nginx WebSocket 反向代理参考配置。
- 将全站共享 `Select` 组件重构为自定义 Portal 圆角浮层下拉菜单，统一浅色/深色主题视觉质感，与输入框保持像素级高度对齐（`32px` / `36px`）并彻底消除 Chromium 原生双箭头与黑框下拉问题。
- 登录 Cookie 根据 `TLS` 或 `X-Forwarded-Proto: https` 自动设置 `Secure` 属性，兼顾 Nginx HTTPS 反代与本地 HTTP 调试。

### Fixed
- 修复切换至远程节点时设置页自更新轮询、修改密码、RDP/SSH 地址拼接、防火墙管理端口识别、Windows 防火墙默认自动放行端口及跨节点遗留确认框等 5 处本机假设问题。

## [0.2.3] - 2026-12-13

### Added
- Linux 正式支持基于 `xterm.js` + PTY 的 Root 网页终端（支持 Bash / sh 切换及完整交互环境）。

### Changed
- Linux 服务架构简化为单一 `root` systemd 服务（`mo-server-panel.service`），移除沙箱与 `control.socket` 提权代理层，覆盖安装与卸载时自动清理旧版遗留控制单元。
- 彻底拆分 `firewall`、`updater`、`security` 与 `api` 的双端平台文件，清除 Linux 构建中的 PowerShell 死代码与 Windows 假桩，并移除冗余的确认请求头与重复限流逻辑。
- 面板和 SSH 防护可直接选择永久封禁或常用时长，自定义封禁时长和统计周期可分别选择秒、分钟、小时或天。
- 精简 `README.md` 与前端页面文案，统一双端交互与放行提示。

### Fixed
- 修复 Linux 网页端与 CLI 自更新忽略面板代理设置的问题，并打通实时进度流、平滑重启与 `.old` 回滚路径。
- 修复 Linux 面板设置页中过时的忘记密码重置命令与软件更新说明。
- 修复 Linux 入侵防护页面两个策略表单的单选组重名与刷新重置问题。
- Linux 新装默认永久封禁；SSH 防护和面板防护的封禁时长填 `0` 表示永久，也可按秒设置临时封禁，保留已有策略的时长。

## [0.2.2] - 2026-12-13

### Added
- 端口规则新增「状态」列，按 TCP、UDP 和端口范围显示监听进程，规则启用开关单独显示。
- 可直接编辑、启停和删除 iptables、ip6tables 的 INPUT 链中已有的普通 TCP/UDP 端口规则。复杂匹配和链跳转保留原样。
- Debian 和 Ubuntu 支持一键安装 fail2ban 和 Nginx。入侵防护新增 SSH 策略、白名单及按来源解封。

### Changed
- Linux 安装时创建面板管理员 `admin`。密码可自设，留空则随机生成。安装结束显示地址、账号和密码，重装保留原登录信息。
- 选择“所有网卡”后监听 `0.0.0.0`。移除首次设置的本机连接和确认码要求。
- Linux 端口通行页面分为「端口规则」「IP 规则」和「监听端口」。精简防火墙、入侵防护和 Nginx 页面的操作提示。
- 以 root 安装时，systemd 服务增加 Nginx 切换工作进程身份、设置临时目录归属和发送信号所需的权限。已有服务需用原安装账号重新执行安装脚本才能更新服务配置。

## [0.2.1] - 2026-12-12

### Added
- Linux 支持一键安装。首次安装可选择端口和监听范围，默认仅监听 `127.0.0.1:8900`。完成后显示 SSH 隧道、首次初始化和服务管理指引。

```bash
# root 直接登录
curl -fsSL https://github.com/mohen-ink/MoServerPanel/releases/latest/download/install-linux.sh | bash

# 普通用户登录
curl -fsSL https://github.com/mohen-ink/MoServerPanel/releases/latest/download/install-linux.sh | sudo bash
```

### Changed
- 安装脚本按架构下载最新正式版，也可使用同目录下的本地程序离线安装。安装时不再下载或验证 SHA256 校验文件。面板自更新仍校验 SHA256。
- Linux 安装不再创建系统账号。通过 `sudo` 安装时沿用原登录用户，直接以 `root` 安装时使用 `root`。已有账号不会被删除。
- 重装保留已保存的监听地址和端口。从 0.2.0 迁移时请确认运行账号可以读写原数据目录，脚本不会自动更改已有文件的归属。

## [0.2.0] - 2026-12-12

MoServerPanel 首次支持 Linux。Windows 用户继续使用 `mo-server-panel.exe`。Linux 用户请按架构下载二进制文件，将它与 `install-linux.sh`、`SHA256SUMS.txt` 放在同一目录，运行 `sudo bash install-linux.sh`。

### Added
- 提供 Linux AMD64 和 ARM64 单文件程序及安装、卸载脚本。面板通过 systemd 管理服务，使用 Unix socket 按需执行特权操作。
- Linux 默认仅监听 `127.0.0.1:8900`，数据保存在 `/var/lib/mo-server-panel`。首次设置时请在服务器上读取 `/var/lib/mo-server-panel/store/setup-code` 中的一次性确认码。
- Linux 系统监控增加 Swap 和平均负载。反向代理使用系统安装的 Nginx，面板独立管理实例和配置。
- Linux 防火墙支持 UFW、firewalld、nftables 和 iptables，可管理端口规则和手动封禁 IP。
- 支持查看 fail2ban 状态、jail 和封禁记录，管理面板专属策略、白名单和解封操作。其他 jail 只读。
- 新增 `/api/system/capabilities` 接口。前端菜单和后端路由按平台能力开放。

### Changed
- 更新检查按系统和架构选择附件。Linux 升级时校验架构、SHA-256 和程序版本，支持通过 systemd 执行升级和失败回滚。
- 面板托管的 Nginx 配置在变更前自动备份并采用原子写入。证书续期部署失败时恢复旧文件。
- 网页终端按需加载，系统监控复用采样结果。
- Go 模块路径统一为 `github.com/mohen-ink/MoServerPanel`。三个平台的构建共用一份前端产物，标签发布前运行 Windows、Ubuntu 和 Debian 测试。

### Limitations
- Linux 使用系统 OpenSSH，不提供 RDP、内置 SSH/SFTP、网页终端或 Windows 账户审计；不接管系统 nginx.service。
- Linux AMD64 已在 Ubuntu 22.04/24.04 虚拟机和 Debian 12/13 容器中通过 CI 测试。ARM64 仅验证了交叉编译。防火墙与 fail2ban 联动、真实证书签发和升级失败恢复仍待实机验证。

## [0.1.8] - 2026-12-06

### Added
- **Nginx 反代站点与 SSL 证书智能联动**：
  - 「绑定域名」输入框支持下拉选择已有 SSL 证书覆盖的域名（支持精确域名与泛域名 `*.example.com`），键入子域名前缀时自动推荐基于泛域名证书的补全建议，点选后自动关联对应证书并联动启用 HTTPS（默认端口自动由 80 切换为 443）。
  - 证书列表按匹配度与有效期自动排序标注，实时校验证书是否覆盖全部绑定域名及过期/临期提醒；无匹配证书时可在新建/编辑站点弹窗内直接发起 **Let's Encrypt (ACME)** 免费证书申请，签发成功后自动回填绑定，无需离开当前表单。
- **Nginx 反代站点与 Windows 防火墙端口联动**：
  - 新建/编辑站点弹窗新增「Windows 防火墙端口联动」状态展示与自动放行开关（管理员权限下默认开启），保存站点时由后端自动检测并放行缺失的 TCP 监听端口（开启「301 跳转 HTTPS」时同步包含 80 端口），已有公网放行规则（含多端口与端口段）自动去重不重复创建。
  - 反代站点列表直观展示每个站点监听端口的防火墙放行状态，新增 `POST /api/nginx/sites/{id}/allow-firewall` 接口供一键补齐放行全部缺失端口。
- **浏览器标签页品牌图标**：新增与面板品牌风格一致的 SVG Favicon 图标。

## [0.1.7] - 2026-12-06

### Added
- **远程桌面本地账户锁定检测、一键解锁与锁定策略管理**：在「远程运维 → 远程桌面」页面接入 Windows 原生 `netapi32.dll`（`NetUserEnum` / `NetUserSetInfo` / `NetUserModalsGet` / `NetUserModalsSet`）：
  - 实时检测所有本地 Windows 账户的锁定状态（`UF_LOCKOUT`）与连续错误密码计数（`badPwCount`），发现被锁定账户时顶部自动告警并支持一键解锁单个或全部锁定账户。
  - 新增「Windows 账户锁定策略」管理卡片，支持一键关闭系统级账户锁定（等价于 `net accounts /lockoutthreshold:0`，彻底避免分布式肉鸡爆破将管理员账户锁死），或自定义锁定阈值、锁定时长与复位观察窗口。
- **WebUI 一键开启 Windows 防火墙（含防锁死护栏）**：在「网络与安全 → 入侵防护」页面的防火墙未开启告警横幅中新增「一键开启防火墙」按钮与引导弹窗，支持展示域 / 专用 / 公用三个配置集状态，可选开启当前活动配置集或全部配置集；开启前默认自动检测并放行当前面板端口、RDP 端口及运行中的内置 SSH 端口（任一放行失败立即中止以防锁死），开启后通过 COM 接口立即同步全部 Fail2Ban 封禁规则。

## [0.1.6] - 2026-12-06

### Changed
- **入侵防护默认封禁时长调整为永久**：RDP / 内置 SSH / Web 面板默认防爆破策略、手动封禁弹窗及 RDP 登录审计页快捷封禁的默认时长均调整为永久封禁（仍支持在策略中自定义为临时封禁）。

### Fixed
- **修复编辑/开关/删除单协议防火墙规则报错 `exit status 1`**：`removeWinRule` 改为先通过 `Get-NetFirewallRule -ErrorAction SilentlyContinue` 查询实际存在的规则再删除，修复单协议（TCP / UDP）规则因不存在 `-UDP` 后缀规则导致 PowerShell 末条命令返回非零退出码的问题，并补充回归单元测试。

## [0.1.5] - 2026-12-06

### Added
- **入侵防护（Fail2Ban）中心**：在「网络与安全 → 入侵防护」中提供统一的防爆破防护，同时覆盖 **RDP 远程桌面**、**内置 SSH / SFTP** 与 **Web 面板登录**：
  - 基于 Windows 原生 `wevtapi.dll`（`EvtSubscribe`）实时订阅 `Security (Event ID 4625)` 与 `RdpCoreTS/Operational (Event ID 140)`，内置跨源 1 对 1 去重机制，零 PowerShell 轮询开销。
  - 通过原生 Windows 防火墙 **COM 接口（`HNetCfg.FwPolicy2`）** 毫秒级下发拦截规则，按 `MoServerPanel` 分组与 `[MSP] Fail2Ban ` 前缀隔离并按每条规则 200 个 IP/CIDR 分片聚合，避免规则膨胀。
  - 支持各模块独立开关与固定/永久封禁阈值、按模块切换「全端口封禁」或「仅封禁目标端口」、自动检测 Windows 防火墙开启状态及 4625 登录失败审核策略（提供一键开启按钮）。
  - 支持防误封白名单（固定免疫本机回环、可开关局域网私网段豁免、自定义 IP/CIDR 与「一键加入当前访问 IP」）、手动封禁/转永久/清空、近 24 小时攻击趋势图、高频攻击 IP / 被爆破用户名排行与审计日志，并在「系统概览」页新增入侵防护状态卡片。
- **远程桌面管理（RDP）**：在「远程运维 → 远程桌面」中支持修改 RDP 注册表端口（可选先自动放行新端口 TCP/UDP 防火墙规则、支持带依赖服务处理的 `TermService` 安全重启，并自动联动更新端口级 Fail2Ban 规则）、基于 WTS API 查看当前在线/挂起会话并支持断开或强制注销，以及查看近期成功/失败 RDP 登录审计并一键封禁来源 IP。
- **本地命令行应急解封**：新增 `mo-server-panel.exe unban <IP|CIDR|all> [--data-dir ...]` 命令，在误封锁定时可在服务器本地直接清理封禁记录并同步移除 Windows 防火墙封禁规则。

### Changed
- 「面板设置」页移除旧版简易内存封禁列表，所有防爆破封禁与策略统一收敛至「入侵防护」页面管理；「SSH 服务」页封禁展示兼容永久封禁与统一策略。

### Fixed
- **修复无反代站点时 Nginx 随面板自启不生效的问题**：移除启动时必须存在反代站点的限制，为 Nginx 自启增加后台退避重试与启动状态检测，并修复前端切换自启开关时意外清空自定义路径的问题。

## [0.1.4] - 2026-11-22

### Fixed
- **修复自更新后台重启失败与设置页循环刷新**：移除 `spawnDetachedPowerShell` 中与 `CREATE_NO_WINDOW` 冲突导致 PowerShell 静默退出的 `DETACHED_PROCESS` 标志，改用 `-ExecutionPolicy Bypass -EncodedCommand` 执行重启脚本并增加服务启动重试与 30 秒超时兜底；前端重连检测改为严格校验 `/api/auth/status` 返回版本与目标版本一致后才提示成功并刷新页面，彻底避免旧进程未重启时每次进入「面板设置」反复刷新。

## [0.1.3] - 2026-11-22

### Added
- **网络代理设置与 Windows 系统代理支持**：在「面板设置」中新增「网络代理设置」，支持 `自动（环境变量 + Windows 系统代理）`、`手动指定代理地址（HTTP / HTTPS / SOCKS5）` 与 `直连` 三种模式，实时展示检测到的系统代理，保存后无需重启立即生效。
- **GitHub 更新支持代理**：WebUI 与命令行 `mo-server-panel.exe update` 均自动应用已配置的代理策略（解决 Windows 服务模式无法读取桌面用户系统代理的问题），CLI 另支持通过 `--proxy` 参数临时指定代理地址。

## [0.1.2] - 2026-11-22

### Added
- **DNS 服务商账号管理**：在「SSL 证书管理」页面新增「DNS 账号」标签页，支持预先添加、编辑和删除 Cloudflare（API Token）与阿里云 DNS（AccessKey）账号，凭证以脱敏形式展示，编辑时留空密钥自动保留原凭证，并禁止误删仍关联证书的账号。
- **ACME 申请与自动续期关联**：申请 Let's Encrypt 免费证书时可直接下拉选用已保存的 DNS 账号（支持在弹窗内快捷新建并自动选中）；手动续期与到期前 30 天后台自动续期均实时读取所关联 DNS 账号的最新凭证，更换 Token 只需修改一次账号即可全局生效。
- **证书设置与自动续期管理**：支持在证书列表中一键切换自动续期开关，并新增「编辑证书设置」弹窗，可随时修改证书名称、联系邮箱、自动续期策略或将旧内联凭证证书重新绑定至已保存的 DNS 账号。

## [0.1.1] - 2026-11-22

### Added
- **GitHub 自动更新**：支持在 WebUI「面板设置 → 软件更新」或通过命令行 `mo-server-panel.exe update [--check]` 从 GitHub Releases 检查并一键更新；下载过程显示实时进度，自动完成 PE 头与 `SHA256SUMS.txt` 完整性校验、新版本自检、Windows 安全原子替换及服务/前台平滑重启，并在重启后自动清理旧版 `.old` 文件。
- SSH / SFTP 与网页终端支持自定义**默认工作目录**，默认落在 `C:\ssh-tmp`（目录不存在时自动创建），避免 Windows 服务模式下落入 `C:\Windows\system32\config\systemprofile` 或 `System32`。

## [0.1.0] - 2026-11-22

### Added
- **单文件架构**：Go 后端内嵌 React 前端静态资源与官方 Windows 版 Nginx（`nginx-1.30.7`），编译产出单个 `mo-server-panel.exe`。
- **端口通行（Windows 防火墙）**：支持面板托管入站规则的增删改查与启停（以 `MoServerPanel` 分组和 `MSP-` 前缀隔离）、本机监听端口与进程扫描、一键放行及系统入站规则查看。
- **Nginx 反向代理与 SSL 证书**：托管内嵌 Nginx 启停与日志查看；可视化管理 HTTP/HTTPS 反向代理、WebSocket 透传、真实 IP 请求头、301 强制跳 HTTPS 及自定义配置，保存前自动 `nginx -t` 校验并失败回滚；支持手动上传 PEM 证书与 Let's Encrypt (ACME) 自动签发（HTTP-01 / Cloudflare DNS-01 / 阿里云 DNS-01）及到期前自动续期。
- **内置 SSH / SFTP 服务**：独立账号与纯密码认证，基于 Windows ConPTY 与 `pkg/sftp`，内置防爆破 IP 封禁与活跃会话管理。
- **系统概览与网页终端**：实时 CPU / 内存 / 磁盘 / 网络速率监控，内置基于 `xterm.js` + ConPTY 的浏览器网页终端（支持 PowerShell / CMD）。
- **Windows 系统服务与 CLI**：支持 `service install|uninstall|start|stop|status` 及本地 `reset-password` 重置管理员密码。
- **现代 WebUI**：基于设计令牌与 CSS 变量，支持浅色 / 深色 / 跟随系统三种主题、侧边栏分组导航、顶栏面包屑与移动端抽屉布局。
- **CI/CD 自动发版**：新增 `.github/workflows/release.yml`，推送 `v*` 标签自动构建发布 `mo-server-panel.exe` 与 `SHA256SUMS.txt`。

### Changed
- 应用名称统一为 **MoServerPanel**（可执行程序 `mo-server-panel.exe`、Windows 服务 `MoServerPanel`、防火墙前缀 `MSP-`）。
- 默认数据目录调整为 `%ProgramData%\MoServerPanel`（通常为 `C:\ProgramData\MoServerPanel`），支持通过 `--data-dir` 参数与 `MSP_DATA_DIR` 环境变量覆盖。

### Fixed
- 修复内置 SSH `exec` 命令在客户端未关闭 stdin 时等待 EOF 导致的超时死锁问题，并改用 PowerShell `-EncodedCommand` 执行命令。
- 修复 Windows 8.3 短路径（如 `RUNNER~1` / `PROGRA~1`）导致内嵌 Nginx 校验与启动失败的问题，初始化数据目录与自定义 Nginx 目录时自动展开为完整长路径。

[Unreleased]: https://github.com/mohen-ink/MoServerPanel/compare/v0.2.8...HEAD
[0.2.8]: https://github.com/mohen-ink/MoServerPanel/compare/v0.2.7...v0.2.8
[0.2.7]: https://github.com/mohen-ink/MoServerPanel/compare/v0.2.6...v0.2.7
[0.2.6]: https://github.com/mohen-ink/MoServerPanel/compare/v0.2.5...v0.2.6
[0.2.5]: https://github.com/mohen-ink/MoServerPanel/compare/v0.2.4...v0.2.5
[0.2.4]: https://github.com/mohen-ink/MoServerPanel/compare/v0.2.3...v0.2.4
[0.2.3]: https://github.com/mohen-ink/MoServerPanel/compare/v0.2.2...v0.2.3
[0.2.2]: https://github.com/mohen-ink/MoServerPanel/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/mohen-ink/MoServerPanel/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.8...v0.2.0
[0.1.8]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.7...v0.1.8
[0.1.7]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.6...v0.1.7
[0.1.6]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.5...v0.1.6
[0.1.5]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.4...v0.1.5
[0.1.4]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/mohen-ink/MoServerPanel/releases/tag/v0.1.0

# Changelog

本项目遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 规范，版本号遵循 [语义化版本 (SemVer)](https://semver.org/lang/zh-CN/)。

## [Unreleased]

### Added
- Linux amd64/arm64 构建、systemd 生命周期、按需 Unix socket 控制服务和本机一次性初始化码。
- Linux UFW、firewalld、nftables 和 iptables 后端，复用端口规则界面并支持独立 IP 封禁。
- 可选 fail2ban 服务、jail 与封禁查看、面板专属策略/白名单和解封；其他 jail 只读，不改系统 SSH。
- `/api/system/capabilities` 平台能力接口，前端菜单及 Windows 专属 API 按平台能力隔离。
- Linux 默认仅监听 `127.0.0.1`，默认数据目录为 `/var/lib/mo-server-panel`，并提供安装/卸载脚本。
- Linux 系统指标中的 Swap 与 Load Average，并为受管 Nginx 配置加入原子写入及变更前备份。

### Changed
- Windows/Linux 专属系统调用按 Go 平台文件隔离；更新检查按当前操作系统和架构选择发布附件。
- Go module 统一为 `github.com/mohen-ink/MoServerPanel`；Linux 构建排除内置 SSH/SFTP 和 RDP。按需加载网页终端，缓存监控采样。
- 多平台构建复用一次前端产物，增加 Linux 安装脚本及校验文件、Ubuntu 和 Debian CI，测试通过后才允许标签发布。
- Linux 更新校验架构、SHA256 和程序版本，支持 systemd 受限升级和失败回滚。证书续期部署失败时恢复旧文件。

### Limitations
- Linux 使用系统 OpenSSH，不提供 RDP、内置 SSH/SFTP、网页终端或 Windows 账户审计；不接管系统 nginx.service。
- Debian/Ubuntu、ARM64 原生运行、系统防火墙和 fail2ban 联动、证书签发、升级恢复和资源目标仍待实测。交叉编译和 CI 配置不代表已通过验收。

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

[Unreleased]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.8...HEAD
[0.1.8]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.7...v0.1.8
[0.1.7]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.6...v0.1.7
[0.1.6]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.5...v0.1.6
[0.1.5]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.4...v0.1.5
[0.1.4]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/mohen-ink/MoServerPanel/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/mohen-ink/MoServerPanel/releases/tag/v0.1.0

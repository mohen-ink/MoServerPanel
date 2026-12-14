import React, { useEffect, useState } from 'react';
import {
  Ban,
  CheckCircle2,
  Copy,
  History,
  Lock,
  LogOut,
  Monitor,
  RefreshCw,
  RotateCw,
  Save,
  Search,
  ShieldAlert,
  ShieldCheck,
  ShieldPlus,
  Unlock,
  Unplug,
  UserCheck,
  Users,
  XCircle,
} from 'lucide-react';
import {
  formatDate,
  LockoutPolicy,
  RDPAccountsOverview,
  RDPLoginHistoryEntry,
  RDPSession,
  RDPStatus,
} from '../api/client';
import { useNode } from '../contexts/NodeContext';
import {
  AdminBanner,
  Alert,
  Badge,
  Button,
  Card,
  cn,
  EmptyState,
  Field,
  IconButton,
  Input,
  Loading,
  PageHeader,
  StatusBadge,
  Switch,
  Table,
  TBody,
  Td,
  Th,
  THead,
  Tr,
  useConfirm,
  useToast,
} from '../components/UI';

export const RdpPage: React.FC<{ onNavigate?: (tab: string) => void }> = ({ onNavigate }) => {
  const { api, isRemote } = useNode();
  const { showToast } = useToast();
  const confirmDialog = useConfirm();

  const [status, setStatus] = useState<RDPStatus | null>(null);
  const [accounts, setAccounts] = useState<RDPAccountsOverview | null>(null);
  const [history, setHistory] = useState<RDPLoginHistoryEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadingHistory, setLoadingHistory] = useState(false);

  const [newPort, setNewPort] = useState<number>(3389);
  const [allowFirewall, setAllowFirewall] = useState(true);
  const [restartService, setRestartService] = useState(false);
  const [savingPort, setSavingPort] = useState(false);
  const [restartingSvc, setRestartingSvc] = useState(false);

  const [lockoutForm, setLockoutForm] = useState<LockoutPolicy>({
    enabled: false,
    threshold: 10,
    durationMinutes: 15,
    observationWindowMinutes: 15,
  });
  const [savingLockout, setSavingLockout] = useState(false);
  const [unlockingUser, setUnlockingUser] = useState<string | null>(null);
  const [showDisabledUsers, setShowDisabledUsers] = useState(false);

  const [historyFilter, setHistoryFilter] = useState<'all' | 'success' | 'fail'>('all');
  const [historySearch, setHistorySearch] = useState('');

  const loadStatus = async (syncPortInput = false) => {
    try {
      const st = await api.rdpStatus();
      setStatus(st);
      if (syncPortInput) {
        setNewPort(st.port || 3389);
      }
    } catch (err: any) {
      showToast('error', err.message || '读取远程桌面状态失败');
    }
  };

  const loadAccounts = async (syncPolicyForm = false) => {
    try {
      const ov = await api.rdpAccounts();
      setAccounts(ov);
      if (syncPolicyForm) {
        setLockoutForm({
          enabled: ov.policy.enabled,
          threshold: ov.policy.threshold > 0 ? ov.policy.threshold : 10,
          durationMinutes: ov.policy.durationMinutes,
          observationWindowMinutes: ov.policy.observationWindowMinutes || 15,
        });
      }
    } catch (err: any) {
      showToast('error', err.message || '读取本地账户与锁定策略失败');
    }
  };

  const loadHistory = async () => {
    setLoadingHistory(true);
    try {
      const res = await api.rdpHistory(120);
      setHistory(res.items || []);
    } catch (err: any) {
      showToast('error', err.message || '读取 RDP 登录日志失败');
    } finally {
      setLoadingHistory(false);
    }
  };

  const loadAll = async (syncForms = false) => {
    setLoading(true);
    await Promise.all([loadStatus(syncForms), loadAccounts(syncForms), loadHistory()]);
    setLoading(false);
  };

  useEffect(() => {
    loadAll(true);
    const timer = window.setInterval(() => {
      loadStatus(false);
      loadAccounts(false);
    }, 8000);
    return () => window.clearInterval(timer);
  }, []);

  const handleSavePort = async (e: React.FormEvent) => {
    e.preventDefault();
    const portNum = Number(newPort);
    if (!Number.isInteger(portNum) || portNum < 1 || portNum > 65535) {
      showToast('error', '端口必须是 1-65535 之间的整数');
      return;
    }

    if (restartService) {
      const ok = await confirmDialog({
        title: `修改 RDP 端口为 ${portNum} 并立即重启服务`,
        description: `修改注册表后将立即重启 TermService，当前正在使用的远程桌面连接会短暂断开。${
          allowFirewall ? `系统会先自动放行端口 ${portNum} 的防火墙规则以防锁死。` : '注意：您未勾选自动放行防火墙，请确认防火墙已放行新端口！'
        }确认继续？`,
        confirmText: '确认修改并重启',
        danger: !allowFirewall,
      });
      if (!ok) return;
    }

    setSavingPort(true);
    try {
      const res = await api.rdpChangePort({
        port: portNum,
        allowFirewall,
        restartService,
      });
      showToast('success', res.message || `RDP 端口已更新为 ${res.newPort}`);
      await loadStatus(true);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSavingPort(false);
    }
  };

  const handleRestartTermService = async () => {
    const ok = await confirmDialog({
      title: '重启远程桌面服务（TermService）',
      description: `重启后新的 RDP 端口（${status?.port || 3389}）将立即生效，当前所有已连接的远程桌面会话会短暂断开，请确认新端口已在防火墙和云安全组放行。`,
      confirmText: '立即重启服务',
      danger: true,
    });
    if (!ok) return;

    setRestartingSvc(true);
    try {
      const res = await api.rdpRestart();
      if (res.status) setStatus(res.status);
      showToast('success', res.message || '远程桌面服务已重启');
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setRestartingSvc(false);
    }
  };

  const handleAllowCurrentPort = async () => {
    if (!status) return;
    try {
      await api.createFirewallRule({
        name: `RDP-${status.port}`,
        protocol: 'Any',
        port: String(status.port),
        action: 'Allow',
        remoteAddress: 'Any',
        enabled: true,
        remark: '放行 Windows 远程桌面 (RDP) 端口',
      });
      showToast('success', `已在防火墙放行端口 ${status.port} (TCP + UDP)`);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handleDisconnect = async (s: RDPSession) => {
    const ok = await confirmDialog({
      title: `断开会话 #${s.sessionId}`,
      description: `确认断开用户「${s.username || '未知'}」${
        s.clientIp ? ` (${s.clientIp})` : ''
      } 的远程桌面连接？断开后其后台运行程序仍会保留。`,
      confirmText: '断开连接',
    });
    if (!ok) return;
    try {
      await api.rdpDisconnectSession(s.sessionId);
      showToast('success', `已断开会话 #${s.sessionId}`);
      loadStatus(false);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handleLogoff = async (s: RDPSession) => {
    const ok = await confirmDialog({
      title: `强制注销会话 #${s.sessionId}`,
      description: `确认强制注销用户「${s.username || '未知'}」的会话？该会话中未保存的程序与数据将被强制终止。`,
      confirmText: '强制注销',
      danger: true,
    });
    if (!ok) return;
    try {
      await api.rdpLogoffSession(s.sessionId);
      showToast('success', `已注销会话 #${s.sessionId}`);
      loadStatus(false);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handleQuickBanIP = async (ip: string) => {
    const ok = await confirmDialog({
      title: `立即永久封禁来源 IP ${ip}`,
      description: `将通过入侵防护立即全端口永久封禁 ${ip} 并写入 Windows 防火墙，后续可在「入侵防护」页面随时解封。`,
      confirmText: '确认永久封禁',
      danger: true,
    });
    if (!ok) return;
    try {
      await api.createBan({
        target: ip,
        durationSeconds: 0,
        blockScope: 'all',
        reason: '从 RDP 登录审计记录手动封禁',
        firewallSync: true,
      });
      showToast('success', `已永久封禁 ${ip}`);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handleSaveLockoutPolicy = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingLockout(true);
    try {
      const payload: LockoutPolicy = {
        enabled: lockoutForm.enabled,
        threshold: lockoutForm.enabled ? Math.max(1, Number(lockoutForm.threshold) || 10) : 0,
        durationMinutes: Math.max(0, Number(lockoutForm.durationMinutes) || 0),
        observationWindowMinutes: Math.max(1, Number(lockoutForm.observationWindowMinutes) || 15),
      };
      const res = await api.rdpUpdateLockoutPolicy(payload);
      showToast('success', res.message || '账户锁定策略已更新');
      await loadAccounts(true);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSavingLockout(false);
    }
  };

  const handleQuickDisableLockout = async () => {
    const ok = await confirmDialog({
      title: '关闭 Windows 系统账户锁定策略',
      description:
        '关闭后（锁定阈值 = 0），Windows 将不再因多次密码错误锁定本地账户，可彻底避免分布式肉鸡爆破 3389 导致管理员自己无法登录（请确保已启用入侵防护 Fail2Ban 与强密码）。确认关闭？',
      confirmText: '确认关闭系统锁定',
    });
    if (!ok) return;
    setSavingLockout(true);
    try {
      const res = await api.rdpUpdateLockoutPolicy({
        enabled: false,
        threshold: 0,
        durationMinutes: lockoutForm.durationMinutes || 30,
        observationWindowMinutes: lockoutForm.observationWindowMinutes || 30,
      });
      showToast('success', res.message || '已关闭 Windows 账户锁定策略');
      await loadAccounts(true);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSavingLockout(false);
    }
  };

  const handleUnlockUser = async (username: string) => {
    setUnlockingUser(username);
    try {
      const res = await api.rdpUnlockAccount(username);
      showToast('success', res.message || `已解锁账户 ${username}`);
      await loadAccounts(false);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setUnlockingUser(null);
    }
  };

  const handleUnlockAll = async () => {
    const lockedUsers = (accounts?.users || []).filter((u) => u.locked);
    if (lockedUsers.length === 0) return;
    setUnlockingUser('__all__');
    try {
      for (const u of lockedUsers) {
        await api.rdpUnlockAccount(u.username);
      }
      showToast('success', `已解锁全部 ${lockedUsers.length} 个被锁定账户`);
      await loadAccounts(false);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setUnlockingUser(null);
    }
  };

  if (loading && !status) {
    return <Loading text="正在读取远程桌面状态..." />;
  }

  const rdpAddr = `${isRemote ? '<节点IP>' : window.location.hostname}:${status?.port || 3389}`;
  const copyAddr = () => {
    navigator.clipboard.writeText(rdpAddr);
    showToast('info', `已复制远程桌面地址 ${rdpAddr}`);
  };

  const filteredHistory = history.filter((item) => {
    if (historyFilter === 'success' && !item.success) return false;
    if (historyFilter === 'fail' && item.success) return false;
    if (!historySearch.trim()) return true;
    const q = historySearch.toLowerCase();
    return (
      item.ip.toLowerCase().includes(q) ||
      (item.username || '').toLowerCase().includes(q) ||
      item.detail.toLowerCase().includes(q)
    );
  });

  const lockedUsers = (accounts?.users || []).filter((u) => u.locked);
  const visibleUsers = (accounts?.users || []).filter((u) => showDisabledUsers || u.enabled || u.locked);

  return (
    <div>
      <PageHeader
        title="远程桌面管理（RDP）"
        description="修改 RDP 监听端口并联动防火墙、管理在线会话、检测/解锁本地锁定账户与审计登录记录"
        actions={
          <>
            <Button variant="secondary" icon={ShieldPlus} onClick={handleAllowCurrentPort}>
              一键放行 {status?.port || 3389} 端口
            </Button>
            {onNavigate && (
              <Button variant="secondary" icon={ShieldAlert} onClick={() => onNavigate('security')}>
                入侵防护设置
              </Button>
            )}
            <Button variant="secondary" disabled={loading} onClick={() => loadAll(false)}>
              <RefreshCw className={cn('w-3.5 h-3.5', loading && 'animate-spin')} />
              刷新
            </Button>
          </>
        }
      />

      <div className="space-y-4">
        <AdminBanner isAdmin={status?.isAdmin ?? true} />

        {lockedUsers.length > 0 && (
          <Alert
            tone="danger"
            title={`检测到 ${lockedUsers.length} 个本地 Windows 账户已被系统锁定`}
            action={
              <Button
                size="sm"
                variant="danger"
                icon={Unlock}
                loading={unlockingUser === '__all__'}
                onClick={handleUnlockAll}
              >
                一键全部解锁
              </Button>
            }
          >
            被锁定账户：
            <strong className="font-mono text-fg mx-1">
              {lockedUsers.map((u) => u.username).join(', ')}
            </strong>
            。多由分布式肉鸡爆破触发 Windows 账户锁定策略引起，可点击右侧按钮秒解，并建议在下方关闭系统账户锁定阈值或更换 RDP 端口。
          </Alert>
        )}

        {status?.portPendingRestart && (
          <Alert
            tone="warning"
            title="RDP 端口修改尚未生效"
            action={
              <Button
                size="sm"
                variant="primary"
                icon={RotateCw}
                loading={restartingSvc}
                onClick={handleRestartTermService}
              >
                重启服务立即生效
              </Button>
            }
          >
            注册表端口已配置为 <strong className="font-mono text-fg">{status.port}</strong>，但当前{' '}
            TermService 仍在监听{' '}
            <strong className="font-mono text-fg">
              {status.listeningPorts.join(', ')}
            </strong>
            。请确认新端口已在云安全组与防火墙放行后重启远程桌面服务。
          </Alert>
        )}

        {/* Quick Connect & Status Bar */}
        <Card bodyClassName="flex flex-wrap items-center justify-between gap-4">
          <div className="flex flex-wrap items-center gap-3">
            <StatusBadge
              active={status?.serviceStatus === 'running'}
              activeText="TermService 运行中"
              inactiveText={`TermService: ${status?.serviceStatus || '未运行'}`}
            />
            {status?.enabled ? (
              <Badge tone="success" icon={CheckCircle2}>
                远程桌面已允许连接
              </Badge>
            ) : (
              <Badge tone="neutral">系统未开启远程桌面</Badge>
            )}
            <Badge tone={status?.fail2banEnabled ? 'brand' : 'warning'} icon={ShieldCheck}>
              {status?.fail2banEnabled ? 'Fail2Ban 实时防护中' : 'Fail2Ban 未启用'}
            </Badge>
          </div>

          <div className="flex items-center gap-2">
            <span className="text-xs text-fg-3">连接地址</span>
            <code className="px-3 py-1.5 rounded-md bg-surface-2 border border-line text-xs font-mono text-fg">
              {rdpAddr}
            </code>
            <IconButton icon={Copy} title="复制连接地址" size="sm" onClick={copyAddr} />
          </div>
        </Card>

        {/* Port Management & Active Sessions */}
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          {/* Change RDP Port */}
          <Card
            title="修改 RDP 监听端口"
            description="远离默认 3389 端口可立刻避开绝大多数公网自动化扫描爆破"
            icon={Monitor}
          >
            <form onSubmit={handleSavePort} className="space-y-4">
              <div className="grid grid-cols-2 gap-3 rounded-lg bg-surface-2/60 border border-line p-3 text-xs">
                <div>
                  <div className="text-fg-3">注册表配置端口</div>
                  <div className="text-base font-semibold font-mono text-fg mt-0.5 tabular-nums">
                    {status?.port ?? 3389}
                  </div>
                </div>
                <div>
                  <div className="text-fg-3">当前实际监听端口</div>
                  <div className="text-base font-semibold font-mono text-fg mt-0.5 tabular-nums">
                    {status?.listeningPorts && status.listeningPorts.length > 0
                      ? status.listeningPorts.join(', ')
                      : '未监听'}
                  </div>
                </div>
              </div>

              <Field
                label="新 RDP 端口号"
                required
                hint="建议使用 10000 - 65535 之间未占用的高位端口（如有云厂商安全组，请同步放行该端口）"
              >
                <Input
                  mono
                  type="number"
                  required
                  min={1}
                  max={65535}
                  value={newPort}
                  onChange={(e) => setNewPort(Number(e.target.value))}
                />
              </Field>

              <div className="space-y-2.5">
                <div className="rounded-lg border border-line p-3">
                  <Switch
                    checked={allowFirewall}
                    onChange={setAllowFirewall}
                    label="自动放行新端口的 Windows 防火墙规则（推荐）"
                    description="将在写入注册表之前自动创建 TCP + UDP 入站放行规则，防止改端口后锁死"
                  />
                </div>
                <div className="rounded-lg border border-line p-3">
                  <Switch
                    checked={restartService}
                    onChange={setRestartService}
                    label="保存后立即重启远程桌面服务（TermService）"
                    description="不勾选则仅保存注册表，稍后可手动点击重启按钮生效"
                  />
                </div>
              </div>

              <div className="text-xs text-fg-3 leading-relaxed">
                安全提示：面板不会自动删除旧端口（如 3389）的防火墙规则。请先用新端口测试成功连入远程桌面后，再前往「端口通行」按需清理旧端口放行规则。
              </div>

              <div className="flex flex-wrap items-center gap-2 pt-1">
                <Button type="submit" variant="primary" icon={Save} loading={savingPort}>
                  {savingPort ? '保存中...' : '保存新端口'}
                </Button>
                <Button
                  variant="secondary"
                  icon={RotateCw}
                  loading={restartingSvc}
                  onClick={handleRestartTermService}
                >
                  重启远程桌面服务
                </Button>
              </div>
            </form>
          </Card>

          {/* Active Sessions */}
          <Card
            title={`当前在线与挂起会话 (${status?.sessions?.length || 0})`}
            description="通过 Windows WTS API 实时枚举远程桌面与控制台登录会话"
            icon={Users}
            extra={
              <IconButton
                icon={RefreshCw}
                title="刷新会话列表"
                size="sm"
                onClick={() => loadStatus(false)}
              />
            }
          >
            {!status?.sessions || status.sessions.length === 0 ? (
              <EmptyState
                icon={Users}
                title="当前没有活跃的用户会话"
                description="当有管理员通过 RDP 或控制台登录系统后，会话将显示在此处。"
              />
            ) : (
              <div className="space-y-2.5">
                {status.sessions.map((s) => (
                  <div
                    key={s.sessionId}
                    className="flex items-center justify-between gap-3 p-3.5 rounded-lg bg-surface-2/60 border border-line"
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="text-[13px] font-semibold font-mono text-fg">
                          {s.domain ? `${s.domain}\\${s.username}` : s.username || '(未登录)'}
                        </span>
                        <Badge tone={s.protocol === 'RDP' ? 'brand' : 'neutral'}>
                          {s.protocol}
                        </Badge>
                        <Badge
                          tone={
                            s.state === 'active' || s.state === 'connected'
                              ? 'success'
                              : 'warning'
                          }
                        >
                          {s.stateLabel}
                        </Badge>
                      </div>
                      <div className="text-xs text-fg-3 mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 font-mono">
                        <span>Session #{s.sessionId}</span>
                        {s.stationName && <span>{s.stationName}</span>}
                        {s.clientIp && <span className="text-fg-2">IP: {s.clientIp}</span>}
                        {s.clientName && <span>主机: {s.clientName}</span>}
                      </div>
                    </div>

                    <div className="flex items-center gap-1.5 shrink-0">
                      {s.state !== 'disconnected' && (
                        <Button
                          size="sm"
                          variant="secondary"
                          icon={Unplug}
                          onClick={() => handleDisconnect(s)}
                        >
                          断开
                        </Button>
                      )}
                      <Button
                        size="sm"
                        variant="danger-outline"
                        icon={LogOut}
                        onClick={() => handleLogoff(s)}
                      >
                        注销
                      </Button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </Card>
        </div>

        {/* Local Accounts Lockout Detection & Policy */}
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          {/* Windows Account Lockout Policy */}
          <Card
            title="Windows 账户锁定策略"
            description="防止分布式 IP 轮流爆破 3389 触发系统账户锁定，导致管理员自己无法登录"
            icon={Lock}
            extra={
              accounts && (
                <Badge tone={accounts.policy.enabled ? 'warning' : 'success'}>
                  {accounts.policy.enabled
                    ? `已开启（${accounts.policy.threshold} 次锁定）`
                    : '已关闭（不会锁账号）'}
                </Badge>
              )
            }
          >
            <form onSubmit={handleSaveLockoutPolicy} className="space-y-4">
              <div className="rounded-lg border border-line p-3.5">
                <Switch
                  checked={lockoutForm.enabled}
                  onChange={(v) => setLockoutForm((prev) => ({ ...prev, enabled: v }))}
                  label="启用 Windows 账户锁定策略"
                  description="关闭后等价于 net accounts /lockoutthreshold:0（推荐在已开启 Fail2Ban 防火墙封禁时关闭，避免账号被爆破锁死）"
                />
              </div>

              {lockoutForm.enabled && (
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <Field label="锁定阈值（次）" hint="1 - 999 次">
                    <Input
                      mono
                      type="number"
                      min={1}
                      max={999}
                      required
                      value={lockoutForm.threshold}
                      onChange={(e) =>
                        setLockoutForm((prev) => ({ ...prev, threshold: Number(e.target.value) }))
                      }
                    />
                  </Field>
                  <Field label="锁定时长（分钟）" hint="0 = 直到手动解锁">
                    <Input
                      mono
                      type="number"
                      min={0}
                      max={99999}
                      required
                      value={lockoutForm.durationMinutes}
                      onChange={(e) =>
                        setLockoutForm((prev) => ({
                          ...prev,
                          durationMinutes: Number(e.target.value),
                        }))
                      }
                    />
                  </Field>
                  <Field label="复位窗口（分钟）" hint="须 ≤ 锁定时长">
                    <Input
                      mono
                      type="number"
                      min={1}
                      max={99999}
                      required
                      value={lockoutForm.observationWindowMinutes}
                      onChange={(e) =>
                        setLockoutForm((prev) => ({
                          ...prev,
                          observationWindowMinutes: Number(e.target.value),
                        }))
                      }
                    />
                  </Field>
                </div>
              )}

              <div className="flex flex-wrap items-center gap-2 pt-1">
                <Button type="submit" variant="primary" icon={Save} loading={savingLockout}>
                  保存锁定策略
                </Button>
                {accounts?.policy.enabled && (
                  <Button
                    variant="secondary"
                    icon={Unlock}
                    loading={savingLockout}
                    onClick={handleQuickDisableLockout}
                  >
                    一键关闭系统账户锁定
                  </Button>
                )}
              </div>
            </form>
          </Card>

          {/* Local Windows Accounts Lock Status */}
          <Card
            title={`本地账户状态检测 (${visibleUsers.length})`}
            description="实时读取 Windows SAM 本地账户锁定标记与连续错误密码计数，支持秒解锁"
            icon={UserCheck}
            extra={
              <div className="flex items-center gap-2">
                <label className="inline-flex items-center gap-1.5 text-xs text-fg-2 cursor-pointer select-none">
                  <input
                    type="checkbox"
                    checked={showDisabledUsers}
                    onChange={(e) => setShowDisabledUsers(e.target.checked)}
                    className="rounded border-line accent-brand cursor-pointer"
                  />
                  显示已禁用
                </label>
                <IconButton
                  icon={RefreshCw}
                  title="刷新本地账户状态"
                  size="sm"
                  onClick={() => loadAccounts(false)}
                />
              </div>
            }
          >
            {visibleUsers.length === 0 ? (
              <EmptyState
                icon={UserCheck}
                title="暂无可显示的本地账户"
                description="勾选右上角「显示已禁用」可查看全部内置本地账号。"
              />
            ) : (
              <div className="space-y-2 max-h-[280px] overflow-y-auto pr-0.5">
                {visibleUsers.map((u) => (
                  <div
                    key={u.username}
                    className={cn(
                      'flex items-center justify-between gap-3 p-3 rounded-lg border',
                      u.locked
                        ? 'bg-danger-soft/50 border-danger/35'
                        : 'bg-surface-2/60 border-line'
                    )}
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="text-[13px] font-semibold font-mono text-fg">
                          {u.username}
                        </span>
                        {u.isAdmin && <Badge tone="brand">管理员</Badge>}
                        {u.locked ? (
                          <Badge tone="danger" icon={Lock}>
                            已锁定
                          </Badge>
                        ) : u.enabled ? (
                          <Badge tone="success">正常</Badge>
                        ) : (
                          <Badge tone="neutral">已禁用</Badge>
                        )}
                      </div>
                      <div className="text-xs text-fg-3 mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5">
                        <span
                          className={cn(
                            'font-mono tabular-nums',
                            u.badPwCount > 0 && 'text-warning-fg font-medium'
                          )}
                        >
                          错误密码计数: {u.badPwCount}
                        </span>
                        {u.lastLogon && (
                          <span className="tabular-nums">
                            上次登录: {formatDate(u.lastLogon)}
                          </span>
                        )}
                      </div>
                    </div>

                    <div className="shrink-0">
                      {u.locked ? (
                        <Button
                          size="sm"
                          variant="danger"
                          icon={Unlock}
                          loading={unlockingUser === u.username}
                          onClick={() => handleUnlockUser(u.username)}
                        >
                          一键解锁
                        </Button>
                      ) : (
                        <span className="text-xs text-fg-3 px-2">未锁定</span>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </Card>
        </div>

        {/* Recent RDP Login History */}
        <Card
          title="近期 RDP 登录审计记录（成功与失败）"
          description="汇总 Windows LocalSessionManager (21/25)、Security (4625) 与 RdpCoreTS (140) 日志"
          icon={History}
          noPadding
          extra={
            <div className="flex flex-wrap items-center gap-2">
              <div className="inline-flex rounded-md border border-line bg-surface-2 p-0.5 text-xs">
                {(
                  [
                    ['all', '全部'],
                    ['success', '仅成功'],
                    ['fail', '仅失败'],
                  ] as const
                ).map(([k, label]) => (
                  <button
                    key={k}
                    type="button"
                    onClick={() => setHistoryFilter(k)}
                    className={cn(
                      'px-2.5 py-1 rounded transition-colors cursor-pointer',
                      historyFilter === k
                        ? 'bg-surface text-fg font-medium shadow-xs'
                        : 'text-fg-2 hover:text-fg'
                    )}
                  >
                    {label}
                  </button>
                ))}
              </div>
              <div className="w-48">
                <Input
                  icon={Search}
                  size="sm"
                  value={historySearch}
                  onChange={(e) => setHistorySearch(e.target.value)}
                  placeholder="搜索 IP 或用户名..."
                />
              </div>
              <IconButton
                icon={RefreshCw}
                title="刷新登录记录"
                size="sm"
                onClick={loadHistory}
              />
            </div>
          }
        >
          {loadingHistory && history.length === 0 ? (
            <Loading text="正在读取 Windows 事件日志..." />
          ) : filteredHistory.length === 0 ? (
            <EmptyState
              icon={History}
              title="暂无匹配的 RDP 登录记录"
              description="当前筛选条件下没有找到远程桌面登录成功或失败事件。"
            />
          ) : (
            <Table maxHeight="520px">
              <THead>
                <tr>
                  <Th>时间</Th>
                  <Th>结果</Th>
                  <Th>来源 IP</Th>
                  <Th>用户名</Th>
                  <Th>事件源</Th>
                  <Th>详情</Th>
                  <Th align="right">操作</Th>
                </tr>
              </THead>
              <TBody>
                {filteredHistory.map((item, idx) => (
                  <Tr key={`${item.timestamp}-${item.ip}-${item.eventId}-${idx}`}>
                    <Td className="text-xs text-fg-2 tabular-nums whitespace-nowrap">
                      {formatDate(item.timestamp)}
                    </Td>
                    <Td>
                      {item.success ? (
                        <Badge tone="success" icon={CheckCircle2}>
                          成功
                        </Badge>
                      ) : (
                        <Badge tone="danger" icon={XCircle}>
                          失败
                        </Badge>
                      )}
                    </Td>
                    <Td className="font-mono text-[12.5px] font-medium text-fg">{item.ip}</Td>
                    <Td className="font-mono text-xs text-fg-2">{item.username || '-'}</Td>
                    <Td>
                      <Badge tone="neutral" className="font-mono">
                        ID {item.eventId}
                      </Badge>
                    </Td>
                    <Td className="text-xs text-fg-2 max-w-[260px]">
                      <div className="truncate" title={item.detail}>
                        {item.detail}
                      </div>
                    </Td>
                    <Td align="right" className="whitespace-nowrap">
                      {!item.success && (
                        <Button
                          size="sm"
                          variant="danger-outline"
                          icon={Ban}
                          onClick={() => handleQuickBanIP(item.ip)}
                        >
                          封禁 IP
                        </Button>
                      )}
                    </Td>
                  </Tr>
                ))}
              </TBody>
            </Table>
          )}
        </Card>
      </div>
    </div>
  );
};

import React, { useEffect, useMemo, useState } from 'react';
import { Pagination } from '../components/Pagination';
import {
  Activity,
  Ban,
  CheckCircle2,
  Clock,
  Infinity as InfinityIcon,
  Plus,
  RefreshCw,
  Save,
  Search,
  ShieldAlert,
  ShieldCheck,
  ShieldOff,
  Sliders,
  Terminal,
  Trash2,
  Unlock,
  UserCheck,
  Users,
} from 'lucide-react';
import {
  BanEntry,
  formatDate,
  JailPolicy,
  SecurityConfig,
  SecurityEvent,
  SecurityOverview,
  WhitelistEntry,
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
  Modal,
  ModalFooter,
  PageHeader,
  Select,
  StatusBadge,
  Switch,
  Table,
  Tabs,
  TBody,
  Td,
  Th,
  THead,
  Tr,
  useConfirm,
  useToast,
} from '../components/UI';

const NAMESPACE_META: Record<string, { label: string; tone: 'brand' | 'warning' | 'danger' | 'neutral' }> = {
  rdp: { label: 'RDP', tone: 'danger' },
  ssh: { label: 'SSH', tone: 'warning' },
  panel: { label: '面板', tone: 'brand' },
  manual: { label: '手动', tone: 'neutral' },
};

const ACTION_META: Record<string, { label: string; tone: 'danger' | 'warning' | 'success' | 'brand' | 'neutral' }> = {
  auth_fail: { label: '认证失败', tone: 'warning' },
  ban: { label: '自动封禁', tone: 'danger' },
  manual_ban: { label: '手动封禁', tone: 'danger' },
  unban: { label: '已解封', tone: 'success' },
};

const DURATION_PRESETS = [
  { label: '永久封禁', seconds: 0 },
  { label: '15 分钟', seconds: 900 },
  { label: '1 小时', seconds: 3600 },
  { label: '6 小时', seconds: 21600 },
  { label: '24 小时', seconds: 86400 },
  { label: '7 天', seconds: 604800 },
];

function formatDurationLabel(seconds: number): string {
  if (seconds <= 0) return '永久';
  if (seconds % 86400 === 0) return `${seconds / 86400} 天`;
  if (seconds % 3600 === 0) return `${seconds / 3600} 小时`;
  if (seconds % 60 === 0) return `${seconds / 60} 分钟`;
  return `${seconds} 秒`;
}

export const SecurityPage: React.FC<{ onNavigate?: (tab: string) => void }> = ({ onNavigate }) => {
  const { api, isRemote, managedOnly } = useNode();
  const { showToast } = useToast();
  const confirmDialog = useConfirm();

  const [subTab, setSubTab] = useState<'bans' | 'events' | 'whitelist' | 'policy'>('bans');
  const [overview, setOverview] = useState<SecurityOverview | null>(null);
  const [bans, setBans] = useState<BanEntry[]>([]);
  const [whitelist, setWhitelist] = useState<WhitelistEntry[]>([]);
  const [events, setEvents] = useState<SecurityEvent[]>([]);
  const [loading, setLoading] = useState(true);

  // Filters
  const [banSearch, setBanSearch] = useState('');
  const [banNsFilter, setBanNsFilter] = useState('');
  const [eventNsFilter, setEventNsFilter] = useState('');
  const [eventActionFilter, setEventActionFilter] = useState('');
  const [eventSearch, setEventSearch] = useState('');

  // Actions state
  const [enablingAudit, setEnablingAudit] = useState(false);
  const [syncingFw, setSyncingFw] = useState(false);

  // Enable Windows Firewall modal
  const [enableFwModalOpen, setEnableFwModalOpen] = useState(false);
  const [enableFwScope, setEnableFwScope] = useState<'active' | 'all'>('active');
  const defaultAllowEssential = !(isRemote && managedOnly);
  const [autoAllowEssential, setAutoAllowEssential] = useState(defaultAllowEssential);
  const [enablingFw, setEnablingFw] = useState(false);

  // Manual ban modal
  const [banModalOpen, setBanModalOpen] = useState(false);
  const [banForm, setBanForm] = useState({
    target: '',
    durationPreset: '0',
    customMinutes: 60,
    blockScope: 'all' as 'all' | 'port',
    targetPort: 3389,
    reason: '',
    firewallSync: true,
  });
  const [banSubmitting, setBanSubmitting] = useState(false);

  // Whitelist modal
  const [wlModalOpen, setWlModalOpen] = useState(false);
  const [wlForm, setWlForm] = useState({ target: '', remark: '' });
  const [wlSubmitting, setWlSubmitting] = useState(false);

  // Policy form
  const [policyForm, setPolicyForm] = useState<SecurityConfig | null>(null);
  const [savingPolicy, setSavingPolicy] = useState(false);

  const loadAll = async (syncPolicyForm = false) => {
    setLoading(true);
    try {
      const [ov, banRes, wlRes, evRes] = await Promise.all([
        api.securityOverview(),
        api.listBans(),
        api.listWhitelist(),
        api.listSecurityEvents({ limit: 250 }),
      ]);
      setOverview(ov);
      setBans(banRes.items || []);
      setWhitelist(wlRes.items || []);
      setEvents(evRes.items || []);
      if (syncPolicyForm || !policyForm) {
        setPolicyForm(structuredClone(ov.policy));
      }
    } catch (err: any) {
      showToast('error', err.message || '加载入侵防护数据失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadAll(true);
    const timer = window.setInterval(() => {
      api
        .securityOverview()
        .then((ov) => setOverview(ov))
        .catch(() => {});
    }, 10000);
    return () => window.clearInterval(timer);
  }, []);

  const handleEnableAudit = async () => {
    setEnablingAudit(true);
    try {
      const res = await api.securityEnableAudit();
      showToast('success', res.message || '已开启登录失败审核策略');
      loadAll(false);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setEnablingAudit(false);
    }
  };

  const handleSyncFirewall = async () => {
    setSyncingFw(true);
    try {
      const res = await api.securitySyncFirewall();
      showToast('success', res.message || '防火墙规则同步成功');
      loadAll(false);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSyncingFw(false);
    }
  };

  const handleEnableFirewall = async (e: React.FormEvent) => {
    e.preventDefault();
    setEnablingFw(true);
    try {
      const profiles =
        enableFwScope === 'all'
          ? ['all']
          : overview?.firewallStatus.activeProfiles && overview.firewallStatus.activeProfiles.length > 0
            ? overview.firewallStatus.activeProfiles
            : ['active'];
      const res = await api.securityEnableFirewall({
        profiles,
        autoAllowEssentialPorts: autoAllowEssential,
      });
      showToast('success', res.message || '已成功开启 Windows 防火墙');
      setEnableFwModalOpen(false);
      loadAll(false);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setEnablingFw(false);
    }
  };

  const openBanModal = (prefillIP = '', defaultReason = '') => {
    setBanForm({
      target: prefillIP,
      durationPreset: '0',
      customMinutes: 60,
      blockScope: 'all',
      targetPort: overview?.rdpPort || 3389,
      reason: defaultReason,
      firewallSync: true,
    });
    setBanModalOpen(true);
  };

  const handleCreateBan = async (e: React.FormEvent) => {
    e.preventDefault();
    const target = banForm.target.trim();
    if (!target) return;

    // Anti-lockout double confirmation if target matches current admin client IP
    if (overview?.clientIp && target === overview.clientIp && banForm.blockScope === 'all') {
      const ok = await confirmDialog({
        title: '高危确认：目标为您当前访问 IP',
        description: `您即将全端口封禁当前访问面板的 IP（${overview.clientIp}），确认后您将立即无法访问面板与远程桌面，需要从其他 IP 或服务器本地执行 mo-server-panel.exe unban 解除。仍要继续吗？`,
        confirmText: '仍要封禁',
        danger: true,
      });
      if (!ok) return;
    }

    const durationSeconds =
      banForm.durationPreset === 'custom'
        ? Math.max(1, Number(banForm.customMinutes) || 60) * 60
        : Number(banForm.durationPreset);

    setBanSubmitting(true);
    try {
      await api.createBan({
        target,
        durationSeconds,
        blockScope: banForm.blockScope,
        targetPort: banForm.blockScope === 'port' ? Number(banForm.targetPort) : 0,
        reason: banForm.reason.trim(),
        firewallSync: banForm.firewallSync,
      });
      showToast('success', `已封禁 ${target}`);
      setBanModalOpen(false);
      loadAll(false);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setBanSubmitting(false);
    }
  };

  const handleUnban = async (b: BanEntry) => {
    try {
      if (b.id) {
        await api.deleteBanById(b.id);
      } else {
        await api.unban(b.namespace, b.ip);
      }
      showToast('success', `已解封 ${b.target || b.ip}`);
      loadAll(false);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handleMakePermanent = async (b: BanEntry) => {
    if (!b.id) return;
    try {
      await api.makeBanPermanent(b.id);
      showToast('success', `已将 ${b.target || b.ip} 转为永久封禁`);
      loadAll(false);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handleUnbanAll = async () => {
    const ok = await confirmDialog({
      title: '清空全部封禁记录',
      description: `确认解除当前全部 ${bans.length} 条封禁记录，并同步移除对应的 Windows 防火墙封禁规则？`,
      confirmText: '全部解封',
      danger: true,
    });
    if (!ok) return;
    try {
      const res = await api.unbanAll();
      showToast('success', `已清空 ${res.removed} 条封禁记录`);
      loadAll(false);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handleQuickAddWhitelist = async (target: string, remark: string) => {
    try {
      const res = await api.addWhitelist(target, remark);
      const extra = res.unbanned > 0 ? `，并自动解封了 ${res.unbanned} 条相关封禁` : '';
      showToast('success', `已将 ${res.entry.target} 加入白名单${extra}`);
      loadAll(false);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handleAddWhitelistSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setWlSubmitting(true);
    try {
      const res = await api.addWhitelist(wlForm.target.trim(), wlForm.remark.trim());
      const extra = res.unbanned > 0 ? `，并自动解封了 ${res.unbanned} 条冲突封禁` : '';
      showToast('success', `已添加白名单 ${res.entry.target}${extra}`);
      setWlModalOpen(false);
      setWlForm({ target: '', remark: '' });
      loadAll(false);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setWlSubmitting(false);
    }
  };

  const handleDeleteWhitelist = async (w: WhitelistEntry) => {
    const ok = await confirmDialog({
      title: '移除白名单',
      description: `确认将 ${w.target} 从白名单移除？移除后该地址如触发爆破阈值将被自动封禁。`,
      confirmText: '移除',
      danger: true,
    });
    if (!ok) return;
    try {
      await api.deleteWhitelist(w.id);
      showToast('success', `已移除白名单 ${w.target}`);
      loadAll(false);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handleTogglePrivateExempt = async (checked: boolean) => {
    if (!overview) return;
    const next: SecurityConfig = { ...overview.policy, ignorePrivateIps: checked };
    try {
      await api.securityUpdatePolicy(next);
      setPolicyForm(next);
      showToast('success', checked ? '已开启局域网私网段自动豁免' : '已关闭局域网私网段自动豁免');
      loadAll(true);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handleSavePolicy = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!policyForm) return;
    setSavingPolicy(true);
    try {
      await api.securityUpdatePolicy(policyForm);
      showToast('success', '入侵防护策略已保存并立即生效');
      loadAll(true);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSavingPolicy(false);
    }
  };

  const handleClearEvents = async () => {
    const ok = await confirmDialog({
      title: '清空攻击日志',
      description: '确认清空所有历史攻击与封禁审计日志？当前生效中的封禁记录不会受到影响。',
      confirmText: '清空日志',
      danger: true,
    });
    if (!ok) return;
    try {
      await api.clearSecurityEvents();
      showToast('success', '已清空攻击日志');
      loadAll(false);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const updateJail = (key: 'rdp' | 'ssh' | 'panel', patch: Partial<JailPolicy>) => {
    setPolicyForm((prev) => {
      if (!prev) return prev;
      return {
        ...prev,
        [key]: { ...prev[key], ...patch },
      };
    });
  };

  const [banPage, setBanPage] = useState(1);
  const [banPageSize, setBanPageSize] = useState(20);
  const [eventPage, setEventPage] = useState(1);
  const [eventPageSize, setEventPageSize] = useState(20);

  const filteredBans = useMemo(() => bans.filter((b) => {
    if (banNsFilter && b.namespace !== banNsFilter) return false;
    if (!banSearch.trim()) return true;
    const q = banSearch.toLowerCase();
    return (
      (b.target || b.ip).toLowerCase().includes(q) ||
      (b.username || '').toLowerCase().includes(q) ||
      (b.reason || '').toLowerCase().includes(q)
    );
  }), [bans, banNsFilter, banSearch]);

  const filteredEvents = useMemo(() => events.filter((ev) => {
    if (eventNsFilter && ev.namespace !== eventNsFilter) return false;
    if (eventActionFilter && ev.action !== eventActionFilter) return false;
    if (!eventSearch.trim()) return true;
    const q = eventSearch.toLowerCase();
    return (
      ev.ip.toLowerCase().includes(q) ||
      (ev.username || '').toLowerCase().includes(q) ||
      (ev.detail || '').toLowerCase().includes(q)
    );
  }), [events, eventNsFilter, eventActionFilter, eventSearch]);

  useEffect(() => {
    setBanPage(1);
  }, [banSearch, banNsFilter, banPageSize]);

  useEffect(() => {
    setEventPage(1);
  }, [eventSearch, eventNsFilter, eventActionFilter, eventPageSize]);

  const safeBanPage = Math.min(banPage, Math.max(1, Math.ceil(filteredBans.length / banPageSize)));
  const pagedBans = useMemo(
    () => filteredBans.slice((safeBanPage - 1) * banPageSize, safeBanPage * banPageSize),
    [filteredBans, safeBanPage, banPageSize]
  );

  const safeEventPage = Math.min(eventPage, Math.max(1, Math.ceil(filteredEvents.length / eventPageSize)));
  const pagedEvents = useMemo(
    () => filteredEvents.slice((safeEventPage - 1) * eventPageSize, safeEventPage * eventPageSize),
    [filteredEvents, safeEventPage, eventPageSize]
  );

  if (loading && !overview) {
    return <Loading text="正在加载入侵防护状态..." />;
  }

  const fw = overview?.firewallStatus;
  const audit = overview?.auditStatus;
  const stats = overview?.stats;
  const monitor = overview?.monitorStatus;

  const activeModulesCount =
    (overview?.policy.rdp.enabled ? 1 : 0) +
    (overview?.policy.ssh.enabled ? 1 : 0) +
    (overview?.policy.panel.enabled ? 1 : 0);

  const maxTrendCount = Math.max(1, ...(stats?.hourlyTrend || []).map((t) => t.count));
  const maxUserCount = Math.max(1, ...(stats?.topUsernames || []).map((u) => u.count));
  const clientAlreadyWhitelisted =
    !!overview?.clientIp &&
    (overview.clientIp === '127.0.0.1' ||
      overview.clientIp === '::1' ||
      whitelist.some((w) => w.target === overview.clientIp));

  const renderJailCard = (
    key: 'rdp' | 'ssh' | 'panel',
    title: string,
    desc: string,
    portHint: string
  ) => {
    if (!policyForm) return null;
    const p = policyForm[key];
    const presetMatch = DURATION_PRESETS.some((d) => d.seconds === p.banDurationSeconds);

    return (
      <Card
        key={key}
        title={title}
        description={desc}
        extra={
          <Switch
            checked={p.enabled}
            onChange={(v) => updateJail(key, { enabled: v })}
            label={p.enabled ? '已启用' : '已关闭'}
          />
        }
      >
        <div className={cn('space-y-4 transition-opacity', !p.enabled && 'opacity-60')}>
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
            <Field label="统计时间窗口（分钟）" hint="在此时间内累计失败达到阈值即触发封禁">
              <Input
                mono
                type="number"
                min={1}
                max={10080}
                value={Math.max(1, Math.round(p.findTimeSeconds / 60))}
                onChange={(e) =>
                  updateJail(key, {
                    findTimeSeconds: Math.max(1, Number(e.target.value) || 1) * 60,
                  })
                }
              />
            </Field>

            <Field label="最大允许失败次数" hint="达到此次数立即封禁来源 IP">
              <Input
                mono
                type="number"
                min={1}
                max={1000}
                value={p.maxRetry}
                onChange={(e) =>
                  updateJail(key, { maxRetry: Math.max(1, Number(e.target.value) || 1) })
                }
              />
            </Field>

            <Field label="固定封禁时长" hint="0 表示永久封禁，到期后自动解封">
              <Select
                value={presetMatch ? String(p.banDurationSeconds) : 'custom'}
                onChange={(e) => {
                  if (e.target.value === 'custom') {
                    updateJail(key, { banDurationSeconds: 7200 });
                  } else {
                    updateJail(key, { banDurationSeconds: Number(e.target.value) });
                  }
                }}
              >
                {DURATION_PRESETS.map((opt) => (
                  <option key={opt.seconds} value={String(opt.seconds)}>
                    {opt.label}
                  </option>
                ))}
                {!presetMatch && (
                  <option value="custom">自定义 ({formatDurationLabel(p.banDurationSeconds)})</option>
                )}
              </Select>
            </Field>
          </div>

          {!presetMatch && (
            <Field label="自定义封禁时长（分钟）" className="max-w-xs">
              <Input
                mono
                type="number"
                min={1}
                value={Math.max(1, Math.round(p.banDurationSeconds / 60))}
                onChange={(e) =>
                  updateJail(key, {
                    banDurationSeconds: Math.max(1, Number(e.target.value) || 1) * 60,
                  })
                }
              />
            </Field>
          )}

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 pt-1">
            <Field label="防火墙封禁粒度" hint={portHint}>
              <Select
                value={p.blockScope}
                onChange={(e) =>
                  updateJail(key, { blockScope: e.target.value as 'all' | 'port' })
                }
              >
                <option value="all">全端口封禁该 IP（彻底屏蔽扫描者）</option>
                <option value="port">仅封禁目标服务端口（降低误封面板风险）</option>
              </Select>
            </Field>

            <div className="flex items-center pt-5">
              <Switch
                checked={p.firewallSync}
                onChange={(v) => updateJail(key, { firewallSync: v })}
                label="联动写入 Windows 防火墙（COM 毫秒级下发）"
                description="关闭后仅做面板/SSH 应用层拦截，RDP 必须开启防火墙联动才生效"
              />
            </div>
          </div>
        </div>
      </Card>
    );
  };

  return (
    <div>
      <PageHeader
        title="入侵防护（Fail2Ban）"
        description="实时监控 RDP / 内置 SSH / 面板登录爆破，自动通过原生 Windows 防火墙 COM 接口下发封禁规则"
        actions={
          <>
            {onNavigate && (
              <Button variant="secondary" onClick={() => onNavigate('rdp')}>
                远程桌面管理
              </Button>
            )}
            <Button
              variant="secondary"
              icon={ShieldCheck}
              loading={syncingFw}
              onClick={handleSyncFirewall}
            >
              同步防火墙
            </Button>
            <Button variant="secondary" disabled={loading} onClick={() => loadAll(false)}>
              <RefreshCw className={cn('w-3.5 h-3.5', loading && 'animate-spin')} />
              刷新
            </Button>
            <Button variant="primary" icon={Ban} onClick={() => openBanModal()}>
              手动封禁 IP
            </Button>
          </>
        }
      />

      <div className="space-y-4">
        <AdminBanner isAdmin={overview?.isAdmin ?? true} />

        {/* Windows Firewall Health Warning */}
        {fw && (!fw.serviceRunning || !fw.activeEnabled) && (
          <Alert
            tone="danger"
            title={
              !fw.serviceRunning
                ? 'Windows Defender 防火墙服务（MpsSvc）未运行'
                : 'Windows 防火墙当前处于关闭状态'
            }
            action={
              <Button
                size="sm"
                variant="primary"
                icon={ShieldCheck}
                onClick={() => {
                  setEnableFwScope('active');
                  setAutoAllowEssential(defaultAllowEssential);
                  setEnableFwModalOpen(true);
                }}
              >
                一键开启防火墙
              </Button>
            }
          >
            {!fw.serviceRunning
              ? '系统防火墙服务未启动，自动写入的封禁规则无法在网络层丢弃 RDP 爆破数据包。点击右侧可自动启动服务并开启防火墙。'
              : `当前活动网络配置集（${
                  fw.activeProfiles.length > 0 ? fw.activeProfiles.join(' / ') : '公用/专用'
                }）未启用 Windows 防火墙，封禁规则暂未生效。`}
          </Alert>
        )}

        {/* Windows Event ID 4625 Audit Policy Warning */}
        {audit && audit.checked && !audit.logonFailureAuditEnabled && (
          <Alert
            tone="warning"
            title="系统尚未开启「审核登录失败（Event ID 4625）」"
            action={
              <Button
                size="sm"
                variant="primary"
                loading={enablingAudit}
                onClick={handleEnableAudit}
              >
                一键开启 4625 审核
              </Button>
            }
          >
            当前仅能依赖 RdpCoreTS 140 事件兜底捕获 RDP 失败 IP，无法记录攻击者尝试的用户名及全部 NLA 认证失败。建议点击右侧按钮开启 Windows 登录失败审核。
          </Alert>
        )}

        {fw?.lastSyncError && overview?.isAdmin && (
          <Alert tone="warning" title="最近一次防火墙同步存在异常">
            {fw.lastSyncError}
          </Alert>
        )}

        {/* Summary Metrics */}
        <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
          <div className="bg-surface border border-line rounded-xl shadow-card p-5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[13px] text-fg-2">当前生效封禁</span>
              <div className="h-8 w-8 rounded-lg bg-danger-soft text-danger-fg grid place-items-center">
                <Ban className="w-4 h-4" />
              </div>
            </div>
            <div className="mt-3 text-[28px] leading-none font-semibold tabular-nums text-fg">
              {stats?.activeBans ?? 0}
            </div>
            <div className="mt-2.5 text-xs text-fg-3">
              永久封禁 {stats?.permanentBans ?? 0} 条 · 防火墙聚合规则 {fw?.ruleCount ?? 0} 条
            </div>
          </div>

          <div className="bg-surface border border-line rounded-xl shadow-card p-5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[13px] text-fg-2">今日认证失败</span>
              <div className="h-8 w-8 rounded-lg bg-warning-soft text-warning-fg grid place-items-center">
                <ShieldAlert className="w-4 h-4" />
              </div>
            </div>
            <div className="mt-3 text-[28px] leading-none font-semibold tabular-nums text-fg">
              {stats?.todayFailures ?? 0}
            </div>
            <div className="mt-2.5 text-xs text-fg-3">
              累计留存记录 {stats?.totalFailures ?? 0} 次失败尝试
            </div>
          </div>

          <div className="bg-surface border border-line rounded-xl shadow-card p-5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[13px] text-fg-2">今日触发封禁</span>
              <div className="h-8 w-8 rounded-lg bg-brand-soft text-brand-fg grid place-items-center">
                <Activity className="w-4 h-4" />
              </div>
            </div>
            <div className="mt-3 text-[28px] leading-none font-semibold tabular-nums text-fg">
              {stats?.todayBans ?? 0}
            </div>
            <div className="mt-2.5 text-xs text-fg-3">
              已启用 {activeModulesCount} / 3 个防护模块 · RDP :{overview?.rdpPort || 3389}
            </div>
          </div>

          <div className="bg-surface border border-line rounded-xl shadow-card p-5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[13px] text-fg-2">防火墙与事件订阅</span>
              <div className="h-8 w-8 rounded-lg bg-surface-2 border border-line text-fg-2 grid place-items-center">
                <ShieldCheck className="w-4 h-4" />
              </div>
            </div>
            <div className="mt-3 flex flex-wrap items-center gap-1.5">
              <StatusBadge
                active={!!fw?.activeEnabled}
                activeText="防火墙正常"
                inactiveText="防火墙未启用"
              />
              <Badge
                tone={
                  monitor?.securityChannelActive || monitor?.rdpCoreTsChannelActive
                    ? 'success'
                    : 'warning'
                }
              >
                {monitor?.securityChannelActive || monitor?.rdpCoreTsChannelActive
                  ? 'EVTX 实时订阅中'
                  : 'EVTX 待就绪'}
              </Badge>
            </div>
            <div className="mt-2.5 text-xs text-fg-3 truncate">
              4625 通道: {monitor?.securityChannelActive ? '活跃' : '未连接'} · 140 通道:{' '}
              {monitor?.rdpCoreTsChannelActive ? '活跃' : '未连接'}
            </div>
          </div>
        </div>

        <Tabs
          value={subTab}
          onChange={(k) => setSubTab(k as typeof subTab)}
          items={[
            { key: 'bans', label: '封禁与黑名单', icon: Ban, count: bans.length },
            { key: 'events', label: '攻击日志与统计', icon: Activity, count: events.length },
            { key: 'whitelist', label: '白名单管理', icon: UserCheck, count: whitelist.length },
            { key: 'policy', label: '防护策略', icon: Sliders },
          ]}
        />

        {/* Tab 1: Active Bans & Blacklist */}
        {subTab === 'bans' && (
          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-2.5">
                <div className="w-64">
                  <Input
                    icon={Search}
                    size="sm"
                    value={banSearch}
                    onChange={(e) => setBanSearch(e.target.value)}
                    placeholder="搜索 IP、用户名或封禁原因..."
                  />
                </div>
                <Select
                  size="sm"
                  wrapperClassName="w-36"
                  value={banNsFilter}
                  onChange={(e) => setBanNsFilter(e.target.value)}
                >
                  <option value="">全部模块</option>
                  <option value="rdp">RDP 远程桌面</option>
                  <option value="ssh">内置 SSH</option>
                  <option value="panel">Web 面板</option>
                  <option value="manual">手动拉黑</option>
                </Select>
              </div>

              {bans.length > 0 && (
                <Button size="sm" variant="danger-outline" icon={Trash2} onClick={handleUnbanAll}>
                  全部解封 ({bans.length})
                </Button>
              )}
            </div>

            <Card noPadding>
              {filteredBans.length === 0 ? (
                <EmptyState
                  icon={ShieldCheck}
                  title={bans.length === 0 ? '当前没有生效中的封禁 IP' : '没有匹配的封禁记录'}
                  description={
                    bans.length === 0
                      ? '检测到 RDP / SSH / 面板连续爆破失败后将自动封禁来源 IP 并同步至 Windows 防火墙。'
                      : '尝试清空搜索关键词或筛选条件。'
                  }
                  action={
                    bans.length === 0 ? (
                      <Button variant="primary" icon={Ban} onClick={() => openBanModal()}>
                        手动封禁 IP
                      </Button>
                    ) : undefined
                  }
                />
              ) : (
                <Table>
                  <THead>
                    <tr>
                      <Th>封禁目标 (IP / 网段)</Th>
                      <Th>来源模块</Th>
                      <Th>封禁范围</Th>
                      <Th>触发详情</Th>
                      <Th>封禁时间 / 到期时间</Th>
                      <Th>防火墙</Th>
                      <Th align="right">操作</Th>
                    </tr>
                  </THead>
                  <TBody>
                    {pagedBans.map((b) => {
                      const nsMeta = NAMESPACE_META[b.namespace] || {
                        label: b.namespace,
                        tone: 'neutral' as const,
                      };
                      const target = b.target || b.ip;
                      return (
                        <Tr key={b.id || `${b.namespace}-${target}`}>
                          <Td>
                            <div className="font-mono text-[13px] font-semibold text-danger-fg">
                              {target}
                            </div>
                            {b.username && (
                              <div className="text-xs text-fg-3 mt-0.5">
                                尝试用户: <span className="font-mono text-fg-2">{b.username}</span>
                              </div>
                            )}
                          </Td>
                          <Td>
                            <div className="flex items-center gap-1.5">
                              <Badge tone={nsMeta.tone}>{nsMeta.label}</Badge>
                              {b.source === 'manual' && <Badge tone="neutral">手动</Badge>}
                            </div>
                          </Td>
                          <Td>
                            {b.blockScope === 'port' && b.targetPort ? (
                              <Badge tone="warning" className="font-mono">
                                端口 {b.targetPort}
                              </Badge>
                            ) : (
                              <Badge tone="danger">全端口</Badge>
                            )}
                          </Td>
                          <Td>
                            <div className="text-xs text-fg-2 max-w-[240px] truncate" title={b.reason}>
                              {b.reason || '-'}
                            </div>
                            {b.failCount > 0 && (
                              <div className="text-[11px] text-fg-3 mt-0.5">
                                窗口内失败 {b.failCount} 次
                              </div>
                            )}
                          </Td>
                          <Td className="text-xs tabular-nums">
                            <div className="text-fg-3">{formatDate(b.bannedAt)}</div>
                            <div className="mt-0.5">
                              {b.permanent ? (
                                <Badge tone="danger" icon={InfinityIcon}>
                                  永久封禁
                                </Badge>
                              ) : (
                                <span className="inline-flex items-center gap-1 text-fg-2">
                                  <Clock className="w-3 h-3 text-fg-3" />
                                  {formatDate(b.expiresAt || b.bannedUntil)}
                                </span>
                              )}
                            </div>
                          </Td>
                          <Td>
                            {b.firewallOn ? (
                              <Badge tone="success">已联动</Badge>
                            ) : (
                              <Badge tone="neutral">仅应用层</Badge>
                            )}
                          </Td>
                          <Td align="right" className="whitespace-nowrap">
                            <div className="flex items-center justify-end gap-1">
                              {!b.permanent && b.id && (
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  icon={InfinityIcon}
                                  title="转为永久封禁"
                                  onClick={() => handleMakePermanent(b)}
                                >
                                  永久
                                </Button>
                              )}
                              <Button
                                size="sm"
                                variant="ghost"
                                icon={UserCheck}
                                title="移入白名单并解封"
                                onClick={() =>
                                  handleQuickAddWhitelist(target, '从封禁列表移入白名单')
                                }
                              >
                                加白
                              </Button>
                              <Button
                                size="sm"
                                variant="secondary"
                                icon={Unlock}
                                onClick={() => handleUnban(b)}
                              >
                                解封
                              </Button>
                            </div>
                          </Td>
                        </Tr>
                      );
                    })}
                  </TBody>
                </Table>
              )}
              {filteredBans.length > 0 && (
                <Pagination
                  total={filteredBans.length}
                  page={safeBanPage}
                  pageSize={banPageSize}
                  onPageChange={setBanPage}
                  onPageSizeChange={setBanPageSize}
                />
              )}
            </Card>
          </div>
        )}

        {/* Tab 2: Events & Attack Statistics */}
        {subTab === 'events' && (
          <div className="space-y-4">
            {/* 24h Attack Trend Bar Chart */}
            <Card title="近 24 小时认证失败趋势" icon={Activity}>
              <div className="flex items-end gap-1.5 h-32 pt-2">
                {(stats?.hourlyTrend || []).map((pt) => {
                  const pct = pt.count > 0 ? Math.max(8, Math.round((pt.count / maxTrendCount) * 100)) : 3;
                  return (
                    <div
                      key={pt.hour}
                      className="flex-1 flex flex-col items-center justify-end h-full group"
                      title={`${pt.hour} — ${pt.count} 次失败`}
                    >
                      <div className="text-[10px] text-fg-3 opacity-0 group-hover:opacity-100 transition-opacity mb-1 tabular-nums">
                        {pt.count}
                      </div>
                      <div
                        className={cn(
                          'w-full rounded-t transition-all',
                          pt.count > 0
                            ? 'bg-brand/80 group-hover:bg-brand'
                            : 'bg-surface-2 border border-line/60'
                        )}
                        style={{ height: `${pct}%` }}
                      />
                    </div>
                  );
                })}
              </div>
              <div className="flex justify-between text-[11px] text-fg-3 font-mono mt-2 pt-2 border-t border-line">
                <span>{stats?.hourlyTrend?.[0]?.hour || '24h前'}</span>
                <span>{stats?.hourlyTrend?.[6]?.hour || ''}</span>
                <span>{stats?.hourlyTrend?.[12]?.hour || ''}</span>
                <span>{stats?.hourlyTrend?.[18]?.hour || ''}</span>
                <span>{stats?.hourlyTrend?.[23]?.hour || '现在'}</span>
              </div>
            </Card>

            {/* Top IPs & Top Usernames */}
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
              <Card title="高频攻击 IP 排行 (Top 8)" icon={ShieldAlert}>
                {!stats?.topIps || stats.topIps.length === 0 ? (
                  <p className="text-xs text-fg-3 py-4 text-center">暂无攻击来源 IP 统计数据</p>
                ) : (
                  <div className="space-y-2.5">
                    {stats.topIps.map((item, idx) => (
                      <div
                        key={item.key}
                        className="flex items-center justify-between gap-3 text-[13px]"
                      >
                        <div className="flex items-center gap-2.5 min-w-0">
                          <span className="w-5 text-xs font-mono text-fg-3 tabular-nums">
                            #{idx + 1}
                          </span>
                          <span className="font-mono text-fg truncate">{item.key}</span>
                          {item.banned && <Badge tone="danger">已封禁</Badge>}
                        </div>
                        <div className="flex items-center gap-2 shrink-0">
                          <span className="text-xs font-mono text-fg-2 tabular-nums">
                            {item.count} 次
                          </span>
                          {!item.banned && (
                            <Button
                              size="sm"
                              variant="danger-outline"
                              onClick={() => openBanModal(item.key, `高频攻击 IP (${item.count} 次失败)`)}
                            >
                              封禁
                            </Button>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </Card>

              <Card title="高频被爆破用户名排行 (Top 8)" icon={Users}>
                {!stats?.topUsernames || stats.topUsernames.length === 0 ? (
                  <p className="text-xs text-fg-3 py-4 text-center">
                    暂无用户名统计（开启 4625 审核后可采集完整 RDP 爆破用户名）
                  </p>
                ) : (
                  <div className="space-y-2.5">
                    {stats.topUsernames.map((item, idx) => (
                      <div key={item.key} className="space-y-1">
                        <div className="flex items-center justify-between text-xs">
                          <span className="font-mono text-fg truncate">
                            <span className="text-fg-3 mr-2">#{idx + 1}</span>
                            {item.key}
                          </span>
                          <span className="font-mono text-fg-2 tabular-nums">{item.count} 次</span>
                        </div>
                        <div className="h-1.5 w-full rounded-full bg-surface-2 overflow-hidden">
                          <div
                            className="h-full rounded-full bg-warning"
                            style={{
                              width: `${Math.max(6, Math.round((item.count / maxUserCount) * 100))}%`,
                            }}
                          />
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </Card>
            </div>

            {/* Event Log Table */}
            <div className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex flex-wrap items-center gap-2.5">
                  <div className="w-60">
                    <Input
                      icon={Search}
                      size="sm"
                      value={eventSearch}
                      onChange={(e) => setEventSearch(e.target.value)}
                      placeholder="搜索 IP、用户名、详情..."
                    />
                  </div>
                  <Select
                    size="sm"
                    wrapperClassName="w-32"
                    value={eventNsFilter}
                    onChange={(e) => setEventNsFilter(e.target.value)}
                  >
                    <option value="">全部模块</option>
                    <option value="rdp">RDP</option>
                    <option value="ssh">SSH</option>
                    <option value="panel">面板</option>
                    <option value="manual">手动</option>
                  </Select>
                  <Select
                    size="sm"
                    wrapperClassName="w-36"
                    value={eventActionFilter}
                    onChange={(e) => setEventActionFilter(e.target.value)}
                  >
                    <option value="">全部动作</option>
                    <option value="auth_fail">认证失败</option>
                    <option value="ban">自动封禁</option>
                    <option value="manual_ban">手动封禁</option>
                    <option value="unban">解封</option>
                  </Select>
                </div>
                {events.length > 0 && (
                  <Button size="sm" variant="secondary" icon={Trash2} onClick={handleClearEvents}>
                    清空日志
                  </Button>
                )}
              </div>

              <Card noPadding>
                {filteredEvents.length === 0 ? (
                  <EmptyState
                    icon={Activity}
                    title="暂无安全事件日志"
                    description="系统捕获到 RDP / SSH / 面板的登录失败与自动封禁动作后将实时记录在此。"
                  />
                ) : (
                  <Table maxHeight="520px">
                    <THead>
                      <tr>
                        <Th>时间</Th>
                        <Th>动作</Th>
                        <Th>模块</Th>
                        <Th>来源 IP</Th>
                        <Th>尝试用户名</Th>
                        <Th>详情</Th>
                        <Th align="right">快捷操作</Th>
                      </tr>
                    </THead>
                    <TBody>
                      {pagedEvents.map((ev) => {
                        const act = ACTION_META[ev.action] || {
                          label: ev.action,
                          tone: 'neutral' as const,
                        };
                        const ns = NAMESPACE_META[ev.namespace] || {
                          label: ev.namespace,
                          tone: 'neutral' as const,
                        };
                        return (
                          <Tr key={ev.id}>
                            <Td className="text-xs text-fg-2 tabular-nums whitespace-nowrap">
                              {formatDate(ev.timestamp)}
                            </Td>
                            <Td>
                              <Badge tone={act.tone}>{act.label}</Badge>
                            </Td>
                            <Td>
                              <Badge tone={ns.tone}>{ns.label}</Badge>
                            </Td>
                            <Td className="font-mono text-[12.5px] text-fg">{ev.ip}</Td>
                            <Td className="font-mono text-xs text-fg-2">{ev.username || '-'}</Td>
                            <Td className="text-xs text-fg-2 max-w-[280px]">
                              <div className="truncate" title={ev.detail}>
                                {ev.detail || '-'}
                              </div>
                            </Td>
                            <Td align="right" className="whitespace-nowrap">
                              {ev.ip && ev.ip !== '*' && ev.action === 'auth_fail' && (
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  icon={Ban}
                                  onClick={() => openBanModal(ev.ip, `来自 ${ev.namespace.toUpperCase()} 攻击日志`)}
                                >
                                  封禁
                                </Button>
                              )}
                            </Td>
                          </Tr>
                        );
                      })}
                    </TBody>
                  </Table>
                )}
                {filteredEvents.length > 0 && (
                  <Pagination
                    total={filteredEvents.length}
                    page={safeEventPage}
                    pageSize={eventPageSize}
                    onPageChange={setEventPage}
                    onPageSizeChange={setEventPageSize}
                  />
                )}
              </Card>
            </div>
          </div>
        )}

        {/* Tab 3: Whitelist */}
        {subTab === 'whitelist' && (
          <div className="space-y-4">
            <Card title="防误封内置豁免与快捷保护" icon={UserCheck}>
              <div className="space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-surface-2/70 border border-line p-3.5">
                  <div className="space-y-0.5">
                    <div className="text-[13px] font-medium text-fg">
                      当前访问面板的客户端 IP：
                      <code className="ml-1.5 px-2 py-0.5 rounded bg-surface border border-line font-mono text-brand-fg">
                        {overview?.clientIp || '未知'}
                      </code>
                    </div>
                    <div className="text-xs text-fg-3">
                      建议将常用的固定公网 IP 或办公出口网段加入白名单，避免全端口封禁时误锁自己。
                    </div>
                  </div>
                  {overview?.clientIp && (
                    <Button
                      size="sm"
                      variant={clientAlreadyWhitelisted ? 'secondary' : 'primary'}
                      icon={clientAlreadyWhitelisted ? CheckCircle2 : Plus}
                      disabled={clientAlreadyWhitelisted}
                      onClick={() =>
                        handleQuickAddWhitelist(overview.clientIp, '当前管理员访问 IP')
                      }
                    >
                      {clientAlreadyWhitelisted ? '当前 IP 已受保护' : '一键加入当前 IP 到白名单'}
                    </Button>
                  )}
                </div>

                <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                  <div className="rounded-lg border border-line p-3.5">
                    <Switch
                      checked={overview?.policy.ignorePrivateIps ?? true}
                      onChange={handleTogglePrivateExempt}
                      label="默认免疫局域网私网段"
                      description="自动豁免 10.0.0.0/8、172.16.0.0/12、192.168.0.0/16 与链路本地地址"
                    />
                  </div>
                  <div className="rounded-lg border border-line p-3.5 flex items-start gap-2.5">
                    <CheckCircle2 className="w-4 h-4 text-success shrink-0 mt-0.5" />
                    <div className="text-xs leading-relaxed">
                      <div className="text-[13px] font-medium text-fg">本机回环地址永久免疫</div>
                      <div className="text-fg-3 mt-0.5">
                        <code className="font-mono">127.0.0.0/8</code> 与{' '}
                        <code className="font-mono">::1</code> 始终受系统保护，不会被自动或手动封禁。
                      </div>
                    </div>
                  </div>
                </div>
              </div>
            </Card>

            <Card
              title={`自定义白名单列表 (${whitelist.length})`}
              description="白名单内的 IP 或 CIDR 网段永远不会被自动封禁；添加时若存在冲突封禁记录将自动解封"
              noPadding
              extra={
                <Button size="sm" variant="primary" icon={Plus} onClick={() => setWlModalOpen(true)}>
                  添加白名单
                </Button>
              }
            >
              {whitelist.length === 0 ? (
                <EmptyState
                  icon={UserCheck}
                  title="暂无自定义白名单条目"
                  description="点击上方「添加白名单」或「一键加入当前 IP 到白名单」保护你的管理出口 IP。"
                />
              ) : (
                <Table>
                  <THead>
                    <tr>
                      <Th>IP / CIDR 网段</Th>
                      <Th>备注</Th>
                      <Th>添加时间</Th>
                      <Th align="right">操作</Th>
                    </tr>
                  </THead>
                  <TBody>
                    {whitelist.map((w) => (
                      <Tr key={w.id}>
                        <Td className="font-mono text-[13px] font-medium text-fg">{w.target}</Td>
                        <Td className="text-xs text-fg-2">{w.remark || '-'}</Td>
                        <Td className="text-xs text-fg-3 tabular-nums">
                          {formatDate(w.createdAt)}
                        </Td>
                        <Td align="right">
                          <IconButton
                            icon={Trash2}
                            title="移除白名单"
                            tone="danger"
                            size="sm"
                            onClick={() => handleDeleteWhitelist(w)}
                          />
                        </Td>
                      </Tr>
                    ))}
                  </TBody>
                </Table>
              )}
            </Card>
          </div>
        )}

        {/* Tab 4: Policies */}
        {subTab === 'policy' && policyForm && (
          <form onSubmit={handleSavePolicy} className="space-y-4">
            {renderJailCard(
              'rdp',
              `RDP 远程桌面防护（当前端口 :${overview?.rdpPort || 3389}）`,
              '通过 Windows 原生 Event Log（Security 4625 + RdpCoreTS 140）实时拦截 3389 暴力破解',
              '选择“仅封禁目标端口”时将同时封禁当前 RDP 端口的 TCP 与 UDP，修改 RDP 端口时自动跟随更新'
            )}
            {renderJailCard(
              'ssh',
              '内置 SSH / SFTP 防护',
              '监控 MoServerPanel 内置 SSH 服务的连续密码错误，支持自动升级为 Windows 防火墙封禁',
              '选择“仅封禁目标端口”时仅阻断当前内置 SSH 监听端口'
            )}
            {renderJailCard(
              'panel',
              'Web 面板登录防护',
              '防止外部暴力猜测 MoServerPanel 管理员登录密码，支持联动防火墙屏蔽来源 IP',
              '选择“仅封禁目标端口”时仅阻断面板监听端口，不影响其他业务服务'
            )}

            <Card
              title="本地命令行应急解封"
              icon={Terminal}
              description="如因全端口封禁误锁当前管理 IP，可直接在服务器本地控制台运行以下命令一键解除"
            >
              <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
                <div className="rounded-lg bg-surface-2 border border-line p-3">
                  <div className="text-fg-3 mb-1">解封指定 IP：</div>
                  <code className="font-mono text-fg">
                    mo-server-panel.exe unban 1.2.3.4
                  </code>
                </div>
                <div className="rounded-lg bg-surface-2 border border-line p-3">
                  <div className="text-fg-3 mb-1">清空全部封禁并清理防火墙规则：</div>
                  <code className="font-mono text-fg">
                    mo-server-panel.exe unban all
                  </code>
                </div>
              </div>
            </Card>

            <div className="flex justify-end">
              <Button type="submit" variant="primary" icon={Save} loading={savingPolicy}>
                {savingPolicy ? '保存中...' : '保存全部防护策略'}
              </Button>
            </div>
          </form>
        )}
      </div>

      {/* Manual Ban Modal */}
      <Modal
        open={banModalOpen}
        title="手动封禁 IP / 网段"
        onClose={() => setBanModalOpen(false)}
      >
        <form onSubmit={handleCreateBan} className="space-y-4">
          {overview?.clientIp && banForm.target.trim() === overview.clientIp && (
            <Alert tone="danger" title="警告：目标 IP 为你当前访问面板的地址">
              如果选择全端口封禁，确认后你将立即被断开连接！
            </Alert>
          )}

          <Field
            label="目标 IP 或 CIDR 网段"
            required
            hint="支持单个 IPv4/IPv6 或网段（例如 198.51.100.23 或 198.51.100.0/24）"
          >
            <Input
              mono
              required
              value={banForm.target}
              onChange={(e) => setBanForm({ ...banForm, target: e.target.value })}
              placeholder="例如：198.51.100.23 或 198.51.100.0/24"
            />
          </Field>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <Field label="封禁时长">
              <Select
                value={banForm.durationPreset}
                onChange={(e) => setBanForm({ ...banForm, durationPreset: e.target.value })}
              >
                {DURATION_PRESETS.map((d) => (
                  <option key={d.seconds} value={String(d.seconds)}>
                    {d.label}
                  </option>
                ))}
                <option value="custom">自定义分钟数</option>
              </Select>
            </Field>

            <Field label="封禁范围">
              <Select
                value={banForm.blockScope}
                onChange={(e) =>
                  setBanForm({ ...banForm, blockScope: e.target.value as 'all' | 'port' })
                }
              >
                <option value="all">全端口封禁</option>
                <option value="port">仅封禁指定端口</option>
              </Select>
            </Field>
          </div>

          {banForm.durationPreset === 'custom' && (
            <Field label="自定义封禁分钟数" required>
              <Input
                mono
                type="number"
                min={1}
                required
                value={banForm.customMinutes}
                onChange={(e) => setBanForm({ ...banForm, customMinutes: Number(e.target.value) })}
              />
            </Field>
          )}

          {banForm.blockScope === 'port' && (
            <Field label="指定封禁端口" required>
              <Input
                mono
                type="number"
                min={1}
                max={65535}
                required
                value={banForm.targetPort}
                onChange={(e) => setBanForm({ ...banForm, targetPort: Number(e.target.value) })}
              />
            </Field>
          )}

          <Field label="封禁原因 / 备注">
            <Input
              value={banForm.reason}
              onChange={(e) => setBanForm({ ...banForm, reason: e.target.value })}
              placeholder="例如：持续爆破 3389 端口"
            />
          </Field>

          <Switch
            checked={banForm.firewallSync}
            onChange={(v) => setBanForm({ ...banForm, firewallSync: v })}
            label="立即写入 Windows 防火墙拦截规则"
          />

          <ModalFooter>
            <Button variant="secondary" onClick={() => setBanModalOpen(false)}>
              取消
            </Button>
            <Button type="submit" variant="danger" icon={ShieldOff} loading={banSubmitting}>
              确认封禁
            </Button>
          </ModalFooter>
        </form>
      </Modal>

      {/* Add Whitelist Modal */}
      <Modal
        open={wlModalOpen}
        title="添加白名单 IP / 网段"
        onClose={() => setWlModalOpen(false)}
      >
        <form onSubmit={handleAddWhitelistSubmit} className="space-y-4">
          <Field
            label="IP 或 CIDR 网段"
            required
            hint="例如：203.0.113.10 或 203.0.113.0/24"
          >
            <Input
              mono
              required
              value={wlForm.target}
              onChange={(e) => setWlForm({ ...wlForm, target: e.target.value })}
              placeholder="输入要放行保护的 IP 或网段"
            />
          </Field>

          <Field label="备注">
            <Input
              value={wlForm.remark}
              onChange={(e) => setWlForm({ ...wlForm, remark: e.target.value })}
              placeholder="例如：公司固定出口 IP"
            />
          </Field>

          <ModalFooter>
            <Button variant="secondary" onClick={() => setWlModalOpen(false)}>
              取消
            </Button>
            <Button type="submit" variant="primary" loading={wlSubmitting}>
              添加到白名单
            </Button>
          </ModalFooter>
        </form>
      </Modal>

      {/* Enable Windows Firewall Modal */}
      <Modal
        open={enableFwModalOpen}
        title="一键开启 Windows 防火墙"
        onClose={() => setEnableFwModalOpen(false)}
      >
        <form onSubmit={handleEnableFirewall} className="space-y-4">
          <div className="rounded-lg bg-surface-2/70 border border-line p-3.5 text-xs space-y-2">
            <div className="font-medium text-fg">当前各网络配置集状态：</div>
            <div className="flex flex-wrap gap-2">
              <Badge tone={fw?.domainEnabled ? 'success' : 'neutral'}>
                域 (Domain): {fw?.domainEnabled ? '已开启' : '已关闭'}
              </Badge>
              <Badge tone={fw?.privateEnabled ? 'success' : 'neutral'}>
                专用 (Private): {fw?.privateEnabled ? '已开启' : '已关闭'}
              </Badge>
              <Badge tone={fw?.publicEnabled ? 'success' : 'neutral'}>
                公用 (Public): {fw?.publicEnabled ? '已开启' : '已关闭'}
              </Badge>
            </div>
            {fw && fw.activeProfiles.length > 0 && (
              <div className="text-fg-3">
                当前服务器活动配置集：
                <span className="font-mono text-fg font-medium ml-1">
                  {fw.activeProfiles.join(', ')}
                </span>
              </div>
            )}
          </div>

          <Field label="开启范围">
            <Select
              value={enableFwScope}
              onChange={(e) => setEnableFwScope(e.target.value as 'active' | 'all')}
            >
              <option value="active">
                仅开启当前活动配置集（
                {fw?.activeProfiles && fw.activeProfiles.length > 0
                  ? fw.activeProfiles.join(', ')
                  : 'Public'}
                ，推荐）
              </option>
              <option value="all">开启全部配置集（Domain + Private + Public）</option>
            </Select>
          </Field>

          <div className="rounded-lg border border-line p-3.5">
            <Switch
              checked={autoAllowEssential}
              onChange={setAutoAllowEssential}
              label="开启前自动放行管理端口"
              description={`放行${managedOnly ? '' : `面板端口 (TCP ${overview?.panelPort || 8900})、`}RDP 端口 (TCP+UDP ${overview?.rdpPort || 3389}) 及运行中的内置 SSH 端口。放行失败时将中止开启防火墙。`}
            />
          </div>

          <Alert tone="warning" title="业务端口提醒">
            若服务器上运行了 Nginx（80 / 443）或其他对外业务端口，请先在「端口通行」页确认已添加对应放行规则，避免开启防火墙后拦截业务访问。
          </Alert>

          <ModalFooter>
            {onNavigate && (
              <Button
                variant="ghost"
                onClick={() => {
                  setEnableFwModalOpen(false);
                  onNavigate('firewall');
                }}
              >
                先去端口通行检查
              </Button>
            )}
            <Button variant="secondary" onClick={() => setEnableFwModalOpen(false)}>
              取消
            </Button>
            <Button type="submit" variant="primary" icon={ShieldCheck} loading={enablingFw}>
              {enablingFw ? '正在开启...' : '确认开启防火墙'}
            </Button>
          </ModalFooter>
        </form>
      </Modal>
    </div>
  );
};

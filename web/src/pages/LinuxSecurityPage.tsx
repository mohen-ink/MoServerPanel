import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity, Ban, CheckCircle2, Clock, Download, Infinity as InfinityIcon, Play, Plus, RefreshCw,
  Save, Search, Shield, ShieldAlert, ShieldCheck, Sliders, Terminal, Trash2, Unlock, UserCheck, Users,
} from 'lucide-react';
import {
  ApiError, BanEntry, Fail2BanBanPageItem, Fail2BanBanRecord, Fail2BanPolicy, Fail2BanStatus,
  formatDate, PaginatedFail2BanBans, SecurityEvent, SecurityStats,
} from '../api/client';
import { Pagination } from '../components/Pagination';
import { useNode } from '../contexts/NodeContext';
import {
  Alert, Badge, Button, Card, cn, EmptyState, Field, IconButton, Input, Loading, Modal, ModalFooter,
  PageHeader, Select, StatusBadge, Switch, Table, Tabs, TBody, Td, Th, THead, Tr, useConfirm, useToast,
} from '../components/UI';

function moduleKey(name: string) {
  if (name === 'sshd') return 'ssh';
  if (name === 'mo-server-panel') return 'panel';
  return name;
}

function ModuleBadge({ name }: { name: string }) {
  switch (moduleKey(name)) {
    case 'ssh': return <Badge tone="warning">SSH</Badge>;
    case 'panel': return <Badge tone="brand">面板</Badge>;
    default: return <Badge tone="neutral">{name}</Badge>;
  }
}

const actions: Record<string, { label: string; tone: 'warning' | 'danger' | 'success' }> = {
  auth_fail: { label: '认证失败', tone: 'warning' },
  ban: { label: '自动封禁', tone: 'danger' },
  unban: { label: '已解封', tone: 'success' },
};

const units = [
  { label: '天', seconds: 86400 },
  { label: '小时', seconds: 3600 },
  { label: '分钟', seconds: 60 },
  { label: '秒', seconds: 1 },
];

const presets = [
  { label: '永久封禁', seconds: 0 },
  { label: '10 分钟', seconds: 600 },
  { label: '1 小时', seconds: 3600 },
  { label: '1 天', seconds: 86400 },
  { label: '7 天', seconds: 604800 },
  { label: '自定义', seconds: null },
];

function duration(seconds: number) {
  const unit = units.find(u => seconds % u.seconds === 0)?.seconds ?? 1;
  return { amount: String(seconds / unit), unit };
}

type Duration = ReturnType<typeof duration>;

function TimeInput({ label, value, onChange, min, max }: {
  label: string;
  value: Duration;
  onChange: (next: Duration) => void;
  min: number;
  max: number;
}) {
  return (
    <div className="flex gap-2">
      <Input aria-label={label} type="number" className="min-w-0 flex-1 tabular-nums" required
        min={Math.ceil(min / value.unit)} max={Math.floor(max / value.unit)}
        value={value.amount} onChange={e => onChange({ ...value, amount: e.target.value })} />
      <Select aria-label={label + '单位'} wrapperClassName="w-20 shrink-0"
        value={value.unit} onChange={e => onChange({ ...value, unit: Number(e.target.value) })}>
        {units.map(u => <option key={u.seconds} value={u.seconds}>{u.label}</option>)}
      </Select>
    </div>
  );
}

function Protection({ initial, busy, save }: {
  initial: Fail2BanPolicy;
  busy: boolean;
  save: (policy: Fail2BanPolicy) => void;
}) {
  const durationName = React.useId();
  const [policy, setPolicy] = useState(initial);
  const [windowTime, setWindowTime] = useState(() => duration(initial.find));
  const [preset, setPreset] = useState(() => presets.find(p => p.seconds === initial.ban)?.seconds ?? null);
  const [custom, setCustom] = useState(() => duration(initial.ban || 1800));
  const title = policy.ssh ? 'SSH 防护' : '面板防护';

  useEffect(() => {
    setPolicy(initial);
    setWindowTime(duration(initial.find));
    setPreset(presets.find(p => p.seconds === initial.ban)?.seconds ?? null);
    setCustom(duration(initial.ban || 1800));
  }, [initial.ssh, initial.enabled, initial.port, initial.retry, initial.find, initial.ban]);

  return (
    <Card title={title} icon={policy.ssh ? Terminal : Shield} className="flex flex-col" bodyClassName="flex flex-1"
      extra={<Switch checked={policy.enabled} disabled={busy} label="自动封禁"
        onChange={enabled => setPolicy({ ...policy, enabled })} />}>
      <form aria-label={title} className="@container flex min-w-0 flex-1 flex-col gap-5" onSubmit={e => {
        e.preventDefault();
        save({ ...policy, ignore: initial.ignore, find: Number(windowTime.amount) * windowTime.unit,
          ban: preset ?? Number(custom.amount) * custom.unit });
      }}>
        <div className="grid grid-cols-2 @[24rem]:grid-cols-[1fr_1fr_1.65fr] gap-3">
          <Field label="端口">
            <Input type="number" required min={1} max={65535} disabled={!policy.ssh}
              value={policy.port} onChange={e => setPolicy({ ...policy, port: Number(e.target.value) })} />
          </Field>
          <Field label="失败次数">
            <Input type="number" required min={1} max={1000} value={policy.retry}
              onChange={e => setPolicy({ ...policy, retry: Number(e.target.value) })} />
          </Field>
          <Field label="统计周期" className="col-span-2 @[24rem]:col-span-1">
            <TimeInput label="统计周期" min={10} max={604800} value={windowTime} onChange={setWindowTime} />
          </Field>
        </div>
        <fieldset>
          <legend className="text-[13px] font-medium text-fg mb-1.5">封禁时长</legend>
          <div className="grid grid-cols-3 @[25rem]:grid-cols-6 gap-1 rounded-lg bg-surface-2 p-1">
            {presets.map(({ label, seconds }) => (
              <label key={label} className="cursor-pointer">
                <input type="radio" name={durationName} className="peer sr-only"
                  checked={preset === seconds} onChange={() => setPreset(seconds)} />
                <span className="flex h-8 items-center justify-center rounded-md text-xs font-medium whitespace-nowrap text-fg-2 hover:text-fg peer-checked:text-brand peer-checked:bg-surface peer-checked:shadow-xs peer-checked:ring-1 peer-checked:ring-brand/30 peer-focus-visible:ring-2 peer-focus-visible:ring-brand">
                  {label}
                </span>
              </label>
            ))}
          </div>
          {preset === null && <div className="mt-2">
            <TimeInput label="自定义时长" min={1} max={31536000} value={custom} onChange={setCustom} />
          </div>}
        </fieldset>
        <div className="mt-auto flex justify-end">
          <Button type="submit" variant="primary" icon={Save} disabled={busy}>保存</Button>
        </div>
      </form>
    </Card>
  );
}

function Overview({ status, stats, totalBans, permanentBans }: {
  status: Fail2BanStatus;
  stats?: SecurityStats;
  totalBans: number;
  permanentBans: number;
}) {
  const { jails, jailItems, sshPolicy, policy } = status;
  const activeBans = Math.max(
    totalBans,
    jailItems.reduce((n, jail) => n + (jail.currentlyBanned ?? jail.bans?.length ?? jail.bannedIps.length), 0)
  );
  const totalFailed = jailItems.reduce((n, jail) => n + (jail.totalFailed ?? 0), 0);
  const currentlyFailed = jailItems.reduce((n, jail) => n + (jail.currentlyFailed ?? 0), 0);
  const activeModulesCount = [sshPolicy, policy].filter(p => p.enabled).length;
  const metrics = [
    {
      label: '当前生效封禁', icon: Ban, color: 'bg-danger-soft text-danger-fg', value: activeBans,
      detail: `永久封禁 ${permanentBans} 条 · 生效规则 ${jails.length} 个`,
    },
    {
      label: '今日认证失败', icon: ShieldAlert, color: 'bg-warning-soft text-warning-fg', value: stats?.todayFailures ?? 0,
      detail: `累计拦截 ${totalFailed} 次 · 当前窗口 ${currentlyFailed} 次`,
    },
    {
      label: '今日触发封禁', icon: Activity, color: 'bg-brand-soft text-brand-fg', value: stats?.todayBans ?? 0,
      detail: `已启用 ${activeModulesCount} / 2 个托管防护 · SSH :${sshPolicy.port || 22}`,
    },
    {
      label: 'Fail2ban 与日志监控', icon: ShieldCheck, color: 'bg-surface-2 border border-line text-fg-2',
      detail: `生效 Jail: ${jails.join(' · ') || '无'}`,
    },
  ];

  return (
    <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
      {metrics.map(({ label, icon: Icon, color, value, detail }) => (
        <Card key={label} className="min-w-0">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[13px] text-fg-2">{label}</span>
            <div className={cn('h-8 w-8 rounded-lg grid place-items-center', color)}>
              <Icon className="w-4 h-4" />
            </div>
          </div>
          {value !== undefined ? (
            <div className="mt-3 text-[28px] leading-none font-semibold tabular-nums text-fg">{value}</div>
          ) : (
            <div className="mt-3 flex flex-wrap items-center gap-1.5">
              <StatusBadge active activeText="Fail2ban 运行中" />
              <Badge tone="brand">systemd journal</Badge>
            </div>
          )}
          <div className="mt-2.5 text-xs text-fg-3 truncate" title={detail}>{detail}</div>
        </Card>
      ))}
    </div>
  );
}

type BanRow = Fail2BanBanRecord & {
  source: string;
  firewallOn: boolean;
  id?: string;
  username?: string;
};

function mergeBans(status: Fail2BanStatus, bans: BanEntry[], events: SecurityEvent[]): BanRow[] {
  // 日志按时间倒序返回，保留每个 IP 最近一次有用户名的尝试。
  const usernames = new Map<string, string>();
  for (const { ip, username } of events) {
    if (username && !usernames.has(ip)) usernames.set(ip, username);
  }
  const rows = status.active ? status.jailItems.flatMap(jail => {
    const records = jail.bans ?? jail.bannedIps.map(ip => ({ ip, permanent: false }));
    return records.map(b => ({
      ...b, source: jail.name, firewallOn: true, username: usernames.get(b.ip),
    }));
  }) : [];
  return [
    ...rows,
    ...bans.map(b => {
      const ip = b.target || b.ip;
      return {
        ip, id: b.id, source: 'panel', firewallOn: false, username: usernames.get(ip) || b.username,
        bannedAt: b.bannedAt, expiresAt: b.expiresAt || b.bannedUntil, permanent: !!b.permanent,
      };
    }),
  ];
}

function BanList({
  status,
  items,
  total,
  totalBans,
  page,
  pageSize,
  search,
  module,
  loadingPage,
  busy,
  onSearchChange,
  onModuleChange,
  onPageChange,
  onPageSizeChange,
  onBan,
  onWhitelist,
  onUnban,
  onUnbanAll,
}: {
  status: Fail2BanStatus;
  items: BanRow[];
  total: number;
  totalBans: number;
  page: number;
  pageSize: number;
  search: string;
  module: string;
  loadingPage: boolean;
  busy: boolean;
  onSearchChange: (v: string) => void;
  onModuleChange: (v: string) => void;
  onPageChange: (p: number) => void;
  onPageSizeChange: (s: number) => void;
  onBan: () => void;
  onWhitelist: (ip: string) => void;
  onUnban: (ban: BanRow) => void;
  onUnbanAll: () => void;
}) {
  const modules = useMemo(() => new Set(['ssh', 'panel', ...status.jails.map(moduleKey)]), [status.jails]);

  return (
    <>
      {status.active && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2.5">
            <div className="w-64">
              <Input size="sm" icon={Search} value={search} onChange={e => onSearchChange(e.target.value)}
                placeholder="搜索 IP、用户名或来源..." />
            </div>
            <Select size="sm" wrapperClassName="w-36" value={module} onChange={e => onModuleChange(e.target.value)}>
              <option value="">全部模块</option>
              {Array.from(modules, key => (
                <option key={key} value={key}>{key === 'ssh' ? 'SSH' : key === 'panel' ? 'Web 面板' : key}</option>
              ))}
            </Select>
          </div>
          {totalBans > 0 && (
            <Button size="sm" variant="danger-outline" icon={Trash2} disabled={busy} onClick={onUnbanAll}>
              全部解封 ({totalBans})
            </Button>
          )}
        </div>
      )}
      <Card noPadding title={status.active ? undefined : '封禁记录'}>
        {loadingPage && !items.length ? (
          <Loading text="正在加载封禁记录..." />
        ) : !items.length ? (
          <EmptyState icon={ShieldCheck}
            title={totalBans ? '没有匹配的封禁记录' : '当前没有生效中的封禁 IP'}
            description={totalBans ? '尝试清空搜索关键词或筛选条件。' : 'SSH 或面板登录失败达到阈值后，将在此显示封禁记录。'}
            action={!totalBans && status.jails.length > 0 && (
              <Button variant="primary" icon={Ban} onClick={onBan}>手动封禁 IP</Button>
            )} />
        ) : (
          <Table>
            <THead>
              <tr>
                <Th>封禁目标 (IP)</Th><Th>来源模块</Th><Th>封禁时间 / 到期时间</Th>
                <Th>联动状态</Th><Th align="right">操作</Th>
              </tr>
            </THead>
            <TBody>
              {items.map(b => (
                <Tr key={b.id || `${b.source}-${b.ip}`}>
                  <Td>
                    <div className="font-mono text-[13px] font-semibold text-danger-fg">{b.ip}</div>
                    {b.username && (
                      <div className="text-xs text-fg-3 mt-0.5">
                        尝试用户: <span className="font-mono text-fg-2">{b.username}</span>
                      </div>
                    )}
                  </Td>
                  <Td><ModuleBadge name={b.source} /></Td>
                  <Td className="text-xs tabular-nums whitespace-nowrap">
                    {b.bannedAt && <div className="text-fg-3">{formatDate(b.bannedAt)}</div>}
                    <div className="mt-0.5">
                      {b.permanent ? (
                        <Badge tone="danger" icon={InfinityIcon}>永久封禁</Badge>
                      ) : (
                        <span className="inline-flex items-center gap-1 text-fg-2">
                          <Clock className="w-3 h-3 text-fg-3" />{formatDate(b.expiresAt)}
                        </span>
                      )}
                    </div>
                  </Td>
                  <Td>
                    {b.firewallOn ? <Badge tone="success">Fail2ban 已联动</Badge> : <Badge tone="neutral">仅应用层</Badge>}
                  </Td>
                  <Td align="right">
                    <div className="flex items-center justify-end gap-1">
                      {status.active && (
                        <Button size="sm" variant="ghost" icon={UserCheck} disabled={busy}
                          onClick={() => onWhitelist(b.ip)}>加白</Button>
                      )}
                      <Button size="sm" variant="secondary" icon={Unlock} disabled={busy}
                        onClick={() => onUnban(b)}>解封</Button>
                    </div>
                  </Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        )}
        {total > 0 && (
          <Pagination
            total={total}
            page={page}
            pageSize={pageSize}
            onPageChange={onPageChange}
            onPageSizeChange={onPageSizeChange}
          />
        )}
      </Card>
    </>
  );
}

function AttackLog({ events, stats, bans, onBan }: {
  events: SecurityEvent[];
  stats?: SecurityStats;
  bans: BanRow[];
  onBan: (ip: string) => void;
}) {
  const [search, setSearch] = useState('');
  const [module, setModule] = useState('');
  const [action, setAction] = useState('');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const query = search.trim().toLowerCase();
  const filtered = useMemo(() => events.filter(ev =>
    (!module || moduleKey(ev.namespace) === module) && (!action || ev.action === action) &&
    (!query || [ev.ip, ev.username, ev.detail].some(value => value?.toLowerCase().includes(query)))
  ), [events, module, action, query]);
  const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize));
  const safePage = Math.min(page, totalPages);
  const pageItems = useMemo(
    () => filtered.slice((safePage - 1) * pageSize, safePage * pageSize),
    [filtered, safePage, pageSize]
  );
  useEffect(() => {
    setPage(1);
  }, [query, module, action, pageSize]);
  const bannedIps = useMemo(() => new Set(bans.map(b => b.ip)), [bans]);
  const maxTrendCount = Math.max(1, ...(stats?.hourlyTrend || []).map(t => t.count));
  const maxUserCount = Math.max(1, ...(stats?.topUsernames || []).map(u => u.count));

  if (!stats) {
    return <Alert tone="warning" title="暂时无法读取攻击日志与统计">请稍后刷新重试。</Alert>;
  }

  return (
    <div className="space-y-4">
      <Card title="近 24 小时认证失败趋势" icon={Activity}>
        <div className="flex items-end gap-1.5 h-32 pt-7">
          {(stats.hourlyTrend || []).map((pt, index) => {
            const pct = pt.count > 0 ? Math.max(8, Math.round((pt.count / maxTrendCount) * 100)) : 3;
            return (
              <div
                key={index}
                className="flex-1 min-w-0 flex flex-col items-center justify-end h-full group"
                title={`${pt.hour} — ${pt.count} 次失败`}
              >
                <div className="text-[10px] text-fg-3 opacity-0 group-hover:opacity-100 transition-opacity mb-1 tabular-nums">
                  {pt.count}
                </div>
                <div
                  className={cn(
                    'w-full shrink-0 rounded-t transition-all',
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
          <span>{stats.hourlyTrend?.[0]?.hour || '24h前'}</span>
          <span>{stats.hourlyTrend?.[6]?.hour || ''}</span>
          <span>{stats.hourlyTrend?.[12]?.hour || ''}</span>
          <span>{stats.hourlyTrend?.[18]?.hour || ''}</span>
          <span>{stats.hourlyTrend?.[23]?.hour || '现在'}</span>
        </div>
      </Card>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <Card title="高频攻击 IP 排行 (Top 8)" icon={ShieldAlert}>
          {!stats.topIps || stats.topIps.length === 0 ? (
            <p className="text-xs text-fg-3 py-4 text-center">暂无攻击来源 IP 统计数据</p>
          ) : (
            <div className="space-y-2.5">
              {stats.topIps.slice(0, 8).map((item, idx) => (
                <div
                  key={item.key}
                  className="flex items-center justify-between gap-3 text-[13px]"
                >
                  <div className="flex items-center gap-2.5 min-w-0">
                    <span className="w-5 text-xs font-mono text-fg-3 tabular-nums">
                      #{idx + 1}
                    </span>
                    <span className="font-mono text-fg truncate">{item.key}</span>
                    {bannedIps.has(item.key) && <Badge tone="danger">已封禁</Badge>}
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    <span className="text-xs font-mono text-fg-2 tabular-nums">
                      {item.count} 次
                    </span>
                    {!bannedIps.has(item.key) && (
                      <Button
                        size="sm"
                        variant="danger-outline"
                        onClick={() => onBan(item.key)}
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
          {!stats.topUsernames || stats.topUsernames.length === 0 ? (
            <p className="text-xs text-fg-3 py-4 text-center">
              暂无用户名统计
            </p>
          ) : (
            <div className="space-y-2.5">
              {stats.topUsernames.slice(0, 8).map((item, idx) => (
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

      <div className="space-y-3">
        <div className="flex flex-wrap items-center gap-2.5">
          <div className="w-60">
            <Input size="sm" icon={Search} value={search} onChange={e => setSearch(e.target.value)}
              placeholder="搜索 IP、用户名、详情..." />
          </div>
          <Select size="sm" wrapperClassName="w-32" value={module} onChange={e => setModule(e.target.value)}>
            <option value="">全部模块</option>
            <option value="ssh">SSH</option>
            <option value="panel">面板</option>
          </Select>
          <Select size="sm" wrapperClassName="w-36" value={action} onChange={e => setAction(e.target.value)}>
            <option value="">全部动作</option>
            {Object.entries(actions).map(([key, meta]) => <option key={key} value={key}>{meta.label}</option>)}
          </Select>
        </div>
        <Card noPadding>
          {!filtered.length ? (
            <EmptyState icon={Activity} title={events.length ? '没有匹配的安全事件' : '暂无安全事件日志'} />
          ) : (
            <Table maxHeight="520px">
              <THead>
                <tr>
                  <Th>时间</Th><Th>动作</Th><Th>模块</Th><Th>来源 IP</Th><Th>尝试用户名</Th>
                  <Th>详情</Th><Th align="right">快捷操作</Th>
                </tr>
              </THead>
              <TBody>
                {pageItems.map(ev => {
                  const meta = actions[ev.action];
                  return (
                    <Tr key={ev.id}>
                      <Td className="text-xs text-fg-2 tabular-nums whitespace-nowrap">{formatDate(ev.timestamp)}</Td>
                      <Td><Badge tone={meta?.tone ?? 'neutral'}>{meta?.label ?? ev.action}</Badge></Td>
                      <Td><ModuleBadge name={ev.namespace} /></Td>
                      <Td className="font-mono text-[12.5px] text-fg">{ev.ip}</Td>
                      <Td className="font-mono text-xs text-fg-2">{ev.username || '-'}</Td>
                      <Td className="text-xs text-fg-2 max-w-[280px]">
                        <div className="truncate" title={ev.detail}>{ev.detail || '-'}</div>
                      </Td>
                      <Td align="right" className="whitespace-nowrap">
                        {ev.action === 'auth_fail' && ev.ip && ev.ip !== '*' && !bannedIps.has(ev.ip) && (
                          <Button size="sm" variant="ghost" icon={Ban} onClick={() => onBan(ev.ip)}>封禁</Button>
                        )}
                      </Td>
                    </Tr>
                  );
                })}
              </TBody>
            </Table>
          )}
          {filtered.length > 0 && (
            <Pagination
              total={filtered.length}
              page={safePage}
              pageSize={pageSize}
              onPageChange={setPage}
              onPageSizeChange={setPageSize}
            />
          )}
        </Card>
      </div>
    </div>
  );
}

function whitelistTargets(ignore: string) {
  return new Set(ignore.split(/[\s,]+/).filter(ip => ip && ip !== '127.0.0.0/8' && ip !== '::1'));
}

function Whitelist({ clientIp, items, busy, onAdd, onRemove }: {
  clientIp?: string;
  items: { target: string; ssh: boolean; panel: boolean }[];
  busy: boolean;
  onAdd: (ip?: string) => void;
  onRemove: (target: string) => void;
}) {
  const protectedIp = clientIp === '::1' || clientIp?.startsWith('127.') || items.some(w => w.target === clientIp);
  return (
    <div className="space-y-4">
      <Card title="防误封内置豁免与快捷保护" icon={UserCheck} bodyClassName="space-y-4">
        {clientIp && (
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-surface-2/70 border border-line p-3.5">
            <div className="text-[13px] font-medium text-fg">
              当前访问面板的客户端 IP：
              <code className="ml-1.5 px-2 py-0.5 rounded bg-surface border border-line font-mono text-brand-fg break-all">
                {clientIp}
              </code>
            </div>
            <Button size="sm" variant={protectedIp ? 'secondary' : 'primary'} icon={protectedIp ? CheckCircle2 : Plus}
              disabled={busy || protectedIp} onClick={() => onAdd(clientIp)}>
              {protectedIp ? '当前 IP 已受保护' : '一键加入当前 IP 到白名单'}
            </Button>
          </div>
        )}
        <div className="rounded-lg border border-line p-3.5 flex items-start gap-2.5">
          <CheckCircle2 className="w-4 h-4 text-success shrink-0 mt-0.5" />
          <div className="text-xs leading-relaxed">
            <div className="text-[13px] font-medium text-fg">本机回环地址永久免疫</div>
            <div className="text-fg-3 mt-0.5">
              <code>127.0.0.0/8</code> 与 <code>::1</code> 自动写入托管规则的 <code>ignoreip</code>，始终受保护。
            </div>
          </div>
        </div>
      </Card>
      <Card title={`自定义白名单列表 (${items.length})`} noPadding
        extra={<Button size="sm" variant="primary" icon={Plus} disabled={busy} onClick={() => onAdd()}>添加白名单</Button>}>
        {!items.length ? <EmptyState icon={UserCheck} title="暂无自定义白名单条目" /> : (
          <Table>
            <THead><tr><Th>IP / CIDR 网段</Th><Th>生效范围</Th><Th align="right">操作</Th></tr></THead>
            <TBody>
              {items.map(({ target, ssh, panel }) => (
                <Tr key={target}>
                  <Td className="font-mono text-[13px] font-medium text-fg">{target}</Td>
                  <Td>
                    <div className="flex items-center gap-1.5">
                      {ssh && <ModuleBadge name="ssh" />}
                      {panel && <ModuleBadge name="panel" />}
                    </div>
                  </Td>
                  <Td align="right">
                    <IconButton icon={Trash2} title="移除白名单" tone="danger" size="sm"
                      disabled={busy} onClick={() => onRemove(target)} />
                  </Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        )}
      </Card>
    </div>
  );
}

function EmergencyCommands() {
  return (
    <Card title="本地命令行应急解封" icon={Terminal} description="如误封管理 IP，请在服务器本地控制台运行以下命令。">
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
        <div className="rounded-lg bg-surface-2 border border-line p-3">
          <div className="text-fg-3 mb-1">解封指定 IP</div>
          <code className="font-mono text-fg">fail2ban-client unban &lt;IP&gt;</code>
        </div>
        <div className="rounded-lg bg-surface-2 border border-line p-3">
          <div className="text-fg-3 mb-1">解除所有 Jail 的封禁</div>
          <code className="font-mono text-fg">fail2ban-client unban --all</code>
        </div>
      </div>
    </Card>
  );
}

export function LinuxSecurityPage() {
  const { nodeId } = useNode();
  return <Fail2BanPanel key={nodeId} />;
}

function Fail2BanPanel() {
  const { api } = useNode();
  const { showToast } = useToast();
  const confirmDialog = useConfirm();
  const [tab, setTab] = useState('bans');
  const [status, setStatus] = useState<Fail2BanStatus>();
  const [bans, setBans] = useState<BanEntry[]>([]);
  const [serverPage, setServerPage] = useState<PaginatedFail2BanBans | null>(null);
  const [serverPaginated, setServerPaginated] = useState(true);
  const [banSearch, setBanSearch] = useState('');
  const [debouncedSearch, setDebouncedSearch] = useState('');
  const [banModule, setBanModule] = useState('');
  const [banPage, setBanPage] = useState(1);
  const [banPageSize, setBanPageSize] = useState(20);
  const [loadingPage, setLoadingPage] = useState(false);
  const [events, setEvents] = useState<SecurityEvent[]>([]);
  const [stats, setStats] = useState<SecurityStats>();
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [modal, setModal] = useState<'ban' | 'whitelist'>();
  const [target, setTarget] = useState('');
  const [jail, setJail] = useState('');
  const busy = loading || submitting;
  const canPoll = !!status && !busy;
  const generation = useRef(0);
  const banReqSeq = useRef(0);

  useEffect(() => {
    const t = window.setTimeout(() => setDebouncedSearch(banSearch.trim()), 250);
    return () => window.clearTimeout(t);
  }, [banSearch]);

  useEffect(() => {
    setBanPage(1);
  }, [debouncedSearch, banModule, banPageSize]);

  const fetchServerBans = useCallback(async (page: number, pageSize: number, search: string, module: string, silent = false) => {
    const seq = ++banReqSeq.current;
    if (!silent) setLoadingPage(true);
    try {
      const res = await api.fail2banBans({ page, pageSize, search, module });
      if (seq !== banReqSeq.current) return true;
      setServerPage(res);
      setServerPaginated(true);
      return true;
    } catch (err) {
      if (seq !== banReqSeq.current) return true;
      if (err instanceof ApiError && err.status === 404) {
        setServerPaginated(false);
        setServerPage(null);
        return false;
      }
      if (!silent) showToast('error', (err as Error).message);
      return true;
    } finally {
      if (!silent && seq === banReqSeq.current) setLoadingPage(false);
    }
  }, [api, showToast]);

  const refreshEvents = useCallback(async (seq: number, silent: boolean) => {
    try {
      const log = await api.fail2banEvents(250);
      if (seq !== generation.current) return;
      setEvents(log?.items ?? []);
      setStats(log?.stats);
    } catch {
      if (!silent && seq === generation.current) {
        // Keep existing stats if background events fetch fails transiently
      }
    }
  }, [api]);

  const refresh = useCallback(async (silent = false, includeEvents = true) => {
    const seq = ++generation.current;
    if (!silent) setLoading(true);
    try {
      if (serverPaginated) {
        const [result, ok] = await Promise.all([
          api.fail2banStatus(true),
          fetchServerBans(banPage, banPageSize, debouncedSearch, banModule, true),
        ]);
        if (seq !== generation.current) return;
        if (!ok) {
          // Remote node is an older agent without /bans pagination: fallback cleanly
          const [full, local] = await Promise.all([api.fail2banStatus(false), api.listBans('panel')]);
          if (seq !== generation.current) return;
          setStatus(full);
          setBans(local.items ?? []);
        } else {
          setStatus(result);
        }
        if (!result.active) setModal(undefined);
        setError('');
      } else {
        const [result, local] = await Promise.all([
          api.fail2banStatus(false),
          api.listBans('panel'),
        ]);
        if (seq !== generation.current) return;
        setStatus(result);
        setBans(local.items ?? []);
        if (!result.active) setModal(undefined);
        setError('');
      }
      if (includeEvents) {
        // Load events asynchronously in the background so first screen renders immediately
        void refreshEvents(seq, silent);
      }
    } catch (err) {
      if (!silent && seq === generation.current) setError((err as Error).message);
    } finally {
      if (!silent && seq === generation.current) setLoading(false);
    }
  }, [api, serverPaginated, fetchServerBans, banPage, banPageSize, debouncedSearch, banModule, refreshEvents]);

  useEffect(() => {
    void refresh(false, true);
    return () => { generation.current++; };
  }, [api]);

  useEffect(() => {
    if (!status || !serverPaginated) return;
    void fetchServerBans(banPage, banPageSize, debouncedSearch, banModule, false);
  }, [banPage, banPageSize, debouncedSearch, banModule, serverPaginated, fetchServerBans]);

  useEffect(() => {
    if (!canPoll) return;
    let pending = false;
    const timer = window.setInterval(async () => {
      if (pending) return;
      pending = true;
      await refresh(true, tab === 'events');
      pending = false;
    }, 15000);
    return () => window.clearInterval(timer);
  }, [canPoll, refresh, tab]);

  const apply = async (action: () => Promise<string>) => {
    if (busy) return;
    const seq = ++generation.current;
    setSubmitting(true);
    try {
      const message = await action();
      if (seq !== generation.current) return;
      setModal(undefined);
      showToast('success', message);
      await refresh();
    } catch (err) {
      if (seq === generation.current) showToast('error', (err as Error).message);
    } finally {
      setSubmitting(false);
    }
  };

  const legacyBans = useMemo(() => (status && !serverPaginated ? mergeBans(status, bans, events) : []), [status, serverPaginated, bans, events]);
  const legacyFiltered = useMemo(() => {
    if (serverPaginated) return [];
    const q = debouncedSearch.toLowerCase();
    return legacyBans.filter(({ ip, source, username }) => {
      const key = moduleKey(source);
      if (banModule && key !== banModule) return false;
      if (!q) return true;
      return [ip, username, source, key === 'panel' ? 'Web 面板' : key].some(v => v?.toLowerCase().includes(q));
    });
  }, [serverPaginated, legacyBans, banModule, debouncedSearch]);

  const eventUsernames = useMemo(() => {
    const map = new Map<string, string>();
    for (const ev of events) {
      if (ev.username && !map.has(ev.ip)) map.set(ev.ip, ev.username);
    }
    return map;
  }, [events]);

  const currentBanItems: BanRow[] = useMemo(() => {
    if (serverPaginated && serverPage) {
      return (serverPage.items || []).map((b: Fail2BanBanPageItem) => ({
        ...b,
        username: b.username || eventUsernames.get(b.ip),
      }));
    }
    const safeP = Math.min(banPage, Math.max(1, Math.ceil(legacyFiltered.length / banPageSize)));
    return legacyFiltered.slice((safeP - 1) * banPageSize, safeP * banPageSize);
  }, [serverPaginated, serverPage, eventUsernames, legacyFiltered, banPage, banPageSize]);

  const filteredTotal = serverPaginated ? (serverPage?.total ?? 0) : legacyFiltered.length;
  const totalBansCount = serverPaginated
    ? (serverPage?.totalBans ?? status?.jailItems.reduce((n, j) => n + j.currentlyBanned, 0) ?? 0)
    : legacyBans.length;
  const permanentBansCount = serverPaginated
    ? (serverPage?.permanentBans ?? status?.jailItems.reduce((n, j) => n + (j.permanentBanned ?? 0), 0) ?? 0)
    : legacyBans.filter(b => b.permanent).length;
  const effectiveBanPage = serverPaginated
    ? (serverPage?.page ?? banPage)
    : Math.min(banPage, Math.max(1, Math.ceil(legacyFiltered.length / banPageSize)));
  const ssh = whitelistTargets(status?.sshPolicy.ignore ?? '');
  const panel = whitelistTargets(status?.policy.ignore ?? '');
  const whitelistItems = Array.from(new Set([...ssh, ...panel]), target => ({
    target, ssh: ssh.has(target), panel: panel.has(target),
  }));
  const clientIp = status?.clientIp?.trim();
  const jails = status?.jails ?? [];

  const openBan = (ip = '') => {
    setTarget(ip);
    setJail(jails.includes('sshd') ? 'sshd' : jails[0] || '');
    setModal('ban');
  };

  const addWhitelist = (ip?: string) => {
    if (!ip) {
      setTarget('');
      setModal('whitelist');
      return;
    }
    return apply(async () => {
      const { unbanned } = await api.addFail2BanWhitelist(ip);
      return `已将 ${ip} 加入白名单` + (unbanned > 0 ? `，并自动解封 ${unbanned} 条记录` : '');
    });
  };

  const submitTarget = async (e: React.FormEvent) => {
    e.preventDefault();
    const ip = target.trim();
    if (!ip || busy) return;
    if (modal === 'whitelist') return addWhitelist(ip);
    if (!jails.includes(jail)) return;
    if (ip.toLowerCase() === clientIp?.toLowerCase()) {
      const ok = await confirmDialog({
        title: '高危确认：目标为您当前访问 IP',
        description: `在 ${jail} 中封禁 ${ip} 可能导致您无法访问面板或 SSH。仍要继续吗？`,
        confirmText: '仍要封禁',
        danger: true,
      });
      if (!ok) return;
    }
    await apply(async () => {
      await api.banFail2BanIP(jail, ip);
      return `已封禁 ${ip}`;
    });
  };

  const unban = (ban: BanRow) => apply(async () => {
    if (ban.firewallOn) await api.unbanFail2BanIP(ban.source, ban.ip);
    else await api.deleteBanById(ban.id!);
    return `已解封 ${ban.ip}`;
  });

  const unbanAll = async () => {
    const ok = await confirmDialog({
      title: '清空全部封禁记录',
      description: `确认解除全部 ${totalBansCount} 条封禁记录？这会同时清除所有 Jail 和面板限流封禁。`,
      confirmText: '全部解封',
      danger: true,
    });
    if (ok) await apply(async () => {
      const { removed } = await api.unbanAllFail2Ban();
      return `已解除 ${removed} 条封禁记录`;
    });
  };

  const removeWhitelist = async (target: string) => {
    const ok = await confirmDialog({
      title: '移除白名单',
      description: `确认将 ${target} 从白名单移除？移除后，登录失败达到阈值时该地址将被自动封禁。`,
      confirmText: '移除',
      danger: true,
    });
    if (ok) await apply(async () => {
      await api.removeFail2BanWhitelist(target);
      return `已移除白名单 ${target}`;
    });
  };

  const install = () => apply(async () => {
    await api.installFail2Ban();
    return 'Fail2ban 已启动';
  });

  const save = (policy: Fail2BanPolicy) => apply(async () => {
    await api.saveJail(policy);
    return '策略已保存';
  });

  return (
    <div>
      <PageHeader
        title="入侵防护（Fail2Ban）"
        description="实时监控 SSH / Web 面板登录爆破，自动联动 Linux Fail2ban 下发封禁规则"
        actions={
          <>
            <Button variant="secondary" disabled={busy} onClick={() => refresh()}>
              <RefreshCw className={cn('w-3.5 h-3.5', loading && 'animate-spin')} />
              刷新
            </Button>
            {status?.active && (
              <Button variant="primary" icon={Ban} disabled={busy} onClick={() => openBan()}>手动封禁 IP</Button>
            )}
          </>
        }
      />
      <div className="space-y-4">
        {error && <Alert tone="danger" title="加载入侵防护数据失败">{error}</Alert>}
        {!status && loading && <Loading text="正在加载入侵防护状态..." />}
        {status && !status.active && (
          <Card bodyClassName="flex flex-wrap items-center justify-between gap-4">
            <div className="flex gap-3 items-center text-sm font-medium">
              Fail2ban
              <Badge tone="neutral">{status.installed ? '未运行' : '未安装'}</Badge>
            </div>
            <Button variant="primary" disabled={busy} loading={submitting} icon={status.installed ? Play : Download} onClick={install}>
              {status.installed ? submitting ? '启动中…' : '启动' : submitting ? '安装中…' : '一键安装'}
            </Button>
          </Card>
        )}
        {status?.active && (
          <>
            {status.error && <Alert tone="warning" title="读取失败">{status.error}</Alert>}
            <Overview status={status} stats={stats} totalBans={totalBansCount} permanentBans={permanentBansCount} />
            <Tabs value={tab} onChange={setTab} items={[
              { key: 'bans', label: '封禁与黑名单', icon: Ban, count: totalBansCount },
              { key: 'events', label: '攻击日志与统计', icon: Activity, count: events.length },
              { key: 'whitelist', label: '白名单管理', icon: UserCheck, count: whitelistItems.length },
              { key: 'policy', label: '防护策略', icon: Sliders },
            ]} />
          </>
        )}
        {status && (status.active ? tab === 'bans' : totalBansCount > 0) && (
          <BanList
            key={String(status.active)}
            status={status}
            items={currentBanItems}
            total={filteredTotal}
            totalBans={totalBansCount}
            page={effectiveBanPage}
            pageSize={banPageSize}
            search={banSearch}
            module={banModule}
            loadingPage={loadingPage}
            busy={busy}
            onSearchChange={setBanSearch}
            onModuleChange={setBanModule}
            onPageChange={setBanPage}
            onPageSizeChange={setBanPageSize}
            onBan={openBan}
            onWhitelist={addWhitelist}
            onUnban={unban}
            onUnbanAll={unbanAll}
          />
        )}
        {status?.active && tab === 'events' && (
          <AttackLog events={events} stats={stats} bans={currentBanItems} onBan={openBan} />
        )}
        {status?.active && tab === 'whitelist' && (
          <Whitelist clientIp={clientIp} items={whitelistItems} busy={busy} onAdd={addWhitelist} onRemove={removeWhitelist} />
        )}
        {status?.active && (
          <div className="space-y-4" hidden={tab !== 'policy'}>
            <div className="grid gap-4 lg:grid-cols-2">
              <Protection initial={status.sshPolicy} busy={busy} save={save} />
              <Protection initial={status.policy} busy={busy} save={save} />
            </div>
            <EmergencyCommands />
          </div>
        )}
      </div>

      <Modal open={!!modal} title={modal === 'ban' ? '手动封禁 IP' : '添加白名单'}
        onClose={() => { if (!busy) setModal(undefined); }}>
        <form className="space-y-4" onSubmit={submitTarget}>
          <Field label={modal === 'ban' ? '目标 IP' : 'IP / CIDR 网段'} required>
            <Input mono required autoFocus disabled={busy} value={target} onChange={e => setTarget(e.target.value)}
              placeholder={modal === 'ban' ? '203.0.113.10' : '203.0.113.10 或 10.0.0.0/8'} />
          </Field>
          {modal === 'ban' && (
            <Field label="目标防护规则" required>
              <Select disabled={busy || !jails.length} value={jail} onChange={e => setJail(e.target.value)}>
                {!jails.length && <option value="">请先启用防护规则</option>}
                {jails.map(name => <option key={name} value={name}>{name}</option>)}
              </Select>
            </Field>
          )}
          <ModalFooter>
            <Button disabled={busy} onClick={() => setModal(undefined)}>取消</Button>
            <Button type="submit" variant={modal === 'ban' ? 'danger' : 'primary'} loading={submitting}
              disabled={busy || !target.trim() || (modal === 'ban' && !jails.includes(jail))}>
              {modal === 'ban' ? '确认封禁' : '添加白名单'}
            </Button>
          </ModalFooter>
        </form>
      </Modal>
    </div>
  );
}

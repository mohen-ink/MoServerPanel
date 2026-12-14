import { useCallback, useEffect, useRef, useState } from 'react';
import {
  ArrowDown, ArrowUp, ArrowUpCircle, Cpu, HardDrive, MemoryStick, MoreHorizontal, Network,
  Pencil, Plus, RefreshCw, Search, Server, ShieldOff, TerminalSquare, Trash2,
} from 'lucide-react';
import { FleetConfig, FleetNode, FleetOverview, formatBytes, formatDate, hubApi, NodeSnapshot } from '../api/client';
import { AddNodeModal } from '../components/AddNodeModal';
import { BatchUpdateModal } from '../components/BatchUpdateModal';
import { nodeStates } from '../components/NodeSwitcher';
import {
  Alert, Badge, Button, cn, EmptyState, Field, IconButton, Input, Loading, Modal, ModalFooter,
  Select, Switch, useConfirm, useToast,
} from '../components/UI';

interface Props {
  config: FleetConfig;
  onNodesChange: (nodes: FleetNode[]) => void;
  onNavigate: (node: FleetNode | undefined, page: 'dashboard' | 'terminal') => void;
}

function systemDisk(s?: NodeSnapshot) {
  return s?.disks?.find(d => d.mountpoint === '/' || /^c:[\\/]?$/i.test(d.mountpoint)) ?? s?.disks?.[0];
}

function average(values: (number | undefined)[]) {
  const valid = values.filter((n): n is number => n !== undefined);
  return valid.length ? valid.reduce((a, b) => a + b, 0) / valid.length : undefined;
}

function uptime(seconds: number) {
  if (seconds >= 86400) return `${Math.floor(seconds / 86400)} 天`;
  if (seconds >= 3600) return `${Math.floor(seconds / 3600)} 小时`;
  return `${Math.floor(seconds / 60)} 分钟`;
}

function Traffic({ recv, sent }: { recv: number; sent: number }) {
  return (
    <>
      <span className="flex items-center gap-1 whitespace-nowrap" title="下载"><ArrowDown className="size-3.5 text-success-fg" /><span className="sr-only">下载</span>{formatBytes(recv)}/s</span>
      <span className="flex items-center gap-1 whitespace-nowrap" title="上传"><ArrowUp className="size-3.5 text-brand-fg" /><span className="sr-only">上传</span>{formatBytes(sent)}/s</span>
    </>
  );
}

function Summary({ live, total, online }: { live: NodeSnapshot[]; total: number; online: number }) {
  const disks = live.map(systemDisk);
  const stats = [
    { label: '在线节点', icon: Network, value: 100 * online / total, color: 'text-success',
      detail: online === total ? '全部在线' : `在线率 ${Math.floor(100 * online / total)}%` },
    { label: '平均 CPU', icon: Cpu, value: average(live.map(s => s.cpuPercent)), color: 'text-brand',
      detail: `共 ${live.reduce((v, s) => v + s.cpuCores, 0)} 核` },
    { label: '平均内存', icon: MemoryStick, value: average(live.map(s => s.memTotal ? s.memPercent : undefined)),
      color: 'text-indigo-500 dark:text-indigo-400', detail: `共 ${formatBytes(live.reduce((v, s) => v + s.memTotal, 0))}` },
    { label: '平均系统盘', icon: HardDrive, value: average(disks.map(d => d?.usedPercent)),
      color: 'text-teal-600 dark:text-teal-400', detail: `共 ${formatBytes(disks.reduce((v, d) => v + (d?.total ?? 0), 0))}` },
  ];
  return (
    <div className="grid grid-cols-2 gap-3 @min-[44rem]:grid-cols-4 @min-[60rem]:gap-4 tabular-nums">
      {stats.map(({ label, icon: Icon, value, color, detail }, i) => (
        <div key={label} title={i === 0 ? '在线数 / 未吊销的节点总数，含主控' : '仅统计主控和在线节点'} className="relative rounded-xl border border-line bg-surface p-3.5 @min-[50rem]:p-5 shadow-card">
          <div className="text-xs @min-[50rem]:text-[13px] font-medium text-fg-2">{label}</div>
          <div className="mt-2 flex items-baseline gap-1 text-2xl @min-[50rem]:text-[28px] font-semibold tracking-tight leading-none">
            {i === 0 ? online : value?.toFixed(1) ?? '—'}
            <span className="text-sm font-medium text-fg-2">{i === 0 ? `/ ${total}` : value != null && '%'}</span>
          </div>
          <div className="mt-2 text-xs text-fg-2">{value == null ? '暂无数据' : detail}</div>
          <div aria-hidden="true" className={cn('absolute grid place-items-center top-3 right-3 size-5 @min-[22rem]:size-9 @min-[22rem]:top-1/2 @min-[22rem]:-translate-y-1/2 @min-[50rem]:right-5 @min-[50rem]:size-12 @min-[68rem]:size-14', color)}>
            <svg viewBox="0 0 40 40" className="absolute inset-0 hidden @min-[22rem]:block -rotate-90 size-full fill-none stroke-current stroke-[3]">
              <circle cx="20" cy="20" r="17" className="opacity-[0.13]" />
              <circle cx="20" cy="20" r="17" pathLength="100" strokeDasharray="100" strokeLinecap="round"
                strokeDashoffset={100 - Math.max(0, Math.min(100, value ?? 0))} className="motion-safe:transition-[stroke-dashoffset] duration-500" />
            </svg>
            <Icon className="size-4 @min-[50rem]:size-5" />
          </div>
        </div>
      ))}
    </div>
  );
}

function Meter({ label, value, detail, title }: { label: string; value?: number; detail?: string; title?: string }) {
  return (
    <div title={title} className="min-w-0 space-y-1.5">
      <div className="flex flex-wrap items-baseline justify-between gap-x-1">
        <span className="text-[11px] text-fg-2 @min-[60rem]:hidden">{label}</span>
        <span className="font-medium">{value == null ? '—' : value.toFixed(1) + '%'}</span>
      </div>
      <div className="h-1 overflow-hidden rounded-full bg-line">
        {value != null && <div className={cn('h-full rounded-full motion-safe:transition-[width] duration-500',
          value >= 85 ? 'bg-danger' : value >= 70 ? 'bg-warning' : 'bg-brand')}
          style={{ width: `${Math.max(0, Math.min(value, 100))}%` }} />}
      </div>
      <div className="text-[11px] leading-4 text-fg-2 @min-[60rem]:text-xs">{detail ?? '—'}</div>
    </div>
  );
}

function NodeActions({ node, edit, remove }: {
  node: FleetNode;
  edit: () => void;
  remove: (revoke: boolean) => void;
}) {
  const [placement, setPlacement] = useState<'above' | 'below'>();
  const close = () => setPlacement(undefined);
  return (
    <div className="relative" onBlur={e => { if (!e.currentTarget.contains(e.relatedTarget)) close(); }}
      onKeyDown={e => {
        if (e.key === 'Escape') {
          close();
          e.currentTarget.querySelector('button')?.focus();
        }
      }}>
      <IconButton icon={MoreHorizontal} title="更多操作" className="text-fg-2! hover:text-fg!" aria-expanded={!!placement}
        onClick={e => {
          const { bottom } = e.currentTarget.getBoundingClientRect();
          setPlacement(placement ? undefined : window.innerHeight - bottom < 136 ? 'above' : 'below');
        }} />
      {placement && (
        <div className={cn('absolute z-10 right-0 w-40 rounded-xl p-1.5 bg-surface border border-line shadow-lg animate-dialog [&_button]:justify-start',
          placement === 'above' ? 'bottom-full mb-1 origin-bottom-right' : 'top-full mt-1 origin-top-right')}
          onClick={close}>
          <Button variant="ghost" className="w-full" icon={Pencil} onClick={edit}>编辑名称与备注</Button>
          {!node.revoked && <Button variant="ghost" className="w-full" icon={ShieldOff} onClick={() => remove(true)}>吊销凭证</Button>}
          <Button variant="ghost" className="w-full text-danger-fg! hover:bg-danger-soft!" icon={Trash2} onClick={() => remove(false)}>删除节点</Button>
        </div>
      )}
    </div>
  );
}

type Row = Pick<FleetNode, 'name' | 'status' | 'snapshot'> & { node?: FleetNode };

function sortedRows({ local, nodes }: FleetOverview, sort: string, showRevoked: boolean) {
  const rows: Row[] = [{ name: local.hostname || '本机', status: 'online', snapshot: local }];
  for (const node of nodes) {
    if (showRevoked || !node.revoked) rows.push({ node, name: node.name, status: node.status, snapshot: node.snapshot });
  }
  const order = { online: 0, stale: 1, offline: 2, pending: 3, revoked: 4 };
  return rows.sort((a, b) => {
    if (sort === 'name') return a.name.localeCompare(b.name, 'zh-CN', { numeric: true });
    if (sort === 'cpu' || sort === 'memory') {
      const key = sort === 'cpu' ? 'cpuPercent' : 'memPercent';
      return (b.snapshot?.[key] ?? -1) - (a.snapshot?.[key] ?? -1);
    }
    return Number(!!a.node) - Number(!!b.node) || order[a.status] - order[b.status];
  });
}

const columns = '@min-[60rem]:grid @min-[60rem]:grid-cols-[minmax(0,2fr)_5rem_0.8fr_1.25fr_1.25fr_1fr_0.8fr_4rem] @min-[60rem]:gap-4 @min-[60rem]:px-5';

function NodeRow({ row, navigate, edit, remove }: {
  row: Row;
  navigate: Props['onNavigate'];
  edit: (node: FleetNode) => void;
  remove: (node: FleetNode, revoke: boolean) => void;
}) {
  const { node, name, status, snapshot: s } = row;
  const [state, color, textColor] = nodeStates[status];
  const online = status === 'online';
  const reachable = online || status === 'stale';
  const disk = systemDisk(s);
  const disks = s?.disks?.map(d => `${d.mountpoint}  ${formatBytes(d.used)} / ${formatBytes(d.total)}  (${d.usedPercent.toFixed(1)}%)`).join('\n');
  const platform = [s?.platform || node?.platform || s?.os || node?.os, s?.arch || node?.arch].filter(Boolean).join(' · ');
  const version = s?.panelVersion || node?.panelVersion;
  const Icon = node ? Server : Network;
  const lastSeen = node?.lastSeen && !node.lastSeen.startsWith('0001') ? formatDate(node.lastSeen) : undefined;
  const statusDetail = status === 'revoked' ? '凭证已吊销' : status === 'pending' ? '等待首次连接'
    : status === 'stale' ? '等待指标更新' : lastSeen ? `上次在线 ${lastSeen}` : '暂无监控数据';

  return (
    <div className={cn(columns, 'group grid grid-cols-3 gap-x-3 gap-y-4 items-center p-4 border border-line rounded-xl shadow-card bg-surface text-[13px] tabular-nums',
      '@min-[60rem]:rounded-none @min-[60rem]:shadow-none @min-[60rem]:border-0 @min-[60rem]:border-t @min-[60rem]:last:rounded-b-xl',
      reachable && 'cursor-pointer transition-colors hover:bg-brand-soft/40 focus-within:bg-brand-soft/40')}
      onClick={reachable ? () => navigate(node, 'dashboard') : undefined}>
      <div className="min-w-0 row-start-1 col-start-1 col-span-3 flex items-center gap-2.5 pr-16 @min-[60rem]:pr-0 @min-[60rem]:col-span-1">
        <span title={node ? '受管节点' : '本机主控'} className={cn('grid size-9 shrink-0 place-items-center border rounded-lg',
          node ? 'border-line bg-surface-2 text-fg-2' : 'border-brand/15 bg-brand-soft text-brand-fg')}>
          <Icon className="size-[17px]" />
        </span>
        <div className="min-w-0">
          <div className="flex items-center gap-1.5">
            <button type="button" disabled={!reachable} title={name}
              className="truncate font-semibold enabled:cursor-pointer enabled:group-hover:text-brand-fg focus-visible:outline-brand">{name}</button>
            {!node && <Badge tone="brand">主控</Badge>}
          </div>
          <div className="mt-0.5 text-xs text-fg-2 truncate" title={platform}>{platform || '受管节点'}</div>
          {node?.remark && <div title={node.remark} className="mt-0.5 truncate text-xs text-fg-2">{node.remark}</div>}
        </div>
      </div>
      <div title={status === 'stale' ? '连接正常，指标已过期。仍可管理节点或打开终端。' : state}
        className={cn('flex items-center gap-2 text-xs whitespace-nowrap', textColor)}>
        <span className={cn('size-1.5 shrink-0 rounded-full ring-[3px] ring-current/10', color)} />{state}
      </div>
      <div className="col-span-2 flex gap-2 justify-end text-xs text-fg-2 min-w-0 @min-[60rem]:col-span-1 @min-[60rem]:block @min-[60rem]:col-start-7 @min-[60rem]:row-start-1 @min-[60rem]:space-y-1">
        {s && <span className="shrink-0 @min-[60rem]:block @min-[60rem]:text-fg" title="运行时间">{uptime(s.uptime)}</span>}
        {version && <span className="truncate @min-[60rem]:block" title={version}>v{version.replace(/^v/, '')}</span>}
      </div>
      {s ? (
        <>
          <Meter label="CPU" value={s.cpuPercent} detail={`${s.cpuCores} 核`} />
          <Meter label="内存" value={s.memTotal ? s.memPercent : undefined}
            detail={s.memTotal ? `${formatBytes(s.memUsed)} / ${formatBytes(s.memTotal)}` : undefined} />
          <Meter label="系统盘" value={disk?.usedPercent} title={disks}
            detail={disk && `${formatBytes(disk.used)} / ${formatBytes(disk.total)}`} />
          <div className="col-span-3 flex flex-wrap gap-x-4 gap-y-1 border-t border-line pt-3 text-xs @min-[60rem]:col-span-1 @min-[60rem]:flex-col @min-[60rem]:border-0 @min-[60rem]:pt-0">
            {online ? <Traffic recv={s.netRecvRate} sent={s.netSentRate} /> : <span className="text-fg-2">暂无网速</span>}
          </div>
        </>
      ) : (
        <div className="col-span-3 @min-[60rem]:col-span-4 flex items-center gap-3 text-xs text-fg-2">
          <span className="h-px flex-1 bg-line" />{statusDetail}<span className="h-px flex-1 bg-line" />
        </div>
      )}
      <div className="flex justify-self-end row-start-1 col-start-3 @min-[60rem]:col-start-8 cursor-default" onClick={e => e.stopPropagation()}>
        {reachable && <IconButton icon={TerminalSquare} tone="brand" className="text-fg-2! hover:text-brand-fg!" title="网页终端" onClick={() => navigate(node, 'terminal')} />}
        {node && <NodeActions node={node} edit={() => edit(node)} remove={revoke => remove(node, revoke)} />}
      </div>
    </div>
  );
}

export function FleetPage({ config, onNodesChange, onNavigate }: Props) {
  const { showToast } = useToast();
  const confirm = useConfirm();
  const [data, setData] = useState<FleetOverview>();
  const [error, setError] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const [updated, setUpdated] = useState('');
  const [query, setQuery] = useState('');
  const [sort, setSort] = useState('default');
  const [showRevoked, setShowRevoked] = useState(false);
  const [adding, setAdding] = useState(false);
  const [batchUpdating, setBatchUpdating] = useState(false);
  const [editing, setEditing] = useState<FleetNode>();
  const [saving, setSaving] = useState(false);
  const generation = useRef(0);

  const refresh = useCallback(async () => {
    const request = ++generation.current;
    setRefreshing(true);
    try {
      const next = await hubApi.fleetOverview();
      if (generation.current !== request) return;
      setData(next);
      setUpdated(new Date().toLocaleTimeString('zh-CN', { hour12: false }));
      onNodesChange(next.nodes);
      setError('');
    } catch (err: any) {
      if (generation.current === request) setError(err.message);
    } finally {
      if (generation.current === request) setRefreshing(false);
    }
  }, [onNodesChange]);

  useEffect(() => {
    let timer: number;
    const poll = () => {
      window.clearInterval(timer);
      if (document.visibilityState === 'hidden') return;
      refresh();
      timer = window.setInterval(refresh, 5000);
    };
    poll();
    document.addEventListener('visibilitychange', poll);
    return () => {
      generation.current++;
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', poll);
    };
  }, [refresh]);

  const remove = async (node: FleetNode, revoke: boolean) => {
    const action = revoke ? '吊销凭证' : '删除节点';
    if (!await confirm({
      title: action, confirmText: action, danger: true,
      description: revoke ? `确认吊销「${node.name}」的凭证？节点将断开连接，需要重新接入。`
        : `确认删除节点「${node.name}」？节点记录和凭证将一并移除。`,
    })) return;
    try {
      if (revoke) await hubApi.revokeNode(node.id);
      else await hubApi.deleteNode(node.id);
      showToast('success', revoke ? '凭证已吊销' : '节点已删除');
      refresh();
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const save = async () => {
    if (!editing) return;
    setSaving(true);
    try {
      await hubApi.patchNode(editing.id, { name: editing.name.trim(), remark: editing.remark.trim() });
      setEditing(undefined);
      showToast('success', '节点已更新');
      refresh();
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSaving(false);
    }
  };

  const keyword = query.trim().toLowerCase();
  const rows = data ? sortedRows(data, sort, showRevoked).filter(({ name, node, snapshot }) =>
    !keyword || [name, node?.remark, snapshot?.hostname].some(v => v?.toLowerCase().includes(keyword))) : [];
  const active = data?.nodes.filter(n => !n.revoked) ?? [];
  const online = active.filter(n => n.status === 'online');
  const live = data ? [data.local, ...online.flatMap(n => n.snapshot ? [n.snapshot] : [])] : [];

  return (
    <div className="@container">
      <div className="mb-5 flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-col @min-[36rem]:flex-row @min-[36rem]:items-center gap-1 @min-[36rem]:gap-4">
          <h1 className="text-xl font-semibold tracking-tight">多机总览</h1>
          {updated && <span className="inline-flex items-center gap-2 text-xs text-fg-2 tabular-nums" title="每 5 秒自动刷新">
            <span className={cn('size-1.5 rounded-full', error ? 'bg-warning' : 'bg-success')} />
            {updated} 更新<span className="hidden @min-[36rem]:inline">· 每 5 秒刷新</span>
          </span>}
        </div>
        <div className="flex items-center gap-2">
          <Button aria-label="刷新" title="刷新" disabled={refreshing} onClick={refresh} className="px-2! @min-[36rem]:px-3!">
            <RefreshCw className="size-3.5" /><span className="hidden @min-[36rem]:inline">刷新</span>
          </Button>
          <Button variant="secondary" icon={ArrowUpCircle} disabled={!data} onClick={() => setBatchUpdating(true)}>批量更新</Button>
          <Button variant="primary" icon={Plus} onClick={() => setAdding(true)}>添加节点</Button>
        </div>
      </div>
      {error && <Alert tone="warning" className="mb-4">刷新失败，{error}</Alert>}
      {!data && !error && <Loading text="正在获取节点状态…" />}
      {data && (
        <>
          <Summary live={live} total={active.length + 1} online={online.length + 1} />
          <section className="mt-6 @min-[60rem]:bg-surface @min-[60rem]:rounded-xl @min-[60rem]:border @min-[60rem]:border-line @min-[60rem]:shadow-card">
            <div className="flex flex-wrap items-center justify-between gap-3 pb-4 @min-[60rem]:p-5">
              <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                <h2 className="text-sm font-semibold flex items-center gap-2">节点列表
                  <span className="rounded-md bg-line/60 px-1.5 text-xs font-medium text-fg-2 tabular-nums">{rows.length}</span>
                </h2>
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs tabular-nums text-fg-2" title="全网实时速率">
                  <span className="hidden @min-[30rem]:inline border-l border-line pl-4">全网速率</span>
                  <Traffic recv={live.reduce((v, s) => v + s.netRecvRate, 0)} sent={live.reduce((v, s) => v + s.netSentRate, 0)} />
                </div>
              </div>
              <div className="flex w-full @min-[55rem]:w-auto flex-wrap items-center justify-between gap-3">
                <div className="w-full @min-[30rem]:w-auto @min-[30rem]:flex-1 @min-[55rem]:w-48">
                  <Input type="search" icon={Search} size="sm" aria-label="搜索节点名称或备注" placeholder="搜索名称或备注" value={query} onChange={e => setQuery(e.target.value)} />
                </div>
                <Select size="sm" wrapperClassName="w-32 shrink-0" aria-label="节点排序" value={sort} onChange={e => setSort(e.target.value)}>
                  <option value="default">默认排序</option>
                  <option value="cpu">按 CPU</option>
                  <option value="memory">按内存</option>
                  <option value="name">按名称</option>
                </Select>
                <Switch label="显示已吊销" checked={showRevoked} onChange={setShowRevoked} />
              </div>
            </div>
            <div className="grid grid-cols-1 @min-[44rem]:grid-cols-2 gap-3 @min-[60rem]:block">
              <div className={cn(columns, 'hidden text-xs text-fg-2 font-medium py-3 bg-surface-2 border-t border-line')}>
                <span>节点</span><span>状态</span><span>CPU</span><span>内存</span><span>系统盘</span><span>实时网速</span><span>运行 / 版本</span><span className="text-right">操作</span>
              </div>
              {rows.map(row => (
                <NodeRow key={row.node?.id ?? data.hubId} row={row} navigate={onNavigate} edit={setEditing} remove={remove} />
              ))}
              {!rows.length && <div className="col-span-full">
                <EmptyState title="没有匹配的节点" icon={Search} action={<Button onClick={() => setQuery('')}>清空搜索</Button>} />
              </div>}
            </div>
          </section>
        </>
      )}
      {adding && <AddNodeModal config={config} onClose={() => setAdding(false)} onManage={node => onNavigate(node, 'dashboard')} />}
      {batchUpdating && data && (
        <BatchUpdateModal overview={data} onClose={() => setBatchUpdating(false)} onCompleted={refresh} />
      )}
      {editing && (
        <Modal open title="编辑节点" onClose={() => setEditing(undefined)}>
          <form className="space-y-4" onSubmit={e => { e.preventDefault(); save(); }}>
            <Field label="节点名称" htmlFor="edit-node-name" required>
              <Input id="edit-node-name" required autoFocus value={editing.name} onChange={e => setEditing({ ...editing, name: e.target.value })} />
            </Field>
            <Field label="备注" htmlFor="edit-node-remark">
              <Input id="edit-node-remark" value={editing.remark} onChange={e => setEditing({ ...editing, remark: e.target.value })} />
            </Field>
            <ModalFooter>
              <Button onClick={() => setEditing(undefined)}>取消</Button>
              <Button type="submit" variant="primary" loading={saving} disabled={!editing.name.trim()}>保存</Button>
            </ModalFooter>
          </form>
        </Modal>
      )}
    </div>
  );
}

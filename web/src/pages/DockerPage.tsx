import { useEffect, useState } from 'react';
import {
  Box, Boxes, Download, Edit2, FileText, HardDrive, Layers, Play, RefreshCw, RotateCw, Search,
  Server, Settings2, Square, Trash2, Plus, Terminal,
} from 'lucide-react';
import {
  DockerContainer, DockerImage, DockerPort, DockerStatus, formatBytes, formatDate, Job,
} from '../api/client';
import {
  Alert, Badge, Button, Card, cn, CopyButton, EmptyState, Field, IconButton, Input, Loading,
  Modal, ModalFooter, PageHeader, Select, Switch, Table, Tabs, TBody, Td, Th, THead, Tr,
  useConfirm, useToast,
} from '../components/UI';
import { useNode } from '../contexts/NodeContext';
import { LogView } from '../components/LogView';
import { TerminalView } from '../components/TerminalView';
import { CreateContainerModal } from './CreateContainerModal';
import { ComposePanel } from './ComposePanel';
import { DockerInstallCard } from './DockerInstallCard';
import { DockerDaemonPanel } from './DockerDaemonPanel';
import { useJob } from '../hooks/useJob';

const shortId = (id: string) => id.replace(/^sha256:/, '').slice(0, 12);
const stateLabels: Record<string, string> = {
  created: '已创建', running: '运行中', paused: '已暂停', restarting: '重启中',
  removing: '删除中', exited: '已停止', dead: '异常',
};

function portText(port: DockerPort) {
  const ip = port.hostIp.includes(':') ? `[${port.hostIp}]` : port.hostIp;
  const target = `${port.containerPort}/${port.protocol}`;
  return port.hostPort ? `${ip}:${port.hostPort} → ${target}` : target;
}

function Overview({ status, containers, images }: {
  status: DockerStatus; containers?: DockerContainer[]; images?: DockerImage[];
}) {
  const running = containers?.filter(c => c.state === 'running').length ?? status.runningContainers;
  const total = containers?.length ?? status.containers;
  const stats = [
    { label: '运行中容器', icon: Box, value: running, suffix: `/ ${total}`, detail: `${total - running} 个未运行`, color: 'text-success-fg bg-success-soft' },
    { label: '本地镜像', icon: HardDrive, value: images?.length ?? status.images,
      detail: images ? `总大小 ${formatBytes(images.reduce((sum, image) => sum + image.size, 0))}` : '总大小 —',
      color: 'text-brand-fg bg-brand-soft' },
    { label: 'Compose 环境', icon: Layers, value: status.composeVersion || '—',
      detail: status.composeVersion ? '可用' : '未检测到插件', color: 'text-indigo-600 bg-indigo-500/10 dark:text-indigo-400' },
    { label: 'Docker 引擎', icon: Server, value: status.version || '—', detail: '运行中',
      color: 'text-teal-600 bg-teal-500/10 dark:text-teal-400' },
  ];
  return (
    <div className="grid grid-cols-2 @min-[44rem]:grid-cols-4 gap-3 @min-[60rem]:gap-4 tabular-nums">
      {stats.map(({ label, value, suffix, detail, icon: Icon, color }) => (
        <div key={label} className="rounded-xl border border-line bg-surface shadow-card p-3.5 @min-[50rem]:p-5 min-w-0">
          <div className="flex items-center justify-between gap-1">
            <span className="text-xs @min-[50rem]:text-[13px] font-medium text-fg-2">{label}</span>
            <span className={cn('grid place-items-center size-7 rounded-lg shrink-0', color)}><Icon className="size-4" /></span>
          </div>
          <div className="mt-2 truncate text-xl @min-[50rem]:text-2xl font-semibold tracking-tight" title={String(value)}>
            {value} <span className="text-sm font-medium text-fg-2">{suffix}</span>
          </div>
          <div className="mt-1.5 text-xs text-fg-2">{detail}</div>
        </div>
      ))}
    </div>
  );
}

function LogsModal({ container, close }: { container: DockerContainer; close: () => void }) {
  const { api } = useNode();
  const [tail, setTail] = useState(200);
  const [revision, setRevision] = useState(0);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setLoading(true);
    setError('');
    api.dockerLogs(container.id, tail, false, signal).then(result => {
      if (!signal.aborted) setText(result.logs);
    }).catch(err => {
      if (!signal.aborted) setError(err.message);
    }).finally(() => {
      if (!signal.aborted) setLoading(false);
    });
    return () => controller.abort();
  }, [api, container.id, tail, revision]);
  return (
    <Modal open title="容器日志" description={container.name} size="lg" onClose={close}>
      <div className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <Select size="sm" aria-label="日志行数" wrapperClassName="w-36" value={tail} onChange={e => setTail(Number(e.target.value))}>
            {[100, 200, 500, 1000].map(n => <option key={n} value={n}>最近 {n} 行</option>)}
          </Select>
          <Button icon={RefreshCw} loading={loading} onClick={() => setRevision(n => n + 1)}>刷新</Button>
          <div className="ml-auto"><CopyButton text={text} /></div>
        </div>
        {error && <Alert tone="danger">{error}</Alert>}
        <LogView text={text} placeholder={loading ? '正在读取日志…' : '暂无日志'} />
      </div>
    </Modal>
  );
}

type Removal = { kind: 'container' | 'image'; id: string; name: string };

function RemoveModal({ target, busy, close, remove }: {
  target: Removal; busy: boolean; close: () => void; remove: (force: boolean) => void;
}) {
  const [force, setForce] = useState(false);
  const container = target.kind === 'container';
  return (
    <Modal open title={container ? '删除容器' : '删除镜像'} size="sm" onClose={close}>
      <div className="space-y-4">
        <p className="text-sm break-all">确认删除 <strong>{target.name}</strong>（{shortId(target.id)}）？此操作无法撤销。</p>
        <Switch checked={force} onChange={setForce} disabled={busy} label="强制删除"
          description={container ? '运行中的容器会被立即终止，未持久化的数据将丢失。' : '可能移除该镜像的所有标签，影响依赖它的容器。'} />
        <ModalFooter>
          <Button disabled={busy} onClick={close}>取消</Button>
          <Button variant="danger" loading={busy} onClick={() => remove(force)}>确认删除</Button>
        </ModalFooter>
      </div>
    </Modal>
  );
}

function PullImage({ visible, refresh }: { visible: boolean; refresh: () => void }) {
  const { api } = useNode();
  const { showToast } = useToast();
  const [open, setOpen] = useState(false);
  const [ref, setRef] = useState('');
  const [started, setStarted] = useState<Job>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const { job, logs, error: pollError, unavailable } = useJob(api, started?.id, result => {
    if (result.state === 'succeeded') {
      showToast('success', '镜像拉取完成');
      refresh();
    } else if (result.state === 'failed') {
      showToast('error', result.error || '拉取失败');
    }
  });
  const current = unavailable ? undefined : job?.id === started?.id ? job : started;
  const running = current?.state === 'running';
  const close = () => {
    setOpen(false);
    if (!running && !busy) setStarted(undefined);
    setError('');
  };
  const submit = async () => {
    setError('');
    setBusy(true);
    try {
      if (running) await api.cancelJob(current.id);
      else setStarted((await api.dockerPull(ref.trim())).job);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      {visible && <Button icon={Download} variant="primary" onClick={() => setOpen(true)}>
        {running ? '查看拉取进度' : '拉取镜像'}
      </Button>}
      <Modal open={open} title="拉取镜像" size={current ? 'lg' : 'md'} onClose={close}>
        <form className="space-y-4" onSubmit={e => { e.preventDefault(); if (!busy && !running && ref.trim()) submit(); }}>
          <Field label="镜像名称" htmlFor="image-ref" hint="未指定标签时使用 latest">
            <Input id="image-ref" mono autoFocus value={ref} placeholder="nginx:alpine" disabled={busy || running}
              onChange={e => { setRef(e.target.value); setStarted(undefined); setError(''); }} />
          </Field>
          {current && <>
            <div className="flex items-center gap-2 text-xs text-fg-2">
              <Badge tone={running ? 'brand' : current.state === 'succeeded' ? 'success' : current.state === 'failed' ? 'danger' : 'neutral'}>
                {{ running: '拉取中', succeeded: '已完成', failed: '拉取失败', canceled: '已取消' }[current.state]}
              </Badge>
              <span className="truncate">{running ? current.stage : current.message}</span>
            </div>
            <LogView text={logs.map(line => line.text).join('\n')} placeholder="等待引擎输出…" />
          </>}
          {(error || pollError || current?.error) && <Alert tone="danger">{error || pollError || current?.error}</Alert>}
          <ModalFooter>
            <Button onClick={close}>{running ? '后台运行' : '关闭'}</Button>
            {running ? <Button variant="danger-outline" loading={busy} onClick={submit}>取消任务</Button>
              : <Button type="submit" variant="primary" icon={Download} loading={busy} disabled={!ref.trim()}>开始拉取</Button>}
          </ModalFooter>
        </form>
      </Modal>
    </>
  );
}

function ContainerTable({ items, busy, action, edit, remove, logs, terminal }: {
  items: DockerContainer[];
  busy: boolean;
  action: (id: string, operation: 'start' | 'stop' | 'restart') => void;
  edit: (container: DockerContainer) => void;
  remove: (target: Removal) => void;
  terminal: (container: DockerContainer) => void;
  logs: (container: DockerContainer) => void;
}) {
  return (
    <Table>
      <THead><tr>
        <Th>容器名称 / ID</Th><Th>镜像</Th><Th>状态</Th><Th>端口映射</Th>
        <Th align="right">CPU</Th><Th align="right">内存</Th><Th align="right">操作</Th>
      </tr></THead>
      <TBody>
        {items.map(c => {
          const running = c.state === 'running';
          const stopped = ['created', 'exited'].includes(c.state);
          return (
            <Tr key={c.id}>
              <Td>
                <div className="font-medium truncate max-w-48" title={c.name}>{c.name}</div>
                <div className="mt-1 font-mono text-xs text-fg-3" title={c.id}>{shortId(c.id)}</div>
              </Td>
              <Td><div className="max-w-48 truncate font-mono text-xs" title={c.image}>{c.image}</div></Td>
              <Td>
                <span title={c.status}>
                  <Badge tone={running ? 'success' : c.state === 'dead' ? 'danger' : stopped ? 'neutral' : 'warning'}>
                    {stateLabels[c.state] ?? c.state}
                  </Badge>
                </span>
              </Td>
              <Td>
                <div className="font-mono text-xs text-fg-2 whitespace-nowrap space-y-1">
                  {c.ports.length ? c.ports.map(portText).map(port => <div key={port}>{port}</div>) : '—'}
                </div>
              </Td>
              <Td align="right" className="tabular-nums">{c.cpuPercent == null ? '—' : `${c.cpuPercent.toFixed(1)}%`}</Td>
              <Td align="right" className="tabular-nums whitespace-nowrap">
                <span title={c.memLimit ? `上限 ${formatBytes(c.memLimit)} · ${c.memPercent?.toFixed(1)}%` : undefined}>
                  {c.memUsed == null ? '—' : formatBytes(c.memUsed)}
                </span>
              </Td>
              <Td>
                <div className="flex items-center justify-end">
                  {running && <Button size="sm" variant="ghost" icon={Terminal} onClick={() => terminal(c)}>终端</Button>}
                  {running && <IconButton icon={Square} title="停止" disabled={busy} onClick={() => action(c.id, 'stop')} />}
                  {stopped && <IconButton icon={Play} title="启动" tone="brand" disabled={busy} onClick={() => action(c.id, 'start')} />}
                  <IconButton icon={RotateCw} title="重启" disabled={busy || !running} onClick={() => action(c.id, 'restart')} />
                  <IconButton icon={Edit2} title="编辑并重建" disabled={busy} onClick={() => edit(c)} />
                  <IconButton icon={FileText} title="查看日志" onClick={() => logs(c)} />
                  <IconButton icon={Trash2} title="删除容器" tone="danger" disabled={busy}
                    onClick={() => remove({ kind: 'container', id: c.id, name: c.name })} />
                </div>
              </Td>
            </Tr>
          );
        })}
      </TBody>
    </Table>
  );
}

function ImageTable({ items, busy, remove }: {
  items: DockerImage[]; busy: boolean; remove: (target: Removal) => void;
}) {
  return (
    <Table>
      <THead><tr>
        <Th>仓库:标签</Th><Th>镜像 ID</Th><Th>大小</Th><Th>状态</Th><Th>创建时间</Th><Th align="right">操作</Th>
      </tr></THead>
      <TBody>
        {items.map(image => (
          <Tr key={image.id}>
            <Td>
              <div className="min-w-40 max-w-80 break-all font-mono text-xs space-y-1">
                {image.repoTags.length ? image.repoTags.map(tag => <div key={tag}>{tag}</div>) : <span className="text-fg-3">无标签</span>}
              </div>
            </Td>
            <Td><span className="font-mono text-xs text-fg-2" title={image.id}>{shortId(image.id)}</span></Td>
            <Td className="whitespace-nowrap tabular-nums">{formatBytes(image.size)}</Td>
            <Td><Badge tone={image.inUse ? 'success' : 'neutral'}>{image.inUse ? '使用中' : '未使用'}</Badge></Td>
            <Td className="whitespace-nowrap text-fg-2">{formatDate(new Date(image.created * 1000).toISOString())}</Td>
            <Td align="right">
              <IconButton icon={Trash2} title="删除镜像" tone="danger" disabled={busy}
                onClick={() => remove({ kind: 'image', id: image.id, name: image.repoTags.join('、') || '无标签镜像' })} />
            </Td>
          </Tr>
        ))}
      </TBody>
    </Table>
  );
}

export function DockerPage() {
  const { api } = useNode();
  const { showToast } = useToast();
  const confirm = useConfirm();
  const [status, setStatus] = useState<DockerStatus>();
  const [containers, setContainers] = useState<DockerContainer[]>();
  const [images, setImages] = useState<DockerImage[]>();
  const [statusError, setStatusError] = useState('');
  const [containerError, setContainerError] = useState('');
  const [imageError, setImageError] = useState('');
  const [revision, setRevision] = useState(0);
  const [refreshing, setRefreshing] = useState(true);
  const [busy, setBusy] = useState(false);
  const [tab, setTab] = useState('containers');
  const [search, setSearch] = useState('');
  const [filter, setFilter] = useState('all');
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<DockerContainer>();
  const [terminal, setTerminal] = useState<DockerContainer>();
  const [logs, setLogs] = useState<DockerContainer>();
  const [target, setTarget] = useState<Removal>();
  const showContainers = tab === 'containers';
  const refresh = () => setRevision(n => n + 1);

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setRefreshing(true);
    api.dockerStatus(signal).then(result => {
      if (signal.aborted) return;
      setStatus(result);
      setStatusError('');
      if (!result.running) {
        setContainers(undefined);
        setImages(undefined);
        setContainerError('');
        setImageError('');
      }
    }).catch(err => {
      if (!signal.aborted) setStatusError(err.message);
    }).finally(() => {
      if (!signal.aborted) setRefreshing(false);
    });
    return () => controller.abort();
  }, [api, revision]);

  useEffect(() => {
    if (!status?.running) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: number;
    const load = async () => {
      try {
        const result = await api.dockerContainers(signal);
        if (signal.aborted) return;
        setContainers(result.items);
        setContainerError('');
      } catch (err) {
        if (!signal.aborted) setContainerError((err as Error).message);
      }
      if (!signal.aborted && showContainers) timer = window.setTimeout(load, 5000);
    };
    if (showContainers) load();
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [api, status?.running, revision, showContainers]);

  useEffect(() => {
    if (!status?.running) return;
    const controller = new AbortController();
    const { signal } = controller;
    api.dockerImages(signal).then(result => {
      if (signal.aborted) return;
      setImages(result.items);
      setImageError('');
    }).catch(err => {
      if (!signal.aborted) setImageError(err.message);
    });
    return () => controller.abort();
  }, [api, status?.running, revision, showContainers]);

  const run = async (operation: () => Promise<unknown>, message: string) => {
    setBusy(true);
    try {
      await operation();
      if (message) showToast('success', message);
      setTarget(undefined);
      refresh();
    } catch (err) {
      showToast('error', (err as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const prune = async () => {
    if (!await confirm({ title: '清理悬空镜像', description: '将删除没有标签且未被容器使用的悬空镜像，此操作无法撤销。', danger: true, confirmText: '确认清理' })) return;
    run(async () => {
      const result = await api.dockerPrune();
      showToast('success', `已删除 ${result.deleted} 个镜像，释放 ${formatBytes(result.spaceReclaimed)}`);
    }, '');
  };

  const query = search.trim().toLowerCase();
  const filteredContainers = containers?.filter(c =>
    (filter === 'all' || (filter === 'running' ? c.state === 'running' : ['exited', 'dead'].includes(c.state))) &&
    [c.name, c.image, c.id].some(value => value.toLowerCase().includes(query)));
  const filteredImages = images?.filter(image => [image.id, ...image.repoTags].some(value => value.toLowerCase().includes(query)));
  const items = showContainers ? filteredContainers : filteredImages;
  const listError = showContainers ? containerError : imageError;
  return (
    <div className="@container">
      <PageHeader title="Docker 容器" description="管理当前节点上的容器、Compose 项目和本地镜像。"
        actions={<Button icon={RefreshCw} onClick={refresh} loading={refreshing}>刷新</Button>} />
      <div className="space-y-5">
        {statusError && <Alert tone="danger">{statusError}</Alert>}
        {!status && refreshing && <Loading />}
        {status && !status.running && (
          !status.installed ? (
            <DockerInstallCard onInstalled={refresh} />
          ) : (
            <Card noPadding>
              <EmptyState icon={Box} title={status.diagnostic || 'Docker 引擎不可用'}
                description={status.canStart ? '启动后将同时启用开机自启。'
                  : '请检查 Docker 服务状态和 /var/run/docker.sock 的访问权限。'}
                action={status.canStart && <Button variant="primary" icon={Play} loading={busy}
                  onClick={() => run(api.dockerStartService, 'Docker 服务已启动')}>启动服务</Button>} />
            </Card>
          )
        )}
        {status?.running && <>
          {status.diagnostic && <Alert tone="warning">{status.diagnostic}</Alert>}
          <Overview status={status} containers={showContainers ? containers : undefined} images={images} />
          <Card noPadding className="overflow-hidden">
            <Tabs className="px-5" value={tab} onChange={key => { setTab(key); setSearch(''); }}
              items={[
                { key: 'containers', label: '容器管理', icon: Box, count: showContainers ? containers?.length ?? status.containers : status.containers },
                { key: 'compose', label: 'Compose 编排', icon: Layers },
                { key: 'images', label: '镜像管理', icon: Boxes, count: images?.length ?? status.images },
                { key: 'daemon', label: '镜像源与代理', icon: Settings2 },
              ]} />
            <ComposePanel visible={tab === 'compose'} revision={revision} refresh={refresh} />
            <DockerDaemonPanel visible={tab === 'daemon'} revision={revision} onUpdated={refresh} />
            <div className={cn('flex flex-wrap gap-3 items-center justify-between p-4', (tab === 'compose' || tab === 'daemon') && 'hidden')}>
              <div className="flex flex-wrap gap-2 items-center grow basis-60 min-w-0">
                <div className="w-full @min-[34rem]:max-w-72 @min-[34rem]:flex-1">
                  <Input size="sm" icon={Search} type="search" aria-label="搜索" value={search} onChange={e => setSearch(e.target.value)}
                    placeholder={showContainers ? '搜索容器名、ID 或镜像' : '搜索仓库、标签或镜像 ID'} />
                </div>
                {showContainers && <Select size="sm" aria-label="容器状态" wrapperClassName="w-32" value={filter} onChange={e => setFilter(e.target.value)}>
                  <option value="all">全部状态</option><option value="running">运行中</option><option value="stopped">已停止</option>
                </Select>}
              </div>
              <div className="flex flex-wrap gap-2 items-center">
                {showContainers ? <>
                  <span className="text-xs text-fg-3">每 5 秒自动刷新</span>
                  <Button icon={Plus} variant="primary" onClick={() => setCreating(true)}>创建容器</Button>
                </> :
                  <Button icon={Trash2} disabled={busy} onClick={prune}>清理悬空镜像</Button>}
                <PullImage visible={tab === 'images'} refresh={refresh} />
              </div>
            </div>
            {tab !== 'compose' && tab !== 'daemon' && listError && <Alert className="mx-4 mb-4" tone="danger">{listError}</Alert>}
            {(tab === 'compose' || tab === 'daemon') ? null : !items ? !listError && <Loading /> : !items.length ? (
              <EmptyState icon={showContainers ? Box : Boxes}
                title={query || (showContainers && filter !== 'all') ? '没有匹配的结果' : showContainers ? '暂无容器' : '暂无本地镜像'} />
            ) : showContainers ? (
              <ContainerTable items={filteredContainers!} busy={busy} edit={setEditing} logs={setLogs} terminal={setTerminal} remove={setTarget}
                action={(id, op) => run(() => api.dockerAction(id, op), { start: '容器已启动', stop: '容器已停止', restart: '容器已重启' }[op])} />
            ) : <ImageTable items={filteredImages!} busy={busy} remove={setTarget} />}
          </Card>
        </>}
      </div>
      {creating && <CreateContainerModal close={() => setCreating(false)} saved={() => {
        setCreating(false);
        showToast('success', '容器已创建并启动');
        refresh();
      }} />}
      {editing && <CreateContainerModal container={editing} close={() => setEditing(undefined)} saved={() => {
        setEditing(undefined);
        showToast('success', '容器已更新并重建');
        refresh();
      }} />}
      {terminal && <Modal open wide title={`容器终端 · ${terminal.name}`} onClose={() => setTerminal(undefined)}>
        <TerminalView containerId={terminal.id} />
      </Modal>}
      {logs && <LogsModal container={logs} close={() => setLogs(undefined)} />}
      {target && <RemoveModal target={target} busy={busy} close={() => { if (!busy) setTarget(undefined); }}
        remove={force => target.kind === 'container'
          ? run(() => api.dockerRemoveContainer(target.id, force), '容器已删除')
          : run(() => api.dockerRemoveImage(target.id, force), '镜像已删除')} />}
    </div>
  );
}

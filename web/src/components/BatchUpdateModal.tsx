import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  ArrowUpCircle,
  CheckCircle2,
  ExternalLink,
  Loader2,
  RefreshCw,
  Server,
  XCircle,
} from 'lucide-react';
import {
  api,
  createNodeClient,
  FleetOverview,
  hubApi,
  UpdateCheckResult,
} from '../api/client';
import { Alert, Badge, Button, cn, Modal, ModalFooter, useToast } from './UI';

const LOCAL_ID = '__local__';

function normalizeVer(v?: string): string {
  return (v || '').trim().replace(/^v/i, '');
}

function compareSemver(a?: string, b?: string): number {
  const pa = normalizeVer(a).split(/[-+]/)[0].split('.').map(n => parseInt(n, 10) || 0);
  const pb = normalizeVer(b).split(/[-+]/)[0].split('.').map(n => parseInt(n, 10) || 0);
  const len = Math.max(pa.length, pb.length, 3);
  for (let i = 0; i < len; i++) {
    const da = pa[i] ?? 0;
    const db = pb[i] ?? 0;
    if (da !== db) return da < db ? -1 : 1;
  }
  return 0;
}

type TargetPhase =
  | 'idle'
  | 'queued'
  | 'checking'
  | 'downloading'
  | 'verifying'
  | 'replacing'
  | 'restarting'
  | 'succeeded'
  | 'skipped'
  | 'failed';

interface TargetItem {
  id: string;
  isLocal: boolean;
  name: string;
  os: string;
  arch: string;
  platform: string;
  version: string;
  online: boolean;
}

interface TargetProgress {
  phase: TargetPhase;
  percent: number;
  message: string;
  error?: string;
}

const phaseBadge = (p: TargetProgress): { label: string; tone: 'neutral' | 'brand' | 'success' | 'danger' | 'warning' } => {
  switch (p.phase) {
    case 'queued': return { label: '等待中', tone: 'neutral' };
    case 'checking': return { label: '检查更新', tone: 'brand' };
    case 'downloading': return { label: `下载中 ${Math.round(p.percent)}%`, tone: 'brand' };
    case 'verifying': return { label: '校验中', tone: 'brand' };
    case 'replacing': return { label: '替换程序', tone: 'brand' };
    case 'restarting': return { label: '重启重连中', tone: 'warning' };
    case 'succeeded': return { label: '已更新', tone: 'success' };
    case 'skipped': return { label: '已最新', tone: 'success' };
    case 'failed': return { label: '失败', tone: 'danger' };
    default: return { label: '就绪', tone: 'neutral' };
  }
};

function sleep(ms: number) {
  return new Promise(resolve => window.setTimeout(resolve, ms));
}

export const BatchUpdateModal: React.FC<{
  overview: FleetOverview;
  onClose: () => void;
  onCompleted: () => void;
}> = ({ overview, onClose, onCompleted }) => {
  const { showToast } = useToast();
  const unmounted = useRef(false);

  const targets = useMemo<TargetItem[]>(() => {
    const localItem: TargetItem = {
      id: LOCAL_ID,
      isLocal: true,
      name: overview.local.hostname || '主控本机',
      os: overview.local.os,
      arch: overview.local.arch,
      platform: overview.local.platform,
      version: overview.local.panelVersion,
      online: true,
    };
    const remotes: TargetItem[] = overview.nodes
      .filter(n => !n.revoked)
      .map(n => ({
        id: n.id,
        isLocal: false,
        name: n.name,
        os: n.os,
        arch: n.arch,
        platform: n.platform,
        version: n.snapshot?.panelVersion || n.panelVersion,
        online: n.status === 'online',
      }));
    return [localItem, ...remotes];
  }, [overview]);

  const [checkingRelease, setCheckingRelease] = useState(true);
  const [release, setRelease] = useState<UpdateCheckResult | null>(null);
  const [checkError, setCheckError] = useState('');
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [running, setRunning] = useState(false);
  const [progress, setProgress] = useState<Record<string, TargetProgress>>({});
  const [hubUpdated, setHubUpdated] = useState(false);

  useEffect(() => {
    unmounted.current = false;
    return () => { unmounted.current = true; };
  }, []);

  const latestVersion = release?.latestVersion || '';

  const isOutdated = useCallback((t: TargetItem) => {
    if (!latestVersion) return true;
    return compareSemver(t.version, latestVersion) < 0;
  }, [latestVersion]);

  const checkLatest = useCallback(async () => {
    setCheckingRelease(true);
    setCheckError('');
    try {
      const res = await api.updateCheck();
      if (unmounted.current) return;
      setRelease(res);
      const autoSelect = new Set<string>();
      for (const t of targets) {
        if (t.online && compareSemver(t.version, res.latestVersion) < 0) {
          autoSelect.add(t.id);
        }
      }
      setSelected(autoSelect);
    } catch (err: any) {
      if (unmounted.current) return;
      setCheckError(err.message || '检查最新版本失败（请检查主控网络或代理设置）');
    } finally {
      if (!unmounted.current) setCheckingRelease(false);
    }
  }, [targets]);

  useEffect(() => {
    void checkLatest();
  }, [checkLatest]);

  const setItemProgress = useCallback((id: string, patch: Partial<TargetProgress>) => {
    if (unmounted.current) return;
    setProgress(prev => ({
      ...prev,
      [id]: {
        ...(prev[id] ?? { phase: 'idle' as TargetPhase, percent: 0, message: '' }),
        ...patch,
      },
    }));
  }, []);

  const updateOne = useCallback(async (target: TargetItem, targetVer: string): Promise<boolean> => {
    const client = target.isLocal ? api : createNodeClient(target.id);
    setItemProgress(target.id, { phase: 'checking', percent: 5, message: '检查节点版本与安装包…', error: undefined });
    try {
      const chk = await client.updateCheck();
      if (!chk.hasUpdate && (!targetVer || compareSemver(chk.currentVersion, targetVer) >= 0)) {
        setItemProgress(target.id, {
          phase: 'skipped',
          percent: 100,
          message: `已是最新 v${normalizeVer(chk.currentVersion)}`,
        });
        return true;
      }

      const wantVer = chk.latestVersion || targetVer;
      setItemProgress(target.id, { phase: 'downloading', percent: 10, message: `开始更新至 v${normalizeVer(wantVer)}…` });
      await client.updateApply();

      let sawRestart = false;
      const deadline = Date.now() + 180_000;
      while (Date.now() < deadline && !unmounted.current) {
        await sleep(1200);
        try {
          const st = await client.updateStatus();
          if (st.state === 'error') {
            setItemProgress(target.id, {
              phase: 'failed',
              percent: st.percent || 0,
              message: st.error || st.message || '更新失败',
              error: st.error || st.message || '更新失败',
            });
            return false;
          }
          if (st.state === 'downloading') {
            setItemProgress(target.id, {
              phase: 'downloading',
              percent: Math.max(10, Math.min(85, st.percent || 15)),
              message: st.message || `正在下载 (${Math.round(st.percent || 0)}%)`,
            });
          } else if (st.state === 'verifying') {
            setItemProgress(target.id, { phase: 'verifying', percent: 88, message: st.message || '校验 SHA-256…' });
          } else if (st.state === 'replacing') {
            setItemProgress(target.id, { phase: 'replacing', percent: 92, message: st.message || '替换可执行文件…' });
          } else if (st.state === 'restarting' || st.state === 'done') {
            sawRestart = true;
            setItemProgress(target.id, { phase: 'restarting', percent: 96, message: '服务重启中，等待重新上线…' });
            break;
          } else if (st.state === 'idle' && sawRestart) {
            break;
          }
        } catch {
          // Connection dropped during restart — transition to reconnect wait
          sawRestart = true;
          setItemProgress(target.id, { phase: 'restarting', percent: 96, message: '节点重启中，等待重连…' });
          break;
        }
      }

      // Wait for node or hub to come back online on target version
      const reconnectDeadline = Date.now() + 90_000;
      while (Date.now() < reconnectDeadline && !unmounted.current) {
        await sleep(2000);
        try {
          if (target.isLocal) {
            const auth = await hubApi.authStatus();
            if (!wantVer || compareSemver(auth.version, wantVer) >= 0) {
              setHubUpdated(true);
              setItemProgress(target.id, {
                phase: 'succeeded',
                percent: 100,
                message: `已更新至 v${normalizeVer(auth.version)}`,
              });
              return true;
            }
          } else {
            const ov = await hubApi.fleetOverview();
            const found = ov.nodes.find(n => n.id === target.id);
            const ver = found?.snapshot?.panelVersion || found?.panelVersion;
            if (found && found.status === 'online' && (!wantVer || compareSemver(ver, wantVer) >= 0)) {
              setItemProgress(target.id, {
                phase: 'succeeded',
                percent: 100,
                message: `已重连，当前 v${normalizeVer(ver)}`,
              });
              return true;
            }
          }
        } catch {
          // Still restarting
        }
      }

      setItemProgress(target.id, {
        phase: 'failed',
        percent: 96,
        message: '等待重连超时（更新可能仍在后台完成，请刷新确认）',
        error: '等待重连超时',
      });
      return false;
    } catch (err: any) {
      const msg = err?.message || '触发更新失败';
      setItemProgress(target.id, { phase: 'failed', percent: 0, message: msg, error: msg });
      return false;
    }
  }, [setItemProgress]);

  const runBatch = async (ids: string[]) => {
    const picked = targets.filter(t => t.online && ids.includes(t.id));
    if (!picked.length || running) return;
    setRunning(true);
    setHubUpdated(false);
    for (const t of picked) {
      setItemProgress(t.id, { phase: 'queued', percent: 0, message: t.isLocal ? '等待被管节点完成后更新主控' : '排队中…', error: undefined });
    }

    const agents = picked.filter(t => !t.isLocal);
    const localTarget = picked.find(t => t.isLocal);

    // Phase 1: Update all selected remote agents in parallel first
    const agentResults = await Promise.all(agents.map(t => updateOne(t, latestVersion)));

    // Phase 2: Update Hub last so remote agent tunnels aren't interrupted mid-update
    let hubOk = true;
    if (localTarget && !unmounted.current) {
      hubOk = await updateOne(localTarget, latestVersion);
    }

    if (unmounted.current) return;
    setRunning(false);
    onCompleted();

    const okCount = agentResults.filter(Boolean).length + (localTarget && hubOk ? 1 : 0);
    const failCount = picked.length - okCount;
    if (failCount === 0) {
      showToast('success', `批量更新完成：全部 ${okCount} 台节点已就绪`);
    } else {
      showToast('error', `批量更新结束：${okCount} 台成功，${failCount} 台失败`);
    }
  };

  const toggleOne = (id: string) => {
    if (running) return;
    setSelected(prev => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const onlineTargets = targets.filter(t => t.online);
  const outdatedTargets = onlineTargets.filter(isOutdated);
  const failedIds = Object.entries(progress).filter(([, p]) => p.phase === 'failed').map(([id]) => id);
  const selectedOnlineCount = onlineTargets.filter(t => selected.has(t.id)).length;

  return (
    <Modal
      open
      wide
      title="多机批量更新"
      description="先并行更新所选被管节点，待其重连后再更新主控本机，避免中断远程隧道"
      onClose={() => { if (!running) onClose(); }}
    >
      <div className="space-y-4">
        {/* Release info banner */}
        <div className="rounded-lg border border-line bg-surface-2/60 p-3.5 flex flex-wrap items-center justify-between gap-3">
          <div className="space-y-1 min-w-0">
            <div className="flex items-center gap-2 flex-wrap">
              <ArrowUpCircle className="w-4 h-4 text-brand shrink-0" />
              <span className="text-sm font-medium text-fg">
                {checkingRelease ? '正在检查 GitHub 最新版本…' : latestVersion ? `最新版本 v${normalizeVer(latestVersion)}` : '版本检查失败'}
              </span>
              {latestVersion && outdatedTargets.length > 0 && (
                <Badge tone="brand">{outdatedTargets.length} 台可更新</Badge>
              )}
              {latestVersion && outdatedTargets.length === 0 && !checkingRelease && (
                <Badge tone="success">全部在线节点已是最新</Badge>
              )}
            </div>
            {release?.releaseUrl && (
              <a
                href={release.releaseUrl}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 text-xs text-brand-fg hover:underline"
              >
                查看 {release.tagName} 发布说明 <ExternalLink className="w-3 h-3" />
              </a>
            )}
          </div>
          <Button size="sm" variant="secondary" disabled={checkingRelease || running} onClick={checkLatest}>
            <RefreshCw className={cn('w-3.5 h-3.5', checkingRelease && 'animate-spin')} />
            重新检查
          </Button>
        </div>

        {checkError && <Alert tone="warning">{checkError}</Alert>}
        {hubUpdated && (
          <Alert tone="success" title="主控已更新完成">
            建议刷新当前浏览器页面以加载最新版本前端界面。
          </Alert>
        )}

        {/* Quick selection toolbar */}
        <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
          <div className="flex flex-wrap items-center gap-1.5">
            <Button
              size="sm"
              variant="secondary"
              disabled={running || outdatedTargets.length === 0}
              onClick={() => setSelected(new Set(outdatedTargets.map(t => t.id)))}
            >
              全选可更新 ({outdatedTargets.length})
            </Button>
            <Button
              size="sm"
              variant="ghost"
              disabled={running || onlineTargets.length === 0}
              onClick={() => setSelected(new Set(onlineTargets.map(t => t.id)))}
            >
              全选在线 ({onlineTargets.length})
            </Button>
            <Button
              size="sm"
              variant="ghost"
              disabled={running || selected.size === 0}
              onClick={() => setSelected(new Set())}
            >
              清空选择
            </Button>
          </div>
          <span className="text-fg-2 tabular-nums">已勾选 {selectedOnlineCount} / {onlineTargets.length} 台在线节点</span>
        </div>

        {/* Node checklist */}
        <div className="border border-line rounded-xl divide-y divide-line max-h-80 overflow-y-auto bg-surface">
          {targets.map(t => {
            const p = progress[t.id];
            const outdated = isOutdated(t);
            const checked = selected.has(t.id);
            const badge = p ? phaseBadge(p) : null;
            const inProgress = p && ['checking', 'downloading', 'verifying', 'replacing', 'restarting'].includes(p.phase);

            return (
              <label
                key={t.id}
                className={cn(
                  'flex flex-col gap-2 px-4 py-3 transition-colors',
                  t.online && !running ? 'cursor-pointer hover:bg-surface-2/50' : 'opacity-65 cursor-not-allowed'
                )}
              >
                <div className="flex items-center justify-between gap-3">
                  <div className="flex items-center gap-3 min-w-0">
                    <input
                      type="checkbox"
                      className="h-4 w-4 rounded border-line accent-brand cursor-pointer disabled:cursor-not-allowed"
                      checked={checked}
                      disabled={!t.online || running}
                      onChange={() => toggleOne(t.id)}
                    />
                    <Server className="w-4 h-4 text-fg-2 shrink-0" />
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5 flex-wrap">
                        <span className="text-sm font-medium text-fg truncate">{t.name}</span>
                        {t.isLocal && <Badge tone="brand">主控 · 最后更新</Badge>}
                        {!t.online && <Badge tone="neutral">离线</Badge>}
                      </div>
                      <div className="text-xs text-fg-3 mt-0.5 truncate">
                        {t.platform || t.os} · {t.arch} · 当前{' '}
                        <span className="font-mono text-fg-2">v{normalizeVer(t.version) || '未知'}</span>
                      </div>
                    </div>
                  </div>

                  <div className="flex items-center gap-2 shrink-0">
                    {!p && t.online && latestVersion && (
                      <Badge tone={outdated ? 'warning' : 'success'}>
                        {outdated ? `→ v${normalizeVer(latestVersion)}` : '已最新'}
                      </Badge>
                    )}
                    {badge && (
                      <span className="inline-flex items-center gap-1.5">
                        {inProgress && <Loader2 className="w-3.5 h-3.5 animate-spin text-brand" />}
                        {p.phase === 'succeeded' && <CheckCircle2 className="w-3.5 h-3.5 text-success" />}
                        {p.phase === 'failed' && <XCircle className="w-3.5 h-3.5 text-danger" />}
                        <Badge tone={badge.tone}>{badge.label}</Badge>
                      </span>
                    )}
                  </div>
                </div>

                {p && p.phase !== 'idle' && (
                  <div className="pl-7 space-y-1">
                    <div className="h-1 w-full rounded-full bg-surface-2 overflow-hidden">
                      <div
                        className={cn(
                          'h-full rounded-full transition-all duration-300',
                          p.phase === 'failed'
                            ? 'bg-danger'
                            : p.phase === 'succeeded' || p.phase === 'skipped'
                              ? 'bg-success'
                              : 'bg-brand'
                        )}
                        style={{ width: `${Math.max(4, Math.min(100, p.percent))}%` }}
                      />
                    </div>
                    {p.message && (
                      <div className={cn('text-xs truncate', p.phase === 'failed' ? 'text-danger-fg' : 'text-fg-2')} title={p.message}>
                        {p.message}
                      </div>
                    )}
                  </div>
                )}
              </label>
            );
          })}
        </div>

        {selected.has(LOCAL_ID) && selectedOnlineCount > 1 && (
          <div className="flex items-start gap-2 text-xs text-fg-2 px-1">
            <AlertTriangle className="w-3.5 h-3.5 text-warning shrink-0 mt-0.5" />
            <span>已包含主控本机：系统会先等待所有被管节点完成更新并重连，最后再重启更新主控。</span>
          </div>
        )}

        <ModalFooter>
          <Button disabled={running} onClick={onClose}>
            {running ? '更新进行中…' : '关闭'}
          </Button>
          {failedIds.length > 0 && !running && (
            <Button variant="secondary" icon={RefreshCw} onClick={() => runBatch(failedIds)}>
              重试失败 ({failedIds.length})
            </Button>
          )}
          {hubUpdated && !running && (
            <Button variant="secondary" onClick={() => window.location.reload()}>
              刷新页面
            </Button>
          )}
          <Button
            variant="primary"
            icon={ArrowUpCircle}
            loading={running}
            disabled={running || selectedOnlineCount === 0}
            onClick={() => runBatch(Array.from(selected))}
          >
            {running ? '正在批量更新…' : `一键更新所选 (${selectedOnlineCount})`}
          </Button>
        </ModalFooter>
      </div>
    </Modal>
  );
};

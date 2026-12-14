import { useEffect, useState } from 'react';
import { Box, Download, Globe, ShieldCheck, Square } from 'lucide-react';
import { DockerInstallRequest, Job } from '../api/client';
import {
  Alert, Badge, Button, Card, cn, Field, Input, Switch, Textarea, useToast,
} from '../components/UI';
import { LogView } from '../components/LogView';
import { useNode } from '../contexts/NodeContext';
import { useJob } from '../hooks/useJob';

const MIRROR_OPTIONS: { value: DockerInstallRequest['mirror']; label: string; hint: string }[] = [
  { value: 'official', label: '官方源', hint: 'download.docker.com' },
  { value: 'aliyun', label: '阿里云镜像', hint: 'mirrors.aliyun.com' },
  { value: 'tuna', label: '清华大学镜像', hint: 'mirrors.tuna.tsinghua.edu.cn' },
];

const PROXY_OPTIONS: { value: DockerInstallRequest['proxyMode']; label: string }[] = [
  { value: 'direct', label: '直连' },
  { value: 'panel', label: '复用节点面板代理' },
  { value: 'custom', label: '自定义代理' },
];

export function DockerInstallCard({ onInstalled }: { onInstalled: () => void }) {
  const { api } = useNode();
  const { showToast } = useToast();
  const [mirror, setMirror] = useState<DockerInstallRequest['mirror']>('official');
  const [proxyMode, setProxyMode] = useState<DockerInstallRequest['proxyMode']>('direct');
  const [proxyUrl, setProxyUrl] = useState('');
  const [mirrorsText, setMirrorsText] = useState('');
  const [configureDaemonProxy, setConfigureDaemonProxy] = useState(false);
  const [noProxy, setNoProxy] = useState('localhost,127.0.0.1');
  const [started, setStarted] = useState<Job>();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    const controller = new AbortController();
    api.jobs(true, controller.signal).then(({ items }) => {
      if (controller.signal.aborted) return;
      const active = items.find(j => j.kind === 'docker_install' && j.state === 'running');
      if (active) setStarted(active);
    }).catch(() => {});
    return () => controller.abort();
  }, [api]);

  const { job, logs, error: pollError, unavailable } = useJob(api, started?.id, result => {
    if (result.state === 'succeeded') {
      showToast('success', result.message || 'Docker 安装完成');
      onInstalled();
    } else if (result.state === 'failed') {
      showToast('error', result.error || 'Docker 安装失败');
    }
  });

  const current = unavailable ? undefined : job?.id === started?.id ? job : started;
  const running = current?.state === 'running';

  const startInstall = async () => {
    setError('');
    setSubmitting(true);
    try {
      const registryMirrors = mirrorsText
        .split(/[\r\n,]+/)
        .map(s => s.trim())
        .filter(Boolean);
      const res = await api.dockerInstall({
        mirror,
        proxyMode,
        proxyUrl: proxyMode === 'custom' ? proxyUrl.trim() : undefined,
        registryMirrors,
        configureDaemonProxy: proxyMode !== 'direct' && configureDaemonProxy,
        noProxy: noProxy.trim() || 'localhost,127.0.0.1',
      });
      setStarted(res.job);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setSubmitting(false);
    }
  };

  const cancelInstall = async () => {
    if (!current) return;
    setSubmitting(true);
    try {
      await api.cancelJob(current.id);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Card
      title="一键安装 Docker Engine"
      description="支持 Debian / Ubuntu（amd64 / arm64），自动安装 Docker CE 与 Compose 插件，不覆盖已有容器环境。"
      icon={Box}
      bodyClassName="space-y-5"
    >
      <div className="space-y-4">
        <fieldset disabled={running || submitting}>
          <legend className="text-[13px] font-medium text-fg mb-2">安装软件源</legend>
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
            {MIRROR_OPTIONS.map(opt => (
              <button
                key={opt.value}
                type="button"
                disabled={running || submitting}
                onClick={() => setMirror(opt.value)}
                className={cn(
                  'text-left rounded-lg border px-3.5 py-2.5 transition cursor-pointer disabled:opacity-60 disabled:cursor-not-allowed',
                  mirror === opt.value
                    ? 'border-brand bg-brand-soft/40 ring-1 ring-brand/30'
                    : 'border-line bg-surface hover:bg-surface-2/60'
                )}
              >
                <div className="text-[13px] font-medium text-fg">{opt.label}</div>
                <div className="text-xs text-fg-3 font-mono mt-0.5 truncate">{opt.hint}</div>
              </button>
            ))}
          </div>
        </fieldset>

        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          <fieldset disabled={running || submitting}>
            <legend className="text-[13px] font-medium text-fg mb-2 flex items-center gap-1.5">
              <Globe className="w-3.5 h-3.5 text-fg-2" />
              安装网络代理
            </legend>
            <div className="grid grid-cols-3 gap-1 rounded-lg bg-surface-2 p-1">
              {PROXY_OPTIONS.map(opt => (
                <button
                  key={opt.value}
                  type="button"
                  disabled={running || submitting}
                  onClick={() => setProxyMode(opt.value)}
                  className={cn(
                    'h-8 rounded-md text-xs font-medium transition cursor-pointer disabled:opacity-60',
                    proxyMode === opt.value
                      ? 'bg-surface text-brand shadow-xs ring-1 ring-brand/30'
                      : 'text-fg-2 hover:text-fg'
                  )}
                >
                  {opt.label}
                </button>
              ))}
            </div>
            {proxyMode === 'custom' && (
              <div className="mt-2.5">
                <Input
                  mono
                  value={proxyUrl}
                  onChange={e => setProxyUrl(e.target.value)}
                  placeholder="http://127.0.0.1:7897 或 socks5h://127.0.0.1:10808"
                  disabled={running || submitting}
                />
              </div>
            )}
            {proxyMode === 'panel' && (
              <p className="mt-2 text-xs text-fg-3">
                将读取当前节点的「面板设置 → 网络代理」配置用于 APT 与 GPG 密钥下载。
              </p>
            )}
          </fieldset>

          <Field
            label="安装后自动配置镜像加速源（可选）"
            hint="每行填写一个加速源地址，装完自动写入 /etc/docker/daemon.json"
          >
            <Textarea
              mono
              rows={2}
              value={mirrorsText}
              onChange={e => setMirrorsText(e.target.value)}
              placeholder="https://docker.1ms.run"
              disabled={running || submitting}
            />
          </Field>
        </div>

        {proxyMode !== 'direct' && (
          <div className="rounded-lg border border-line bg-surface-2/40 p-3.5 space-y-3">
            <Switch
              checked={configureDaemonProxy}
              onChange={setConfigureDaemonProxy}
              disabled={running || submitting}
              label="装完同步写入 Docker 拉取代理（daemon.json）"
              description="开启后容器镜像拉取也将默认经过上述代理"
            />
            {configureDaemonProxy && (
              <Field label="NO_PROXY（不走代理的地址）">
                <Input
                  mono
                  size="sm"
                  value={noProxy}
                  onChange={e => setNoProxy(e.target.value)}
                  placeholder="localhost,127.0.0.1"
                  disabled={running || submitting}
                />
              </Field>
            )}
          </div>
        )}
      </div>

      {(error || pollError || current?.error) && (
        <Alert tone="danger">{error || pollError || current?.error}</Alert>
      )}

      {current && (
        <div className="space-y-2.5">
          <div className="flex items-center justify-between gap-2 text-xs">
            <div className="flex items-center gap-2 min-w-0">
              <Badge
                tone={
                  running ? 'brand' : current.state === 'succeeded' ? 'success' : current.state === 'failed' ? 'danger' : 'neutral'
                }
              >
                {{ running: '安装中', succeeded: '安装完成', failed: '安装失败', canceled: '已取消' }[current.state]}
              </Badge>
              <span className="text-fg-2 truncate">{running ? current.stage : current.message || current.stage}</span>
            </div>
            <span className="text-fg-3 tabular-nums shrink-0">{logs.length} 行日志</span>
          </div>
          <LogView text={logs.map(l => l.text).join('\n')} placeholder="等待安装输出…" />
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-3 pt-1 border-t border-line">
        <div className="flex items-center gap-1.5 text-xs text-fg-3">
          <ShieldCheck className="w-3.5 h-3.5 text-success shrink-0" />
          <span>代理仅在本次安装临时生效，不会修改系统全局 APT 代理。</span>
        </div>
        <div className="flex items-center gap-2">
          {running ? (
            <Button variant="danger-outline" icon={Square} loading={submitting} onClick={cancelInstall}>
              取消安装
            </Button>
          ) : (
            <Button
              variant="primary"
              icon={Download}
              loading={submitting}
              disabled={proxyMode === 'custom' && !proxyUrl.trim()}
              onClick={startInstall}
            >
              一键安装 Docker
            </Button>
          )}
        </div>
      </div>
    </Card>
  );
}

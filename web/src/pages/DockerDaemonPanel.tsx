import { useEffect, useState } from 'react';
import { Globe, Plus, RotateCw, Save, Server, Trash2 } from 'lucide-react';
import { DockerDaemonConfig, DockerDaemonUpdate } from '../api/client';
import {
  Alert, Badge, Button, cn, Field, IconButton, Input, Loading, useConfirm, useToast,
} from '../components/UI';
import { useNode } from '../contexts/NodeContext';

const PROXY_MODES: { value: DockerDaemonUpdate['proxyMode']; label: string }[] = [
  { value: 'off', label: '关闭代理' },
  { value: 'panel', label: '复用面板代理' },
  { value: 'custom', label: '自定义代理' },
];

export function DockerDaemonPanel({
  visible,
  revision,
  onUpdated,
}: {
  visible: boolean;
  revision: number;
  onUpdated: () => void;
}) {
  const { api } = useNode();
  const { showToast } = useToast();
  const confirm = useConfirm();

  const [config, setConfig] = useState<DockerDaemonConfig>();
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [loadError, setLoadError] = useState('');

  const [mirrors, setMirrors] = useState<string[]>([]);
  const [proxyMode, setProxyMode] = useState<DockerDaemonUpdate['proxyMode']>('off');
  const [httpProxy, setHttpProxy] = useState('');
  const [httpsProxy, setHttpsProxy] = useState('');
  const [noProxy, setNoProxy] = useState('localhost,127.0.0.1');

  const syncForm = (data: DockerDaemonConfig) => {
    setConfig(data);
    setMirrors(data.registryMirrors?.length ? [...data.registryMirrors] : []);
    setHttpProxy(data.httpProxy || '');
    setHttpsProxy(data.httpsProxy || '');
    setNoProxy(data.noProxy || 'localhost,127.0.0.1');
    if (data.httpProxy || data.httpsProxy) {
      setProxyMode('custom');
    } else {
      setProxyMode('off');
    }
  };

  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    setLoading(true);
    setLoadError('');
    api.dockerDaemonConfig(controller.signal).then(data => {
      if (!controller.signal.aborted) syncForm(data);
    }).catch(err => {
      if (!controller.signal.aborted) setLoadError((err as Error).message);
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });
    return () => controller.abort();
  }, [api, visible, revision]);

  if (!visible) return null;
  if (loading && !config) return <div className="p-6"><Loading text="正在读取 daemon.json 配置..." /></div>;
  if (loadError && !config) return <div className="p-4"><Alert tone="danger">{loadError}</Alert></div>;
  if (!config) return null;

  const updateMirror = (idx: number, value: string) => {
    setMirrors(prev => prev.map((m, i) => (i === idx ? value : m)));
  };

  const removeMirror = (idx: number) => {
    setMirrors(prev => prev.filter((_, i) => i !== idx));
  };

  const addMirror = () => {
    setMirrors(prev => [...prev, '']);
  };

  const handleSave = async (restart: boolean) => {
    if (restart) {
      const ok = await confirm({
        title: '保存配置并重启 Docker 服务',
        description: config.runningContainers > 0
          ? `当前有 ${config.runningContainers} 个运行中的容器，重启 docker.service 会造成短暂中断。若新配置导致 Docker 无法启动，系统将自动回滚至原配置并重新启动。`
          : '将写入 /etc/docker/daemon.json 并重启 docker.service 使配置生效；若启动失败将自动回滚原配置。',
        confirmText: '保存并重启',
        danger: config.runningContainers > 0,
      });
      if (!ok) return;
    }

    setSaving(true);
    try {
      const next = await api.dockerUpdateDaemonConfig({
        registryMirrors: mirrors.map(m => m.trim()).filter(Boolean),
        proxyMode,
        httpProxy: proxyMode === 'custom' ? httpProxy.trim() : undefined,
        httpsProxy: proxyMode === 'custom' ? httpsProxy.trim() : undefined,
        noProxy: proxyMode === 'off' ? '' : noProxy.trim() || 'localhost,127.0.0.1',
        restart,
      });
      syncForm(next);
      showToast('success', restart ? '配置已保存并重启 Docker 生效' : '配置已写入 daemon.json（重启 Docker 后生效）');
      if (restart) onUpdated();
    } catch (err) {
      showToast('error', (err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  const blocked = config.customConfigFile || !!config.rawError;

  return (
    <div className="p-5 space-y-5">
      {config.rawError && (
        <Alert tone="danger" title="现有 daemon.json 格式异常">
          {config.rawError}。为避免丢失原有配置，请先在终端修复 {config.configFile} 后再通过面板管理。
        </Alert>
      )}
      {config.customConfigFile && (
        <Alert tone="warning" title="检测到自定义 --config-file 启动参数">
          当前 docker.service 指定了自定义配置文件路径，面板已禁止直接覆盖默认 {config.configFile}。
        </Alert>
      )}
      {config.hasMirrorFlag && (
        <Alert tone="warning" title="检测到命令行 --registry-mirror 参数">
          docker.service 启动参数已设置镜像加速源，同时在 daemon.json 中配置 registry-mirrors 会导致启动冲突。
        </Alert>
      )}
      {config.systemdProxyFiles.length > 0 && (
        <Alert tone="warning" title="检测到 systemd 环境变量代理配置">
          存在 {config.systemdProxyFiles.join('、')}。Docker 23+ 中 daemon.json 的 proxies 优先级高于环境变量，但关闭 JSON 代理后 systemd 环境变量代理仍会生效。
        </Alert>
      )}

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        {/* Registry Mirrors */}
        <div className="rounded-xl border border-line bg-surface-2/30 p-4 space-y-3.5">
          <div className="flex items-center justify-between gap-2">
            <div>
              <div className="text-sm font-medium text-fg flex items-center gap-1.5">
                <Server className="w-4 h-4 text-fg-2" />
                镜像加速源（registry-mirrors）
              </div>
              <div className="text-xs text-fg-3 mt-0.5">
                配置文件：<code className="font-mono">{config.configFile}</code>（保留其他未知字段）
              </div>
            </div>
            <Button size="sm" variant="secondary" icon={Plus} disabled={blocked || saving} onClick={addMirror}>
              添加源
            </Button>
          </div>

          {mirrors.length === 0 ? (
            <div className="rounded-lg border border-dashed border-line px-4 py-6 text-center text-xs text-fg-3">
              当前未配置镜像加速源，点击右上角「添加源」新增（如 <code className="font-mono">https://docker.1ms.run</code>）。
            </div>
          ) : (
            <div className="space-y-2">
              {mirrors.map((mirror, idx) => (
                <div key={idx} className="flex items-center gap-2">
                  <Input
                    mono
                    size="sm"
                    value={mirror}
                    disabled={blocked || saving}
                    onChange={e => updateMirror(idx, e.target.value)}
                    placeholder="https://docker.1ms.run"
                  />
                  <IconButton
                    icon={Trash2}
                    size="sm"
                    tone="danger"
                    title="移除该镜像源"
                    disabled={blocked || saving}
                    onClick={() => removeMirror(idx)}
                  />
                </div>
              ))}
            </div>
          )}
        </div>

        {/* Daemon Proxies */}
        <div className="rounded-xl border border-line bg-surface-2/30 p-4 space-y-3.5">
          <div className="flex items-center justify-between gap-2">
            <div>
              <div className="text-sm font-medium text-fg flex items-center gap-1.5">
                <Globe className="w-4 h-4 text-fg-2" />
                拉取代理（proxies）
              </div>
              <div className="text-xs text-fg-3 mt-0.5">
                用于 <code className="font-mono">docker pull</code> 等引擎网络请求
              </div>
            </div>
            {!config.supportsJsonProxy && <Badge tone="warning">需 Docker 23+</Badge>}
          </div>

          <div className="grid grid-cols-3 gap-1 rounded-lg bg-surface-2 p-1">
            {PROXY_MODES.map(opt => (
              <button
                key={opt.value}
                type="button"
                disabled={blocked || saving || (!config.supportsJsonProxy && opt.value !== 'off')}
                onClick={() => setProxyMode(opt.value)}
                className={cn(
                  'h-8 rounded-md text-xs font-medium transition cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed',
                  proxyMode === opt.value
                    ? 'bg-surface text-brand shadow-xs ring-1 ring-brand/30'
                    : 'text-fg-2 hover:text-fg'
                )}
              >
                {opt.label}
              </button>
            ))}
          </div>

          {proxyMode === 'panel' && (
            <div className="rounded-lg border border-line bg-surface p-3 text-xs space-y-1">
              <div className="text-fg-2 font-medium">当前节点面板代理</div>
              {config.panelProxyAvailable ? (
                <div className="font-mono text-brand-fg break-all">{config.panelProxyUrl}</div>
              ) : (
                <div className="text-warning-fg">当前节点未配置或未检测到面板代理，请先前往「面板设置」配置网络代理。</div>
              )}
            </div>
          )}

          {proxyMode === 'custom' && (
            <div className="space-y-3">
              <Field label="HTTP 代理（http-proxy）">
                <Input
                  mono
                  size="sm"
                  disabled={blocked || saving}
                  value={httpProxy}
                  onChange={e => setHttpProxy(e.target.value)}
                  placeholder="http://127.0.0.1:10808"
                />
              </Field>
              <Field label="HTTPS 代理（https-proxy）">
                <Input
                  mono
                  size="sm"
                  disabled={blocked || saving}
                  value={httpsProxy}
                  onChange={e => setHttpsProxy(e.target.value)}
                  placeholder="http://127.0.0.1:10808"
                />
              </Field>
            </div>
          )}

          {proxyMode !== 'off' && (
            <Field label="不走代理（no-proxy）">
              <Input
                mono
                size="sm"
                disabled={blocked || saving}
                value={noProxy}
                onChange={e => setNoProxy(e.target.value)}
                placeholder="localhost,127.0.0.1"
              />
            </Field>
          )}
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3 pt-3 border-t border-line">
        <div className="text-xs text-fg-3">
          保存前会执行配置校验并自动备份至 <code className="font-mono">{config.configFile}.bak</code>，重启失败自动回滚。
        </div>
        <div className="flex items-center gap-2">
          <Button
            variant="secondary"
            icon={Save}
            disabled={blocked || saving || (proxyMode === 'panel' && !config.panelProxyAvailable)}
            loading={saving}
            onClick={() => handleSave(false)}
          >
            仅保存配置
          </Button>
          <Button
            variant="primary"
            icon={RotateCw}
            disabled={blocked || saving || (proxyMode === 'panel' && !config.panelProxyAvailable)}
            loading={saving}
            onClick={() => handleSave(true)}
          >
            保存并重启 Docker
          </Button>
        </div>
      </div>
    </div>
  );
}

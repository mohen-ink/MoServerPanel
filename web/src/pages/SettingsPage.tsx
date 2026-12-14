import React, { useEffect, useState } from 'react';
import {
  ArrowUpCircle,
  CheckCircle2,
  ChevronDown,
  FileCode2,
  Download,
  ExternalLink,
  Globe,
  Key,
  Network,
  RefreshCw,
  Save,
  ServerCog,
  ShieldCheck,
} from 'lucide-react';
import {
  hubApi,
  FleetConfig,
  formatBytes,
  formatDate,
  SettingsData,
  UpdateCheckResult,
  UpdateStatus,
} from '../api/client';
import { useNode } from '../contexts/NodeContext';
import {
  Alert,
  Badge,
  Button,
  Card,
  CodeBlock,
  CopyButton,
  Field,
  Input,
  PageHeader,
  ProgressBar,
  Select,
  Switch,
  useConfirm,
  useToast,
} from '../components/UI';

interface FleetProps {
  fleet: FleetConfig;
  onFleetChange: (config: FleetConfig) => void;
}

function FleetSettings({ fleet, port, onFleetChange }: FleetProps & { port: number }) {
  const { showToast } = useToast();
  const [address, setAddress] = useState(fleet.publicUrl || '');
  const [saving, setSaving] = useState(false);
  const enabled = fleet.mode === 'hub';
  const save = async (enable: boolean) => {
    setSaving(true);
    try {
      const config = await hubApi.updateFleetConfig({
        mode: enable ? 'hub' : 'standalone',
        publicUrl: enable ? address.trim().replace(/\/+$/, '') : fleet.publicUrl,
      });
      setAddress(config.publicUrl || '');
      onFleetChange(config);
      if (enable === enabled) showToast('success', '主控地址已保存');
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSaving(false);
    }
  };
  const nginx = `location / {
    proxy_pass http://127.0.0.1:${port};
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_read_timeout 3600s;
}`;
  return (
    <Card title="多机联邦" icon={Network} noPadding
      extra={fleet.mode === 'agent' ? <Badge tone="brand">{fleet.managedOnly ? '纯受管' : '受管'}</Badge>
        : <Badge tone={enabled ? 'success' : 'neutral'}>{enabled ? '主控模式' : '单机模式'}</Badge>}>
      {fleet.mode === 'agent' ? (
        <div className="space-y-3 p-5 text-[13px]">
          <div className="flex flex-wrap items-baseline gap-2"><span className="text-fg-2">主控地址</span>
            <code className="break-all text-xs">{fleet.hubUrl}</code>
          </div>
          <p className="text-fg-2 leading-relaxed">如需退出联邦，请在本机运行 <code className="rounded bg-surface-2 px-1.5 py-1 break-all text-fg">mo-server-panel fleet leave</code>，然后重启服务。</p>
        </div>
      ) : (
        <>
          <Switch label={<strong className="font-medium">启用多机主控模式</strong>} checked={enabled} disabled={saving} onChange={save}
            className="flex! w-full flex-row-reverse justify-between p-5"
            description={<span className="text-fg-2">{enabled ? '受管节点主动连接本机。关闭后将断开现有连接。' : '启用后可在「多机总览」集中管理其他服务器，立即生效。'}</span>} />
          {enabled && (
            <div className="border-t border-line animate-page">
              <form className="p-5" onSubmit={e => { e.preventDefault(); save(true); }}>
                <Field label="主控对外地址" htmlFor="fleet-public-url">
                  <div className="flex flex-wrap items-center gap-2">
                    <Input id="fleet-public-url" type="url" mono className="flex-auto sm:flex-1 min-w-0 sm:min-w-48" placeholder="https://panel.example.com"
                      value={address} disabled={saving} onChange={e => setAddress(e.target.value)} />
                    {!address && <Button disabled={saving} onClick={() => setAddress(window.location.origin)}>使用当前地址</Button>}
                    <Button type="submit" variant="primary" icon={Save} loading={saving} disabled={address === (fleet.publicUrl || '')}>保存地址</Button>
                  </div>
                </Field>
                <p className="mt-2 text-xs text-fg-2 leading-relaxed">生成接入命令时默认使用此地址。建议使用节点可访问的 HTTPS 地址。</p>
              </form>
              <details className="group border-t border-line text-[13px]">
                <summary className="flex cursor-pointer list-none items-center gap-2 rounded-b-xl px-5 py-3.5 text-fg-2 transition-colors hover:text-fg hover:bg-surface-2 [&::-webkit-details-marker]:hidden">
                  <FileCode2 className="size-4 shrink-0" />Nginx 反向代理参考配置
                  <ChevronDown className="ml-auto size-4 shrink-0 motion-safe:transition-transform group-open:rotate-180" />
                </summary>
                <div className="px-5 pb-5">
                  <div className="flex items-center justify-between gap-3 mb-2 text-xs text-fg-2">
                    <p>请保留 WebSocket 升级请求头，以支持节点长连接。</p><CopyButton text={nginx} />
                  </div>
                  <CodeBlock>{nginx}</CodeBlock>
                </div>
              </details>
            </div>
          )}
        </>
      )}
    </Card>
  );
}

export const SettingsPage: React.FC<FleetProps & { linux: boolean; selfUpdate: boolean }> = ({ linux, selfUpdate, fleet, onFleetChange }) => {
  const { api, isRemote, managedOnly, capabilities, reloadCapabilities } = useNode();
  const { showToast } = useToast();
  const confirm = useConfirm();
  const [settings, setSettings] = useState<SettingsData | null>(null);
  const [listenAddr, setListenAddr] = useState('0.0.0.0');
  const [port, setPort] = useState(8900);
  const [proxyMode, setProxyMode] = useState<'auto' | 'custom' | 'direct'>('auto');
  const [proxyUrl, setProxyUrl] = useState('');
  const [savingProxy, setSavingProxy] = useState(false);
  const [oldPassword, setOldPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [saving, setSaving] = useState(false);

  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [updateCheck, setUpdateCheck] = useState<UpdateCheckResult | null>(null);
  const [updateStatus, setUpdateStatus] = useState<UpdateStatus | null>(null);
  const reconnecting = updateStatus?.state === 'restarting';
  const isUpdating = !!updateStatus && ['downloading', 'verifying', 'replacing', 'restarting'].includes(updateStatus.state);

  useEffect(() => {
    if (!isUpdating || !updateStatus) return;
    const normalize = (v?: string) => (v || '').trim().replace(/^v/i, '');
    const target = normalize(updateStatus.targetVersion || updateCheck?.latestVersion);
    const previous = normalize(settings?.version || capabilities?.panelVersion);
    let cancelled = false;
    let timer: number;
    let attempts = 0;

    const reconnect = async () => {
      try {
        const version = normalize(isRemote
          ? (await api.capabilities()).panelVersion
          : (await hubApi.authStatus()).version);
        if (cancelled) return;
        if (version && (target ? version === target : version !== previous)) {
          showToast('success', `面板已重启并更新至 v${version}`);
          if (isRemote) {
            setSettings(s => s && { ...s, version });
            setUpdateStatus(null);
            setUpdateCheck(null);
            reloadCapabilities();
          } else {
            timer = window.setTimeout(() => window.location.reload(), 800);
          }
          return;
        }
        const st = await api.updateStatus();
        if (cancelled) return;
        if (st.state === 'error' || (st.state === 'done' && st.restartMode === 'manual')) {
          setUpdateStatus(st);
          return;
        }
      } catch {
        // The node may be offline while restarting.
      }
      if (cancelled) return;
      if (++attempts >= 45) {
        setUpdateStatus({ ...updateStatus, state: 'error', error: '等待新版本上线超时，请检查面板服务' });
        return;
      }
      timer = window.setTimeout(reconnect, 1500);
    };

    const poll = async () => {
      const st = await api.updateStatus().catch(() => null);
      if (cancelled) return;
      if (!st || st.state === 'idle' || (isRemote && st.state === 'done' && st.restartMode !== 'manual')) {
        setUpdateStatus({ ...updateStatus, state: 'restarting', targetVersion: st?.targetVersion || target });
        return;
      }
      setUpdateStatus(st);
      if (st.state === 'done') showToast('success', st.message || '已是最新版本');
      if (st.state === 'error') showToast('error', st.error || '更新失败');
    };

    timer = reconnecting ? window.setTimeout(reconnect, 1500) : window.setTimeout(poll, 600);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [api, isRemote, updateStatus, updateCheck, isUpdating, reconnecting, settings?.version,
    capabilities?.panelVersion, reloadCapabilities, showToast]);

  const load = async () => {
    try {
      const [s, u] = await Promise.all([
        api.getSettings(),
        api.updateStatus().catch(() => null),
      ]);
      setSettings(s);
      setListenAddr(s.listenAddr);
      setPort(s.port);
      setProxyMode(s.proxy?.mode || 'auto');
      setProxyUrl(s.proxy?.url || '');
      if (u && u.state !== 'idle') setUpdateStatus(u);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  useEffect(() => {
    load();
  }, []);

  const handleCheckUpdate = async () => {
    setCheckingUpdate(true);
    try {
      const res = await api.updateCheck();
      setUpdateCheck(res);
      if (res.hasUpdate) {
        showToast('info', `发现新版本 v${res.latestVersion}`);
      } else {
        showToast('success', `当前已是最新版本 v${res.currentVersion}`);
      }
    } catch (err: any) {
      showToast('error', err.message || '检查更新失败');
    } finally {
      setCheckingUpdate(false);
    }
  };

  const handleApplyUpdate = async () => {
    if (!updateCheck?.hasUpdate) return;
    const ok = await confirm({
      title: `更新至 v${updateCheck.latestVersion}`,
      description: `将从 GitHub Releases 下载 ${updateCheck.assetName}（${formatBytes(
        updateCheck.assetSize
      )}），自动校验 SHA256、替换可执行文件并重启面板服务。期间页面连接会短暂中断几秒，确认继续？`,
      confirmText: '立即更新并重启',
    });
    if (!ok) return;

    try {
      const st = await api.updateApply();
      setUpdateStatus(st);
    } catch (err: any) {
      showToast('error', err.message || '启动更新失败');
    }
  };

  const handleSaveProxy = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingProxy(true);
    try {
      const res = await api.updateProxySettings(proxyMode, proxyUrl);
      setProxyMode(res.proxy.mode);
      setProxyUrl(res.proxy.url);
      showToast('success', res.message || '代理设置已保存并立即生效');
      load();
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSavingProxy(false);
    }
  };

  const handleSaveSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    if (managedOnly) return;
    setSaving(true);
    try {
      const res = await api.updateSettings(listenAddr, Number(port));
      showToast('success', res.message || '保存成功');
      load();
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSaving(false);
    }
  };

  const handleChangePwd = async (e: React.FormEvent) => {
    e.preventDefault();
    if (newPassword.length < 8) {
      showToast('error', '新密码长度至少为 8 位');
      return;
    }
    try {
      await hubApi.changePassword(oldPassword, newPassword);
      showToast('success', '管理员密码修改成功');
      setOldPassword('');
      setNewPassword('');
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  return (
    <div className="max-w-4xl">
      <PageHeader
        title="面板设置"
        description={isRemote ? '管理节点监听参数、网络代理与软件更新' : '管理面板监听参数、管理员密码、网络代理与软件更新'}
      />

      <div className="space-y-4">
        <div className={isRemote ? '' : 'grid grid-cols-1 lg:grid-cols-2 gap-4'}>
          {/* Panel Network Settings */}
          <Card title="面板监听与运行信息" icon={ServerCog}>
            <form onSubmit={handleSaveSettings} className="space-y-4">
              <Field label="监听地址">
                <Input
                  mono
                  disabled={managedOnly}
                  value={listenAddr}
                  onChange={(e) => setListenAddr(e.target.value)}
                />
              </Field>

              <Field label="监听端口">
                <Input
                  mono
                  type="number"
                  min={1}
                  max={65535}
                  disabled={managedOnly}
                  value={port}
                  onChange={(e) => setPort(Number(e.target.value))}
                />
              </Field>

              {settings && (
                <dl className="grid grid-cols-[110px_1fr] gap-y-2 text-xs pt-3 border-t border-line">
                  <dt className="text-fg-3">版本</dt>
                  <dd className="text-fg font-mono">v{settings.version}</dd>

                  <dt className="text-fg-3">数据目录</dt>
                  <dd className="text-fg font-mono truncate" title={settings.dataDir}>
                    {settings.dataDir}
                  </dd>

                  <dt className="text-fg-3">管理员权限</dt>
                  <dd className="text-fg">
                    {settings.isAdmin ? '是 (Elevated)' : '否 (普通权限)'}
                  </dd>

                  <dt className="text-fg-3">{linux ? 'systemd 状态' : 'Windows 服务状态'}</dt>
                  <dd className="text-fg font-mono">{settings.serviceStatus}</dd>
                </dl>
              )}

              <div className="pt-1">
                {managedOnly ? <p className="text-xs text-fg-3">纯受管节点不开放本地面板</p> : (
                  <Button type="submit" variant="primary" icon={Save} loading={saving}>
                    保存监听设置
                  </Button>
                )}
              </div>
            </form>
          </Card>

          {/* Change Admin Password */}
          {!isRemote && (
            <Card title="修改管理员密码" icon={Key}>
              <form onSubmit={handleChangePwd} className="space-y-4">
                <Field label="当前密码">
                  <Input
                    type="password"
                    required
                    value={oldPassword}
                    onChange={(e) => setOldPassword(e.target.value)}
                  />
                </Field>

                <Field label="新密码（至少 8 位）">
                  <Input
                    type="password"
                    required
                    value={newPassword}
                    onChange={(e) => setNewPassword(e.target.value)}
                  />
                </Field>

                <div className="pt-1">
                  <Button type="submit" variant="primary" icon={Key}>
                    更新密码
                  </Button>
                </div>

                <div className="text-xs text-fg-3 pt-1">
                  如忘记密码，可在服务器本地运行：
                  <code className="block mt-1.5 px-2.5 py-1.5 rounded-md bg-surface-2 border border-line text-fg font-mono">
                    {linux ? 'sudo /usr/local/bin/mo-server-panel' : 'mo-server-panel.exe'} reset-password --password 新密码
                  </code>
                </div>
              </form>
            </Card>
          )}
        </div>

        {!isRemote && <FleetSettings fleet={fleet} port={settings?.port ?? port} onFleetChange={onFleetChange} />}

        {/* Network Proxy Settings */}
        <Card
          title="网络代理设置"
          description="用于 GitHub 软件检查更新与下载安装包，保存后立即生效（无需重启面板）"
          icon={Globe}
        >
          <form onSubmit={handleSaveProxy} className="space-y-4">
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <Field label="代理模式">
                <Select
                  value={proxyMode}
                  onChange={(e) => setProxyMode(e.target.value as 'auto' | 'custom' | 'direct')}
                >
                  <option value="auto">{linux ? '自动（环境变量）' : '自动（环境变量 + Windows 系统代理）'}</option>
                  <option value="custom">手动指定代理地址（服务模式推荐）</option>
                  <option value="direct">直连（不使用代理）</option>
                </Select>
              </Field>

              {proxyMode === 'custom' && (
                <Field label="代理地址" required>
                  <Input
                    mono
                    required
                    value={proxyUrl}
                    onChange={(e) => setProxyUrl(e.target.value)}
                    placeholder="http://127.0.0.1:7897 或 socks5://127.0.0.1:7897"
                  />
                </Field>
              )}
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
              <div className="text-xs text-fg-3">
                {settings?.detectedSystemProxy ? (
                  <span>
                    当前检测到系统代理（
                    {settings.detectedSystemProxySource === 'env' ? '环境变量' : 'Windows 系统设置'}
                    ）：
                    <code className="ml-1 px-1.5 py-0.5 rounded bg-surface-2 border border-line text-fg font-mono">
                      {settings.detectedSystemProxy}
                    </code>
                  </span>
                ) : (
                  <span>
                    当前未检测到系统代理。服务模式下建议使用「手动指定代理地址」。
                  </span>
                )}
              </div>

              <Button type="submit" variant="primary" icon={Save} loading={savingProxy}>
                保存代理设置
              </Button>
            </div>
          </form>
        </Card>

        {/* GitHub Self-Update */}
        <Card
          title="软件更新（GitHub Releases）"
          icon={ArrowUpCircle}
          extra={
            <div className="flex items-center gap-2">
              <a
                href="https://github.com/mohen-ink/MoServerPanel/releases"
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 text-xs text-fg-3 hover:text-fg transition-colors px-2 py-1"
              >
                GitHub Releases
                <ExternalLink className="w-3.5 h-3.5" />
              </a>
              <Button
                size="sm"
                variant="secondary"
                icon={RefreshCw}
                loading={checkingUpdate}
                disabled={isUpdating}
                onClick={handleCheckUpdate}
              >
                检查更新
              </Button>
            </div>
          }
        >
          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-2.5 text-xs">
                <span className="text-fg-3">当前版本</span>
                <Badge tone="neutral" className="font-mono">
                  v{settings?.version || updateCheck?.currentVersion || '0.1.0'}
                </Badge>
                {updateCheck && !updateCheck.hasUpdate && (
                  <Badge tone="success">已是最新版本</Badge>
                )}
                {updateCheck?.hasUpdate && (
                  <Badge tone="brand">发现新版本 v{updateCheck.latestVersion}</Badge>
                )}
                {updateCheck?.publishedAt && (
                  <span className="text-fg-3">发布于 {formatDate(updateCheck.publishedAt)}</span>
                )}
              </div>

              {updateCheck?.hasUpdate && selfUpdate && updateCheck.hasChecksum && updateCheck.assetName && (
                <Button
                  size="sm"
                  variant="primary"
                  icon={Download}
                  loading={isUpdating}
                  onClick={handleApplyUpdate}
                >
                  立即更新至 v{updateCheck.latestVersion}
                </Button>
              )}
            </div>

            {isUpdating && updateStatus && (
              <div className="rounded-lg border border-line bg-surface-2 p-3.5 space-y-2">
                <div className="flex items-center justify-between text-xs">
                  <span className="text-fg font-medium">
                    {reconnecting
                      ? '服务正在重启，等待面板自动重连...'
                      : updateStatus.message || '正在更新...'}
                  </span>
                  <span className="text-fg-3 font-mono tabular-nums">
                    {updateStatus.state === 'downloading' && updateStatus.totalBytes > 0
                      ? `${formatBytes(updateStatus.downloadedBytes)} / ${formatBytes(
                          updateStatus.totalBytes
                        )} (${updateStatus.percent}%)`
                      : `${updateStatus.percent}%`}
                  </span>
                </div>
                <ProgressBar
                  value={reconnecting ? 100 : updateStatus.percent}
                  tone={reconnecting ? 'success' : 'brand'}
                  size="md"
                />
              </div>
            )}

            {updateStatus?.state === 'error' && updateStatus.error && (
              <Alert tone="danger" title="更新失败">
                {updateStatus.error}
              </Alert>
            )}

            {updateCheck?.hasUpdate && (
              <div className="rounded-lg border border-line bg-surface-2/60 p-3.5 space-y-2.5">
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                  <div className="flex items-center gap-2 font-medium text-fg">
                    <span>{updateCheck.releaseName || `MoServerPanel ${updateCheck.tagName}`}</span>
                    {updateCheck.assetSize > 0 && (
                      <span className="text-fg-3 font-mono">
                        ({formatBytes(updateCheck.assetSize)})
                      </span>
                    )}
                    {updateCheck.hasChecksum && (
                      <span className="inline-flex items-center gap-1 text-success-fg">
                        <ShieldCheck className="w-3.5 h-3.5" />
                        SHA256 校验
                      </span>
                    )}
                  </div>
                  {updateCheck.releaseUrl && (
                    <a
                      href={updateCheck.releaseUrl}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 text-brand-fg hover:underline"
                    >
                      查看完整发布说明
                      <ExternalLink className="w-3 h-3" />
                    </a>
                  )}
                </div>
                {updateCheck.releaseNotes && (
                  <pre className="text-xs text-fg-2 whitespace-pre-wrap font-sans leading-relaxed max-h-56 overflow-y-auto pt-1 border-t border-line">
                    {updateCheck.releaseNotes}
                  </pre>
                )}
              </div>
            )}

            {!updateCheck && !isUpdating && (
              <div className="flex items-center gap-2 text-xs text-fg-3">
                <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                <span>
                  点击「检查更新」从 GitHub 获取最新 Release，支持 SHA256 完整性校验、自动替换单文件并平滑重启服务；也可在命令行执行{' '}
                  <code className="px-1.5 py-0.5 rounded bg-surface-2 border border-line text-fg font-mono">
                    {linux ? 'sudo /usr/local/bin/mo-server-panel update' : 'mo-server-panel.exe update'}
                  </code>
                  。
                </span>
              </div>
            )}
          </div>
        </Card>
      </div>
    </div>
  );
};

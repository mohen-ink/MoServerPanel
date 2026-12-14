import { useEffect, useState } from 'react';
import { ArrowRight, CheckCircle2, Clock3, Link2, Loader2, Server, SquareTerminal } from 'lucide-react';
import { FleetConfig, FleetInvitation, FleetNode, hubApi } from '../api/client';
import { Button, cn, CodeBlock, CopyButton, Field, Input, Modal, ModalFooter, Switch, useToast } from './UI';

interface Props {
  config: FleetConfig;
  onClose: () => void;
  onManage: (node: FleetNode) => void;
}

const tabs = [
  { key: 'linux', label: 'Linux' },
  { key: 'windows', label: 'Windows' },
  { key: 'existing', label: '已安装面板' },
];

function endpoint(value: string, proxy = false) {
  const url = new URL(value.trim());
  if (!(proxy ? url.protocol === 'https:' : /^https?:$/.test(url.protocol)) ||
      url.username || url.password || /[?#]/.test(url.href)) throw new Error();
  return url.href.replace(/\/+$/, '');
}

function commands(hub: string, token: string, name: string, managed: boolean, proxy: string) {
  const sh = (value: string) => `'${value.replaceAll("'", "'\\''")}'`;
  // PowerShell also accepts typographic single quotes as string delimiters.
  const ps = (value: string) => `'${value.replace(/['\u2018-\u201b]/g, "$&$&")}'`;
  const linux = `--hub ${sh(hub)} --token ${sh(token)} --name ${sh(name)}${managed ? ' --managed-only' : ''}`;
  const windows = `-Hub ${ps(hub)} -Token ${ps(token)} -Name ${ps(name)}${managed ? ' -ManagedOnly' : ''}`;
  const bin = 'sudo /usr/local/bin/mo-server-panel';
  const exe = '.\\mo-server-panel.exe';
  return {
    linux: `curl -fsSL ${sh(hub + '/fleet/install.sh')} | sudo bash -s -- ${linux}${proxy ? ' --gh-proxy ' + sh(proxy + '/') : ''}`,
    windows: `irm ${ps(hub + '/fleet/install.ps1')} | iex; Install-MoAgent ${windows}${proxy ? ' -GhProxy ' + ps(proxy + '/') : ''}`,
    linuxJoin: `${bin} --help | grep -q 'fleet join ' && ${bin} fleet join ${linux} && ${bin} service restart`,
    // The enrollment already contains the name. Avoid legacy PowerShell's native quote handling.
    windowsJoin: `if (${exe} --help | Select-String 'fleet join ') { ${exe} fleet join --hub ${ps(hub)} --token ${ps(token)}${managed ? ' --managed-only' : ''}; if ($LASTEXITCODE -eq 0) { ${exe} service restart } }`,
  };
}

function Command({ title, text }: { title: string; text: string }) {
  return (
    <div className="overflow-hidden rounded-xl border border-line-strong">
      <div className="flex items-center justify-between gap-2 border-b border-line bg-surface-2 px-3 py-2 text-xs font-medium">
        <span className="flex items-center gap-2"><SquareTerminal className="size-4 shrink-0 text-fg-2" />{title}</span>
        <CopyButton text={text} />
      </div>
      <CodeBlock wrap className="rounded-none! border-0! select-all">{text}</CodeBlock>
    </div>
  );
}

export function AddNodeModal({ config, onClose, onManage }: Props) {
  const { showToast } = useToast();
  const [name, setName] = useState('');
  const [managed, setManaged] = useState(true);
  const [hub, setHub] = useState(config.publicUrl || window.location.origin);
  const [proxy, setProxy] = useState('');
  const [busy, setBusy] = useState(false);
  const [invite, setInvite] = useState<FleetInvitation>();
  const [online, setOnline] = useState<FleetNode>();
  const [connected, setConnected] = useState(false);
  const [expired, setExpired] = useState(false);
  const [tab, setTab] = useState('linux');

  useEffect(() => {
    if (!invite) return;
    let stopped = false;
    let timer: number;
    const check = async () => {
      try {
        const { nodes } = await hubApi.fleetNodes();
        if (stopped) return;
        const node = nodes.find(n => n.id === invite.nodeId);
        if (node) setConnected(true);
        if (node?.status === 'online' || node?.status === 'stale') {
          setOnline(node);
          showToast('success', '节点已成功接入并上线！');
          return;
        }
        if (!node && Date.now() >= Date.parse(invite.expiresAt)) {
          setExpired(true);
          return;
        }
      } catch {
        // Retry transient failures while the dialog is open.
      }
      if (!stopped) timer = window.setTimeout(check, 3000);
    };
    timer = window.setTimeout(check, 3000);
    return () => { stopped = true; window.clearTimeout(timer); };
  }, [invite, showToast]);

  const generate = async () => {
    try {
      setHub(endpoint(hub));
      if (proxy.trim()) setProxy(endpoint(proxy, true));
      else setProxy('');
    } catch {
      showToast('error', '请检查主控地址和加速前缀，加速前缀需使用 HTTPS');
      return;
    }
    setBusy(true);
    try {
      setInvite(await hubApi.createEnrollment({ name: name.trim(), managedOnly: managed }));
      setExpired(false);
      setConnected(false);
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setBusy(false);
    }
  };
  const cmd = invite && commands(hub, invite.token, name.trim(), managed, proxy);
  return (
    <Modal open title={invite && !online && !expired ? '接入节点' : '添加节点'} onClose={onClose}
      description={!invite ? '填写节点信息，再到目标服务器执行接入命令。' : undefined}
      size={invite && !online && !expired ? 'lg' : 'md'}>
      {!invite || !cmd ? (
        <form onSubmit={e => { e.preventDefault(); generate(); }}>
          <fieldset className="min-w-0 space-y-4 mb-5" disabled={busy}>
            <Field label="节点名称" htmlFor="fleet-name" required>
              <Input id="fleet-name" icon={Server} required autoFocus placeholder="例如 香港应用服务器 01" value={name} onChange={e => setName(e.target.value)} />
            </Field>
            <Field label="主控访问地址" htmlFor="fleet-hub" required>
              <Input id="fleet-hub" icon={Link2} required mono type="url" value={hub} onChange={e => setHub(e.target.value)} />
              <p className="mt-1.5 text-xs text-fg-2">请确保目标服务器能访问此地址。</p>
            </Field>
            <Field label="GitHub 下载加速前缀（选填）" htmlFor="fleet-proxy">
              <Input id="fleet-proxy" mono type="url" placeholder="https://gh-proxy.com/" value={proxy} onChange={e => setProxy(e.target.value)} />
            </Field>
            <Switch checked={managed} onChange={setManaged} label={<strong className="font-medium">纯受管模式</strong>}
              className="w-full flex-row-reverse justify-between rounded-lg border border-line bg-surface-2 p-3.5"
              description={<span className="text-fg-2">{managed ? '不开放本机面板端口，无需设置本机密码。' : '保留节点的本机面板，可独立登录管理。'}</span>} />
          </fieldset>
          <ModalFooter>
            <Button onClick={onClose}>取消</Button>
            <Button type="submit" variant="primary" loading={busy} disabled={!name.trim()}>生成一键命令<ArrowRight className="size-3.5" /></Button>
          </ModalFooter>
        </form>
      ) : online || expired ? (
        <div className="flex flex-col items-center gap-3 py-3 text-center animate-page" role="status">
          {online ? <CheckCircle2 className="size-12 p-2.5 rounded-full bg-success-soft text-success-fg" />
            : <Clock3 className="size-12 p-2.5 rounded-full bg-warning-soft text-warning-fg" />}
          <p className="font-semibold break-all">{online ? `${online.name} 已上线` : '接入码已过期'}</p>
          <p className="text-[13px] text-fg-2 mb-2">{online ? '已建立连接，可以查看系统状态或打开终端。' : '请重新生成命令并在目标服务器上执行。'}</p>
          {online ? <Button variant="primary" onClick={() => onManage(online)}>立即管理<ArrowRight className="size-3.5" /></Button>
            : <Button variant="primary" loading={busy} onClick={generate}>重新生成</Button>}
        </div>
      ) : (
        <div className="space-y-4 animate-page">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="flex min-w-0 items-center gap-2 text-sm font-semibold"><Server className="size-4 shrink-0 text-fg-2" /><span className="truncate" title={name}>{name}</span></span>
            <span className="inline-flex items-center gap-2 text-xs text-brand-fg" role="status">
              <Loader2 className="size-3.5 motion-safe:animate-spin" />{connected ? '已接入，等待上线' : '等待节点上线'}
            </span>
          </div>
          <div role="group" aria-label="接入方式" className="grid grid-cols-[1fr_1fr_1.25fr] rounded-lg border border-line bg-surface-2 p-1">
            {tabs.map(({ key, label }) => (
              <button key={key} type="button" aria-pressed={tab === key} onClick={() => setTab(key)}
                className={cn('h-8 rounded-md text-xs sm:text-[13px] font-medium cursor-pointer transition-colors focus-visible:outline-brand',
                  tab === key ? 'bg-surface shadow-sm ring-1 ring-line' : 'text-fg-2 hover:text-fg')}>{label}</button>
            ))}
          </div>
          {tab === 'linux' && <Command title="在 Linux 终端安装并接入" text={cmd.linux} />}
          {tab === 'windows' && <Command title="在管理员 PowerShell 中安装并接入" text={cmd.windows} />}
          {tab === 'existing' && (
            <>
              <p className="text-xs text-fg-2 leading-relaxed">适用于已支持 Fleet 的面板服务。使用自定义数据目录时，请在 <code>join</code> 后加 <code>--data-dir</code> 和目录路径。</p>
              <Command title="Linux 终端" text={cmd.linuxJoin} />
              <Command title="Windows · 在安装目录打开管理员 PowerShell" text={cmd.windowsJoin} />
            </>
          )}
          <p className="flex items-start gap-2 text-xs leading-5 text-fg-2">
            <Clock3 className="mt-0.5 size-4 shrink-0" />
            {connected ? '接入码已使用，正在等待节点建立连接。' :
              `接入码仅可使用一次，10 分钟内有效（${new Date(invite.expiresAt).toLocaleTimeString('zh-CN', { hour12: false })} 到期）。请勿分享命令。`}
          </p>
        </div>
      )}
    </Modal>
  );
}

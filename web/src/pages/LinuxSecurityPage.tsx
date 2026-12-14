import React, { useCallback, useEffect, useState } from 'react';
import { Download, Play, RefreshCw, Save, Shield, Terminal, Unlock } from 'lucide-react';
import { BanEntry, Fail2BanPolicy, Fail2BanStatus } from '../api/client';
import { useNode } from '../contexts/NodeContext';
import { Alert, Badge, Button, Card, EmptyState, Field, Input, Loading, PageHeader, Select, Switch, Table, TBody, Td, Th, THead, Tr, useToast } from '../components/UI';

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
  }, [initial.ssh, initial.enabled, initial.port, initial.retry, initial.find, initial.ban, initial.ignore]);

  return (
    <Card title={title} icon={policy.ssh ? Terminal : Shield} className="flex flex-col" bodyClassName="flex flex-1"
      extra={<Switch checked={policy.enabled} disabled={busy} label="自动封禁"
        onChange={enabled => setPolicy({ ...policy, enabled })} />}>
      <form aria-label={title} className="@container flex min-w-0 flex-1 flex-col gap-5" onSubmit={e => {
        e.preventDefault();
        save({ ...policy, find: Number(windowTime.amount) * windowTime.unit,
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
        <Field label="白名单">
          <Input placeholder="IP 或网段，多个用空格分隔" value={policy.ignore}
            onChange={e => setPolicy({ ...policy, ignore: e.target.value })} />
        </Field>
        <div className="mt-auto flex justify-end">
          <Button type="submit" variant="primary" icon={Save} disabled={busy}>保存</Button>
        </div>
      </form>
    </Card>
  );
}

export const LinuxSecurityPage: React.FC = () => {
  const { api } = useNode();
  const { showToast } = useToast();
  const [status, setStatus] = useState<Fail2BanStatus>();
  const [bans, setBans] = useState<BanEntry[]>([]);
  const [busy, setBusy] = useState(false);
  const [installing, setInstalling] = useState(false);
  const [error, setError] = useState('');

  const refresh = useCallback(async () => {
    setBusy(true);
    try {
      const [result, local] = await Promise.all([api.fail2banStatus(), api.listBans('panel')]);
      setStatus(result);
      setBans(local.items ?? []);
      setError('');
    } catch (err: any) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }, []);
  useEffect(() => { void refresh(); }, [refresh]);

  const apply = async (action: () => Promise<unknown>, message: string) => {
    setBusy(true);
    setError('');
    try {
      await action();
      showToast('success', message);
      await refresh();
    } catch (err: any) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  };
  const install = async () => {
    setInstalling(true);
    await apply(api.installFail2Ban, 'Fail2ban 已启动');
    setInstalling(false);
  };
  const records = [
    ...bans.map(ban => ({ source: '面板登录', ip: ban.target || ban.ip, unban: () => api.deleteBanById(ban.id!) })),
    ...(status?.jailItems ?? []).flatMap(jail => jail.bannedIps.map(ip => ({
      source: jail.name === 'mo-server-panel' ? '面板防护' : jail.name === 'sshd' ? 'SSH' : jail.name,
      ip, unban: () => api.unbanFail2BanIP(jail.name, ip),
    }))),
  ];
  return (
    <div>
      <PageHeader title="入侵防护"
        extra={status?.active && <Badge tone="success">Fail2ban 运行中</Badge>}
        actions={<Button icon={RefreshCw} disabled={busy} onClick={refresh}>刷新</Button>} />
      <div className="space-y-4">
        {error && <Alert tone="danger" title="操作失败">{error}</Alert>}
        {!status && busy && <Loading />}
        {status && <>
          {!status.active && <Card bodyClassName="flex flex-wrap items-center justify-between gap-4">
            <div className="flex gap-3 items-center text-sm font-medium">
              Fail2ban
              <Badge tone="neutral">{status.installed ? '未运行' : '未安装'}</Badge>
            </div>
            <Button variant="primary" disabled={busy} loading={installing} icon={status.installed ? Play : Download} onClick={install}>
              {status.installed ? installing ? '启动中…' : '启动' : installing ? '安装中…' : '一键安装'}
            </Button>
          </Card>}
          {status.active && <>
            {status.error && <Alert tone="warning" title="读取失败">{status.error}</Alert>}
            <div className="grid gap-4 lg:grid-cols-2">
              {[status.policy, status.sshPolicy].map(policy => <Protection key={policy.ssh ? 'ssh' : 'panel'}
                initial={policy} busy={busy} save={p => apply(() => api.saveJail(p), '策略已保存')} />)}
            </div>
          </>}
          <Card title="封禁记录" noPadding>
            {!records.length ? <EmptyState icon={Shield} title="暂无封禁记录" /> : <Table>
              <THead><tr><Th>来源</Th><Th>IP 地址</Th><Th align="right">操作</Th></tr></THead>
              <TBody>
                {records.map(({source, ip, unban}, index) => <Tr key={index}>
                  <Td>{source}</Td><Td className="font-mono">{ip}</Td><Td align="right">
                    <Button icon={Unlock} size="sm" disabled={busy} onClick={() => apply(unban, '已解封')}>解封</Button>
                  </Td>
                </Tr>)}
              </TBody>
            </Table>}
          </Card>
        </>}
      </div>
    </div>
  );
};

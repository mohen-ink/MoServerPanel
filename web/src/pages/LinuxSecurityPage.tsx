import React, { useCallback, useEffect, useState } from 'react';
import { Download, Play, RefreshCw, Save, Shield, Unlock } from 'lucide-react';
import { api, BanEntry, Fail2BanPolicy, Fail2BanStatus } from '../api/client';
import { Alert, Badge, Button, Card, EmptyState, Field, Input, Loading, PageHeader, Switch, Table, TBody, Td, Th, THead, Tr, useToast } from '../components/UI';

function Protection({ initial, busy, save }: {
  initial: Fail2BanPolicy;
  busy: boolean;
  save: (policy: Fail2BanPolicy) => void;
}) {
  const [policy, setPolicy] = useState(initial);
  useEffect(() => setPolicy(initial), [initial]);
  return <Card title={policy.ssh ? 'SSH 防护' : '面板防护'}>
    <form className="space-y-4" onSubmit={e => { e.preventDefault(); save(policy); }}>
      <Switch checked={policy.enabled} onChange={enabled => setPolicy({...policy, enabled})} label="登录失败自动封禁" />
      <div className="grid grid-cols-2 gap-3">
        <Field label="端口"><Input type="number" required min={1} max={65535} disabled={!policy.ssh}
          value={policy.port} onChange={e => setPolicy({...policy, port: Number(e.target.value)})} /></Field>
        <Field label="失败次数"><Input type="number" required min={1} max={1000} value={policy.retry} onChange={e => setPolicy({...policy, retry: Number(e.target.value)})} /></Field>
        <Field label="统计时长（秒）"><Input type="number" required min={10} max={604800} value={policy.find} onChange={e => setPolicy({...policy, find: Number(e.target.value)})} /></Field>
        <Field label="封禁时长（秒）"><Input type="number" required min={60} max={31536000} value={policy.ban} onChange={e => setPolicy({...policy, ban: Number(e.target.value)})} /></Field>
      </div>
      <Field label="白名单"><Input placeholder="IP 或网段，多个用空格分隔" value={policy.ignore} onChange={e => setPolicy({...policy, ignore: e.target.value})} /></Field>
      <Button type="submit" variant="primary" icon={Save} disabled={busy}>保存</Button>
    </form>
  </Card>;
}

export const LinuxSecurityPage: React.FC = () => {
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
      <PageHeader title="入侵防护" actions={<Button icon={RefreshCw} disabled={busy} onClick={refresh}>刷新</Button>} />
      <div className="space-y-4">
        {error && <Alert tone="danger" title="操作失败">{error}</Alert>}
        {!status && busy && <Loading />}
        {status && <>
          <Card bodyClassName="flex flex-wrap items-center justify-between gap-4">
            <div className="flex gap-3 items-center text-sm font-medium">
              Fail2ban
              <Badge tone={status.active ? 'success' : 'neutral'}>{status.active ? '运行中' : status.installed ? '未运行' : '未安装'}</Badge>
            </div>
            {!status.active && <Button variant="primary" disabled={busy} loading={installing} icon={status.installed ? Play : Download} onClick={install}>
              {status.installed ? installing ? '启动中…' : '启动' : installing ? '安装中…' : '一键安装'}
            </Button>}
          </Card>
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

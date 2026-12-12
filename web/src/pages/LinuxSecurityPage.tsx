import React, { useCallback, useEffect, useState } from 'react';
import { RefreshCw, Save, Shield, Unlock } from 'lucide-react';
import { api, BanEntry, Fail2BanPolicy, Fail2BanStatus } from '../api/client';
import { Alert, Badge, Button, Card, EmptyState, Field, Input, Loading, PageHeader, Switch, Table, TBody, Td, Th, THead, Tr, useConfirm, useToast } from '../components/UI';

export const LinuxSecurityPage: React.FC = () => {
  const { showToast } = useToast();
  const confirm = useConfirm();
  const [status, setStatus] = useState<Fail2BanStatus>();
  const [policy, setPolicy] = useState<Fail2BanPolicy>();
  const [bans, setBans] = useState<BanEntry[]>([]);
  const [busy, setBusy] = useState(false);

  const refresh = useCallback(async () => {
    setBusy(true);
    try {
      const [result, local] = await Promise.all([api.fail2banStatus(), api.listBans('panel')]);
      setStatus(result);
      setPolicy(result.policy);
      setBans(local.items ?? []);
    } catch (error: any) {
      showToast('error', error.message);
    } finally {
      setBusy(false);
    }
  }, [showToast]);

  useEffect(() => { void refresh(); }, [refresh]);

  const apply = async (title: string, description: string, action: () => Promise<unknown>) => {
    if (!await confirm({ title, description, danger: true, confirmText: '确认执行' })) return;
    setBusy(true);
    try {
      await action();
      showToast('success', '操作已完成');
      await refresh();
    } catch (error: any) {
      showToast('error', error.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <PageHeader title="入侵防护" description="fail2ban 管理网络层封禁，面板登录限流独立生效。两者需分别解封。"
        actions={<Button icon={RefreshCw} disabled={busy} onClick={refresh}>刷新</Button>} />
      {!status && busy && <Loading text="正在读取防护状态…" />}
      {status && <div className="space-y-4">
        <Card title="fail2ban">
          <div className="flex flex-wrap gap-3 items-center text-sm">
            <Badge tone={status.active ? 'success' : 'warning'}>{status.active ? '运行中' : status.installed ? '状态不可用' : '未安装'}</Badge>
            <span>{status.jails.length} 个 jail</span>
            <span>面板防护：{status.managed ? `TCP ${status.policy.port}` : '未托管'}</span>
          </div>
          {!status.installed && <p className="mt-3 text-sm text-fg-2">可在服务器上运行 <code>sudo apt install fail2ban python3-systemd</code>，确认系统配置并启动 fail2ban 后刷新。面板不会自动启用 SSH 防护。</p>}
          {status.error && <Alert tone="warning" title="部分防护状态不可用">{status.error}</Alert>}
        </Card>
        {status.active && policy && <Card title="面板专属 jail · mo-server-panel">
          <div className="space-y-4">
            <Switch checked={policy.enabled} onChange={enabled => setPolicy({...policy, enabled})} label="监控面板登录失败" description="使用 systemd 日志和当前面板端口，不修改其他 jail。通过本机隧道连接时不会封禁回环地址。" />
            <div className="grid gap-4 sm:grid-cols-3">
              <Field label="统计窗口（秒）"><Input type="number" value={policy.find} onChange={event => setPolicy({...policy, find: Number(event.target.value)})} /></Field>
              <Field label="失败次数"><Input type="number" value={policy.retry} onChange={event => setPolicy({...policy, retry: Number(event.target.value)})} /></Field>
              <Field label="封禁时长（秒）"><Input type="number" value={policy.ban} onChange={event => setPolicy({...policy, ban: Number(event.target.value)})} /></Field>
            </div>
            <Field label="此 jail 的白名单（IP 或 CIDR，空格分隔）"><Input value={policy.ignore} onChange={event => setPolicy({...policy, ignore: event.target.value})} /></Field>
            <Button variant="primary" icon={Save} disabled={busy} onClick={() => apply('应用面板防护策略？', '仅写入面板专属 filter 和 jail，校验后重载该 jail。请先确认管理地址已加入白名单。', () => api.saveJail(policy))}>保存并应用</Button>
          </div>
        </Card>}
        <Card title="封禁记录" noPadding>
          {!bans.length && !status.jailItems.length ? <EmptyState icon={Shield} title="暂无防护记录" description="面板限流及系统 jail 记录将在此显示。" /> : <Table>
            <THead><tr><Th>来源</Th><Th>地址</Th><Th>操作</Th></tr></THead>
            <TBody>
              {bans.map(ban => <Tr key={ban.id}><Td>面板限流</Td><Td>{ban.target || ban.ip}</Td><Td>
                {ban.id && <Button icon={Unlock} size="sm" disabled={busy} onClick={() => apply('解除面板限流？', `${ban.target || ban.ip} · 不影响 fail2ban。`, () => api.deleteBanById(ban.id!))}>解封</Button>}
              </Td></Tr>)}
              {status.jailItems.map(jail => (jail.bannedIps.length ? jail.bannedIps : ['']).map(ip => (
                <Tr key={`${jail.name}:${ip}`}><Td>{jail.name}</Td><Td className="font-mono">{ip || '无封禁'}</Td><Td>
                  {status.managed && jail.name === 'mo-server-panel' ? ip && <Button icon={Unlock} size="sm" disabled={busy}
                    onClick={() => apply('解除 fail2ban 封禁？', `${ip} · 仅作用于 ${jail.name}。`, () => api.unbanFail2BanIP(jail.name, ip))}>解封</Button> : '系统托管 · 只读'}
                </Td></Tr>
              )))}
            </TBody>
          </Table>}
        </Card>
      </div>}
    </div>
  );
};

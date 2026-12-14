import React, { useEffect, useState } from 'react';
import {
  Edit2,
  Plus,
  Radio,
  RefreshCw,
  Search,
  Shield,
  ShieldCheck,
  Trash2,
} from 'lucide-react';
import { FirewallRule, ListeningPort, SystemFirewallRule } from '../api/client';
import { useNode } from '../contexts/NodeContext';
import {
  AdminBanner,
  Badge,
  Button,
  Card,
  cn,
  EmptyState,
  Field,
  IconButton,
  Input,
  Loading,
  Modal,
  ModalFooter,
  PageHeader,
  Select,
  StatusBadge,
  Switch,
  Table,
  Tabs,
  TBody,
  Td,
  Th,
  THead,
  Tr,
  useConfirm,
  useToast,
} from '../components/UI';

const emptyForm = {
  name: '',
  protocol: 'TCP',
  port: '',
  action: 'Allow',
  remoteAddress: 'Any',
  enabled: true,
  remark: '',
};

type Rule = typeof emptyForm & { id: string; family?: string; group?: string };

function matchesPort(r: Rule, p: Pick<ListeningPort, 'protocol' | 'port'>) {
  if (r.protocol !== 'Any' && r.protocol !== p.protocol) return false;
  return r.port.split(',').some(part => {
    const [low, high = low] = part.split('-').map(Number);
    return p.port >= low && p.port <= high;
  });
}

function Usage({ ports, rule }: { ports: ListeningPort[] | null; rule: Rule }) {
  if (!ports) return <Badge tone="neutral">未知</Badge>;
  const used = ports.filter(p => matchesPort(rule, p));
  if (!used.length) return <Badge tone="neutral">未使用</Badge>;
  const names = [...new Set(used.filter(p => p.pid > 0).map(p => p.processName).filter(Boolean))];
  const detail = used.map(p => [p.protocol, p.port, p.processName, p.pid > 0 ? 'PID ' + p.pid : ''].join(' ')).join('\n');
  return <span title={detail} className="whitespace-nowrap">
    <Badge tone="success">已使用{names.length > 0 && `（${names[0]}${names.length > 1 ? ' +' + (names.length - 1) : ''}）`}</Badge>
  </span>;
}

export const FirewallPage: React.FC = () => {
  const { api, isRemote, managedOnly, capabilities } = useNode();
  const { showToast } = useToast();
  const confirmDialog = useConfirm();
  const [subTab, setSubTab] = useState('rules');
  const [isAdmin, setIsAdmin] = useState(true);
  const [managed, setManaged] = useState<FirewallRule[]>([]);
  const [ports, setPorts] = useState<ListeningPort[] | null>(null);
  const [panelPort, setPanelPort] = useState<number>();
  const [sysRules, setSysRules] = useState<SystemFirewallRule[]>([]);
  const [sysSearch, setSysSearch] = useState('');
  const [search, setSearch] = useState('');
  const [loading, setLoading] = useState(true);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<Rule | null>(null);
  const [form, setForm] = useState({ ...emptyForm });
  const [submitting, setSubmitting] = useState(false);
  const linux = capabilities?.os === 'linux';
  const ipBlock = linux && form.protocol === 'IP';
  const ipTab = subTab === 'ip';
  const backendLabel = linux ? capabilities.firewallBackend || 'Linux' : 'Windows Defender';
  const rules: Rule[] = [...managed];
  for (const r of sysRules) {
    if (linux && r.editId) rules.push({
      id: r.editId, family: r.family, group: r.group || '', name: '', remark: r.remark || '',
      protocol: r.protocol, port: r.localPort, remoteAddress: r.remoteAddress,
      action: r.action, enabled: r.enabled,
    });
  }
  const portCount = rules.filter(r => r.protocol !== 'IP').length;
  const query = search.trim().toLowerCase();
  const visible = rules.filter(r => (r.protocol === 'IP') === ipTab && (!query ||
    [r.name, r.remark, r.protocol, r.port, r.remoteAddress, r.family, r.group].join(' ').toLowerCase().includes(query)));
  const other = sysRules.filter(r => !r.managed && !r.editId);

  const refresh = async () => {
    setLoading(true);
    const [list, sockets, system, settings] = await Promise.allSettled([
      api.listFirewallRules(), api.listListeningPorts(),
      linux || subTab === 'system' ? api.listSystemFirewallRules() : Promise.resolve({ items: [] }),
      isRemote && !managedOnly ? api.getSettings() : null,
    ]);
    if (settings.status === 'fulfilled') setPanelPort(settings.value?.port);
    else showToast('error', settings.reason.message);
    if (list.status === 'fulfilled') {
      setManaged(list.value.items || []);
      setIsAdmin(list.value.isAdmin);
    } else showToast('error', list.reason.message);
    setPorts(sockets.status === 'fulfilled' ? sockets.value.items || [] : null);
    if (sockets.status === 'rejected') showToast('error', sockets.reason.message);
    setSysRules(system.status === 'fulfilled' ? system.value.items || [] : []);
    if (system.status === 'rejected') showToast('error', system.reason.message);
    setLoading(false);
  };

  useEffect(() => { void refresh(); }, [api, linux, managedOnly, subTab === 'system']);

  const openCreate = (prefill?: Partial<typeof emptyForm>) => {
    setEditing(null);
    setForm({ ...emptyForm, ...(ipTab ? {protocol:'IP', port:'*', action:'Block', remoteAddress:''} : {}), ...prefill });
    setModalOpen(true);
  };

  const openEdit = (r: Rule) => {
    setEditing(r);
    setForm({
      name: r.name, protocol: r.protocol, port: r.port, action: r.action,
      remoteAddress: r.remoteAddress || 'Any', enabled: r.enabled, remark: r.remark || '',
    });
    setModalOpen(true);
  };

  const affectsAccess = (r: Rule) => {
    const currentPort = isRemote ? panelPort : Number(window.location.port || (location.protocol === 'https:' ? 443 : 80));
    const management = managedOnly ? /^sshd/i : /^(sshd|mo-server-panel)/i;
    return matchesPort(r, { protocol: 'TCP', port: 22 }) ||
      (!managedOnly && !!currentPort && matchesPort(r, { protocol: 'TCP', port: currentPort })) ||
      !!ports?.some(p => p.protocol === 'TCP' && management.test(p.processName) && matchesPort(r, p));
  };

  const save = async (rule: Rule | null, data: typeof emptyForm, toggle = false) => {
    const next = { ...data, id: rule?.id || '' };
    if (linux && ((next.action === 'Block' && next.enabled && affectsAccess(next)) ||
        (rule?.enabled && rule.action === 'Allow' && affectsAccess(rule) &&
         (!next.enabled || next.action !== 'Allow' || rule.port !== next.port || rule.protocol !== next.protocol ||
          rule.remoteAddress !== next.remoteAddress)))) {
      const description = managedOnly ? '可能中断 SSH 连接，继续吗？' : '可能中断 SSH 或面板连接，继续吗？';
      if (!await confirmDialog({ title: '修改管理端口', description, danger: true })) return;
    }
    setSubmitting(true);
    try {
      if (rule?.family) await api.changeSystemRule(rule.id, data);
      else if (!rule) await api.createFirewallRule(data);
      else if (toggle) await api.toggleFirewallRule(rule.id, data.enabled);
      else await api.updateFirewallRule(rule.id, data);
      showToast('success', '已保存');
      setModalOpen(false);
      await refresh();
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleDelete = async (r: Rule) => {
    let target = r.protocol === 'IP' ? r.remoteAddress : `${r.protocol} ${r.port} · ${r.remoteAddress === 'Any' ? '所有 IP' : r.remoteAddress}`;
    if (r.action === 'Allow' && r.enabled && affectsAccess(r)) target += '，可能中断管理连接。';
    if (!await confirmDialog({title: '删除规则', description: target, confirmText: '删除', danger: true})) return;
    setSubmitting(true);
    try {
      if (r.family) await api.changeSystemRule(r.id);
      else await api.deleteFirewallRule(r.id);
      showToast('success', '已删除');
      await refresh();
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSubmitting(false);
    }
  };

  const filteredSys = sysRules.filter((r) => {
    if (!sysSearch.trim()) return true;
    const q = sysSearch.toLowerCase();
    return (
      r.displayName.toLowerCase().includes(q) ||
      r.localPort.toLowerCase().includes(q) ||
      r.protocol.toLowerCase().includes(q) ||
      r.group.toLowerCase().includes(q)
    );
  });

  const addLabel = ipTab ? '封禁 IP' : '添加端口规则';
  return (
    <div>
      <PageHeader title="端口通行" extra={<Badge tone="neutral">{backendLabel}</Badge>}
        actions={<>
          <Button disabled={loading || submitting} onClick={refresh}>
            <RefreshCw className={cn('w-3.5 h-3.5', loading && 'animate-spin')} /> 刷新
          </Button>
          <Button variant="primary" icon={Plus} onClick={() => openCreate()}>{addLabel}</Button>
        </>}
      />
      <div className="space-y-4">
        {!linux && <AdminBanner isAdmin={isAdmin} />}
        <Tabs value={subTab} onChange={tab => {setSubTab(tab); setSearch('');}} items={[
          { key: 'rules', label: '端口规则', icon: Shield, count: portCount },
          ...(linux ? [{key: 'ip', label: 'IP 规则', icon: ShieldCheck, count: rules.length - portCount}] : []),
          { key: 'ports', label: '监听端口', icon: Radio },
          ...(!linux ? [{key:'system', label:'系统入站规则', icon: ShieldCheck}] : []),
        ]} />
        {(subTab === 'rules' || ipTab) && <>
          <Card noPadding>
            {(rules.length > 0 || query) && <div className="p-4 max-w-sm">
              <Input icon={Search} value={search} onChange={e => setSearch(e.target.value)}
                placeholder={ipTab ? '搜索 IP、描述' : '搜索端口、协议、IP、描述'} />
            </div>}
            {loading && !visible.length ? <Loading /> : !visible.length ? (
              <EmptyState icon={Shield} title={query ? '没有匹配的规则' : ipTab ? '暂无 IP 规则' : '暂无端口规则'}
                action={!query && <Button variant="primary" icon={Plus} onClick={() => openCreate()}>{addLabel}</Button>} />
            ) : (
              <Table>
                <THead>
                  <tr>
                    {!ipTab && <><Th>协议</Th><Th>端口</Th><Th>状态</Th></>}
                    <Th>策略</Th><Th>来源 IP</Th><Th>描述</Th><Th>启用</Th><Th align="right">操作</Th>
                  </tr>
                </THead>
                <TBody>
                  {visible.map(r => (
                    <Tr key={r.id}>
                      {!ipTab && <>
                        <Td>{r.protocol === 'Any' ? 'TCP + UDP' : r.protocol}</Td>
                        <Td className="font-mono tabular-nums">{r.port}</Td>
                        <Td><Usage ports={ports} rule={r} /></Td>
                      </>}
                      <Td><Badge tone={r.action === 'Allow' ? 'success' : 'danger'}>{r.action === 'Allow' ? '允许' : '拒绝'}</Badge></Td>
                      <Td className="font-mono text-[12.5px]">{!r.remoteAddress || r.remoteAddress === 'Any' ? '所有 IP' : r.remoteAddress}
                        {r.family && <span className="ml-2 text-fg-3 text-xs">{r.family}</span>}
                      </Td>
                      <Td className="max-w-[260px]">
                        <div className="flex items-center gap-1.5 min-w-0">
                          {r.group && <Badge tone="neutral" className="shrink-0 font-mono text-[11px]">{r.group}</Badge>}
                          <div className="truncate" title={r.name || r.remark}>{r.name || r.remark || (r.group ? '' : '—')}</div>
                        </div>
                        {r.remark && r.name && r.remark !== r.name && <div className="truncate text-xs text-fg-2" title={r.remark}>{r.remark}</div>}
                      </Td>
                      <Td><Switch checked={r.enabled} disabled={submitting || loading} onChange={enabled => save(r, {...r, enabled}, true)} /></Td>
                      <Td align="right">
                        <div className="flex justify-end gap-1">
                          <IconButton icon={Edit2} title="编辑" size="sm" disabled={submitting || loading} onClick={() => openEdit(r)} />
                          <IconButton icon={Trash2} title="删除" tone="danger" size="sm" disabled={submitting || loading} onClick={() => handleDelete(r)} />
                        </div>
                      </Td>
                    </Tr>
                  ))}
                </TBody>
              </Table>
            )}
          </Card>
          {linux && !ipTab && other.length > 0 && <details className="border border-line rounded-xl bg-surface">
            <summary className="cursor-pointer px-5 py-3 text-sm text-fg-2">其他系统规则（{other.length}）</summary>
            <div className="overflow-auto max-h-72 border-t border-line">
              {other.map((r,i) => <pre className="px-5 py-2 font-mono text-xs" key={i}>{r.family} {r.displayName}</pre>)}
            </div>
          </details>}
        </>}

        {/* Tab 2: Listening Ports */}
        {subTab === 'ports' && (
          <Card noPadding>
            {loading && !ports ? (
              <Loading text="正在扫描监听端口..." />
            ) : !ports ? <EmptyState icon={Radio} title="监听状态未知" /> : ports.length === 0 ? (
              <EmptyState
                icon={Radio}
                title="暂未检测到监听端口"
              />
            ) : (
              <Table>
                <THead>
                  <tr>
                    <Th>协议</Th>
                    <Th>监听地址</Th>
                    <Th>端口</Th>
                    <Th>进程</Th>
                    <Th>PID</Th>
                    <Th>放行规则</Th>
                    <Th align="right">快捷操作</Th>
                  </tr>
                </THead>
                <TBody>
                  {ports.map((p, idx) => {
                    const allowed = p.managedAllow || rules.some(r => r.enabled && r.action === 'Allow' && matchesPort(r, p));
                    return (
                    <Tr key={`${p.protocol}-${p.localAddr}-${p.port}-${idx}`}>
                      <Td>
                        <Badge tone="neutral">{p.protocol}</Badge>
                      </Td>
                      <Td className="font-mono text-[12.5px] text-fg-2">{p.localAddr}</Td>
                      <Td className="font-mono text-[12.5px] font-semibold tabular-nums">
                        {p.port}
                      </Td>
                      <Td>
                        <div className="font-medium text-fg">{p.processName}</div>
                        {p.processPath && (
                          <div
                            className="text-xs text-fg-3 truncate max-w-xs mt-0.5"
                            title={p.processPath}
                          >
                            {p.processPath}
                          </div>
                        )}
                      </Td>
                      <Td className="font-mono text-[12.5px] text-fg-2 tabular-nums">{p.pid}</Td>
                      <Td>
                        {allowed ? (
                          <StatusBadge active={true} activeText="已放行" />
                        ) : (
                          <span className="text-xs text-fg-3">—</span>
                        )}
                      </Td>
                      <Td align="right" className="whitespace-nowrap">
                        {!allowed && (
                          <Button
                            size="sm"
                            variant="secondary"
                            icon={ShieldCheck}
                            onClick={() =>
                              openCreate({
                                name: `${p.processName.replace('.exe', '')}-${p.port}`,
                                protocol: p.protocol,
                                port: String(p.port),
                                action: 'Allow',
                                remark: `快速放行进程 ${p.processName} (PID ${p.pid})`,
                              })
                            }
                          >
                            一键放行
                          </Button>
                        )}
                      </Td>
                    </Tr>
                  );})}
                </TBody>
              </Table>
            )}
          </Card>
        )}

        {/* Tab 3: System Inbound Rules */}
        {subTab === 'system' && (
          <div className="space-y-4">
            <div className="max-w-sm">
              <Input
                icon={Search}
                value={sysSearch}
                onChange={(e) => setSysSearch(e.target.value)}
                placeholder="搜索规则名、端口、协议或分组..."
              />
            </div>

            <Card noPadding>
              {loading ? (
                <Loading text={`正在读取${backendLabel}规则...`} />
              ) : filteredSys.length === 0 ? (
                <EmptyState
                  icon={ShieldCheck}
                  title="没有匹配的系统规则"
                  description="尝试调整搜索关键词。"
                />
              ) : (
                <Table maxHeight="600px">
                  <THead>
                    <tr>
                      <Th>显示名称</Th>
                      <Th>协议</Th>
                      <Th>本地端口</Th>
                      <Th>策略</Th>
                      <Th>状态</Th>
                      <Th>配置集</Th>
                    </tr>
                  </THead>
                  <TBody>
                    {filteredSys.slice(0, 300).map((r,index) => (
                      <Tr key={`${r.name}-${index}`}>
                        <Td>
                          <div className="flex items-center gap-2">
                            <span className="text-fg">{r.displayName || r.name}</span>
                            {r.managed && <Badge tone="brand">面板管理</Badge>}
                          </div>
                        </Td>
                        <Td>
                          <Badge tone="neutral">{r.protocol}</Badge>
                        </Td>
                        <Td className="font-mono text-[12.5px] text-fg">{r.localPort}</Td>
                        <Td>
                          {r.action === 'Allow' ? (
                            <Badge tone="success">{r.action}</Badge>
                          ) : (
                            <Badge tone="danger">{r.action}</Badge>
                          )}
                        </Td>
                        <Td>
                          <StatusBadge
                            active={r.enabled}
                            activeText="启用"
                            inactiveText="禁用"
                          />
                        </Td>
                        <Td className="text-xs text-fg-2">{r.profile}</Td>
                      </Tr>
                    ))}
                  </TBody>
                </Table>
              )}
            </Card>
          </div>
        )}
      </div>

      {/* Create / Edit Modal */}
      <Modal
        open={modalOpen}
        title={ipBlock ? editing ? '编辑 IP 规则' : '封禁 IP' : editing ? '编辑端口规则' : '添加端口通行规则'}
        onClose={() => setModalOpen(false)}
      >
        <form onSubmit={e => { e.preventDefault(); void save(editing, form); }} className="space-y-4">
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {!editing?.family && <Field label="规则名称" className="md:col-span-2">
              <Input
                value={form.name}
                onChange={(e) => setForm({ ...form, name: e.target.value })}
                placeholder="例如：放行 Web HTTPS"
              />
            </Field>}

            {!ipBlock && <><Field label="协议">
              <Select
                value={form.protocol}
                onChange={(e) => setForm({ ...form, protocol: e.target.value })}
              >
                <option value="TCP">TCP</option>
                <option value="UDP">UDP</option>
                {!editing?.family && !['ufw','firewalld'].includes(backendLabel) && <option value="Any">TCP + UDP</option>}
              </Select>
            </Field>

            <Field label="策略">
              <Select
                value={form.action}
                onChange={(e) => setForm({ ...form, action: e.target.value })}
              >
                <option value="Allow">允许</option>
                <option value="Block">拒绝</option>
              </Select>
            </Field>

            <Field label="端口 / 端口段" required className="md:col-span-2">
              <Input
                mono
                required
                value={form.port}
                onChange={(e) => setForm({ ...form, port: e.target.value })}
                placeholder={editing?.family || ['ufw','firewalld'].includes(backendLabel) ? '80 或 8000-8010' : '80,443 或 8000-8010'}
              />
            </Field></>}

            <Field
              label={ipBlock ? 'IP / CIDR' : '来源 IP / CIDR（留空或 Any 表示全部）'}
              className="md:col-span-2"
            >
              <Input
                mono
                value={form.remoteAddress}
                required={ipBlock}
                onChange={(e) => setForm({ ...form, remoteAddress: e.target.value })}
                placeholder={editing?.family === 'IPv6' ? '2001:db8::/64' : '192.0.2.10 或 192.0.2.0/24'}
              />
            </Field>

            <Field label={editing?.family ? '描述' : '备注'} className="md:col-span-2">
              <Input
                value={form.remark}
                onChange={(e) => setForm({ ...form, remark: e.target.value })}
                placeholder="选填"
              />
            </Field>
          </div>

          <Switch
            checked={form.enabled}
            onChange={(v) => setForm({ ...form, enabled: v })}
            label="启用规则"
          />

          <ModalFooter>
            <Button variant="secondary" onClick={() => setModalOpen(false)}>
              取消
            </Button>
            <Button type="submit" variant="primary" loading={submitting}>
              {submitting ? '正在应用...' : '保存并应用'}
            </Button>
          </ModalFooter>
        </form>
      </Modal>
    </div>
  );
};

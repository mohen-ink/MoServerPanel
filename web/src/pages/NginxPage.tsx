import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Check,
  CheckCircle2,
  ChevronDown,
  Code2,
  Download,
  Edit2,
  FileText,
  Globe,
  KeyRound,
  Lock,
  Play,
  Plus,
  RefreshCw,
  RotateCw,
  Shield,
  ShieldAlert,
  ShieldCheck,
  ShieldPlus,
  Sparkles,
  Square,
  Trash2,
} from 'lucide-react';
import {
  Certificate,
  DNSAccount,
  FirewallRule,
  formatDate,
  NginxStatus,
  ProxySite,
} from '../api/client';
import { useNode } from '../contexts/NodeContext';
import {
  Alert,
  Badge,
  Button,
  Card,
  cn,
  CodeBlock,
  EmptyState,
  Field,
  IconButton,
  Input,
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
  Textarea,
  Th,
  THead,
  Tr,
  useConfirm,
  useToast,
} from '../components/UI';
import {
  buildCertDomainOptions,
  certDaysLeft,
  evaluateCertCoverage,
  findBestMatchingCert,
  isCertExpired,
  isCertExpiringSoon,
  isPortCoveredByFirewallRules,
  normalizeDomain,
  parseDomainsText,
} from '../utils/certMatch';

const PROVIDER_LABELS: Record<string, string> = {
  cloudflare: 'Cloudflare',
  alidns: '阿里云 DNS',
};

const providerLabel = (provider?: string) =>
  (provider && PROVIDER_LABELS[provider.toLowerCase()]) || provider || '-';

const defaultSiteForm = {
  type: 'proxy' as 'proxy' | 'static',
  rootDir: '',
  indexFilesText: 'index.html index.htm',
  spaFallback: false,
  name: '',
  enabled: true,
  domainsText: '',
  listenPort: 80,
  upstream: 'http://127.0.0.1:3000',
  ssl: false,
  certId: '',
  forceHttps: false,
  webSocket: true,
  realIpHeaders: true,
  clientMaxBodySize: '50m',
  customConfig: '',
  autoAllowFirewall: true,
};

interface QuickAcmeForm {
  name: string;
  domainsText: string;
  email: string;
  challengeMode: 'dns' | 'http01';
  dnsAccountId: string;
  autoRenew: boolean;
  staging: boolean;
}

const defaultQuickAcmeForm: QuickAcmeForm = {
  name: '',
  domainsText: '',
  email: '',
  challengeMode: 'dns',
  dnsAccountId: '',
  autoRenew: true,
  staging: false,
};

function splitLastDomainSegment(text: string): { prefix: string; currentToken: string } {
  const match = text.match(/^(.*[\s,])([^\s,]*)$/);
  if (!match) {
    return { prefix: '', currentToken: text.trim() };
  }
  return { prefix: match[1], currentToken: match[2].trim() };
}

export const NginxPage: React.FC<{ linux: boolean; firewall: boolean }> = ({ linux, firewall }) => {
  const { api, capabilities } = useNode();
  const supportsStatic = capabilities?.features.nginxStatic !== false;
  const { showToast } = useToast();
  const confirmDialog = useConfirm();
  const [status, setStatus] = useState<NginxStatus | null>(null);
  const [sites, setSites] = useState<ProxySite[]>([]);
  const [certs, setCerts] = useState<Certificate[]>([]);
  const [dnsAccounts, setDnsAccounts] = useState<DNSAccount[]>([]);
  const [fwRules, setFwRules] = useState<FirewallRule[]>([]);
  const [isAdmin, setIsAdmin] = useState(true);
  const [busyAction, setBusyAction] = useState(false);
  const [allowingSiteId, setAllowingSiteId] = useState<string | null>(null);

  const [modalOpen, setModalOpen] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [form, setForm] = useState({ ...defaultSiteForm });
  const isStatic = supportsStatic && form.type === 'static';
  const [saving, setSaving] = useState(false);
  const [userDisabledSsl, setUserDisabledSsl] = useState(false);

  // Domain selector combobox state
  const [domainDropdownOpen, setDomainDropdownOpen] = useState(false);
  const [showAllCertDomains, setShowAllCertDomains] = useState(false);
  const domainComboRef = useRef<HTMLDivElement>(null);
  const domainInputRef = useRef<HTMLInputElement>(null);

  // Inline Quick ACME Certificate Modal state (returns seamlessly to site modal)
  const [quickAcmeOpen, setQuickAcmeOpen] = useState(false);
  const [quickAcmeForm, setQuickAcmeForm] = useState<QuickAcmeForm>({ ...defaultQuickAcmeForm });
  const [issuingCert, setIssuingCert] = useState(false);
  const [allowingPort80, setAllowingPort80] = useState(false);

  const [previewConf, setPreviewConf] = useState<string | null>(null);
  const [logsModal, setLogsModal] = useState(false);
  const [logType, setLogType] = useState<'access' | 'error'>('error');
  const [logContent, setLogContent] = useState('');

  const load = async () => {
    try {
      const [sRes, cRes, dRes, fwRes] = await Promise.all([
        api.listNginxSites(),
        api.listCerts(),
        api.listDNSAccounts(),
        firewall ? api.listFirewallRules() : { items: [], isAdmin: false },
      ]);
      setSites(sRes.items || []);
      setStatus(sRes.status);
      setCerts(cRes.items || []);
      setDnsAccounts(dRes.items || []);
      setFwRules(fwRes.items || []);
      setIsAdmin(firewall && fwRes.isAdmin);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  useEffect(() => {
    load();
  }, []);

  // Close domain dropdown when clicking outside
  useEffect(() => {
    if (!domainDropdownOpen) return;
    const handleOutside = (e: MouseEvent) => {
      if (domainComboRef.current && !domainComboRef.current.contains(e.target as Node)) {
        setDomainDropdownOpen(false);
      }
    };
    document.addEventListener('mousedown', handleOutside);
    return () => document.removeEventListener('mousedown', handleOutside);
  }, [domainDropdownOpen]);

  const certDomainOptions = useMemo(() => buildCertDomainOptions(certs), [certs]);
  const siteDomains = useMemo(() => parseDomainsText(form.domainsText), [form.domainsText]);

  const bestMatchCert = useMemo(
    () => findBestMatchingCert(certs, siteDomains),
    [certs, siteDomains]
  );

  const selectedCert = useMemo(
    () => certs.find((c) => c.id === form.certId) || null,
    [certs, form.certId]
  );

  const selectedCertCoverage = useMemo(() => {
    if (!selectedCert || siteDomains.length === 0) return null;
    return evaluateCertCoverage(selectedCert, siteDomains);
  }, [selectedCert, siteDomains]);

  const sortedCertOptions = useMemo(() => {
    return certs
      .map((cert) => ({
        cert,
        coverage: evaluateCertCoverage(cert, siteDomains),
        expired: isCertExpired(cert),
        daysLeft: certDaysLeft(cert),
      }))
      .sort((a, b) => {
        const score = (x: {
          coverage: { fullMatch: boolean; partialMatch: boolean };
          expired: boolean;
        }) => {
          if (x.coverage.fullMatch && !x.expired) return 0;
          if (x.coverage.partialMatch && !x.expired) return 1;
          if (!x.expired) return 2;
          if (x.coverage.fullMatch) return 3;
          return 4;
        };
        const diff = score(a) - score(b);
        if (diff !== 0) return diff;
        return b.daysLeft - a.daysLeft;
      });
  }, [certs, siteDomains]);

  // Domain dropdown suggestions: wildcard prefix expansion + existing cert domains
  const { currentToken } = useMemo(
    () => splitLastDomainSegment(form.domainsText),
    [form.domainsText]
  );

  const wildcardCompletions = useMemo(() => {
    const tok = normalizeDomain(currentToken);
    if (showAllCertDomains || !tok || tok.includes('.') || tok.includes('*')) return [];
    if (!/^[a-z0-9-]+$/i.test(tok)) return [];
    const seen = new Set<string>();
    const results: Array<{
      domain: string;
      wildcardPattern: string;
      certId: string;
      certName: string;
      daysLeft: number;
    }> = [];
    for (const opt of certDomainOptions) {
      if (!opt.isWildcard || !opt.wildcardBase || opt.expired) continue;
      const candidate = `${tok}.${opt.wildcardBase}`;
      if (seen.has(candidate)) continue;
      seen.add(candidate);
      results.push({
        domain: candidate,
        wildcardPattern: opt.domain,
        certId: opt.certId,
        certName: opt.certName,
        daysLeft: opt.daysLeft,
      });
    }
    return results;
  }, [currentToken, showAllCertDomains, certDomainOptions]);

  const filteredCertDomainOptions = useMemo(() => {
    if (showAllCertDomains || !currentToken) return certDomainOptions;
    const q = normalizeDomain(currentToken);
    return certDomainOptions.filter(
      (opt) => opt.domain.includes(q) || opt.certName.toLowerCase().includes(q)
    );
  }, [certDomainOptions, currentToken, showAllCertDomains]);

  // Firewall ports required for current form
  const formRequiredPorts = useMemo(() => {
    const p = Number(form.listenPort);
    const ports: number[] = [];
    if (Number.isInteger(p) && p >= 1 && p <= 65535) {
      ports.push(p);
    }
    if (form.ssl && form.forceHttps && p === 443) {
      ports.push(80);
    }
    return ports;
  }, [form.listenPort, form.ssl, form.forceHttps]);

  const formMissingPorts = useMemo(
    () => formRequiredPorts.filter((p) => !isPortCoveredByFirewallRules(fwRules, p)),
    [formRequiredPorts, fwRules]
  );

  const port80Allowed = useMemo(() => isPortCoveredByFirewallRules(fwRules, 80), [fwRules]);

  const runAction = async (label: string, fn: () => Promise<any>) => {
    setBusyAction(true);
    try {
      const res = await fn();
      if (label === '校验配置') {
        showToast('success', res.output || 'Nginx 配置语法校验通过');
      } else {
        showToast('success', `Nginx ${label}成功`);
        setStatus(res);
      }
      load();
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setBusyAction(false);
    }
  };

  const openCreate = () => {
    setEditingId(null);
    setUserDisabledSsl(false);
    setDomainDropdownOpen(false);
    setShowAllCertDomains(false);
    setForm({
      ...defaultSiteForm,
      autoAllowFirewall: isAdmin && firewall,
    });
    setModalOpen(true);
  };

  const openEdit = (s: ProxySite) => {
    setEditingId(s.id);
    setUserDisabledSsl(!s.ssl);
    setDomainDropdownOpen(false);
    setShowAllCertDomains(false);
    setForm({
      name: s.name,
      enabled: s.enabled,
      domainsText: (s.domains || []).join(', '),
      listenPort: s.listenPort || (s.ssl ? 443 : 80),
      type: s.type || 'proxy',
      rootDir: s.rootDir || '',
      indexFilesText: s.indexFiles?.join(' ') || defaultSiteForm.indexFilesText,
      spaFallback: !!s.spaFallback,
      upstream: s.upstream || defaultSiteForm.upstream,
      ssl: s.ssl,
      certId: s.certId || '',
      forceHttps: s.forceHttps,
      webSocket: s.webSocket,
      realIpHeaders: s.realIpHeaders,
      clientMaxBodySize: s.clientMaxBodySize || '50m',
      customConfig: s.customConfig || '',
      autoAllowFirewall: isAdmin && firewall,
    });
    setModalOpen(true);
  };

  const handleDomainsInputChange = (nextText: string) => {
    const nextDomains = parseDomainsText(nextText);
    const nextBest = findBestMatchingCert(certs, nextDomains);
    setShowAllCertDomains(false);

    if (certDomainOptions.length > 0) {
      const { currentToken: nextTok } = splitLastDomainSegment(nextText);
      const normTok = normalizeDomain(nextTok);
      const hasWildcardSuggestion =
        Boolean(normTok) &&
        !normTok.includes('.') &&
        !normTok.includes('*') &&
        /^[a-z0-9-]+$/i.test(normTok) &&
        certDomainOptions.some((o) => o.isWildcard && !o.expired);
      const hasDirectMatch =
        !normTok ||
        certDomainOptions.some(
          (o) => o.domain.includes(normTok) || o.certName.toLowerCase().includes(normTok)
        );
      setDomainDropdownOpen(hasWildcardSuggestion || hasDirectMatch);
    }

    setForm((prev) => {
      let nextCertId = prev.certId;
      if (prev.ssl && nextBest && !isCertExpired(nextBest)) {
        const curCert = certs.find((c) => c.id === prev.certId);
        const curCoversAll =
          curCert &&
          !isCertExpired(curCert) &&
          evaluateCertCoverage(curCert, nextDomains).fullMatch;
        if (!curCoversAll) {
          nextCertId = nextBest.id;
        }
      }
      return {
        ...prev,
        domainsText: nextText,
        certId: nextCertId,
      };
    });
  };

  const handlePickCertDomain = (
    pickedDomain: string,
    pickedCertId: string,
    selectWildcardStar = false
  ) => {
    const existingList = parseDomainsText(form.domainsText);
    const normalizedPicked = normalizeDomain(pickedDomain);
    const { prefix, currentToken: token } = splitLastDomainSegment(form.domainsText);

    let nextText = form.domainsText;
    let insertedStart = 0;

    if (existingList.includes(normalizedPicked)) {
      // Already in list; keep text as-is and just link cert
      nextText = form.domainsText;
      insertedStart = form.domainsText.toLowerCase().indexOf(normalizedPicked);
    } else if (!form.domainsText.trim()) {
      nextText = normalizedPicked;
      insertedStart = 0;
    } else if (showAllCertDomains && token && token.includes('.')) {
      const base = form.domainsText.replace(/[,\s]+$/, '');
      nextText = `${base}, ${normalizedPicked}`;
      insertedStart = base.length + 2;
    } else if (prefix) {
      const cleanPrefix = prefix.replace(/\s*$/, ' ');
      nextText = `${cleanPrefix}${normalizedPicked}`;
      insertedStart = cleanPrefix.length;
    } else {
      nextText = normalizedPicked;
      insertedStart = 0;
    }

    const nextDomains = parseDomainsText(nextText);
    const bestForAll = findBestMatchingCert(certs, nextDomains);
    const targetCertId =
      bestForAll && !isCertExpired(bestForAll) ? bestForAll.id : pickedCertId;

    setDomainDropdownOpen(false);
    setShowAllCertDomains(false);

    setForm((prev) => {
      const shouldEnableSsl = prev.ssl || !userDisabledSsl;
      const nextListenPort =
        shouldEnableSsl && !prev.ssl && prev.listenPort === 80 ? 443 : prev.listenPort;
      return {
        ...prev,
        domainsText: nextText,
        ssl: shouldEnableSsl,
        certId: shouldEnableSsl ? targetCertId : prev.certId,
        listenPort: nextListenPort,
      };
    });

    if (selectWildcardStar && normalizedPicked.startsWith('*.') && insertedStart >= 0) {
      requestAnimationFrame(() => {
        const el = domainInputRef.current;
        if (el) {
          el.focus();
          el.setSelectionRange(insertedStart, insertedStart + 1);
        }
      });
    } else {
      requestAnimationFrame(() => {
        domainInputRef.current?.focus();
      });
    }
  };

  const handleToggleSsl = (checked: boolean) => {
    setUserDisabledSsl(!checked);
    setForm((prev) => {
      let nextCertId = prev.certId;
      if (checked) {
        const curCert = certs.find((c) => c.id === prev.certId);
        const curValid =
          curCert &&
          (siteDomains.length === 0 || evaluateCertCoverage(curCert, siteDomains).fullMatch);
        if ((!nextCertId || !curValid) && bestMatchCert) {
          nextCertId = bestMatchCert.id;
        }
      }
      return {
        ...prev,
        ssl: checked,
        certId: nextCertId,
        listenPort:
          checked && prev.listenPort === 80
            ? 443
            : !checked && prev.listenPort === 443
              ? 80
              : prev.listenPort,
      };
    });
  };

  const handleOneClickEnableMatchedCert = (cert: Certificate) => {
    setUserDisabledSsl(false);
    setForm((prev) => ({
      ...prev,
      ssl: true,
      certId: cert.id,
      listenPort: prev.listenPort === 80 ? 443 : prev.listenPort,
    }));
  };

  const openQuickAcmeModal = () => {
    const lastEmail = certs.find((c) => c.source === 'acme' && c.acmeEmail)?.acmeEmail || '';
    const defaultDnsId = dnsAccounts[0]?.id || '';
    const prefillDomains = siteDomains.join(', ');
    setQuickAcmeForm({
      name: '',
      domainsText: prefillDomains,
      email: quickAcmeForm.email || lastEmail,
      challengeMode: defaultDnsId ? 'dns' : 'http01',
      dnsAccountId: defaultDnsId,
      autoRenew: true,
      staging: false,
    });
    setDomainDropdownOpen(false);
    setModalOpen(false);
    setQuickAcmeOpen(true);
  };

  const closeQuickAcmeModal = () => {
    setQuickAcmeOpen(false);
    setModalOpen(true);
  };

  const handleQuickAllowPort80ForAcme = async () => {
    setAllowingPort80(true);
    try {
      await api.createFirewallRule({
        name: 'Nginx-ACME-HTTP-80',
        protocol: 'TCP',
        port: '80',
        action: 'Allow',
        remoteAddress: 'Any',
        enabled: true,
        remark: '放行 80 端口用于 Let’s Encrypt HTTP-01 验证',
      });
      const fwRes = await api.listFirewallRules();
      setFwRules(fwRes.items || []);
      showToast('success', '已放行防火墙 TCP 80 端口');
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setAllowingPort80(false);
    }
  };

  const handleQuickIssueACME = async (e: React.FormEvent) => {
    e.preventDefault();
    if (quickAcmeForm.challengeMode === 'dns' && !quickAcmeForm.dnsAccountId) {
      showToast('error', '请先在「SSL 证书」页添加 DNS 账号，或切换为 HTTP-01 验证');
      return;
    }

    const reqDomains = parseDomainsText(quickAcmeForm.domainsText);
    if (reqDomains.length === 0) {
      showToast('error', '请至少填写一个有效域名');
      return;
    }

    setIssuingCert(true);
    try {
      const created = await api.issueACMECert({
        name: quickAcmeForm.name.trim(),
        domains: reqDomains,
        email: quickAcmeForm.email.trim(),
        challenge: quickAcmeForm.challengeMode === 'http01' ? 'http01' : 'dns',
        dnsAccountId:
          quickAcmeForm.challengeMode === 'dns' ? quickAcmeForm.dnsAccountId : undefined,
        autoRenew: quickAcmeForm.autoRenew,
        staging: quickAcmeForm.staging,
      });

      setCerts((prev) => [...prev, created]);
      setUserDisabledSsl(false);
      setForm((prev) => ({
        ...prev,
        domainsText: prev.domainsText.trim() ? prev.domainsText : (created.domains || []).join(', '),
        ssl: true,
        certId: created.id,
        listenPort: prev.listenPort === 80 ? 443 : prev.listenPort,
      }));
      showToast('success', `证书「${created.name}」申请成功，已自动关联到当前站点`);
      setQuickAcmeOpen(false);
      setModalOpen(true);
      load();
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setIssuingCert(false);
    }
  };

  const handleSaveSite = async (e: React.FormEvent) => {
    e.preventDefault();
    const shouldAutoAllow = isAdmin && form.autoAllowFirewall && formMissingPorts.length > 0;
    setSaving(true);
    const payload = {
      name: form.name.trim(),
      enabled: form.enabled,
      domains: form.domainsText
        .split(/[\s,]+/)
        .map((x) => x.trim())
        .filter(Boolean),
      listenPort: Number(form.listenPort),
      type: supportsStatic ? form.type : undefined,
      upstream: isStatic ? '' : form.upstream.trim(),
      rootDir: isStatic ? form.rootDir.trim() : undefined,
      indexFiles: isStatic ? form.indexFilesText.split(/\s+/).filter(Boolean) : undefined,
      spaFallback: isStatic ? form.spaFallback : undefined,
      ssl: form.ssl,
      certId: form.ssl ? form.certId : '',
      forceHttps: form.ssl ? form.forceHttps : false,
      webSocket: !isStatic && form.webSocket,
      realIpHeaders: !isStatic && form.realIpHeaders,
      clientMaxBodySize: form.clientMaxBodySize.trim() || '50m',
      customConfig: form.customConfig,
      autoAllowFirewall: shouldAutoAllow,
    };
    try {
      const res = editingId
        ? await api.updateNginxSite(editingId, payload)
        : await api.createNginxSite(payload);

      const baseMsg = editingId
        ? '站点已更新并完成 Nginx 校验'
        : '站点已创建并完成 Nginx 校验';

      if (res.firewall?.allowedPorts && res.firewall.allowedPorts.length > 0) {
        showToast(
          'success',
          `${baseMsg}，并已自动放行防火墙 TCP ${res.firewall.allowedPorts.join(', ')} 端口`
        );
      } else {
        showToast('success', baseMsg);
      }

      if (res.firewall?.error) {
        showToast('error', `防火墙自动放行失败：${res.firewall.error}`);
      }

      setModalOpen(false);
      load();
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setSaving(false);
    }
  };

  const handleDeleteSite = async (s: ProxySite) => {
    const ok = await confirmDialog({
      title: '删除站点',
      description: `确认删除站点「${s.name}」？此操作不可撤销。`,
      confirmText: '删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await api.deleteNginxSite(s.id);
      showToast('success', '站点已删除');
      load();
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handlePreview = async (s: ProxySite) => {
    try {
      const res = await api.previewNginxSite(s.id);
      setPreviewConf(res.config);
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const handleQuickAllowPort = async (s: ProxySite) => {
    setAllowingSiteId(s.id);
    try {
      const res = await api.allowNginxSiteFirewall(s.id);
      if (res.allowedPorts && res.allowedPorts.length > 0) {
        showToast('success', `已放行防火墙 TCP ${res.allowedPorts.join(', ')} 端口`);
      } else {
        showToast('info', `所需端口 (TCP ${(res.requiredPorts || [s.listenPort]).join(', ')}) 均已放行，无需重复创建`);
      }
      if (res.error) {
        showToast('error', `部分端口放行失败：${res.error}`);
      }
      load();
    } catch (err: any) {
      showToast('error', err.message);
    } finally {
      setAllowingSiteId(null);
    }
  };

  const openLogs = async (type: 'access' | 'error') => {
    setLogType(type);
    setLogsModal(true);
    try {
      const res = await api.nginxLogs(type, 250);
      setLogContent(res.content || '(暂无日志内容)');
    } catch (err: any) {
      setLogContent(`读取日志失败: ${err.message}`);
    }
  };

  const toggleAutoStart = async () => {
    if (!status) return;
    try {
      const res = await api.nginxSettings(!status.autoStart);
      setStatus(res);
      showToast('success', res.autoStart ? '已开启随面板自动启动 Nginx' : '已关闭自动启动 Nginx');
    } catch (err: any) {
      showToast('error', err.message);
    }
  };

  const selectedCertExpired = selectedCert ? isCertExpired(selectedCert) : false;
  const selectedCertExpiringSoon = selectedCert ? isCertExpiringSoon(selectedCert) : false;
  const selectedCertDays = selectedCert ? certDaysLeft(selectedCert) : 0;

  return (
    <div>
      <PageHeader
        title="Nginx 网站"
        description={status?.version || undefined}
        actions={
          <Button variant="primary" icon={Plus} onClick={openCreate}>
            新建站点
          </Button>
        }
      />

      <div className="space-y-4">
        {/* Nginx Service Control Bar */}
        {linux && status && !status.installed ? (
          <Card bodyClassName="flex flex-wrap items-center justify-between gap-4">
            <div className="flex items-center gap-3 text-sm font-medium">Nginx <Badge tone="neutral">未安装</Badge></div>
            <Button variant="primary" loading={busyAction} icon={Download} onClick={() => runAction('安装', api.installNginx)}>
              {busyAction ? '安装中…' : '一键安装'}
            </Button>
          </Card>
        ) : (
        <Card bodyClassName="flex flex-wrap items-center justify-between gap-4">
          <div className="flex flex-wrap items-center gap-4">
            <StatusBadge active={!!status?.running} />
            <div className="text-xs text-fg-2">
              PID:{' '}
              <span className="font-mono text-fg tabular-nums">
                {status?.running ? status.pid : '-'}
              </span>
            </div>
            <Switch
              checked={!!status?.autoStart}
              onChange={toggleAutoStart}
              label="随面板自启"
            />
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {!status?.running ? (
              <Button
                size="sm"
                variant="primary"
                icon={Play}
                disabled={busyAction}
                onClick={() => runAction('启动', api.nginxStart)}
              >
                启动
              </Button>
            ) : (
              <>
                <Button
                  size="sm"
                  variant="secondary"
                  icon={RefreshCw}
                  disabled={busyAction}
                  onClick={() => runAction('重载配置', api.nginxReload)}
                >
                  热重载
                </Button>
                <Button
                  size="sm"
                  variant="secondary"
                  icon={RotateCw}
                  disabled={busyAction}
                  onClick={() => runAction('重启', api.nginxRestart)}
                >
                  重启
                </Button>
                <Button
                  size="sm"
                  variant="danger-outline"
                  icon={Square}
                  disabled={busyAction}
                  onClick={() => runAction('停止', api.nginxStop)}
                >
                  停止
                </Button>
              </>
            )}
            <Button
              size="sm"
              variant="secondary"
              icon={CheckCircle2}
              disabled={busyAction}
              onClick={() => runAction('校验配置', api.nginxTest)}
            >
              nginx -t
            </Button>
            <Button
              size="sm"
              variant="ghost"
              icon={FileText}
              onClick={() => openLogs('error')}
            >
              日志
            </Button>
          </div>
        </Card>
        )}
        {/* Sites Table */}
        <Card noPadding>
          {sites.length === 0 ? (
            <EmptyState
              icon={Globe}
              title="暂无站点"
              action={
                <Button variant="primary" icon={Plus} onClick={openCreate}>
                  新建站点
                </Button>
              }
            />
          ) : (
            <Table>
              <THead>
                <tr>
                  <Th>站点名称</Th>
                  <Th>域名 / 监听端口</Th>
                  <Th>{supportsStatic ? '上游地址 / 根目录' : '上游地址'}</Th>
                  <Th>特性</Th>
                  <Th>状态</Th>
                  <Th align="right">操作</Th>
                </tr>
              </THead>
              <TBody>
                {sites.map((s) => {
                  const staticSite = s.type === 'static';
                  const target = staticSite ? s.rootDir : s.upstream;
                  const fwPorts =
                    s.firewallPorts && s.firewallPorts.length > 0
                      ? s.firewallPorts
                      : s.ssl && s.forceHttps && s.listenPort === 443
                        ? [s.listenPort, 80]
                        : [s.listenPort];
                  const fwMissing = s.firewallMissing || [];
                  const fwAllowed = s.firewallAllowed ?? fwMissing.length === 0;
                  return (
                    <Tr key={s.id}>
                      <Td>
                        <div className="flex items-center gap-2">
                          <span className="font-medium">{s.name}</span>
                          <Badge tone={staticSite ? 'brand' : 'neutral'}>{staticSite ? '静态' : '反代'}</Badge>
                        </div>
                      </Td>
                      <Td>
                        <div className="font-mono text-[12.5px] text-fg">
                          {s.domains && s.domains.length > 0 ? s.domains.join(', ') : '* (任意域名)'}
                        </div>
                        <div className="flex flex-wrap items-center gap-1.5 mt-1">
                          <span className="text-xs text-fg-2 font-mono">
                            :{s.listenPort}
                            {s.ssl && s.forceHttps && s.listenPort === 443 ? ' + :80' : ''}
                          </span>
                          {!firewall ? null : fwAllowed ? (
                            <Badge tone="success" icon={ShieldCheck}>
                              已放行
                            </Badge>
                          ) : (
                            <Badge tone="warning" icon={ShieldAlert}>
                              未放行 :{fwMissing.join(', :')}
                            </Badge>
                          )}
                        </div>
                      </Td>
                      <Td>
                        <div className="max-w-xs break-all font-mono text-[12.5px]" title={target}>
                          {target}
                        </div>
                      </Td>
                      <Td>
                        <div className="flex flex-wrap gap-1">
                          {s.ssl && (
                            <Badge tone="success" icon={Lock}>
                              HTTPS
                            </Badge>
                          )}
                          {staticSite && s.spaFallback && <Badge tone="brand">SPA</Badge>}
                          {!staticSite && s.webSocket && <Badge tone="brand">WS</Badge>}
                          {s.ssl && s.forceHttps && (
                            <Badge tone="neutral">
                              {s.listenPort === 443 ? '301→HTTPS' : '同端口 301→HTTPS'}
                            </Badge>
                          )}
                        </div>
                      </Td>
                      <Td>
                        <StatusBadge active={s.enabled} activeText="已启用" inactiveText="已停用" />
                      </Td>
                      <Td align="right" className="whitespace-nowrap">
                        <div className="flex items-center justify-end gap-1">
                          {!firewall ? null : fwAllowed ? (
                            <IconButton
                              icon={ShieldCheck}
                              size="sm"
                              disabled
                              className="!text-success !opacity-70"
                              title={`所需端口 (TCP ${fwPorts.join(', ')}) 均已在防火墙放行`}
                            />
                          ) : (
                            <IconButton
                              icon={ShieldPlus}
                              tone="brand"
                              size="sm"
                              disabled={allowingSiteId === s.id}
                              title={`一键放行防火墙缺失端口 (TCP ${fwMissing.join(', ')})`}
                              onClick={() => handleQuickAllowPort(s)}
                            />
                          )}
                          <IconButton
                            icon={Code2}
                            size="sm"
                            title="查看生成配置"
                            onClick={() => handlePreview(s)}
                          />
                          <IconButton
                            icon={Edit2}
                            size="sm"
                            title="编辑"
                            onClick={() => openEdit(s)}
                          />
                          <IconButton
                            icon={Trash2}
                            tone="danger"
                            size="sm"
                            title="删除"
                            onClick={() => handleDeleteSite(s)}
                          />
                        </div>
                      </Td>
                    </Tr>
                  );
                })}
              </TBody>
            </Table>
          )}
        </Card>
      </div>

      {/* Create/Edit Site Modal */}
      <Modal
        open={modalOpen}
        wide
        title={editingId ? '编辑站点' : '新建站点'}
        onClose={() => {
          setDomainDropdownOpen(false);
          setModalOpen(false);
        }}
      >
        <form onSubmit={handleSaveSite} className="space-y-4">
          {supportsStatic && (
            <div className="flex items-center gap-3" role="group" aria-label="站点类型">
              <span className="text-[13px] font-medium text-fg">站点类型</span>
              <div className="inline-flex rounded-lg border border-line bg-surface-2 p-1">
                {(['proxy', 'static'] as const).map((type) => (
                  <button
                    key={type}
                    type="button"
                    aria-pressed={form.type === type}
                    onClick={() => setForm({ ...form, type })}
                    className={cn(
                      'rounded-md px-4 py-1.5 text-[13px] font-medium transition-colors cursor-pointer',
                      form.type === type ? 'bg-surface text-brand shadow-sm' : 'text-fg-2 hover:text-fg'
                    )}
                  >
                    {type === 'proxy' ? '反向代理' : '静态网站'}
                  </button>
                ))}
              </div>
            </div>
          )}
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <Field label="站点名称" required>
              <Input
                required
                value={form.name}
                onChange={(e) => setForm({ ...form, name: e.target.value })}
                placeholder="例如：我的 API 服务"
              />
            </Field>

            <Field label="监听端口" required>
              <Input
                mono
                type="number"
                required
                min={1}
                max={65535}
                value={form.listenPort}
                onChange={(e) => setForm({ ...form, listenPort: Number(e.target.value) })}
              />
            </Field>

            {/* Domain Input + Cert Domain Dropdown Selector */}
            <Field
              label="绑定域名（多个用逗号或空格分隔，留空表示按端口匹配任意域名）"
              hint={
                certDomainOptions.length > 0
                  ? '可直接输入域名，或点击右侧下拉框选择已有证书域名并自动联动 HTTPS 证书（泛域名点选后可直接替换 * 为子域名前缀）。'
                  : undefined
              }
              className="md:col-span-2"
            >
              <div ref={domainComboRef} className="relative">
                <div className="flex items-stretch gap-2">
                  <div className="relative flex-1 min-w-0">
                    <input
                      ref={domainInputRef}
                      type="text"
                      value={form.domainsText}
                      onFocus={() => {
                        if (certDomainOptions.length > 0 && !form.domainsText.trim()) {
                          setShowAllCertDomains(false);
                          setDomainDropdownOpen(true);
                        }
                      }}
                      onBlur={() => setDomainDropdownOpen(false)}
                      onChange={(e) => handleDomainsInputChange(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Escape' && domainDropdownOpen) {
                          e.stopPropagation();
                          e.nativeEvent.stopImmediatePropagation();
                          setDomainDropdownOpen(false);
                        }
                      }}
                      placeholder="app.example.com, www.example.com"
                      className={cn(
                        'w-full h-9 rounded-md bg-surface border border-line text-[13px] text-fg font-mono placeholder:text-fg-3 transition-[border-color,box-shadow] hover:border-line-strong focus:outline-none focus:border-brand focus:ring-3 focus:ring-brand/15 px-3',
                        certDomainOptions.length > 0 && 'pr-8'
                      )}
                    />
                    {certDomainOptions.length > 0 && (
                      <button
                        type="button"
                        tabIndex={-1}
                        title="展开/收起已有证书域名列表"
                        onMouseDown={(e) => e.preventDefault()}
                        onClick={() => {
                          setShowAllCertDomains(true);
                          setDomainDropdownOpen((open) => !open);
                        }}
                        className="absolute right-1.5 top-1/2 -translate-y-1/2 h-6 w-6 inline-flex items-center justify-center rounded text-fg-3 hover:text-fg hover:bg-surface-2 transition-colors cursor-pointer"
                      >
                        <ChevronDown
                          className={cn(
                            'w-4 h-4 transition-transform duration-150',
                            domainDropdownOpen && 'rotate-180'
                          )}
                        />
                      </button>
                    )}
                  </div>

                  {certDomainOptions.length > 0 && (
                    <Button
                      variant="secondary"
                      icon={KeyRound}
                      className="h-9 shrink-0"
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => {
                        if (domainDropdownOpen && showAllCertDomains) {
                          setDomainDropdownOpen(false);
                        } else {
                          setShowAllCertDomains(true);
                          setDomainDropdownOpen(true);
                        }
                      }}
                    >
                      选择证书域名
                      <ChevronDown
                        className={cn(
                          'w-3.5 h-3.5 text-fg-3 transition-transform duration-150',
                          domainDropdownOpen && 'rotate-180'
                        )}
                      />
                    </Button>
                  )}
                </div>

                {/* Dropdown Panel */}
                {domainDropdownOpen && certDomainOptions.length > 0 && (
                  <div
                    onMouseDown={(e) => e.preventDefault()}
                    className="absolute left-0 right-0 mt-1.5 z-20 rounded-lg border border-line bg-surface shadow-xl overflow-hidden"
                  >
                    <div className="px-3 py-1.5 bg-surface-2/80 border-b border-line flex items-center justify-between text-[11px] text-fg-3">
                      <span>已有 SSL 证书覆盖的域名（点击填入并自动关联证书）</span>
                      <span>{certDomainOptions.length} 个域名</span>
                    </div>
                    <div className="max-h-56 overflow-y-auto divide-y divide-line/60">
                      {/* Dynamic subdomain completions based on wildcard certs */}
                      {wildcardCompletions.map((comp) => {
                        const alreadyAdded = siteDomains.includes(comp.domain);
                        return (
                          <button
                            key={`wc-${comp.domain}-${comp.certId}`}
                            type="button"
                            onClick={() => handlePickCertDomain(comp.domain, comp.certId, false)}
                            className="w-full px-3 py-2 text-left hover:bg-brand-soft/60 transition-colors flex items-center justify-between gap-2 cursor-pointer"
                          >
                            <div className="min-w-0 flex items-center gap-2">
                              <Sparkles className="w-3.5 h-3.5 text-brand shrink-0" />
                              <span className="font-mono text-[12.5px] font-medium text-fg truncate">
                                {comp.domain}
                              </span>
                              <span className="text-[11px] text-fg-3 truncate">
                                匹配泛域名 {comp.wildcardPattern} · {comp.certName}
                              </span>
                            </div>
                            <div className="flex items-center gap-1.5 shrink-0">
                              <Badge tone="brand">补全子域名</Badge>
                              {alreadyAdded && <Check className="w-3.5 h-3.5 text-success" />}
                            </div>
                          </button>
                        );
                      })}

                      {/* Existing cert domain list */}
                      {filteredCertDomainOptions.length === 0 && wildcardCompletions.length === 0 ? (
                        <div className="px-3 py-4 text-center text-xs text-fg-3">
                          未找到包含「{currentToken}」的已有证书域名，可直接输入后在下方一键申请证书。
                        </div>
                      ) : (
                        filteredCertDomainOptions.map((opt) => {
                          const alreadyAdded = siteDomains.includes(opt.domain);
                          return (
                            <button
                              key={`${opt.domain}-${opt.certId}`}
                              type="button"
                              onClick={() =>
                                handlePickCertDomain(opt.domain, opt.certId, opt.isWildcard)
                              }
                              className="w-full px-3 py-2 text-left hover:bg-surface-2/80 transition-colors flex items-center justify-between gap-2 cursor-pointer"
                            >
                              <div className="min-w-0">
                                <div className="flex items-center gap-2">
                                  <span className="font-mono text-[12.5px] text-fg truncate">
                                    {opt.domain}
                                  </span>
                                  {opt.isWildcard && <Badge tone="brand">泛域名</Badge>}
                                  {alreadyAdded && <Check className="w-3.5 h-3.5 text-success shrink-0" />}
                                </div>
                                <div className="text-[11px] text-fg-3 truncate mt-0.5">
                                  证书：{opt.certName}
                                  {opt.isWildcard ? '（点选后可直接输入子域名前缀替换 *）' : ''}
                                </div>
                              </div>
                              <div className="shrink-0">
                                <Badge
                                  tone={
                                    opt.expired
                                      ? 'danger'
                                      : opt.daysLeft <= 30
                                        ? 'warning'
                                        : 'success'
                                  }
                                >
                                  {opt.expired ? '已过期' : `剩余 ${opt.daysLeft} 天`}
                                </Badge>
                              </div>
                            </button>
                          );
                        })
                      )}
                    </div>
                  </div>
                )}
              </div>
            </Field>

            {isStatic ? (
              <>
                <Field label="网站根目录" required hint="填写目标服务器上的绝对路径">
                  <Input
                    mono
                    required
                    value={form.rootDir}
                    onChange={(e) => setForm({ ...form, rootDir: e.target.value })}
                    placeholder={linux ? '/var/www/example' : 'C:\\www\\example'}
                  />
                </Field>
                <Field label="默认首页文件" hint="多个文件用空格分隔，按顺序查找">
                  <Input
                    mono
                    value={form.indexFilesText}
                    onChange={(e) => setForm({ ...form, indexFilesText: e.target.value })}
                    placeholder={defaultSiteForm.indexFilesText}
                  />
                </Field>
                <div className="md:col-span-2">
                  <Switch
                    checked={form.spaFallback}
                    onChange={(v) => setForm({ ...form, spaFallback: v })}
                    label="SPA 路由回退（History 模式）"
                    description="找不到文件或目录时返回第一个首页文件。"
                  />
                </div>
              </>
            ) : (
              <Field label="反向代理目标地址 (Upstream)" required className="md:col-span-2">
                <Input
                  mono
                  required
                  value={form.upstream}
                  onChange={(e) => setForm({ ...form, upstream: e.target.value })}
                  placeholder="http://127.0.0.1:3000"
                />
              </Field>
            )}
          </div>

          {/* HTTPS / SSL Certificate Linkage Section */}
          <div className="p-4 rounded-lg bg-surface-2/50 border border-line space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <Switch
                checked={form.ssl}
                onChange={handleToggleSsl}
                label="启用 HTTPS (SSL/TLS)"
              />
              <Button
                size="sm"
                variant="secondary"
                icon={Sparkles}
                onClick={openQuickAcmeModal}
              >
                申请新证书 (ACME)
              </Button>
            </div>

            {/* Auto-matched cert suggestion when HTTPS is currently off */}
            {!form.ssl && bestMatchCert && !isCertExpired(bestMatchCert) && (
              <Alert
                tone="success"
                title="已匹配到现有证书"
                action={
                  <Button
                    size="sm"
                    variant="primary"
                    icon={Lock}
                    onClick={() => handleOneClickEnableMatchedCert(bestMatchCert)}
                  >
                    一键启用 HTTPS
                  </Button>
                }
              >
                证书「{bestMatchCert.name}」（剩余 {certDaysLeft(bestMatchCert)} 天）覆盖当前全部域名。
              </Alert>
            )}

            {form.ssl && (
              <div className="space-y-3 pt-1">
                <Field label="选择 SSL 证书" required>
                  <Select
                    required
                    value={form.certId}
                    onChange={(e) => {
                      setForm({ ...form, certId: e.target.value });
                    }}
                  >
                    <option value="">
                      {certs.length === 0
                        ? '-- 暂无可用证书，请点击右上角「申请新证书」或在 SSL 证书页导入 --'
                        : '-- 请选择 SSL 证书 --'}
                    </option>
                    {sortedCertOptions.map(({ cert: c, coverage, expired, daysLeft }) => {
                      const tags: string[] = [];
                      if (coverage.fullMatch && !expired) tags.push('推荐匹配');
                      else if (coverage.partialMatch && !expired) tags.push('部分匹配');
                      tags.push(expired ? '已过期' : `剩余 ${daysLeft} 天`);
                      return (
                        <option key={c.id} value={c.id}>
                          [{tags.join(' · ')}] {c.name} ({c.domains.join(', ')})
                        </option>
                      );
                    })}
                  </Select>
                </Field>

                {/* Certificate validity & domain coverage feedback */}
                {!selectedCert && siteDomains.length > 0 && !bestMatchCert && (
                  <Alert
                    tone="info"
                    title="未找到匹配证书"
                    action={
                      <Button
                        size="sm"
                        variant="primary"
                        icon={Sparkles}
                        onClick={openQuickAcmeModal}
                      >
                        立即申请
                      </Button>
                    }
                  >
                    已有证书未覆盖 <span className="font-mono text-fg">{siteDomains.join(', ')}</span>，可直接一键申请 Let&apos;s Encrypt 免费证书并自动绑定。
                  </Alert>
                )}

                {selectedCert && selectedCertExpired && (
                  <Alert tone="danger" title="所选证书已过期">
                    证书「{selectedCert.name}」已于 {formatDate(selectedCert.notAfter)} 过期，启用后浏览器将提示安全警告，请先续期或更换证书。
                  </Alert>
                )}

                {selectedCert && !selectedCertExpired && selectedCertExpiringSoon && (
                  <Alert tone="warning" title="证书即将过期">
                    证书「{selectedCert.name}」剩余 {selectedCertDays} 天（到期时间 {formatDate(selectedCert.notAfter)}），请注意续期。
                  </Alert>
                )}

                {selectedCert && selectedCertCoverage && !selectedCertCoverage.fullMatch && (
                  <Alert
                    tone="warning"
                    title="证书与绑定域名不完全匹配"
                    action={
                      bestMatchCert && bestMatchCert.id !== selectedCert.id ? (
                        <Button
                          size="sm"
                          variant="secondary"
                          onClick={() => {
                            setForm((prev) => ({ ...prev, certId: bestMatchCert.id }));
                          }}
                        >
                          切换到「{bestMatchCert.name}」
                        </Button>
                      ) : (
                        <Button
                          size="sm"
                          variant="secondary"
                          icon={Sparkles}
                          onClick={openQuickAcmeModal}
                        >
                          申请匹配证书
                        </Button>
                      )
                    }
                  >
                    未覆盖域名：
                    <span className="font-mono text-fg">
                      {selectedCertCoverage.unmatched.join(', ')}
                    </span>
                    （证书仅覆盖{' '}
                    <span className="font-mono">{selectedCert.domains.join(', ')}</span>）。
                  </Alert>
                )}

                {selectedCert &&
                  !selectedCertExpired &&
                  (!selectedCertCoverage || selectedCertCoverage.fullMatch) && (
                    <div className="flex items-center gap-2 text-xs text-success-fg px-3 py-2 rounded-md bg-success-soft/70 border border-success/20">
                      <CheckCircle2 className="w-3.5 h-3.5 text-success shrink-0" />
                      <span>
                        证书「{selectedCert.name}」有效（剩余 {selectedCertDays} 天）
                        {siteDomains.length > 0 ? '，已覆盖全部绑定域名' : ''}。
                      </span>
                    </div>
                  )}

                <Switch
                  checked={form.forceHttps}
                  onChange={(v) => setForm({ ...form, forceHttps: v })}
                  label={
                    Number(form.listenPort) === 443
                      ? '同时监听 80 端口并强制 301 跳转 HTTPS'
                      : '同端口强制 301 跳转 HTTPS（无需 80 端口）'
                  }
                  description={
                    Number(form.listenPort) === 443
                      ? '额外监听 TCP 80 端口，将 http:// 域名请求 301 跳转到 https://，同时处理同端口明文 HTTP 访问。'
                      : `通过 Nginx error_page 497 将 http://域名:${Number(form.listenPort) || 443} 自动 301 跳转到 https://，不额外监听或放行 80 端口。`
                  }
                />
              </div>
            )}
          </div>

          {/* Firewall Port Linkage Section */}
          {firewall && <div className="p-4 rounded-lg bg-surface-2/50 border border-line space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2 text-[13px] font-medium text-fg">
                <Shield className="w-4 h-4 text-brand shrink-0" />
                <span>系统防火墙端口联动</span>
              </div>
              <div className="flex flex-wrap items-center gap-1.5">
                {formRequiredPorts.map((p) => {
                  const allowed = !formMissingPorts.includes(p);
                  const isRedirect80 = p === 80 && form.ssl && form.forceHttps && Number(form.listenPort) === 443;
                  return (
                    <Badge
                      key={p}
                      tone={allowed ? 'success' : 'warning'}
                      icon={allowed ? ShieldCheck : ShieldAlert}
                    >
                      TCP {p}
                      {isRedirect80 ? ' (301)' : ''} · {allowed ? '已放行' : '未放行'}
                    </Badge>
                  );
                })}
              </div>
            </div>

            {formRequiredPorts.length === 0 ? (
              <p className="text-xs text-fg-3">请先填写 1-65535 范围内的有效监听端口。</p>
            ) : formMissingPorts.length === 0 ? (
              <div className="flex items-center gap-2 text-xs text-success-fg">
                <CheckCircle2 className="w-3.5 h-3.5 text-success shrink-0" />
                <span>
                  所需监听端口（TCP {formRequiredPorts.join(', ')}）均已在面板防火墙中放行，保存时无需重复创建规则。
                </span>
              </div>
            ) : (
              <div className="space-y-2">
                <Switch
                  checked={isAdmin && form.autoAllowFirewall}
                  disabled={!isAdmin}
                  onChange={(v) => setForm({ ...form, autoAllowFirewall: v })}
                  label={`保存站点时自动放行未开放的端口（TCP ${formMissingPorts.join(', ')}）`}
                />
                {!isAdmin && (
                  <Alert tone="warning" title="需要管理员权限">
                    当前面板没有防火墙管理权限。
                  </Alert>
                )}
              </div>
            )}
          </div>}

          <div className={cn('grid gap-3', !isStatic && 'sm:grid-cols-3')}>
            {!isStatic && (
              <>
                <div className="rounded-lg border border-line p-3">
                  <Switch
                    checked={form.webSocket}
                    onChange={(v) => setForm({ ...form, webSocket: v })}
                    label="支持 WebSocket 升级"
                  />
                </div>
                <div className="rounded-lg border border-line p-3">
                  <Switch
                    checked={form.realIpHeaders}
                    onChange={(v) => setForm({ ...form, realIpHeaders: v })}
                    label="透传 Host / 真实 IP 请求头"
                  />
                </div>
              </>
            )}
            <div className="rounded-lg border border-line p-3">
              <Switch
                checked={form.enabled}
                onChange={(v) => setForm({ ...form, enabled: v })}
                label="启用该站点"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <Field label="最大请求体大小 (client_max_body_size)">
              <Input
                mono
                value={form.clientMaxBodySize}
                onChange={(e) => setForm({ ...form, clientMaxBodySize: e.target.value })}
                placeholder="50m"
              />
            </Field>
          </div>

          <Field
            label="高级：附加 Nginx server 块指令（可选）"
            hint="可添加 /api/ 局部反代或自定义响应头。"
          >
            <Textarea
              mono
              rows={3}
              value={form.customConfig}
              onChange={(e) => setForm({ ...form, customConfig: e.target.value })}
              placeholder="# 例如：add_header X-Frame-Options SAMEORIGIN;"
            />
          </Field>

          <ModalFooter>
            <Button variant="secondary" onClick={() => setModalOpen(false)}>
              取消
            </Button>
            <Button type="submit" variant="primary" loading={saving}>
              {saving ? '校验并保存...' : '保存并重载 Nginx'}
            </Button>
          </ModalFooter>
        </form>
      </Modal>

      {/* Quick Inline ACME Certificate Modal */}
      <Modal
        open={quickAcmeOpen}
        wide
        title="申请 Let's Encrypt 免费证书 (ACME)"
        description="申请成功后将自动返回并绑定到当前站点。"
        onClose={closeQuickAcmeModal}
      >
        <form onSubmit={handleQuickIssueACME} className="space-y-4">
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <Field label="证书名称">
              <Input
                value={quickAcmeForm.name}
                onChange={(e) => setQuickAcmeForm({ ...quickAcmeForm, name: e.target.value })}
                placeholder="留空默认使用第一个域名"
              />
            </Field>

            <Field label="联系邮箱" required>
              <Input
                type="email"
                required
                value={quickAcmeForm.email}
                onChange={(e) => setQuickAcmeForm({ ...quickAcmeForm, email: e.target.value })}
                placeholder="admin@example.com"
              />
            </Field>

            <Field
              label="申请域名（多个用逗号分隔，DNS 验证支持泛域名）"
              required
              className="md:col-span-2"
            >
              <Input
                mono
                required
                value={quickAcmeForm.domainsText}
                onChange={(e) =>
                  setQuickAcmeForm({ ...quickAcmeForm, domainsText: e.target.value })
                }
                placeholder="app.example.com, *.example.com"
              />
            </Field>

            <Field label="域名验证方式" className="md:col-span-2">
              <Select
                value={quickAcmeForm.challengeMode}
                onChange={(e) =>
                  setQuickAcmeForm({
                    ...quickAcmeForm,
                    challengeMode: e.target.value as 'dns' | 'http01',
                    dnsAccountId:
                      e.target.value === 'dns'
                        ? quickAcmeForm.dnsAccountId || dnsAccounts[0]?.id || ''
                        : quickAcmeForm.dnsAccountId,
                  })
                }
              >
                <option value="dns">
                  DNS-01 — 使用已保存 DNS 账号（支持泛域名，无需 80 端口，推荐）
                </option>
                <option value="http01">
                  HTTP-01 — 文件验证（需域名已解析到本机且公网 80 端口可达）
                </option>
              </Select>
            </Field>

            {quickAcmeForm.challengeMode === 'dns' && (
              <div className="md:col-span-2">
                {dnsAccounts.length === 0 ? (
                  <Alert tone="warning" title="尚未配置 DNS 账号">
                    请先前往「SSL 证书 → DNS 账号」添加 Cloudflare 或阿里云 DNS 账号，或将上方验证方式切换为 HTTP-01。
                  </Alert>
                ) : (
                  <Field label="选择 DNS 账号" required>
                    <Select
                      required
                      value={quickAcmeForm.dnsAccountId}
                      onChange={(e) =>
                        setQuickAcmeForm({ ...quickAcmeForm, dnsAccountId: e.target.value })
                      }
                    >
                      {dnsAccounts.map((acc) => (
                        <option key={acc.id} value={acc.id}>
                          {acc.name} ({providerLabel(acc.provider)})
                        </option>
                      ))}
                    </Select>
                  </Field>
                )}
              </div>
            )}

            {firewall && quickAcmeForm.challengeMode === 'http01' && !port80Allowed && (
              <div className="md:col-span-2">
                <Alert
                  tone="warning"
                  title="防火墙尚未放行 80 端口"
                  action={
                    isAdmin ? (
                      <Button
                        size="sm"
                        variant="primary"
                        icon={ShieldPlus}
                        loading={allowingPort80}
                        onClick={handleQuickAllowPort80ForAcme}
                      >
                        放行 80 端口
                      </Button>
                    ) : undefined
                  }
                >
                  HTTP-01 验证要求公网能够访问本机 TCP 80 端口，否则签发会失败。
                </Alert>
              </div>
            )}
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div className="rounded-lg border border-line p-3">
              <Switch
                checked={quickAcmeForm.autoRenew}
                onChange={(v) => setQuickAcmeForm({ ...quickAcmeForm, autoRenew: v })}
                label="到期前 30 天自动续期"
              />
            </div>
            <div className="rounded-lg border border-line p-3">
              <Switch
                checked={quickAcmeForm.staging}
                onChange={(v) => setQuickAcmeForm({ ...quickAcmeForm, staging: v })}
                label="使用 Let's Encrypt 测试环境 (Staging)"
              />
            </div>
          </div>

          <ModalFooter>
            <Button variant="secondary" onClick={closeQuickAcmeModal}>
              返回站点配置
            </Button>
            <Button
              type="submit"
              variant="primary"
              icon={Sparkles}
              loading={issuingCert}
              disabled={quickAcmeForm.challengeMode === 'dns' && dnsAccounts.length === 0}
            >
              {issuingCert ? '正在向 Let’s Encrypt 申请...' : '立即申请并关联'}
            </Button>
          </ModalFooter>
        </form>
      </Modal>

      {/* Preview Config Modal */}
      <Modal
        open={previewConf !== null}
        wide
        title="生成的 Nginx 站点配置"
        onClose={() => setPreviewConf(null)}
      >
        <CodeBlock>{previewConf}</CodeBlock>
      </Modal>

      {/* Logs Modal */}
      <Modal open={logsModal} wide title="Nginx 运行日志" onClose={() => setLogsModal(false)}>
        <div className="space-y-4">
          <Tabs
            value={logType}
            onChange={(k) => openLogs(k as 'access' | 'error')}
            items={[
              { key: 'error', label: 'error.log' },
              { key: 'access', label: 'access.log' },
            ]}
          />
          <CodeBlock wrap maxHeight="55vh">
            {logContent}
          </CodeBlock>
        </div>
      </Modal>
    </div>
  );
};

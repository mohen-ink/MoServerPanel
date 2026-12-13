export interface AuthStatus {
  initialized: boolean;
  authenticated: boolean;
  username: string;
  version: string;
}

export interface PlatformCapabilities {
  os: string;
  arch: string;
  version: string;
  firewallBackend?: string;
  firewallActive: boolean;
  intrusionBackend?: string;
  features: {
    selfUpdate: boolean;
    firewall: boolean;
    intrusionProtection: boolean;
    fail2ban: boolean;
    rdp: boolean;
    embeddedSsh: boolean;
    webTerminal: boolean;
    nginx: boolean;
    certificates: boolean;
    securityAudit: boolean;
  };
}

export interface Fail2BanPolicy {
  ssh?: boolean;
  enabled: boolean;
  port: number;
  find: number;
  retry: number;
  ban: number;
  ignore: string;
}

export interface Fail2BanStatus {
  sshPolicy: Fail2BanPolicy;
  managed: boolean;
  policy: Fail2BanPolicy;
  installed: boolean;
  active: boolean;
  jails: string[];
  jailItems: { name: string; bannedIps: string[] }[];
  error?: string;
}

export interface DiskInfo {
  mountpoint: string;
  fstype: string;
  total: number;
  used: number;
  usedPercent: number;
}

export interface SystemOverview {
  hostname: string;
  os: string;
  platform: string;
  arch: string;
  uptime: number;
  isAdmin: boolean;
  cpuCores: number;
  cpuModel: string;
  memAvailable: number;
  swapUsed: number;
  swapTotal: number;
  load1: number;
  load5: number;
  load15: number;
  cpuPercent: number;
  memTotal: number;
  memUsed: number;
  memPercent: number;
  netBytesSent: number;
  netBytesRecv: number;
  netSentRate: number;
  netRecvRate: number;
  disks: DiskInfo[];
  collectedAt: string;
}

export interface NginxStatus {
  installed: boolean;
  running: boolean;
  pid: number;
  version: string;
  nginxDir: string;
  autoStart: boolean;
  siteCount: number;
  activeSite: number;
}

export interface SiteFirewallResult {
  requiredPorts: number[];
  allowedPorts: number[];
  skippedPorts: number[];
  missingPorts: number[];
  error?: string;
}

export interface ProxySite {
  id: string;
  name: string;
  enabled: boolean;
  domains: string[];
  listenPort: number;
  upstream: string;
  ssl: boolean;
  certId: string;
  forceHttps: boolean;
  webSocket: boolean;
  realIpHeaders: boolean;
  clientMaxBodySize: string;
  customConfig: string;
  createdAt: string;
  updatedAt: string;
  firewallPorts?: number[];
  firewallMissing?: number[];
  firewallAllowed?: boolean;
}

export interface ProxySiteInput extends Partial<ProxySite> {
  autoAllowFirewall?: boolean;
}

export interface ProxySiteMutationResult extends ProxySite {
  firewall?: SiteFirewallResult;
}

export interface DNSAccount {
  id: string;
  name: string;
  provider: 'cloudflare' | 'alidns' | string;
  config: Record<string, string>;
  remark?: string;
  createdAt: string;
  updatedAt: string;
}

export interface Certificate {
  id: string;
  name: string;
  source: 'manual' | 'acme';
  domains: string[];
  issuer: string;
  notBefore: string;
  notAfter: string;
  certPath: string;
  keyPath: string;
  acmeEmail?: string;
  acmeChallenge?: string;
  dnsAccountId?: string;
  dnsAccountName?: string;
  acmeStaging?: boolean;
  autoRenew: boolean;
  lastRenewAt?: string;
  lastError?: string;
  createdAt: string;
}

export interface FirewallRule {
  id: string;
  winRuleName: string;
  name: string;
  protocol: string;
  port: string;
  action: string;
  remoteAddress: string;
  enabled: boolean;
  remark: string;
  createdAt: string;
  updatedAt: string;
}

export interface ListeningPort {
  protocol: string;
  localAddr: string;
  port: number;
  pid: number;
  processName: string;
  processPath: string;
  managedAllow: boolean;
}

export interface SystemFirewallRule {
  editId?: string;
  family?: string;
  remark?: string;
  name: string;
  displayName: string;
  enabled: boolean;
  action: string;
  profile: string;
  group: string;
  protocol: string;
  localPort: string;
  remoteAddress: string;
  managed: boolean;
}

export interface SSHSession {
  id: string;
  remoteIp: string;
  username: string;
  mode: string;
  startedAt: string;
}

export interface SSHStatus {
  running: boolean;
  enabled: boolean;
  autoStart: boolean;
  listenAddr: string;
  port: number;
  username: string;
  passwordSet: boolean;
  defaultShell: string;
  workDir: string;
  enableSftp: boolean;
  activeSessions: number;
  hostFingerprint: string;
  sessions: SSHSession[];
}

export interface BanEntry {
  id?: string;
  target?: string;
  namespace: string;
  ip: string;
  source?: string;
  blockScope?: 'all' | 'port' | string;
  targetPort?: number;
  failCount: number;
  username?: string;
  reason?: string;
  permanent?: boolean;
  firewallOn?: boolean;
  bannedAt?: string;
  expiresAt?: string;
  bannedUntil?: string;
}

export interface JailPolicy {
  enabled: boolean;
  findTimeSeconds: number;
  maxRetry: number;
  banDurationSeconds: number;
  blockScope: 'all' | 'port';
  firewallSync: boolean;
}

export interface SecurityConfig {
  initialized: boolean;
  ignorePrivateIps: boolean;
  rdp: JailPolicy;
  ssh: JailPolicy;
  panel: JailPolicy;
}

export interface SecurityFirewallStatus {
  serviceRunning: boolean;
  serviceStatus: string;
  domainEnabled: boolean;
  privateEnabled: boolean;
  publicEnabled: boolean;
  activeProfiles: string[];
  activeEnabled: boolean;
  ruleCount: number;
  lastSyncAt?: string;
  lastSyncError?: string;
}

export interface AuditPolicyStatus {
  checked: boolean;
  logonFailureAuditEnabled: boolean;
  logonSuccessAuditEnabled: boolean;
  error?: string;
}

export interface MonitorStatus {
  securityChannelActive: boolean;
  securityChannelError?: string;
  rdpCoreTsChannelActive: boolean;
  rdpCoreTsChannelError?: string;
}

export interface RankItem {
  key: string;
  count: number;
  banned?: boolean;
}

export interface TrendPoint {
  hour: string;
  count: number;
}

export interface SecurityStats {
  activeBans: number;
  permanentBans: number;
  todayFailures: number;
  todayBans: number;
  totalFailures: number;
  topIps: RankItem[];
  topUsernames: RankItem[];
  hourlyTrend: TrendPoint[];
}

export interface SecurityOverview {
  policy: SecurityConfig;
  isAdmin: boolean;
  clientIp: string;
  rdpPort: number;
  panelPort: number;
  firewallStatus: SecurityFirewallStatus;
  auditStatus: AuditPolicyStatus;
  monitorStatus: MonitorStatus;
  stats: SecurityStats;
}

export interface SecurityDashboardSummary {
  enabled: boolean;
  rdpEnabled: boolean;
  activeBans: number;
  todayBans: number;
  todayFailures: number;
  firewallHealthy: boolean;
  auditEnabled: boolean;
}

export interface WhitelistEntry {
  id: string;
  target: string;
  remark?: string;
  createdAt: string;
}

export interface SecurityEvent {
  id: string;
  timestamp: string;
  namespace: string;
  action: 'auth_fail' | 'ban' | 'unban' | 'manual_ban' | string;
  ip: string;
  username?: string;
  detail?: string;
  source?: string;
}

export interface RDPSession {
  sessionId: number;
  username: string;
  domain?: string;
  stationName: string;
  state: string;
  stateLabel: string;
  clientName?: string;
  clientIp?: string;
  protocol: string;
}

export interface RDPStatus {
  enabled: boolean;
  port: number;
  listeningPorts: number[];
  portPendingRestart: boolean;
  serviceStatus: string;
  isAdmin: boolean;
  activeSessionCount: number;
  sessions: RDPSession[];
  fail2banEnabled: boolean;
}

export interface RDPChangePortResult {
  oldPort: number;
  newPort: number;
  firewallRuleCreated: boolean;
  serviceRestarted: boolean;
  pendingRestart: boolean;
  message: string;
}

export interface RDPLoginHistoryEntry {
  timestamp: string;
  success: boolean;
  ip: string;
  username?: string;
  eventId: number;
  source: string;
  detail: string;
}

export interface LockoutPolicy {
  enabled: boolean;
  threshold: number;
  durationMinutes: number;
  observationWindowMinutes: number;
}

export interface LocalUserInfo {
  username: string;
  fullName?: string;
  comment?: string;
  isAdmin: boolean;
  enabled: boolean;
  locked: boolean;
  badPwCount: number;
  lastLogon?: string;
}

export interface RDPAccountsOverview {
  policy: LockoutPolicy;
  users: LocalUserInfo[];
  lockedCount: number;
  isAdmin: boolean;
}

export interface DashboardData {
  system: SystemOverview;
  nginx: NginxStatus;
  ssh: SSHStatus;
  firewall: {
    total: number;
    enabled: number;
    isAdmin: boolean;
  };
  certs: {
    total: number;
    expiringSoon: number;
  };
  security?: SecurityDashboardSummary;
  serviceStatus: string;
  version: string;
}

export interface ProxyConfig {
  mode: 'auto' | 'custom' | 'direct';
  url: string;
}

export interface SettingsData {
  listenAddr: string;
  port: number;
  username: string;
  dataDir: string;
  version: string;
  isAdmin: boolean;
  serviceStatus: string;
  proxy?: ProxyConfig;
  detectedSystemProxy?: string;
  detectedSystemProxySource?: string;
}

export interface UpdateCheckResult {
  currentVersion: string;
  latestVersion: string;
  tagName: string;
  hasUpdate: boolean;
  releaseName: string;
  releaseNotes: string;
  releaseUrl: string;
  publishedAt: string;
  assetName: string;
  assetSize: number;
  hasChecksum: boolean;
}

export interface UpdateStatus {
  state: 'idle' | 'downloading' | 'verifying' | 'replacing' | 'restarting' | 'done' | 'error';
  targetVersion?: string;
  downloadedBytes: number;
  totalBytes: number;
  percent: number;
  message?: string;
  error?: string;
  restartMode?: string;
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    credentials: 'include',
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers || {}),
    },
  });

  const text = await res.text();
  let data: any = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }

  if (!res.ok) {
    throw new ApiError(res.status, data?.error || data?.message || `请求失败 (${res.status})`);
  }
  return data as T;
}

export const api = {
  capabilities: () => request<PlatformCapabilities>('/api/system/capabilities'),
  fail2banStatus: () => request<Fail2BanStatus>('/api/system/fail2ban'),
  installFail2Ban: () => request<{ ok: boolean }>('/api/system/fail2ban/install', {
    method: 'POST', headers: { 'X-MSP-Confirm': 'fail2ban' },
  }),
  unbanFail2BanIP: (jail: string, ip: string) => request<{ ok: boolean }>('/api/system/fail2ban/unban', {
    method: 'POST',
    body: JSON.stringify({ jail, ip, confirm: true }),
  }),
  saveJail: (policy: Fail2BanPolicy) => request<{ ok: boolean }>('/api/system/fail2ban/policy', {
    method: 'PUT',
    body: JSON.stringify({ policy, confirm: true }),
  }),
  // Auth
  authStatus: () => request<AuthStatus>('/api/auth/status'),
  setup: (username: string, password: string) =>
    request<{ ok: boolean; username: string }>('/api/auth/setup', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  login: (username: string, password: string) =>
    request<{ ok: boolean; username: string }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  logout: () => request<{ ok: boolean }>('/api/auth/logout', { method: 'POST' }),
  changePassword: (oldPassword: string, newPassword: string) =>
    request<{ ok: boolean }>('/api/auth/change-password', {
      method: 'POST',
      body: JSON.stringify({ oldPassword, newPassword }),
    }),
  // Security / Fail2Ban
  securityOverview: () => request<SecurityOverview>('/api/security/overview'),
  securityUpdatePolicy: (policy: SecurityConfig) =>
    request<{ ok: boolean; policy: SecurityConfig }>('/api/security/policy', {
      method: 'PUT',
      body: JSON.stringify(policy),
    }),
  securityEnableAudit: () =>
    request<{ ok: boolean; auditStatus: AuditPolicyStatus; message: string }>(
      '/api/security/audit/enable',
      { method: 'POST' }
    ),
  securitySyncFirewall: () =>
    request<{ ok: boolean; message: string }>('/api/security/firewall/sync', { method: 'POST' }),
  securityEnableFirewall: (payload: {
    profiles: string[];
    autoAllowEssentialPorts: boolean;
  }) =>
    request<{
      ok: boolean;
      enabledProfiles: string[];
      createdRules: string[];
      firewallStatus: SecurityFirewallStatus;
      message: string;
    }>('/api/security/firewall/enable', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  listBans: (namespace = '') =>
    request<{ items: BanEntry[]; total?: number }>(
      `/api/security/bans${namespace ? `?namespace=${encodeURIComponent(namespace)}` : ''}`
    ),
  createBan: (payload: {
    target: string;
    durationSeconds: number;
    blockScope: 'all' | 'port';
    targetPort?: number;
    reason?: string;
    firewallSync?: boolean;
  }) =>
    request<BanEntry>('/api/security/bans', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  makeBanPermanent: (id: string) =>
    request<BanEntry>(`/api/security/bans/${id}/permanent`, { method: 'POST' }),
  deleteBanById: (id: string) =>
    request<{ ok: boolean }>(`/api/security/bans/${id}`, { method: 'DELETE' }),
  unban: (namespace: string, ip: string) =>
    request<{ ok: boolean }>('/api/security/bans', {
      method: 'DELETE',
      body: JSON.stringify({ namespace, ip }),
    }),
  unbanAll: () =>
    request<{ ok: boolean; removed: number }>('/api/security/bans', {
      method: 'DELETE',
      body: JSON.stringify({ all: true }),
    }),
  listWhitelist: () =>
    request<{ items: WhitelistEntry[]; ignorePrivateIps: boolean; clientIp: string }>(
      '/api/security/whitelist'
    ),
  addWhitelist: (target: string, remark = '') =>
    request<{ entry: WhitelistEntry; unbanned: number }>('/api/security/whitelist', {
      method: 'POST',
      body: JSON.stringify({ target, remark }),
    }),
  deleteWhitelist: (id: string) =>
    request<{ ok: boolean }>(`/api/security/whitelist/${id}`, { method: 'DELETE' }),
  listSecurityEvents: (params?: {
    namespace?: string;
    action?: string;
    search?: string;
    limit?: number;
  }) => {
    const qs = new URLSearchParams();
    if (params?.namespace) qs.set('namespace', params.namespace);
    if (params?.action) qs.set('action', params.action);
    if (params?.search) qs.set('search', params.search);
    if (params?.limit) qs.set('limit', String(params.limit));
    const q = qs.toString();
    return request<{ items: SecurityEvent[]; total: number }>(
      `/api/security/events${q ? `?${q}` : ''}`
    );
  },
  clearSecurityEvents: () =>
    request<{ ok: boolean }>('/api/security/events', { method: 'DELETE' }),

  // RDP Remote Desktop
  rdpStatus: () => request<RDPStatus>('/api/rdp/status'),
  rdpChangePort: (payload: { port: number; allowFirewall: boolean; restartService: boolean }) =>
    request<RDPChangePortResult>('/api/rdp/port', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  rdpRestart: () =>
    request<{ ok: boolean; status: RDPStatus; message: string }>('/api/rdp/restart', {
      method: 'POST',
    }),
  rdpDisconnectSession: (sessionId: number) =>
    request<{ ok: boolean }>(`/api/rdp/sessions/${sessionId}/disconnect`, { method: 'POST' }),
  rdpLogoffSession: (sessionId: number) =>
    request<{ ok: boolean }>(`/api/rdp/sessions/${sessionId}/logoff`, { method: 'POST' }),
  rdpHistory: (limit = 100) =>
    request<{ items: RDPLoginHistoryEntry[]; total: number }>(`/api/rdp/history?limit=${limit}`),
  rdpAccounts: () => request<RDPAccountsOverview>('/api/rdp/accounts'),
  rdpUpdateLockoutPolicy: (payload: LockoutPolicy) =>
    request<{ ok: boolean; policy: LockoutPolicy; message: string }>(
      '/api/rdp/accounts/lockout-policy',
      {
        method: 'PUT',
        body: JSON.stringify(payload),
      }
    ),
  rdpUnlockAccount: (username: string) =>
    request<{ ok: boolean; message: string }>('/api/rdp/accounts/unlock', {
      method: 'POST',
      body: JSON.stringify({ username }),
    }),

  // Dashboard & Settings
  dashboard: () => request<DashboardData>('/api/dashboard'),
  getSettings: () => request<SettingsData>('/api/settings'),
  updateSettings: (listenAddr: string, port: number) =>
    request<{ ok: boolean; message: string }>('/api/settings', {
      method: 'PUT',
      body: JSON.stringify({ listenAddr, port }),
    }),
  updateProxySettings: (mode: 'auto' | 'custom' | 'direct', url: string) =>
    request<{ ok: boolean; proxy: ProxyConfig; message: string }>('/api/settings/proxy', {
      method: 'PUT',
      body: JSON.stringify({ mode, url }),
    }),

  // Firewall
  listFirewallRules: () => request<{ items: FirewallRule[]; isAdmin: boolean }>('/api/firewall/rules'),
  createFirewallRule: (payload: Partial<FirewallRule>) =>
    request<FirewallRule>('/api/firewall/rules', {
      headers: { 'X-MSP-Confirm': 'firewall', 'Content-Type': 'application/json' },
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateFirewallRule: (id: string, payload: Partial<FirewallRule>) =>
    request<FirewallRule>(`/api/firewall/rules/${id}`, {
      headers: { 'X-MSP-Confirm': 'firewall', 'Content-Type': 'application/json' },
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  toggleFirewallRule: (id: string, enabled: boolean) =>
    request<FirewallRule>(`/api/firewall/rules/${id}/toggle`, {
      headers: { 'X-MSP-Confirm': 'firewall', 'Content-Type': 'application/json' },
      method: 'POST',
      body: JSON.stringify({ enabled }),
    }),
  deleteFirewallRule: (id: string) =>
    request<{ ok: boolean }>(`/api/firewall/rules/${id}`, { method: 'DELETE', headers: { 'X-MSP-Confirm': 'firewall' } }),
  listListeningPorts: () => request<{ items: ListeningPort[]; isAdmin: boolean }>('/api/firewall/ports'),
  listSystemFirewallRules: () => request<{ items: SystemFirewallRule[] }>('/api/firewall/system-rules'),
  changeSystemRule: (id: string, rule?: Partial<FirewallRule>) =>
    request<{ ok: boolean }>(`/api/firewall/system-rules/${encodeURIComponent(id)}`, {
      method: rule ? 'PUT' : 'DELETE', headers: { 'X-MSP-Confirm': 'firewall' },
      body: rule ? JSON.stringify(rule) : undefined,
    }),

  // Nginx
  nginxStatus: () => request<NginxStatus>('/api/nginx/status'),
  installNginx: () => request<NginxStatus>('/api/nginx/install', {
    method: 'POST', headers: { 'X-MSP-Confirm': 'nginx' },
  }),
  nginxStart: () => request<NginxStatus>('/api/nginx/start', { method: 'POST' }),
  nginxStop: () => request<NginxStatus>('/api/nginx/stop', { method: 'POST' }),
  nginxRestart: () => request<NginxStatus>('/api/nginx/restart', { method: 'POST' }),
  nginxReload: () => request<NginxStatus>('/api/nginx/reload', { method: 'POST' }),
  nginxTest: () => request<{ ok: boolean; output: string }>('/api/nginx/test', { method: 'POST' }),
  nginxSettings: (autoStart: boolean, customPath?: string) =>
    request<NginxStatus>('/api/nginx/settings', {
      method: 'PUT',
      body: JSON.stringify(
        customPath === undefined ? { autoStart } : { autoStart, customPath }
      ),
    }),
  nginxLogs: (type: 'access' | 'error', lines = 200) =>
    request<{ type: string; content: string }>(`/api/nginx/logs?type=${type}&lines=${lines}`),
  listNginxSites: () =>
    request<{ items: ProxySite[]; status: NginxStatus; isAdmin?: boolean }>('/api/nginx/sites'),
  createNginxSite: (payload: ProxySiteInput) =>
    request<ProxySiteMutationResult>('/api/nginx/sites', {
      headers: payload.autoAllowFirewall ? { 'X-MSP-Confirm': 'firewall' } : {},
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateNginxSite: (id: string, payload: ProxySiteInput) =>
    request<ProxySiteMutationResult>(`/api/nginx/sites/${id}`, {
      headers: payload.autoAllowFirewall ? { 'X-MSP-Confirm': 'firewall' } : {},
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteNginxSite: (id: string) =>
    request<{ ok: boolean }>(`/api/nginx/sites/${id}`, { method: 'DELETE' }),
  previewNginxSite: (id: string) =>
    request<{ config: string }>(`/api/nginx/sites/${id}/preview`),
  allowNginxSiteFirewall: (id: string) =>
    request<SiteFirewallResult>(`/api/nginx/sites/${id}/allow-firewall`, { method: 'POST', headers: { 'X-MSP-Confirm': 'firewall' } }),

  // Certificates & DNS Accounts
  listCerts: () => request<{ items: Certificate[] }>('/api/certs'),
  uploadManualCert: (payload: { name: string; certPem: string; keyPem: string }) =>
    request<Certificate>('/api/certs/manual', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  issueACMECert: (payload: {
    name: string;
    domains: string[];
    email: string;
    challenge: string;
    dnsAccountId?: string;
    providerConfig?: Record<string, string>;
    autoRenew: boolean;
    staging?: boolean;
  }) =>
    request<Certificate>('/api/certs/acme', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateCert: (
    id: string,
    payload: {
      name?: string;
      autoRenew?: boolean;
      acmeEmail?: string;
      challenge?: string;
      dnsAccountId?: string;
    }
  ) =>
    request<Certificate>(`/api/certs/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  renewCert: (id: string) => request<Certificate>(`/api/certs/${id}/renew`, { method: 'POST' }),
  deleteCert: (id: string) => request<{ ok: boolean }>(`/api/certs/${id}`, { method: 'DELETE' }),

  listDNSAccounts: () => request<{ items: DNSAccount[] }>('/api/dns-accounts'),
  createDNSAccount: (payload: {
    name: string;
    provider: string;
    config: Record<string, string>;
    remark?: string;
  }) =>
    request<DNSAccount>('/api/dns-accounts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateDNSAccount: (
    id: string,
    payload: {
      name: string;
      provider: string;
      config: Record<string, string>;
      remark?: string;
    }
  ) =>
    request<DNSAccount>(`/api/dns-accounts/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteDNSAccount: (id: string) =>
    request<{ ok: boolean }>(`/api/dns-accounts/${id}`, { method: 'DELETE' }),

  // SSH
  sshStatus: () => request<SSHStatus>('/api/ssh/status'),
  sshUpdateConfig: (payload: {
    autoStart: boolean;
    listenAddr: string;
    port: number;
    username: string;
    password?: string;
    defaultShell: string;
    workDir: string;
    enableSftp: boolean;
  }) =>
    request<SSHStatus>('/api/ssh/config', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  sshStart: () => request<SSHStatus>('/api/ssh/start', { method: 'POST' }),
  sshStop: () => request<SSHStatus>('/api/ssh/stop', { method: 'POST' }),
  sshKickSession: (id: string) =>
    request<{ ok: boolean }>(`/api/ssh/sessions/${id}/kick`, { method: 'POST' }),

  // Self-update (GitHub Releases)
  updateCheck: () => request<UpdateCheckResult>('/api/update/check'),
  updateStatus: () => request<UpdateStatus>('/api/update/status'),
  updateApply: () => request<UpdateStatus>('/api/update/apply', { method: 'POST' }),
};

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let idx = 0;
  let val = bytes;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`;
}

export function formatUptime(sec: number): string {
  const days = Math.floor(sec / 86400);
  const hours = Math.floor((sec % 86400) / 3600);
  const mins = Math.floor((sec % 3600) / 60);
  if (days > 0) return `${days} 天 ${hours} 小时`;
  if (hours > 0) return `${hours} 小时 ${mins} 分钟`;
  return `${mins} 分钟`;
}

export function formatDate(iso?: string): string {
  if (!iso) return '-';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString('zh-CN', { hour12: false });
}

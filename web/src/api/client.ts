export interface AuthStatus {
  initialized: boolean;
  authenticated: boolean;
  username: string;
  version: string;
}

export interface PlatformCapabilities {
  panelVersion?: string;
  os: string;
  arch: string;
  version: string;
  firewallBackend?: string;
  firewallActive: boolean;
  intrusionBackend?: string;
  features: {
    docker?: boolean;
    selfUpdate: boolean;
    firewall: boolean;
    intrusionProtection: boolean;
    fail2ban: boolean;
    rdp: boolean;
    embeddedSsh: boolean;
    webTerminal: boolean;
    nginx: boolean;
    nginxStatic?: boolean;
    certificates: boolean;
    securityAudit: boolean;
  };
}

export interface Job {
  id: string;
  kind: string;
  resource?: string;
  state: 'running' | 'succeeded' | 'failed' | 'canceled';
  stage?: string;
  progress?: number;
  message?: string;
  error?: string;
  createdAt: string;
  finishedAt?: string;
  lineCount: number;
}

export interface JobLogLine {
  seq: number;
  time: string;
  text: string;
}

export interface DockerStatus {
  installed: boolean;
  running: boolean;
  canStart: boolean;
  version?: string;
  composeVersion?: string;
  containers: number;
  runningContainers: number;
  images: number;
  diagnostic?: string;
}

export interface DockerPort {
  hostIp: string;
  hostPort: number;
  containerPort: number;
  protocol: string;
}

export interface DockerNetwork {
  id: string;
  name: string;
  driver: string;
  scope: string;
}

export interface DockerMount {
  hostPath: string;
  containerPath: string;
  readOnly: boolean;
}

export interface CreateContainerRequest {
  name?: string;
  image: string;
  ports?: DockerPort[];
  volumes?: DockerMount[];
  env?: string[];
  network?: string;
  restartPolicy?: '' | 'no' | 'always' | 'unless-stopped' | 'on-failure';
  cmd?: string[];
}

export interface ContainerEditConfig {
  id: string;
  name: string;
  image: string;
  ports: DockerPort[];
  volumes: DockerMount[];
  env: string[];
  network: string;
  restartPolicy: '' | 'no' | 'always' | 'unless-stopped' | 'on-failure';
  cmd?: string[];
  composeProject?: string;
  running: boolean;
}

export interface ComposeProject {
  name: string;
  status: string;
  running: number;
  total: number;
  configFiles: string[];
  workDir: string;
  managed: boolean;
  adopted: boolean;
}

export interface ComposeContent {
  composeYaml: string;
  envText: string;
}

export interface ComposeFiles extends ComposeContent {
  name: string;
  managed: boolean;
  workDir: string;
  configFile: string;
}

export type ComposeAction = 'up' | 'pull_up' | 'restart' | 'down';
type TerminalOptions = { shell: string; cols: number; rows: number };

export interface DockerContainer {
  id: string;
  name: string;
  image: string;
  state: string;
  status: string;
  ports: DockerPort[];
  cpuPercent?: number;
  memUsed?: number;
  memLimit?: number;
  memPercent?: number;
}

export interface DockerImage {
  id: string;
  repoTags: string[];
  size: number;
  created: number;
  inUse: boolean;
}

export interface DockerInstallRequest {
  mirror: 'official' | 'aliyun' | 'tuna';
  proxyMode: 'direct' | 'panel' | 'custom';
  proxyUrl?: string;
  registryMirrors?: string[];
  configureDaemonProxy?: boolean;
  noProxy?: string;
}

export interface DockerDaemonConfig {
  registryMirrors: string[];
  httpProxy: string;
  httpsProxy: string;
  noProxy: string;
  configFile: string;
  exists: boolean;
  supportsJsonProxy: boolean;
  customConfigFile: boolean;
  hasMirrorFlag: boolean;
  systemdProxyFiles: string[];
  runningContainers: number;
  panelProxyUrl?: string;
  panelProxyAvailable: boolean;
  rawError?: string;
}

export interface DockerDaemonUpdate {
  registryMirrors: string[];
  proxyMode: 'off' | 'panel' | 'custom';
  httpProxy?: string;
  httpsProxy?: string;
  noProxy?: string;
  restart: boolean;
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

export interface Fail2BanBanRecord {
  ip: string;
  bannedAt?: string;
  expiresAt?: string;
  permanent: boolean;
}

export interface Fail2BanJailStatus {
  name: string;
  currentlyFailed: number;
  totalFailed: number;
  currentlyBanned: number;
  totalBanned: number;
  permanentBanned?: number;
  bannedIps: string[];
  bans?: Fail2BanBanRecord[];
}

export interface Fail2BanBanPageItem {
  id?: string;
  ip: string;
  source: string;
  firewallOn: boolean;
  username?: string;
  bannedAt?: string;
  expiresAt?: string;
  permanent: boolean;
}

export interface PaginatedFail2BanBans {
  items: Fail2BanBanPageItem[];
  total: number;
  page: number;
  pageSize: number;
  totalBans: number;
  permanentBans: number;
}

export interface Fail2BanStatus {
  sshPolicy: Fail2BanPolicy;
  managed: boolean;
  policy: Fail2BanPolicy;
  installed: boolean;
  active: boolean;
  jails: string[];
  jailItems: Fail2BanJailStatus[];
  clientIp?: string;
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
  type?: 'proxy' | 'static';
  rootDir?: string;
  indexFiles?: string[];
  spaFallback?: boolean;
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

export interface FleetConfig {
  mode: 'standalone' | 'hub' | 'agent';
  instanceId: string;
  publicUrl?: string;
  hubUrl?: string;
  managedOnly: boolean;
}

export interface NodeSnapshot extends SystemOverview {
  panelVersion: string;
  managedOnly: boolean;
}

export interface FleetNode {
  id: string;
  name: string;
  remark: string;
  revoked: boolean;
  managedOnly: boolean;
  os: string;
  platform: string;
  arch: string;
  panelVersion: string;
  createdAt: string;
  lastSeen?: string;
  status: 'pending' | 'online' | 'stale' | 'offline' | 'revoked';
  connectedAt?: string;
  snapshotAt?: string;
  snapshot?: NodeSnapshot;
}

export interface FleetOverview {
  hubId: string;
  local: NodeSnapshot;
  nodes: FleetNode[];
}

export interface FleetInvitation {
  nodeId: string;
  token: string;
  expiresAt: string;
}

export const hubApi = {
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

  fleetConfig: () => request<FleetConfig>('/api/fleet/config'),
  updateFleetConfig: (payload: { mode?: 'hub' | 'standalone'; publicUrl?: string }) =>
    request<FleetConfig>('/api/fleet/config', { method: 'PUT', body: JSON.stringify(payload) }),
  fleetOverview: () => request<FleetOverview>('/api/fleet/overview'),
  fleetNodes: () => request<{ nodes: FleetNode[] }>('/api/fleet/nodes'),
  createEnrollment: (payload: { name: string; managedOnly: boolean }) =>
    request<FleetInvitation>('/api/fleet/enrollments', { method: 'POST', body: JSON.stringify(payload) }),
  patchNode: (id: string, payload: { name?: string; remark?: string }) =>
    request<{ ok: boolean }>(`/api/fleet/nodes/${encodeURIComponent(id)}`, {
      method: 'PATCH', body: JSON.stringify(payload),
    }),
  revokeNode: (id: string) =>
    request<{ ok: boolean }>(`/api/fleet/nodes/${encodeURIComponent(id)}/revoke`, { method: 'POST' }),
  deleteNode: (id: string) =>
    request<{ ok: boolean }>(`/api/fleet/nodes/${encodeURIComponent(id)}`, { method: 'DELETE' }),
};

export function createNodeClient(nodeId: string | null) {
  const prefix = nodeId ? '/api/nodes/' + encodeURIComponent(nodeId) + '/proxy' : '/api';
  const nodeRequest = <T>(path: string, init?: RequestInit) => request<T>(prefix + path, init);
  const wsURL = (path: string, { shell, cols, rows }: TerminalOptions) => {
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const query = new URLSearchParams({ shell, cols: String(cols), rows: String(rows) });
    return `${protocol}//${window.location.host}${prefix}${path}?${query}`;
  };
  return Object.freeze({
    terminalURL: (options: TerminalOptions) => wsURL('/terminal/ws', options),
    dockerExecURL: (id: string, options: TerminalOptions) =>
      wsURL(`/docker/containers/${encodeURIComponent(id)}/exec/ws`, options),
    capabilities: (signal?: AbortSignal) => nodeRequest<PlatformCapabilities>('/system/capabilities', { signal }),
    jobs: (active = false, signal?: AbortSignal) => nodeRequest<{ items: Job[] }>(`/jobs?active=${active}`, { signal }),
    job: (id: string, after = 0, signal?: AbortSignal) =>
      nodeRequest<{ job: Job; logs: JobLogLine[]; nextSeq: number }>(`/jobs/${encodeURIComponent(id)}?after=${after}`, { signal }),
    cancelJob: (id: string) => nodeRequest<{ ok: boolean }>(`/jobs/${encodeURIComponent(id)}/cancel`, { method: 'POST' }),
    dockerStatus: (signal?: AbortSignal) => nodeRequest<DockerStatus>('/docker/status', { signal }),
    dockerStartService: () => nodeRequest<{ ok: boolean }>('/docker/service/start', { method: 'POST' }),
    dockerInstall: (payload: DockerInstallRequest) =>
      nodeRequest<{ job: Job }>('/docker/install', { method: 'POST', body: JSON.stringify(payload) }),
    dockerDaemonConfig: (signal?: AbortSignal) => nodeRequest<DockerDaemonConfig>('/docker/daemon', { signal }),
    dockerUpdateDaemonConfig: (payload: DockerDaemonUpdate) =>
      nodeRequest<DockerDaemonConfig>('/docker/daemon', { method: 'PUT', body: JSON.stringify(payload) }),
    dockerContainers: (signal?: AbortSignal) => nodeRequest<{ items: DockerContainer[] }>('/docker/containers', { signal }),
    dockerNetworks: (signal?: AbortSignal) => nodeRequest<{ items: DockerNetwork[] }>('/docker/networks', { signal }),
    dockerCreate: (payload: CreateContainerRequest) =>
      nodeRequest<{ id: string }>('/docker/containers', { method: 'POST', body: JSON.stringify(payload) }),
    dockerContainerConfig: (id: string, signal?: AbortSignal) =>
      nodeRequest<ContainerEditConfig>(`/docker/containers/${encodeURIComponent(id)}/config`, { signal }),
    dockerUpdateContainer: (id: string, payload: CreateContainerRequest) =>
      nodeRequest<{ id: string }>(`/docker/containers/${encodeURIComponent(id)}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      }),
    dockerCompose: (signal?: AbortSignal) =>
      nodeRequest<{ items: ComposeProject[]; appsDir: string }>('/docker/compose', { signal }),
    composeFiles: (name: string, signal?: AbortSignal) =>
      nodeRequest<ComposeFiles>(`/docker/compose/${encodeURIComponent(name)}/files`, { signal }),
    composeCreate: (payload: ComposeContent & { name: string; startNow: boolean }) =>
      nodeRequest<{ project: ComposeProject; job?: Job }>('/docker/compose', { method: 'POST', body: JSON.stringify(payload) }),
    composeSave: (name: string, payload: ComposeContent & { adopt?: boolean }) =>
      nodeRequest<{ ok: boolean }>(`/docker/compose/${encodeURIComponent(name)}/files`, { method: 'PUT', body: JSON.stringify(payload) }),
    composeAction: (name: string, action: ComposeAction) =>
      nodeRequest<{ job: Job }>(`/docker/compose/${encodeURIComponent(name)}/action`, { method: 'POST', body: JSON.stringify({ action }) }),
    composeDelete: (name: string) =>
      nodeRequest<{ ok: boolean }>(`/docker/compose/${encodeURIComponent(name)}`, { method: 'DELETE' }),
    dockerAction: (id: string, action: 'start' | 'stop' | 'restart') =>
      nodeRequest<{ ok: boolean }>(`/docker/containers/${encodeURIComponent(id)}/${action}`, { method: 'POST' }),
    dockerRemoveContainer: (id: string, force = false) =>
      nodeRequest<{ ok: boolean }>(`/docker/containers/${encodeURIComponent(id)}?force=${force}`, { method: 'DELETE' }),
    dockerLogs: (id: string, tail = 200, timestamps = false, signal?: AbortSignal) =>
      nodeRequest<{ logs: string }>(`/docker/containers/${encodeURIComponent(id)}/logs?tail=${tail}&timestamps=${timestamps}`, { signal }),
    dockerImages: (signal?: AbortSignal) => nodeRequest<{ items: DockerImage[] }>('/docker/images', { signal }),
    dockerPull: (ref: string) => nodeRequest<{ job: Job }>('/docker/images/pull', {
      method: 'POST', body: JSON.stringify({ ref }),
    }),
    dockerRemoveImage: (id: string, force = false) =>
      nodeRequest<{ ok: boolean }>(`/docker/images/${encodeURIComponent(id)}?force=${force}`, { method: 'DELETE' }),
    dockerPrune: () => nodeRequest<{ deleted: number; spaceReclaimed: number }>('/docker/images/prune', { method: 'POST' }),
    fail2banStatus: (summary = false) =>
      nodeRequest<Fail2BanStatus>(`/system/fail2ban${summary ? '?summary=1' : ''}`),
    fail2banBans: (params: { page?: number; pageSize?: number; search?: string; module?: string } = {}) => {
      const qs = new URLSearchParams();
      if (params.page) qs.set('page', String(params.page));
      if (params.pageSize) qs.set('pageSize', String(params.pageSize));
      if (params.search?.trim()) qs.set('search', params.search.trim());
      if (params.module) qs.set('module', params.module);
      const q = qs.toString();
      return nodeRequest<PaginatedFail2BanBans>(`/system/fail2ban/bans${q ? `?${q}` : ''}`);
    },
    fail2banEvents: (limit = 250) =>
      nodeRequest<{ items: SecurityEvent[]; total: number; stats: SecurityStats }>(`/system/fail2ban/events?limit=${limit}`),
    installFail2Ban: () => nodeRequest<{ ok: boolean }>('/system/fail2ban/install', { method: 'POST' }),
    banFail2BanIP: (jail: string, ip: string) => nodeRequest<{ ok: boolean }>('/system/fail2ban/ban', {
      method: 'POST',
      body: JSON.stringify({ jail, ip }),
    }),
    unbanFail2BanIP: (jail: string, ip: string) => nodeRequest<{ ok: boolean }>('/system/fail2ban/unban', {
      method: 'POST',
      body: JSON.stringify({ jail, ip }),
    }),
    unbanAllFail2Ban: (jail = '') => nodeRequest<{ ok: boolean; removed: number }>('/system/fail2ban/unban-all', {
      method: 'POST',
      body: JSON.stringify(jail ? { jail } : {}),
    }),
    addFail2BanWhitelist: (target: string) => nodeRequest<{ ok: boolean; unbanned: number }>('/system/fail2ban/whitelist', {
      method: 'POST',
      body: JSON.stringify({ target }),
    }),
    removeFail2BanWhitelist: (target: string) => nodeRequest<{ ok: boolean }>('/system/fail2ban/whitelist', {
      method: 'DELETE',
      body: JSON.stringify({ target }),
    }),
    saveJail: (policy: Fail2BanPolicy) => nodeRequest<{ ok: boolean }>('/system/fail2ban/policy', {
      method: 'PUT',
      body: JSON.stringify({ policy }),
    }),
    // Security / Fail2Ban
    securityOverview: () => nodeRequest<SecurityOverview>('/security/overview'),
    securityUpdatePolicy: (policy: SecurityConfig) =>
      nodeRequest<{ ok: boolean; policy: SecurityConfig }>('/security/policy', {
        method: 'PUT',
        body: JSON.stringify(policy),
      }),
    securityEnableAudit: () =>
      nodeRequest<{ ok: boolean; auditStatus: AuditPolicyStatus; message: string }>(
        '/security/audit/enable',
        { method: 'POST' }
      ),
    securitySyncFirewall: () =>
      nodeRequest<{ ok: boolean; message: string }>('/security/firewall/sync', { method: 'POST' }),
    securityEnableFirewall: (payload: {
      profiles: string[];
      autoAllowEssentialPorts: boolean;
    }) =>
      nodeRequest<{
        ok: boolean;
        enabledProfiles: string[];
        createdRules: string[];
        firewallStatus: SecurityFirewallStatus;
        message: string;
      }>('/security/firewall/enable', {
        method: 'POST',
        body: JSON.stringify(payload),
      }),
    listBans: (namespace = '') =>
      nodeRequest<{ items: BanEntry[]; total?: number }>(
        `/security/bans${namespace ? `?namespace=${encodeURIComponent(namespace)}` : ''}`
      ),
    createBan: (payload: {
      target: string;
      durationSeconds: number;
      blockScope: 'all' | 'port';
      targetPort?: number;
      reason?: string;
      firewallSync?: boolean;
    }) =>
      nodeRequest<BanEntry>('/security/bans', {
        method: 'POST',
        body: JSON.stringify(payload),
      }),
    makeBanPermanent: (id: string) =>
      nodeRequest<BanEntry>(`/security/bans/${id}/permanent`, { method: 'POST' }),
    deleteBanById: (id: string) =>
      nodeRequest<{ ok: boolean }>(`/security/bans/${id}`, { method: 'DELETE' }),
    unban: (namespace: string, ip: string) =>
      nodeRequest<{ ok: boolean }>('/security/bans', {
        method: 'DELETE',
        body: JSON.stringify({ namespace, ip }),
      }),
    unbanAll: () =>
      nodeRequest<{ ok: boolean; removed: number }>('/security/bans', {
        method: 'DELETE',
        body: JSON.stringify({ all: true }),
      }),
    listWhitelist: () =>
      nodeRequest<{ items: WhitelistEntry[]; ignorePrivateIps: boolean; clientIp: string }>(
        '/security/whitelist'
      ),
    addWhitelist: (target: string, remark = '') =>
      nodeRequest<{ entry: WhitelistEntry; unbanned: number }>('/security/whitelist', {
        method: 'POST',
        body: JSON.stringify({ target, remark }),
      }),
    deleteWhitelist: (id: string) =>
      nodeRequest<{ ok: boolean }>(`/security/whitelist/${id}`, { method: 'DELETE' }),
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
      return nodeRequest<{ items: SecurityEvent[]; total: number }>(
        `/security/events${q ? `?${q}` : ''}`
      );
    },
    clearSecurityEvents: () =>
      nodeRequest<{ ok: boolean }>('/security/events', { method: 'DELETE' }),

    // RDP Remote Desktop
    rdpStatus: () => nodeRequest<RDPStatus>('/rdp/status'),
    rdpChangePort: (payload: { port: number; allowFirewall: boolean; restartService: boolean }) =>
      nodeRequest<RDPChangePortResult>('/rdp/port', {
        method: 'PUT',
        body: JSON.stringify(payload),
      }),
    rdpRestart: () =>
      nodeRequest<{ ok: boolean; status: RDPStatus; message: string }>('/rdp/restart', {
        method: 'POST',
      }),
    rdpDisconnectSession: (sessionId: number) =>
      nodeRequest<{ ok: boolean }>(`/rdp/sessions/${sessionId}/disconnect`, { method: 'POST' }),
    rdpLogoffSession: (sessionId: number) =>
      nodeRequest<{ ok: boolean }>(`/rdp/sessions/${sessionId}/logoff`, { method: 'POST' }),
    rdpHistory: (limit = 100) =>
      nodeRequest<{ items: RDPLoginHistoryEntry[]; total: number }>(`/rdp/history?limit=${limit}`),
    rdpAccounts: () => nodeRequest<RDPAccountsOverview>('/rdp/accounts'),
    rdpUpdateLockoutPolicy: (payload: LockoutPolicy) =>
      nodeRequest<{ ok: boolean; policy: LockoutPolicy; message: string }>(
        '/rdp/accounts/lockout-policy',
        {
          method: 'PUT',
          body: JSON.stringify(payload),
        }
      ),
    rdpUnlockAccount: (username: string) =>
      nodeRequest<{ ok: boolean; message: string }>('/rdp/accounts/unlock', {
        method: 'POST',
        body: JSON.stringify({ username }),
      }),

    // Dashboard & Settings
    dashboard: () => nodeRequest<DashboardData>('/dashboard'),
    getSettings: () => nodeRequest<SettingsData>('/settings'),
    updateSettings: (listenAddr: string, port: number) =>
      nodeRequest<{ ok: boolean; message: string }>('/settings', {
        method: 'PUT',
        body: JSON.stringify({ listenAddr, port }),
      }),
    updateProxySettings: (mode: 'auto' | 'custom' | 'direct', url: string) =>
      nodeRequest<{ ok: boolean; proxy: ProxyConfig; message: string }>('/settings/proxy', {
        method: 'PUT',
        body: JSON.stringify({ mode, url }),
      }),

    // Firewall
    listFirewallRules: () => nodeRequest<{ items: FirewallRule[]; isAdmin: boolean }>('/firewall/rules'),
    createFirewallRule: (payload: Partial<FirewallRule>) =>
      nodeRequest<FirewallRule>('/firewall/rules', {
        method: 'POST',
        body: JSON.stringify(payload),
      }),
    updateFirewallRule: (id: string, payload: Partial<FirewallRule>) =>
      nodeRequest<FirewallRule>(`/firewall/rules/${id}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      }),
    toggleFirewallRule: (id: string, enabled: boolean) =>
      nodeRequest<FirewallRule>(`/firewall/rules/${id}/toggle`, {
        method: 'POST',
        body: JSON.stringify({ enabled }),
      }),
    deleteFirewallRule: (id: string) =>
      nodeRequest<{ ok: boolean }>(`/firewall/rules/${id}`, { method: 'DELETE' }),
    listListeningPorts: () => nodeRequest<{ items: ListeningPort[]; isAdmin: boolean }>('/firewall/ports'),
    listSystemFirewallRules: () => nodeRequest<{ items: SystemFirewallRule[] }>('/firewall/system-rules'),
    changeSystemRule: (id: string, rule?: Partial<FirewallRule>) =>
      nodeRequest<{ ok: boolean }>(`/firewall/system-rules/${encodeURIComponent(id)}`, {
        method: rule ? 'PUT' : 'DELETE',
        body: rule ? JSON.stringify(rule) : undefined,
      }),

    // Nginx
    nginxStatus: () => nodeRequest<NginxStatus>('/nginx/status'),
    installNginx: () => nodeRequest<NginxStatus>('/nginx/install', { method: 'POST' }),
    nginxStart: () => nodeRequest<NginxStatus>('/nginx/start', { method: 'POST' }),
    nginxStop: () => nodeRequest<NginxStatus>('/nginx/stop', { method: 'POST' }),
    nginxRestart: () => nodeRequest<NginxStatus>('/nginx/restart', { method: 'POST' }),
    nginxReload: () => nodeRequest<NginxStatus>('/nginx/reload', { method: 'POST' }),
    nginxTest: () => nodeRequest<{ ok: boolean; output: string }>('/nginx/test', { method: 'POST' }),
    nginxSettings: (autoStart: boolean, customPath?: string) =>
      nodeRequest<NginxStatus>('/nginx/settings', {
        method: 'PUT',
        body: JSON.stringify(
          customPath === undefined ? { autoStart } : { autoStart, customPath }
        ),
      }),
    nginxLogs: (type: 'access' | 'error', lines = 200) =>
      nodeRequest<{ type: string; content: string }>(`/nginx/logs?type=${type}&lines=${lines}`),
    listNginxSites: () =>
      nodeRequest<{ items: ProxySite[]; status: NginxStatus; isAdmin?: boolean }>('/nginx/sites'),
    createNginxSite: (payload: ProxySiteInput) =>
      nodeRequest<ProxySiteMutationResult>('/nginx/sites', {
        method: 'POST',
        body: JSON.stringify(payload),
      }),
    updateNginxSite: (id: string, payload: ProxySiteInput) =>
      nodeRequest<ProxySiteMutationResult>(`/nginx/sites/${id}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      }),
    deleteNginxSite: (id: string) =>
      nodeRequest<{ ok: boolean }>(`/nginx/sites/${id}`, { method: 'DELETE' }),
    previewNginxSite: (id: string) =>
      nodeRequest<{ config: string }>(`/nginx/sites/${id}/preview`),
    allowNginxSiteFirewall: (id: string) =>
      nodeRequest<SiteFirewallResult>(`/nginx/sites/${id}/allow-firewall`, { method: 'POST' }),

    // Certificates & DNS Accounts
    listCerts: () => nodeRequest<{ items: Certificate[] }>('/certs'),
    uploadManualCert: (payload: { name: string; certPem: string; keyPem: string }) =>
      nodeRequest<Certificate>('/certs/manual', {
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
      nodeRequest<Certificate>('/certs/acme', {
        method: 'POST',
        body: JSON.stringify(payload),
      }),
    issueACMECertAsync: (payload: {
      name: string;
      domains: string[];
      email: string;
      challenge: string;
      dnsAccountId?: string;
      providerConfig?: Record<string, string>;
      autoRenew: boolean;
      staging?: boolean;
    }) =>
      nodeRequest<{ job: Job }>('/certs/acme/async', {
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
      nodeRequest<Certificate>(`/certs/${id}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      }),
    renewCert: (id: string) => nodeRequest<Certificate>(`/certs/${id}/renew`, { method: 'POST' }),
    renewCertAsync: (id: string) =>
      nodeRequest<{ job: Job }>(`/certs/${id}/renew/async`, { method: 'POST' }),
    deleteCert: (id: string) => nodeRequest<{ ok: boolean }>(`/certs/${id}`, { method: 'DELETE' }),

    listDNSAccounts: () => nodeRequest<{ items: DNSAccount[] }>('/dns-accounts'),
    createDNSAccount: (payload: {
      name: string;
      provider: string;
      config: Record<string, string>;
      remark?: string;
    }) =>
      nodeRequest<DNSAccount>('/dns-accounts', {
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
      nodeRequest<DNSAccount>(`/dns-accounts/${id}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      }),
    deleteDNSAccount: (id: string) =>
      nodeRequest<{ ok: boolean }>(`/dns-accounts/${id}`, { method: 'DELETE' }),

    // SSH
    sshStatus: () => nodeRequest<SSHStatus>('/ssh/status'),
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
      nodeRequest<SSHStatus>('/ssh/config', {
        method: 'PUT',
        body: JSON.stringify(payload),
      }),
    sshStart: () => nodeRequest<SSHStatus>('/ssh/start', { method: 'POST' }),
    sshStop: () => nodeRequest<SSHStatus>('/ssh/stop', { method: 'POST' }),
    sshKickSession: (id: string) =>
      nodeRequest<{ ok: boolean }>(`/ssh/sessions/${id}/kick`, { method: 'POST' }),

    // Self-update (GitHub Releases)
    updateCheck: () => nodeRequest<UpdateCheckResult>('/update/check'),
    updateStatus: () => nodeRequest<UpdateStatus>('/update/status'),
    updateApply: () => nodeRequest<UpdateStatus>('/update/apply', { method: 'POST' }),
  });
}

export type NodeClient = ReturnType<typeof createNodeClient>;
export const api = createNodeClient(null);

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

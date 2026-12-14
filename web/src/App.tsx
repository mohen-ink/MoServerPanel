import React, { useEffect, useState } from 'react';
import {
  Box,
  ChevronRight,
  Globe,
  KeyRound,
  LayoutDashboard,
  Loader2,
  LogOut,
  Menu,
  Monitor,
  MonitorCog,
  Moon,
  Server,
  Network,
  Settings,
  Shield,
  ShieldAlert,
  Sun,
  Terminal,
  TerminalSquare,
  X,
} from 'lucide-react';
import { AuthStatus, FleetConfig, FleetNode, hubApi } from './api/client';
import { NodeProvider, useNode } from './contexts/NodeContext';
import { NodeSwitcher } from './components/NodeSwitcher';
import { SetupPage } from './pages/SetupPage';
import { LoginPage } from './pages/LoginPage';
import { DashboardPage } from './pages/DashboardPage';
const DockerPage = React.lazy(() => import('./pages/DockerPage').then(module => ({ default: module.DockerPage })));
import { FleetPage } from './pages/FleetPage';
import { FirewallPage } from './pages/FirewallPage';
import { SecurityPage } from './pages/SecurityPage';
import { LinuxSecurityPage } from './pages/LinuxSecurityPage';
import { NginxPage } from './pages/NginxPage';
import { CertsPage } from './pages/CertsPage';
import { RdpPage } from './pages/RdpPage';
import { SshPage } from './pages/SshPage';
const TerminalPage = React.lazy(() => import('./pages/TerminalPage').then(module => ({default: module.TerminalPage})));
import { SettingsPage } from './pages/SettingsPage';
import { Button, cn, EmptyState, IconButton, Loading, useToast } from './components/UI';
import { ThemeMode, useTheme } from './components/theme';

const navGroups = [
  {
    title: '概览',
    items: [
      { key: 'fleet', label: '多机总览', icon: Network },
      { key: 'dashboard', label: '系统概览', icon: LayoutDashboard },
    ],
  },
  {
    title: '网络与安全',
    items: [
      { key: 'firewall', label: '端口通行', icon: Shield },
      { key: 'security', label: '入侵防护', icon: ShieldAlert },
      { key: 'nginx', label: 'Nginx 网站', icon: Globe },
      { key: 'certs', label: 'SSL 证书', icon: KeyRound },
      { key: 'docker', label: 'Docker 容器', icon: Box },
    ],
  },
  {
    title: '远程运维',
    items: [
      { key: 'rdp', label: '远程桌面', icon: MonitorCog },
      { key: 'ssh', label: 'SSH 服务', icon: Terminal },
      { key: 'terminal', label: '网页终端', icon: TerminalSquare },
    ],
  },
  {
    title: '系统',
    items: [{ key: 'settings', label: '面板设置', icon: Settings }],
  },
];

const THEME_CYCLE: ThemeMode[] = ['light', 'dark', 'system'];
const THEME_META: Record<ThemeMode, { icon: typeof Sun; title: string }> = {
  light: { icon: Sun, title: '浅色模式' },
  dark: { icon: Moon, title: '深色模式' },
  system: { icon: Monitor, title: '跟随系统' },
};

export default function App() {
  const [auth, setAuth] = useState<AuthStatus | null>(null);
  const theme = useTheme();

  const checkAuth = async () => {
    try {
      const st = await hubApi.authStatus();
      setAuth(st);
    } catch {
      setAuth({ initialized: true, authenticated: false, username: '', version: '' });
    }
  };

  useEffect(() => {
    checkAuth();
  }, []);

  if (!auth) {
    return (
      <div className="min-h-screen flex flex-col items-center justify-center gap-3 bg-canvas text-fg">
        <div className="h-9 w-9 rounded-lg bg-gradient-to-br from-brand to-[#6366f1] text-white grid place-items-center shadow-sm">
          <Server className="w-5 h-5" />
        </div>
        <div className="flex items-center gap-2 text-[13px] text-fg-3">
          <Loader2 className="w-4 h-4 animate-spin" />
          <span>正在连接 MoServerPanel...</span>
        </div>
      </div>
    );
  }

  if (!auth.initialized) {
    return (
      <SetupPage
        onDone={(username) =>
          setAuth({ ...auth, initialized: true, authenticated: true, username })
        }
      />
    );
  }

  if (!auth.authenticated) {
    return (
      <LoginPage
        onSuccess={(username) => setAuth({ ...auth, authenticated: true, username })}
      />
    );
  }

  const handleLogout = async () => {
    await hubApi.logout();
    setAuth({ ...auth, authenticated: false });
  };

  return <AuthenticatedPanel auth={auth} handleLogout={handleLogout} theme={theme} />;
}

function nodeFromURL() {
  return new URLSearchParams(window.location.search).get('node') || null;
}

interface PanelProps {
  auth: AuthStatus;
  handleLogout: () => void;
  theme: ReturnType<typeof useTheme>;
}

function AuthenticatedPanel(props: PanelProps) {
  const [tab, setTab] = useState('dashboard');
  const [selectedId, setSelectedId] = useState(nodeFromURL);
  const [fleet, setFleet] = useState<FleetConfig | null>(null);
  const [nodes, setNodes] = useState<FleetNode[]>();
  const [error, setError] = useState('');
  const [retry, setRetry] = useState(0);

  useEffect(() => {
    let disposed = false;
    setError('');
    hubApi.fleetConfig().then(config => {
      if (!disposed) setFleet(config);
    }).catch(err => { if (!disposed) setError(err.message); });
    return () => { disposed = true; };
  }, [retry]);

  const isHub = fleet?.mode === 'hub';
  const viewingFleet = tab === 'fleet';
  useEffect(() => {
    if (!isHub || viewingFleet) return;
    let disposed = false;
    let timer: number;
    const refresh = async () => {
      try {
        const { nodes } = await hubApi.fleetNodes();
        if (!disposed) setNodes(nodes);
      } catch (err: any) {
        if (!disposed) setError(err.message);
      } finally {
        if (!disposed) timer = window.setTimeout(refresh, 15000);
      }
    };
    refresh();
    return () => {
      disposed = true;
      window.clearTimeout(timer);
    };
  }, [isHub, viewingFleet, retry]);

  useEffect(() => {
    const sync = () => {
      setSelectedId(nodeFromURL());
      setTab(current => current === 'fleet' ? 'dashboard' : current);
    };
    window.addEventListener('popstate', sync);
    return () => window.removeEventListener('popstate', sync);
  }, []);

  const selectNode = (id: string | null) => {
    if (id === selectedId) return;
    const url = new URL(window.location.href);
    if (id) url.searchParams.set('node', id);
    else url.searchParams.delete('node');
    window.history.pushState(null, '', url);
    setSelectedId(id);
  };

  if (!fleet || (isHub && selectedId && !nodes)) {
    if (!error) return <Loading />;
    return <EmptyState icon={Server} title={error} action={<Button onClick={() => setRetry(r => r + 1)}>重试</Button>} />;
  }
  const available = isHub ? (nodes ?? []).filter(n => !n.revoked) : undefined;
  const nodeId = isHub ? selectedId : null;
  const node = available?.find(n => n.id === nodeId);
  if (nodeId && !node) {
    return <EmptyState icon={Server} title="节点不存在或已吊销" action={<Button onClick={() => selectNode(null)}>返回本机</Button>} />;
  }
  return (
    <div key={nodeId ?? 'local'}>
      <NodeProvider node={node}>
        <Workspace {...props} tab={tab} setTab={setTab} nodes={available} selectNode={selectNode}
          fleet={fleet} onNodesChange={setNodes} onFleetChange={config => {
            selectNode(null);
            setFleet(config);
            if (config.mode !== 'hub') setNodes(undefined);
          }} />
      </NodeProvider>
    </div>
  );
}

interface WorkspaceProps extends PanelProps {
  fleet: FleetConfig;
  onFleetChange: (config: FleetConfig) => void;
  onNodesChange: (nodes: FleetNode[]) => void;
  tab: string;
  setTab: (tab: string) => void;
  nodes?: FleetNode[];
  selectNode: (id: string | null) => void;
}

function Workspace({ auth, handleLogout, theme, tab, setTab, nodes, selectNode, fleet, onFleetChange, onNodesChange }: WorkspaceProps) {
  const { nodeId, nodeName, isRemote, capabilities, capabilitiesLoading, capabilitiesError, reloadCapabilities } = useNode();
  const version = capabilities?.panelVersion || (isRemote ? nodes?.find(n => n.id === nodeId)?.panelVersion : auth.version);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const { mode, setMode } = theme;
  const { dismissConfirm } = useToast();
  // Also dismiss pending actions on browser navigation, revocation and logout.
  React.useLayoutEffect(() => dismissConfirm, [dismissConfirm]);

  const supportedNavGroups = navGroups.map((group) => ({
    ...group,
    items: group.items.filter((item) => {
      const features = capabilities?.features;
      if (item.key === 'fleet') return fleet.mode === 'hub';
      if (!features) return item.key === 'dashboard';
      if (item.key === 'firewall') return features.firewall;
      if (item.key === 'security') return features.securityAudit || features.intrusionProtection;
      if (item.key === 'nginx') return features.nginx;
      if (item.key === 'certs') return features.certificates;
      if (item.key === 'docker') return features.docker;
      if (item.key === 'rdp') return features.rdp;
      if (item.key === 'ssh') return features.embeddedSsh;
      if (item.key === 'terminal') return features.webTerminal;
      return true;
    }),
  })).filter((group) => group.items.length > 0);
  const supportedItems = supportedNavGroups.flatMap((group) => group.items);
  const currentItem = supportedItems.find(i => i.key === tab) ?? supportedItems.find(i => i.key === 'dashboard')!;
  const activeTab = currentItem.key;
  const themeMeta = THEME_META[mode];
  const cycleTheme = () => {
    const idx = THEME_CYCLE.indexOf(mode);
    setMode(THEME_CYCLE[(idx + 1) % THEME_CYCLE.length]);
  };

  const selectTab = (key: string) => {
    if (key === 'fleet') selectNode(null);
    setTab(key);
    setMobileNavOpen(false);
  };

  const renderSidebarContent = (isMobile = false) => (
    <>
      <div className="h-14 px-4 flex items-center justify-between gap-2 border-b border-line shrink-0">
        <div className="flex items-center gap-2.5 min-w-0">
          <div className="h-7 w-7 rounded-lg bg-gradient-to-br from-brand to-[#6366f1] text-white grid place-items-center shadow-sm shrink-0">
            <Server className="w-4 h-4" />
          </div>
          <div className="min-w-0">
            <div className="text-sm font-semibold tracking-tight text-fg truncate">
              MoServerPanel
            </div>
            <div className="text-[11px] text-fg-3 leading-none mt-0.5">
              {version ? `v${version}` : '—'}
            </div>
          </div>
        </div>
        {isMobile && (
          <IconButton
            icon={X}
            title="关闭导航菜单"
            size="sm"
            onClick={() => setMobileNavOpen(false)}
          />
        )}
      </div>

      {nodes && <NodeSwitcher nodes={nodes} onSelect={id => {
        selectNode(id);
        if (tab === 'fleet') setTab('dashboard');
        setMobileNavOpen(false);
      }} />}

      <nav className="flex-1 overflow-y-auto px-3 py-3">
        {supportedNavGroups.map((group, groupIdx) => (
          <div key={group.title}>
            <div
              className={cn(
                'px-3 pb-1.5 text-[11px] font-medium text-fg-3',
                groupIdx === 0 ? 'pt-1' : 'pt-4'
              )}
            >
              {group.title}
            </div>
            <div className="space-y-0.5">
              {group.items.map((item) => {
                const Icon = item.icon;
                const active = activeTab === item.key;
                return (
                  <button
                    key={item.key}
                    type="button"
                    onClick={() => selectTab(item.key)}
                    className={cn(
                      'w-full h-9 px-3 rounded-md flex items-center gap-2.5 text-[13px] transition-colors cursor-pointer',
                      active
                        ? 'bg-brand-soft text-brand-fg font-medium'
                        : 'text-fg-2 hover:bg-surface-2 hover:text-fg'
                    )}
                  >
                    <Icon className="w-4 h-4 shrink-0" />
                    <span className="truncate">{item.label}</span>
                  </button>
                );
              })}
            </div>
          </div>
        ))}
      </nav>

      <div className="p-3 border-t border-line shrink-0">
        <div className="flex items-center justify-between gap-2 px-2 py-1.5 rounded-lg bg-surface-2/60 border border-line">
          <div className="flex items-center gap-2.5 min-w-0">
            <div className="h-8 w-8 rounded-full bg-brand-soft text-brand-fg text-xs font-semibold grid place-items-center shrink-0">
              {(auth.username || 'A').slice(0, 1).toUpperCase()}
            </div>
            <div className="min-w-0">
              <div className="text-[13px] font-medium text-fg truncate">{auth.username}</div>
              <div className="text-[11px] text-fg-3 leading-none mt-0.5">管理员</div>
            </div>
          </div>
          <IconButton icon={LogOut} tone="danger" title="退出登录" onClick={handleLogout} />
        </div>
      </div>
    </>
  );

  return (
    <div className="flex h-screen overflow-hidden bg-canvas text-fg">
      {/* Desktop Sidebar */}
      <aside className="hidden lg:flex w-[232px] shrink-0 bg-surface border-r border-line flex-col">
        {renderSidebarContent(false)}
      </aside>

      {/* Mobile Drawer */}
      {mobileNavOpen && (
        <div className="fixed inset-0 z-40 flex lg:hidden">
          <div
            onClick={() => setMobileNavOpen(false)}
            className="fixed inset-0 bg-black/45 dark:bg-black/60 backdrop-blur-[2px] animate-overlay"
          />
          <aside className="relative z-10 w-[232px] h-full bg-surface border-r border-line flex flex-col shadow-2xl">
            {renderSidebarContent(true)}
          </aside>
        </div>
      )}

      {/* Main Column */}
      <div className="flex-1 min-w-0 flex flex-col">
        <header className="h-14 shrink-0 flex items-center justify-between px-4 lg:px-8 border-b border-line bg-surface/80 backdrop-blur">
          <div className="flex items-center gap-2 text-[13px] min-w-0">
            <IconButton
              icon={Menu}
              title="打开导航菜单"
              onClick={() => setMobileNavOpen(true)}
              className="lg:hidden mr-1"
            />
            {isRemote ? (
              <span className="truncate text-brand-fg" title={nodeName}>{nodeName}{version && ` · v${version}`}</span>
            ) : <span className="text-fg-3 hidden sm:inline">MoServerPanel</span>}
            <ChevronRight className={cn('w-3.5 h-3.5 text-fg-3 shrink-0', !isRemote && 'hidden sm:inline')} />
            <span className="text-fg font-medium shrink-0">{currentItem.label}</span>
          </div>

          <div className="flex items-center gap-1">
            <IconButton
              icon={themeMeta.icon}
              title={themeMeta.title}
              onClick={cycleTheme}
            />
          </div>
        </header>

        <main className="flex-1 overflow-y-auto">
          <div key={`${nodeId ?? 'local'}:${activeTab}`} className="animate-page mx-auto w-full max-w-[1400px] px-4 py-6 lg:px-8">
            {activeTab === 'fleet' ? (
              <FleetPage config={fleet} onNodesChange={onNodesChange} onNavigate={(node, page) => {
                if (node && !nodes?.some(n => n.id === node.id)) onNodesChange([...(nodes ?? []), node]);
                selectNode(node?.id ?? null);
                setTab(page);
              }} />
            ) : capabilitiesLoading && !capabilities ? <Loading /> : capabilitiesError ? (
              <EmptyState icon={Server} title={capabilitiesError} action={<Button onClick={reloadCapabilities}>重试</Button>} />
            ) : (
              <>
                {activeTab === 'dashboard' && <DashboardPage onNavigate={setTab} />}
                {activeTab === 'firewall' && <FirewallPage />}
                {activeTab === 'security' && (capabilities?.os === 'linux' ? <LinuxSecurityPage /> : <SecurityPage onNavigate={setTab} />)}
                {activeTab === 'nginx' && <NginxPage linux={capabilities?.os === 'linux'} firewall={!!capabilities?.features.firewall} />}
                {activeTab === 'certs' && <CertsPage />}
                {activeTab === 'docker' && <React.Suspense fallback={<Loading />}><DockerPage /></React.Suspense>}
                {activeTab === 'rdp' && <RdpPage onNavigate={setTab} />}
                {activeTab === 'ssh' && <SshPage />}
                {activeTab === 'terminal' && <React.Suspense fallback="正在加载终端…"><TerminalPage /></React.Suspense>}
                {activeTab === 'settings' && <SettingsPage linux={capabilities?.os === 'linux'} selfUpdate={!!capabilities?.features.selfUpdate}
                  fleet={fleet} onFleetChange={onFleetChange} />}
              </>
            )}
          </div>
        </main>
      </div>
    </div>
  );
}

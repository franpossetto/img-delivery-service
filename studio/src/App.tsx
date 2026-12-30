import { useCallback, useEffect, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  ChevronsUpDown,
  Database,
  FolderKanban,
  KeyRound,
  Layers,
  Lock,
  LogOut,
  Play,
  Rocket,
  Sparkles,
  Workflow,
  XCircle,
} from 'lucide-react';
import { api } from './api';
import { ApiClientError, AppConfig, ProviderProfile, StorageConnection } from './types';
import { WizardView } from './components/WizardView';
import { StorageView } from './components/StorageView';
import { TemplatesView } from './components/TemplatesView';
import { PlaygroundView } from './components/PlaygroundView';
import { AppsKeysView } from './components/AppsKeysView';
import { MetricsView } from './components/MetricsView';
import { ProjectsView } from './components/ProjectsView';
import { ProjectCanvasView } from './components/ProjectCanvasView';

type Tab = 'projects' | 'canvas' | 'wizard' | 'storage' | 'templates' | 'playground' | 'metrics' | 'keys';

interface NavItem {
  id: Tab;
  label: string;
  icon: typeof Rocket;
  adminOnly?: boolean;
  group: 'project' | 'service';
}

const NAV_ITEMS: NavItem[] = [
  { id: 'canvas', label: 'Canvas', icon: Workflow, adminOnly: true, group: 'project' },
  { id: 'templates', label: 'Transform Pipeline', icon: Layers, adminOnly: true, group: 'project' },
  { id: 'playground', label: 'Playground', icon: Play, group: 'project' },
  { id: 'metrics', label: 'Request Metrics', icon: Activity, adminOnly: true, group: 'project' },
  { id: 'keys', label: 'Settings & Keys', icon: KeyRound, adminOnly: true, group: 'project' },
  { id: 'projects', label: 'All Projects', icon: FolderKanban, adminOnly: true, group: 'service' },
  { id: 'storage', label: 'Storage Connections', icon: Database, adminOnly: true, group: 'service' },
  { id: 'wizard', label: 'Setup Wizard', icon: Rocket, adminOnly: true, group: 'service' },
];

export function App() {
  const [adminToken, setAdminToken] = useState<string>(() => sessionStorage.getItem('img_studio_admin_token') ?? '');
  const [tokenInput, setTokenInput] = useState(adminToken);
  const [appKey, setAppKey] = useState<string>(() => sessionStorage.getItem('img_studio_app_key') ?? '');
  const [, setAppKeys] = useState<Record<string, string>>(() => {
    try {
      return JSON.parse(sessionStorage.getItem('img_studio_app_keys') ?? '{}') as Record<string, string>;
    } catch {
      return {};
    }
  });
  const [activeAppId, setActiveAppId] = useState<string>(() => sessionStorage.getItem('img_studio_active_app') ?? '');

  const [tab, setTab] = useState<Tab>('projects');
  const [providers, setProviders] = useState<ProviderProfile[]>([]);
  const [connections, setConnections] = useState<StorageConnection[]>([]);
  const [apps, setApps] = useState<AppConfig[]>([]);
  const [readyStatus, setReadyStatus] = useState<'ok' | 'down' | 'checking'>('checking');
  const [readonlyMode, setReadonlyMode] = useState(false);
  const [authError, setAuthError] = useState<string | null>(null);
  const [toast, setToast] = useState<{ kind: 'success' | 'error'; msg: string } | null>(null);
  const [initialized, setInitialized] = useState(false);
  const [openCreateNonce, setOpenCreateNonce] = useState(0);

  const notify = useCallback((kind: 'success' | 'error', msg: string) => {
    setToast({ kind, msg });
    setTimeout(() => setToast(null), 4000);
  }, []);

  const updateAppKey = useCallback(
    (val: string, forAppId?: string) => {
      setAppKey(val);
      sessionStorage.setItem('img_studio_app_key', val);
      const targetId = forAppId ?? activeAppId;
      if (targetId) {
        setAppKeys((prev) => {
          const next = { ...prev, [targetId]: val };
          sessionStorage.setItem('img_studio_app_keys', JSON.stringify(next));
          return next;
        });
      }
    },
    [activeAppId],
  );

  const selectProject = useCallback((id: string, goTo?: Tab) => {
    setActiveAppId(id);
    sessionStorage.setItem('img_studio_active_app', id);
    setAppKeys((prev) => {
      const saved = prev[id] ?? '';
      setAppKey(saved);
      sessionStorage.setItem('img_studio_app_key', saved);
      return prev;
    });
    if (goTo) setTab(goTo);
  }, []);

  const refreshAdmin = useCallback(
    async (tokenOverride?: string) => {
      const token = tokenOverride ?? adminToken;
      if (!token) return;
      setAuthError(null);
      setReadonlyMode(false);
      try {
        const provs = await api.listProviders(token);
        setProviders(provs);
        try {
          const [conns, appList] = await Promise.all([api.listConnections(token), api.listApps(token)]);
          setConnections(conns);
          setApps(appList);
          if (!initialized) {
            setInitialized(true);
            if (appList.length > 0 && (!activeAppId || !appList.some((a) => a.id === activeAppId))) {
              setActiveAppId(appList[0].id);
              sessionStorage.setItem('img_studio_active_app', appList[0].id);
            }
            if (conns.length === 0 || appList.length === 0) {
              setTab('wizard');
            } else {
              setTab('canvas');
            }
          }
        } catch (err) {
          if (err instanceof ApiClientError && err.code === 'ADMIN_READONLY') {
            setReadonlyMode(true);
            setTab('playground');
          } else {
            throw err;
          }
        }
      } catch (err) {
        if (err instanceof ApiClientError && (err.status === 401 || err.status === 503)) {
          setAuthError(err.message);
        } else {
          notify('error', err instanceof Error ? err.message : 'Failed to load admin state');
        }
      }
    },
    [adminToken, activeAppId, initialized, notify],
  );

  useEffect(() => {
    void api
      .readyz()
      .then((res) => setReadyStatus(res.status === 'ready' ? 'ok' : 'down'))
      .catch(() => setReadyStatus('down'));
  }, []);

  useEffect(() => {
    if (adminToken) {
      void refreshAdmin(adminToken);
    }
  }, [adminToken, refreshAdmin]);

  function handleConnect(e: React.FormEvent) {
    e.preventDefault();
    const trimmed = tokenInput.trim();
    sessionStorage.setItem('img_studio_admin_token', trimmed);
    setAdminToken(trimmed);
  }

  function handleSignOut() {
    sessionStorage.removeItem('img_studio_admin_token');
    setAdminToken('');
    setTokenInput('');
    setInitialized(false);
  }

  const activeNav = NAV_ITEMS.find((i) => i.id === tab);
  const activeApp = apps.find((a) => a.id === activeAppId) ?? apps[0];

  const renderNavGroup = (group: NavItem['group'], title: string) => {
    const items = NAV_ITEMS.filter(
      (item) =>
        item.group === group &&
        !(readonlyMode && item.adminOnly) &&
        !(item.id === 'wizard' && apps.length > 0),
    );
    if (items.length === 0) return null;
    return (
      <div className="space-y-0.5">
        <div className="px-2.5 pb-1 text-[10px] font-medium uppercase tracking-wider text-zinc-500">{title}</div>
        {items.map((item) => {
          const Icon = item.icon;
          const active = tab === item.id;
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => setTab(item.id)}
              className={`group relative flex w-full items-center gap-2.5 rounded-md px-2.5 py-1.5 text-[13px] font-medium transition-colors ${
                active
                  ? 'bg-white/[0.08] text-white'
                  : 'text-zinc-400 hover:bg-white/[0.04] hover:text-zinc-200'
              }`}
            >
              {active && (
                <span className="absolute left-0 top-1.5 bottom-1.5 w-[2px] rounded-full bg-violet-400" />
              )}
              <Icon className={`h-3.5 w-3.5 shrink-0 ${active ? 'text-violet-400' : 'text-zinc-500 group-hover:text-zinc-300'}`} />
              <span className="truncate">{item.label}</span>
            </button>
          );
        })}
      </div>
    );
  };

  return (
    <div className="min-h-screen flex flex-col bg-[#0b0b0f] text-zinc-100">
      {/* Compact Edge-to-Edge Top Bar with Supabase-style Project Switcher */}
      <header className="sticky top-0 z-30 flex h-12 shrink-0 items-center justify-between border-b border-white/[0.07] bg-[#0d0e13]/95 px-4 backdrop-blur-md">
        <div className="flex items-center gap-2 text-[13px] min-w-0">
          <button
            type="button"
            onClick={() => !readonlyMode && setTab('projects')}
            className="flex items-center gap-2 font-semibold tracking-tight text-white hover:text-violet-300 transition shrink-0"
          >
            <div className="flex h-6 w-6 items-center justify-center rounded-md bg-violet-500/15 text-violet-400 ring-1 ring-violet-500/30">
              <Sparkles className="h-3.5 w-3.5" />
            </div>
            <span>img-delivery</span>
          </button>

          {adminToken && !authError && (
            <>
              <span className="text-zinc-600">/</span>
              {readonlyMode ? (
                <span className="rounded border border-white/[0.08] bg-white/[0.03] px-2 py-0.5 font-mono text-xs text-zinc-400">
                  playground-only
                </span>
              ) : (
                <div className="relative flex items-center">
                  <select
                    value={activeApp?.id ?? ''}
                    onChange={(e) => {
                      if (e.target.value === '__new__') {
                        setOpenCreateNonce((n) => n + 1);
                        setTab('projects');
                      } else if (e.target.value === '__all__') {
                        setTab('projects');
                      } else {
                        selectProject(e.target.value);
                      }
                    }}
                    className="appearance-none rounded-md border border-white/[0.1] bg-[#14151c] pl-2.5 pr-7 py-1 font-mono text-xs text-white hover:border-white/[0.2] focus:border-violet-500 focus:outline-none cursor-pointer"
                  >
                    {apps.length === 0 ? (
                      <option value="__new__">No projects — Create</option>
                    ) : (
                      <>
                        {apps.map((a) => (
                          <option key={a.id} value={a.id}>
                            {a.id}
                          </option>
                        ))}
                        <option value="__all__">View all projects…</option>
                        <option value="__new__">+ New project…</option>
                      </>
                    )}
                  </select>
                  <ChevronsUpDown className="pointer-events-none absolute right-2 h-3 w-3 text-zinc-400" />
                </div>
              )}

              <span className="text-zinc-600 hidden sm:inline">/</span>
              <span className="text-zinc-400 truncate hidden sm:inline">{activeNav?.label ?? 'Studio'}</span>
            </>
          )}
        </div>

        <div className="flex items-center gap-2.5 shrink-0">
          <div
            className={`inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 text-[11px] font-medium ${
              readyStatus === 'ok'
                ? 'border-emerald-500/20 bg-emerald-500/10 text-emerald-300'
                : readyStatus === 'down'
                  ? 'border-rose-500/20 bg-rose-500/10 text-rose-300'
                  : 'border-white/[0.08] bg-white/[0.03] text-zinc-400'
            }`}
          >
            <span className="h-1.5 w-1.5 rounded-full bg-current" />
            <span className="font-mono">libvips:{readyStatus}</span>
          </div>

          {adminToken && (
            <button
              type="button"
              onClick={handleSignOut}
              className="inline-flex items-center gap-1.5 rounded-md border border-white/[0.08] bg-white/[0.03] px-2.5 py-1 text-xs text-zinc-300 transition hover:border-white/[0.15] hover:bg-white/[0.06] hover:text-white"
            >
              <LogOut className="h-3 w-3" />
              <span className="hidden sm:inline">Disconnect</span>
            </button>
          )}
        </div>
      </header>

      {/* Toast */}
      {toast && (
        <div className="fixed bottom-4 right-4 z-50 flex items-center gap-2 rounded-lg border border-white/[0.1] bg-[#16171d] px-3.5 py-2 text-xs text-zinc-100 shadow-2xl">
          {toast.kind === 'success' ? (
            <CheckCircle2 className="h-3.5 w-3.5 text-emerald-400" />
          ) : (
            <XCircle className="h-3.5 w-3.5 text-rose-400" />
          )}
          <span>{toast.msg}</span>
        </div>
      )}

      {/* Auth Gate or Workspace Shell */}
      {!adminToken || authError ? (
        <main className="relative flex flex-1 items-center justify-center p-4">
          <div className="pointer-events-none absolute inset-0 bg-[radial-gradient(ellipse_at_top,rgba(139,92,246,0.08),transparent_55%)]" />
          <div className="relative w-full max-w-sm rounded-xl border border-white/[0.08] bg-[#111217] p-6 shadow-2xl space-y-5">
            <div className="flex items-center gap-3">
              <div className="flex h-9 w-9 items-center justify-center rounded-lg bg-violet-500/15 text-violet-400 ring-1 ring-violet-500/25">
                <Lock className="h-4 w-4" />
              </div>
              <div>
                <h1 className="text-sm font-semibold text-white">Connect to Img Studio</h1>
                <p className="text-xs text-zinc-400">Authenticate with your ADMIN_TOKEN</p>
              </div>
            </div>

            {authError && (
              <div className="rounded-md border border-rose-500/25 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
                {authError}
              </div>
            )}

            <form onSubmit={handleConnect} className="space-y-3">
              <input
                type="password"
                required
                placeholder="ADMIN_TOKEN"
                value={tokenInput}
                onChange={(e) => setTokenInput(e.target.value)}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-3 py-2 font-mono text-xs text-white placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none"
              />
              <button
                type="submit"
                className="w-full rounded-md bg-violet-600 py-2 text-xs font-medium text-white transition hover:bg-violet-500"
              >
                Unlock Studio
              </button>
            </form>

            <div className="border-t border-white/[0.07] pt-3.5 text-center">
              <button
                type="button"
                onClick={() => {
                  setAuthError(null);
                  setReadonlyMode(true);
                  setAdminToken('playground-only');
                  setTab('playground');
                }}
                className="text-xs text-zinc-400 transition hover:text-violet-300"
              >
                Open Playground with an App API Key →
              </button>
            </div>
          </div>
        </main>
      ) : (
        <div className="flex flex-1 flex-col md:flex-row min-h-0">
          {/* Minimalist Full-Height Sidebar */}
          <aside className="w-full md:w-52 shrink-0 border-b md:border-b-0 md:border-r border-white/[0.07] bg-[#0d0e13]/60 px-2.5 py-4 space-y-5">
            {renderNavGroup('project', activeApp ? `Project · ${activeApp.id}` : 'Project')}
            {!readonlyMode && renderNavGroup('service', 'Service (Global)')}
          </aside>

          {/* Main Content Canvas */}
          <main className="flex-1 min-w-0 overflow-y-auto px-5 py-5 md:px-8 md:py-6">
            <div className="mx-auto max-w-[1440px] space-y-5">
              {readonlyMode && (
                <div className="flex items-center gap-2 rounded-md border border-amber-500/25 bg-amber-500/10 px-3.5 py-2 text-xs text-amber-200">
                  <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-400" />
                  <span>
                    Read-only mode. Set <code className="font-mono text-amber-100">STORAGE_DRIVER=sqlite</code> and{' '}
                    <code className="font-mono text-amber-100">ADMIN_TOKEN</code> to view projects, canvas, and templates.
                  </span>
                </div>
              )}

              {tab === 'projects' && !readonlyMode && (
                <ProjectsView
                  adminToken={adminToken}
                  apps={apps}
                  providers={providers}
                  connections={connections}
                  selectedAppId={activeApp?.id ?? ''}
                  openCreateNonce={openCreateNonce}
                  onSelectProject={(id, goTo) => selectProject(id, goTo ?? 'canvas')}
                  onRefresh={() => refreshAdmin()}
                  onOpenWizard={() => setTab('wizard')}
                  onNotify={notify}
                />
              )}

              {tab === 'canvas' && !readonlyMode && (
                <ProjectCanvasView
                  adminToken={adminToken}
                  app={activeApp}
                  apps={apps}
                  providers={providers}
                  connections={connections}
                  onRefresh={() => refreshAdmin()}
                  onUseAppKey={(token, id) => updateAppKey(token, id)}
                  onNavigateTab={(t) => setTab(t)}
                  onNotify={notify}
                />
              )}

              {tab === 'wizard' && !readonlyMode && (
                <WizardView
                  adminToken={adminToken}
                  providers={providers}
                  connections={connections}
                  onRefresh={() => refreshAdmin()}
                  onApiKeyCreated={updateAppKey}
                  onFinish={() => setTab('playground')}
                  onNotify={notify}
                />
              )}

              {tab === 'storage' && !readonlyMode && (
                <StorageView
                  adminToken={adminToken}
                  providers={providers}
                  connections={connections}
                  onRefresh={() => refreshAdmin()}
                  onNotify={notify}
                />
              )}

              {tab === 'templates' && !readonlyMode && (
                <TemplatesView
                  adminToken={adminToken}
                  apps={apps}
                  selectedAppId={activeApp?.id}
                  onSelectApp={(id) => selectProject(id)}
                  onRefresh={() => refreshAdmin()}
                  onNotify={notify}
                />
              )}

              {tab === 'playground' && (
                <PlaygroundView
                  appKey={appKey}
                  onAppKeyChange={updateAppKey}
                  apps={apps}
                  selectedAppId={activeApp?.id ?? ''}
                  onSelectApp={(id) => selectProject(id)}
                  onNotify={notify}
                />
              )}

              {tab === 'metrics' && !readonlyMode && (
                <MetricsView
                  adminToken={adminToken}
                  apps={apps}
                  selectedAppId={activeApp?.id}
                  onSelectApp={(id) => selectProject(id)}
                />
              )}

              {tab === 'keys' && !readonlyMode && (
                <AppsKeysView
                  adminToken={adminToken}
                  apps={apps}
                  providers={providers}
                  selectedAppId={activeApp?.id}
                  onSelectApp={(id) => selectProject(id)}
                  connections={connections}
                  onRefresh={() => refreshAdmin()}
                  onUseAppKey={updateAppKey}
                  onNotify={notify}
                />
              )}
            </div>
          </main>
        </div>
      )}
    </div>
  );
}

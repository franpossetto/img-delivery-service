import { useEffect, useState } from 'react';
import {
  ArrowRight,
  CheckCircle2,
  Database,
  FolderKanban,
  KeyRound,
  Layers,
  Loader2,
  PlugZap,
  Plus,
  Rocket,
  X,
  XCircle,
} from 'lucide-react';
import { api } from '../api';
import { AppConfig, ConnectionPayload, ProviderProfile, StorageConnection } from '../types';
import { StorageProviderFields } from './StorageConnectionEditor';

interface Props {
  adminToken: string;
  apps: AppConfig[];
  providers: ProviderProfile[];
  connections: StorageConnection[];
  selectedAppId: string;
  openCreateNonce?: number;
  onSelectProject: (appId: string, goTo?: 'canvas' | 'playground' | 'templates') => void;
  onRefresh: () => Promise<void>;
  onOpenWizard: () => void;
  onNotify: (kind: 'success' | 'error', msg: string) => void;
}

type StorageMode = 'dedicated' | 'existing';

export function ProjectsView({
  adminToken,
  apps,
  providers,
  connections,
  selectedAppId,
  openCreateNonce = 0,
  onSelectProject,
  onRefresh,
  onOpenWizard,
  onNotify,
}: Props) {
  const [creating, setCreating] = useState(false);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [storageMode, setStorageMode] = useState<StorageMode>('dedicated');
  const [dryWrite, setDryWrite] = useState(false);
  const [testResult, setTestResult] = useState<{ ok: boolean; msg: string } | null>(null);

  const [appId, setAppId] = useState('');
  const [connId, setConnId] = useState(connections[0]?.id ?? '');
  const [bucket, setBucket] = useState('');
  const [prefix, setPrefix] = useState('');
  const [publicBaseUrl, setPublicBaseUrl] = useState('');
  const [rpm, setRpm] = useState(120);
  const [burst, setBurst] = useState(30);

  const [selectedProvider, setSelectedProvider] = useState<string>(providers[0]?.id ?? 'r2');
  const [connForm, setConnForm] = useState<ConnectionPayload>({
    name: '',
    provider: providers[0]?.id ?? 'r2',
    region: providers[0]?.default_region ?? '',
  });

  const activeProfile = providers.find((p) => p.id === selectedProvider) ?? providers[0];
  const isLocalDedicated = storageMode === 'dedicated' && activeProfile?.kind === 'local';

  function resetCreateForm() {
    const firstProvider = providers[0];
    const firstConn = connections[0];
    setStorageMode('dedicated');
    setSelectedProvider(firstProvider?.id ?? 'r2');
    setConnForm({
      name: '',
      provider: firstProvider?.id ?? 'r2',
      region: firstProvider?.default_region ?? '',
      endpoint: '',
      local_root: '',
      access_key_id: '',
      secret_access_key: '',
    });
    setConnId(firstConn?.id ?? '');
    setBucket('');
    setPublicBaseUrl('');
    setAppId('');
    setPrefix('');
    setRpm(120);
    setBurst(30);
    setDryWrite(false);
    setTestResult(null);
  }

  function openCreate() {
    resetCreateForm();
    setCreating(true);
  }

  useEffect(() => {
    if (openCreateNonce > 0) {
      openCreate();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [openCreateNonce]);

  function handleSelectProvider(providerId: string) {
    const p = providers.find((item) => item.id === providerId);
    setSelectedProvider(providerId);
    setTestResult(null);
    setConnForm({
      name: '',
      provider: providerId,
      region: p?.default_region ?? '',
      endpoint: '',
      local_root: '',
      access_key_id: '',
      secret_access_key: '',
    });
  }

  function handleSwitchMode(mode: StorageMode) {
    setStorageMode(mode);
    setTestResult(null);
    if (mode === 'existing') {
      const target = connections.find((c) => c.id === connId) ?? connections[0];
      if (target) {
        setConnId(target.id);
        setBucket(target.bucket ?? '');
        setPublicBaseUrl(target.public_base_url ?? '');
      }
    }
  }

  async function handleTestDedicated() {
    setTesting(true);
    setTestResult(null);
    try {
      const id = appId.trim() || 'project';
      await api.testUnsavedConnection(adminToken, {
        ...connForm,
        name: `${id}-storage`,
        provider: selectedProvider,
        bucket: bucket.trim() || (isLocalDedicated ? id : ''),
        public_base_url: publicBaseUrl.trim(),
        dry_write: dryWrite,
      });
      setTestResult({
        ok: true,
        msg: dryWrite ? 'Connected + dry write/delete succeeded' : 'Connection verified',
      });
    } catch (err) {
      setTestResult({
        ok: false,
        msg: err instanceof Error ? err.message : 'Connection test failed',
      });
    } finally {
      setTesting(false);
    }
  }

  async function handleCreate(e: React.FormEvent) {
    e.preventDefault();
    const id = appId.trim();
    if (!/^[a-zA-Z0-9_-]+$/.test(id)) {
      onNotify('error', 'Project ID must contain only letters, numbers, hyphens, or underscores');
      return;
    }
    if (apps.some((a) => a.id === id)) {
      onNotify('error', `Project "${id}" already exists`);
      return;
    }

    setSaving(true);
    let createdConnId: string | null = null;
    try {
      let targetConnId = connId;
      const effectiveBucket = bucket.trim() || (isLocalDedicated ? id : '');

      if (storageMode === 'dedicated') {
        const createdConn = await api.createConnection(adminToken, {
          ...connForm,
          name: `${id}-storage`,
          provider: selectedProvider,
          bucket: effectiveBucket,
          public_base_url: publicBaseUrl.trim(),
        });
        createdConnId = createdConn.id;
        targetConnId = createdConn.id;
      }

      await api.createApp(adminToken, {
        id,
        storage: {
          connection_id: targetConnId,
          bucket: effectiveBucket,
          prefix: prefix.trim() || id,
          public_base_url: publicBaseUrl.trim(),
        },
        rate_limit: { requests_per_minute: Number(rpm), burst: Number(burst) },
      });

      onNotify('success', `Created project "${id}"`);
      setCreating(false);
      await onRefresh();
      onSelectProject(id, 'canvas');
    } catch (err) {
      if (createdConnId) {
        await api.deleteConnection(adminToken, createdConnId).catch(() => {
          // Best-effort cleanup if app creation failed after connection creation
        });
      }
      onNotify('error', err instanceof Error ? err.message : 'Failed to create project');
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-white/[0.07] pb-4">
        <div>
          <div className="flex items-center gap-2">
            <h1 className="text-lg font-semibold tracking-tight text-white">Projects</h1>
            <span className="rounded border border-white/[0.08] bg-white/[0.03] px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
              Service Level
            </span>
          </div>
          <p className="text-xs text-zinc-400 mt-0.5">
            Each project has its own storage binding (bucket/prefix), transform pipeline, API keys, and rate limits.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={onOpenWizard}
            className="inline-flex items-center gap-1.5 rounded-md border border-white/[0.08] bg-[#111217] px-3 py-1.5 text-xs font-medium text-zinc-200 hover:border-white/[0.15] hover:bg-white/[0.04]"
          >
            <Rocket className="h-3.5 w-3.5 text-violet-400" />
            Setup Wizard
          </button>
          <button
            type="button"
            onClick={openCreate}
            className="inline-flex items-center gap-1.5 rounded-md bg-violet-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-violet-500"
          >
            <Plus className="h-3.5 w-3.5" />
            New Project
          </button>
        </div>
      </div>

      {creating && (
        <form onSubmit={handleCreate} className="rounded-lg border border-violet-500/40 bg-[#111217] p-5 space-y-5">
          <div className="flex items-center justify-between border-b border-white/[0.06] pb-3">
            <h2 className="text-xs font-semibold uppercase tracking-wider text-white">Create Project</h2>
            <button type="button" onClick={() => setCreating(false)} className="text-zinc-400 hover:text-white">
              <X className="h-4 w-4" />
            </button>
          </div>

          {/* Core project identity & limits */}
          <div className="grid gap-3.5 sm:grid-cols-4">
            <label className="block space-y-1 sm:col-span-2">
              <span className="text-[11px] font-medium text-zinc-400">
                Project ID <span className="text-rose-400">*</span>
              </span>
              <input
                required
                placeholder="e.g. storefront"
                value={appId}
                onChange={(e) => {
                  const next = e.target.value;
                  if (!prefix || prefix === appId) setPrefix(next);
                  setAppId(next);
                }}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none"
              />
            </label>
            <label className="block space-y-1">
              <span className="text-[11px] font-medium text-zinc-400">Rate Limit (req/min)</span>
              <input
                type="number"
                value={rpm}
                onChange={(e) => setRpm(Number(e.target.value))}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
              />
            </label>
            <label className="block space-y-1">
              <span className="text-[11px] font-medium text-zinc-400">Burst</span>
              <input
                type="number"
                value={burst}
                onChange={(e) => setBurst(Number(e.target.value))}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
              />
            </label>
          </div>

          {/* Storage mode selector */}
          <div className="space-y-3 border-t border-white/[0.06] pt-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
                Project Storage
              </span>
              <div className="inline-flex rounded-md border border-white/[0.1] bg-[#0b0b0f] p-0.5 text-xs">
                <button
                  type="button"
                  onClick={() => handleSwitchMode('dedicated')}
                  className={`rounded px-2.5 py-1 font-medium transition ${
                    storageMode === 'dedicated'
                      ? 'bg-violet-600 text-white'
                      : 'text-zinc-400 hover:text-zinc-200'
                  }`}
                >
                  Dedicated Storage
                </button>
                <button
                  type="button"
                  disabled={connections.length === 0}
                  onClick={() => handleSwitchMode('existing')}
                  className={`rounded px-2.5 py-1 font-medium transition disabled:opacity-40 disabled:cursor-not-allowed ${
                    storageMode === 'existing'
                      ? 'bg-violet-600 text-white'
                      : 'text-zinc-400 hover:text-zinc-200'
                  }`}
                >
                  Reuse Existing ({connections.length})
                </button>
              </div>
            </div>

            {storageMode === 'dedicated' ? (
              <div className="space-y-3.5 rounded-md border border-white/[0.07] bg-[#0d0e14] p-4">
                <StorageProviderFields
                  providers={providers}
                  selectedProvider={selectedProvider}
                  onSelectProvider={handleSelectProvider}
                  form={connForm}
                  onChange={setConnForm}
                  excludeFields={['name', 'bucket', 'public_base_url']}
                />

                <div className="grid gap-3.5 sm:grid-cols-3 border-t border-white/[0.06] pt-3">
                  {!isLocalDedicated && (
                    <label className="block space-y-1">
                      <span className="text-[11px] font-medium text-zinc-400">
                        Bucket <span className="text-rose-400">*</span>
                      </span>
                      <input
                        required
                        placeholder="media-assets"
                        value={bucket}
                        onChange={(e) => setBucket(e.target.value)}
                        className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none"
                      />
                    </label>
                  )}
                  <label className="block space-y-1">
                    <span className="text-[11px] font-medium text-zinc-400">
                      Storage Key Prefix <span className="text-rose-400">*</span>
                    </span>
                    <input
                      required
                      placeholder="e.g. storefront"
                      value={prefix}
                      onChange={(e) => setPrefix(e.target.value)}
                      className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none"
                    />
                  </label>
                  <label className={`block space-y-1 ${isLocalDedicated ? 'sm:col-span-2' : ''}`}>
                    <span className="text-[11px] font-medium text-zinc-400">Public Base URL (CDN)</span>
                    <input
                      placeholder="https://cdn.example.com"
                      value={publicBaseUrl}
                      onChange={(e) => setPublicBaseUrl(e.target.value)}
                      className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none"
                    />
                  </label>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 border-t border-white/[0.06] pt-3">
                  <label className="inline-flex items-center gap-2 text-xs text-zinc-400 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={dryWrite}
                      onChange={(e) => setDryWrite(e.target.checked)}
                      className="accent-violet-500"
                    />
                    Dry write/delete check on test
                  </label>
                  <button
                    type="button"
                    disabled={testing}
                    onClick={() => void handleTestDedicated()}
                    className="inline-flex items-center gap-1.5 rounded-md border border-white/[0.1] bg-white/[0.04] px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-white/[0.08] disabled:opacity-50"
                  >
                    {testing ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <PlugZap className="h-3.5 w-3.5 text-emerald-400" />}
                    Test Connection
                  </button>
                </div>

                {testResult && (
                  <div
                    className={`flex items-center gap-2 rounded-md border px-3 py-2 text-xs ${
                      testResult.ok
                        ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-300'
                        : 'border-rose-500/25 bg-rose-500/10 text-rose-300'
                    }`}
                  >
                    {testResult.ok ? (
                      <CheckCircle2 className="h-3.5 w-3.5 shrink-0" />
                    ) : (
                      <XCircle className="h-3.5 w-3.5 shrink-0" />
                    )}
                    <span>{testResult.msg}</span>
                  </div>
                )}
              </div>
            ) : (
              <div className="grid gap-3.5 sm:grid-cols-3 rounded-md border border-white/[0.07] bg-[#0d0e14] p-4">
                <label className="block space-y-1">
                  <span className="text-[11px] font-medium text-zinc-400">Storage Connection</span>
                  <select
                    value={connId}
                    onChange={(e) => {
                      const c = connections.find((item) => item.id === e.target.value);
                      setConnId(e.target.value);
                      if (c?.bucket) setBucket(c.bucket);
                      if (c?.public_base_url) setPublicBaseUrl(c.public_base_url);
                    }}
                    className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 text-xs text-white focus:border-violet-500 focus:outline-none"
                  >
                    {connections.map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.name} ({c.provider})
                      </option>
                    ))}
                  </select>
                </label>
                <label className="block space-y-1">
                  <span className="text-[11px] font-medium text-zinc-400">
                    Bucket <span className="text-rose-400">*</span>
                  </span>
                  <input
                    required
                    value={bucket}
                    onChange={(e) => setBucket(e.target.value)}
                    className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                  />
                </label>
                <label className="block space-y-1">
                  <span className="text-[11px] font-medium text-zinc-400">
                    Storage Key Prefix <span className="text-rose-400">*</span>
                  </span>
                  <input
                    required
                    value={prefix}
                    onChange={(e) => setPrefix(e.target.value)}
                    className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                  />
                </label>
                <label className="block space-y-1 sm:col-span-3">
                  <span className="text-[11px] font-medium text-zinc-400">Public Base URL (CDN)</span>
                  <input
                    value={publicBaseUrl}
                    onChange={(e) => setPublicBaseUrl(e.target.value)}
                    className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                  />
                </label>
              </div>
            )}
          </div>

          <div className="flex justify-end gap-2 border-t border-white/[0.06] pt-3">
            <button
              type="button"
              onClick={() => setCreating(false)}
              className="rounded-md border border-white/[0.08] px-3 py-1.5 text-xs text-zinc-300 hover:bg-white/[0.05]"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={saving}
              className="inline-flex items-center gap-1.5 rounded-md bg-violet-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-violet-500 disabled:opacity-50"
            >
              {saving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              Create Project
            </button>
          </div>
        </form>
      )}

      {apps.length === 0 ? (
        <div className="rounded-lg border border-dashed border-white/[0.1] bg-[#111217]/50 p-12 text-center space-y-3">
          <FolderKanban className="mx-auto h-8 w-8 text-zinc-500" />
          <div className="space-y-1">
            <h2 className="text-sm font-medium text-white">No projects yet</h2>
            <p className="text-xs text-zinc-400 max-w-md mx-auto">
              Create your first project with the Setup Wizard or click New Project above.
            </p>
          </div>
          <div className="pt-2">
            <button
              type="button"
              onClick={onOpenWizard}
              className="inline-flex items-center gap-1.5 rounded-md bg-violet-600 px-4 py-2 text-xs font-medium text-white hover:bg-violet-500"
            >
              <Rocket className="h-3.5 w-3.5" />
              Launch Setup Wizard
            </button>
          </div>
        </div>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {apps.map((app) => {
            const conn = connections.find((c) => c.id === app.storage.connection_id);
            const presetCount = Object.keys(app.presets ?? {}).length;
            const isSelected = app.id === selectedAppId;

            return (
              <div
                key={app.id}
                onClick={() => onSelectProject(app.id, 'canvas')}
                className={`group cursor-pointer rounded-lg border bg-[#111217] p-5 transition hover:border-violet-500/50 ${
                  isSelected ? 'border-violet-500/60 ring-1 ring-violet-500/20' : 'border-white/[0.08]'
                }`}
              >
                <div className="flex items-start justify-between gap-3">
                  <div className="flex items-center gap-2.5 min-w-0">
                    <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-white/[0.08] bg-[#0b0b0f] text-violet-400">
                      <FolderKanban className="h-4 w-4" />
                    </div>
                    <div className="min-w-0">
                      <h2 className="font-mono text-sm font-semibold text-white truncate">{app.id}</h2>
                      <p className="font-mono text-[11px] text-zinc-500 truncate">
                        {conn ? `${conn.name} (${conn.provider})` : 's3'} · {app.storage.bucket}
                      </p>
                    </div>
                  </div>
                  {isSelected && (
                    <span className="rounded bg-violet-500/15 px-1.5 py-0.5 text-[10px] font-medium text-violet-300">
                      Active
                    </span>
                  )}
                </div>

                <div className="mt-4 grid grid-cols-3 gap-2 border-t border-white/[0.06] pt-3 text-[11px]">
                  <div className="space-y-0.5">
                    <span className="flex items-center gap-1 text-zinc-500">
                      <Layers className="h-3 w-3" /> Presets
                    </span>
                    <span className="font-mono text-zinc-200">{presetCount}</span>
                  </div>
                  <div className="space-y-0.5">
                    <span className="flex items-center gap-1 text-zinc-500">
                      <Database className="h-3 w-3" /> Prefix
                    </span>
                    <span className="font-mono text-zinc-200 truncate block">{app.storage.prefix || app.id}</span>
                  </div>
                  <div className="space-y-0.5">
                    <span className="flex items-center gap-1 text-zinc-500">
                      <KeyRound className="h-3 w-3" /> Limit
                    </span>
                    <span className="font-mono text-zinc-200">{app.rate_limit?.requests_per_minute ?? 120}/m</span>
                  </div>
                </div>

                <div className="mt-4 flex items-center justify-between border-t border-white/[0.06] pt-3 text-xs">
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      onSelectProject(app.id, 'playground');
                    }}
                    className="text-zinc-400 hover:text-white"
                  >
                    Open Playground
                  </button>
                  <span className="inline-flex items-center gap-1 font-medium text-violet-400 group-hover:translate-x-0.5 transition-transform">
                    Canvas <ArrowRight className="h-3 w-3" />
                  </span>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

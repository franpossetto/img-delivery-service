import { useEffect, useState } from 'react';
import {
  Activity,
  ArrowRight,
  Check,
  Copy,
  Cpu,
  Database,
  Layers,
  Loader2,
  Plus,
  Save,
  Shield,
  Trash2,
  X,
} from 'lucide-react';
import { api, formatBytes } from '../api';
import { APIKeyInfo, AppConfig, ProviderProfile, RequestMetric, StorageConnection } from '../types';
import { InlineConnectionPanel } from './StorageConnectionEditor';

type NodeId = 'ingest' | 'pipeline' | 'storage' | 'telemetry';

interface Props {
  adminToken: string;
  app: AppConfig | undefined;
  apps: AppConfig[];
  providers: ProviderProfile[];
  connections: StorageConnection[];
  onRefresh: () => Promise<void>;
  onUseAppKey: (token: string, appId: string) => void;
  onNavigateTab: (tab: 'templates' | 'storage' | 'playground' | 'keys') => void;
  onNotify: (kind: 'success' | 'error', msg: string) => void;
}

export function ProjectCanvasView({
  adminToken,
  app,
  apps,
  providers,
  connections,
  onRefresh,
  onUseAppKey,
  onNavigateTab,
  onNotify,
}: Props) {
  const [selectedNode, setSelectedNode] = useState<NodeId | null>('ingest');
  const [keys, setKeys] = useState<APIKeyInfo[]>([]);
  const [metrics, setMetrics] = useState<RequestMetric[]>([]);
  const [newKeyLabel, setNewKeyLabel] = useState('primary');
  const [newPlaintextKey, setNewPlaintextKey] = useState('');
  const [copied, setCopied] = useState(false);

  // Editable per-project storage & rate limit state
  const [connId, setConnId] = useState('');
  const [bucket, setBucket] = useState('');
  const [prefix, setPrefix] = useState('');
  const [publicBaseUrl, setPublicBaseUrl] = useState('');
  const [rpm, setRpm] = useState(120);
  const [burst, setBurst] = useState(30);
  const [savingConfig, setSavingConfig] = useState(false);

  useEffect(() => {
    if (!app) return;
    setConnId(app.storage.connection_id ?? '');
    setBucket(app.storage.bucket ?? '');
    setPrefix(app.storage.prefix ?? '');
    setPublicBaseUrl(app.storage.public_base_url ?? '');
    setRpm(app.rate_limit?.requests_per_minute ?? 120);
    setBurst(app.rate_limit?.burst ?? 30);

    void Promise.all([api.listKeys(adminToken, app.id), api.listMetrics(adminToken)])
      .then(([k, m]) => {
        setKeys(k);
        setMetrics(m.filter((item) => item.app_id === app.id));
      })
      .catch(() => {
        // Ignore transient errors
      });
  }, [adminToken, app]);

  if (!app) {
    return (
      <div className="rounded-lg border border-dashed border-white/[0.1] p-10 text-center text-xs text-zinc-400">
        Select or create a project first to view its architecture canvas.
      </div>
    );
  }

  const conn = connections.find((c) => c.id === app.storage.connection_id);
  const presetEntries = Object.entries(app.presets ?? {});
  const totalVariants = presetEntries.reduce((acc, [, p]) => acc + (p.variants?.length ?? 0), 0);

  async function handleSaveProjectConfig(e: React.FormEvent) {
    e.preventDefault();
    if (!app) return;
    setSavingConfig(true);
    try {
      await api.updateApp(adminToken, app.id, {
        storage: {
          connection_id: connId,
          bucket: bucket.trim(),
          prefix: prefix.trim() || app.id,
          public_base_url: publicBaseUrl.trim(),
        },
        rate_limit: {
          requests_per_minute: Number(rpm),
          burst: Number(burst),
        },
      });
      onNotify('success', `Saved configuration for "${app.id}"`);
      await onRefresh();
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to update project');
    } finally {
      setSavingConfig(false);
    }
  }

  async function handleCreateKey(e: React.FormEvent) {
    e.preventDefault();
    if (!app) return;
    try {
      const res = await api.createKey(adminToken, app.id, newKeyLabel.trim() || 'default');
      setNewPlaintextKey(res.token);
      onUseAppKey(res.token, app.id);
      onNotify('success', 'Generated new API key');
      const k = await api.listKeys(adminToken, app.id);
      setKeys(k);
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to create API key');
    }
  }

  async function handleRevokeKey(keyId: string) {
    if (!app || !confirm('Revoke this API key?')) return;
    try {
      await api.deleteKey(adminToken, app.id, keyId);
      onNotify('success', 'API key revoked');
      const k = await api.listKeys(adminToken, app.id);
      setKeys(k);
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to revoke key');
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-white/[0.07] pb-4">
        <div>
          <div className="flex items-center gap-2">
            <h1 className="font-mono text-lg font-semibold tracking-tight text-white">{app.id}</h1>
            <span className="rounded border border-emerald-500/25 bg-emerald-500/10 px-2 py-0.5 text-[10px] font-medium text-emerald-300">
              Project Canvas
            </span>
          </div>
          <p className="text-xs text-zinc-400 mt-0.5">
            Click any component node to inspect or edit this project&apos;s auth, pipeline, storage binding, or telemetry.
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => onNavigateTab('templates')}
            className="inline-flex items-center gap-1.5 rounded-md border border-white/[0.08] bg-[#111217] px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-white/[0.05]"
          >
            <Layers className="h-3.5 w-3.5 text-violet-400" />
            Edit Pipeline
          </button>
          <button
            type="button"
            onClick={() => onNavigateTab('playground')}
            className="inline-flex items-center gap-1.5 rounded-md bg-violet-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-violet-500"
          >
            Test in Playground
            <ArrowRight className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>

      {/* Canvas + Right Inspector Drawer */}
      <div className="flex flex-col lg:flex-row gap-5 min-h-[540px]">
        {/* Railway Dot-Grid Canvas */}
        <div
          className="relative flex-1 rounded-xl border border-white/[0.08] bg-[#09090d] p-6 md:p-8 overflow-auto"
          style={{
            backgroundImage: 'radial-gradient(rgba(255, 255, 255, 0.1) 1px, transparent 1px)',
            backgroundSize: '22px 22px',
          }}
        >
          <div className="flex flex-col items-center justify-center gap-6 min-h-[440px]">
            <div className="flex flex-col xl:flex-row items-center gap-4">
              {/* Node 1: Ingest & Auth */}
              <button
                type="button"
                onClick={() => setSelectedNode('ingest')}
                className={`w-64 text-left rounded-lg border bg-[#12131a] p-4 shadow-xl transition ${
                  selectedNode === 'ingest'
                    ? 'border-violet-500 ring-2 ring-violet-500/25'
                    : 'border-white/[0.1] hover:border-white/[0.22]'
                }`}
              >
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    <div className="flex h-7 w-7 items-center justify-center rounded-md bg-violet-500/15 text-violet-400">
                      <Shield className="h-4 w-4" />
                    </div>
                    <div>
                      <div className="text-xs font-semibold text-white">Ingest & Auth</div>
                      <div className="font-mono text-[10px] text-zinc-500">POST /v1/images</div>
                    </div>
                  </div>
                  <span className="h-2 w-2 rounded-full bg-emerald-400" />
                </div>
                <div className="mt-3 space-y-1 border-t border-white/[0.06] pt-2.5 font-mono text-[11px] text-zinc-400">
                  <div className="flex justify-between">
                    <span>API Keys</span>
                    <span className="text-zinc-200">{keys.length} active</span>
                  </div>
                  <div className="flex justify-between">
                    <span>Rate Limit</span>
                    <span className="text-zinc-200">{app.rate_limit?.requests_per_minute ?? 120} req/m</span>
                  </div>
                </div>
              </button>

              <div className="hidden xl:flex items-center text-zinc-600">
                <div className="h-[1px] w-8 bg-white/[0.15]" />
                <ArrowRight className="h-3.5 w-3.5 -ml-1 text-zinc-500" />
              </div>

              {/* Node 2: Transform Engine */}
              <button
                type="button"
                onClick={() => setSelectedNode('pipeline')}
                className={`w-64 text-left rounded-lg border bg-[#12131a] p-4 shadow-xl transition ${
                  selectedNode === 'pipeline'
                    ? 'border-violet-500 ring-2 ring-violet-500/25'
                    : 'border-white/[0.1] hover:border-white/[0.22]'
                }`}
              >
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    <div className="flex h-7 w-7 items-center justify-center rounded-md bg-sky-500/15 text-sky-400">
                      <Cpu className="h-4 w-4" />
                    </div>
                    <div>
                      <div className="text-xs font-semibold text-white">Transform Engine</div>
                      <div className="font-mono text-[10px] text-zinc-500">libvips · sequential</div>
                    </div>
                  </div>
                  <span className="h-2 w-2 rounded-full bg-emerald-400" />
                </div>
                <div className="mt-3 space-y-1 border-t border-white/[0.06] pt-2.5 font-mono text-[11px] text-zinc-400">
                  <div className="flex justify-between">
                    <span>Templates</span>
                    <span className="text-zinc-200">{presetEntries.length}</span>
                  </div>
                  <div className="flex justify-between">
                    <span>Total Variants</span>
                    <span className="text-zinc-200">{totalVariants}</span>
                  </div>
                </div>
              </button>

              <div className="hidden xl:flex items-center text-zinc-600">
                <div className="h-[1px] w-8 bg-white/[0.15]" />
                <ArrowRight className="h-3.5 w-3.5 -ml-1 text-zinc-500" />
              </div>

              {/* Node 3: Storage Binding */}
              <button
                type="button"
                onClick={() => setSelectedNode('storage')}
                className={`w-64 text-left rounded-lg border bg-[#12131a] p-4 shadow-xl transition ${
                  selectedNode === 'storage'
                    ? 'border-violet-500 ring-2 ring-violet-500/25'
                    : 'border-white/[0.1] hover:border-white/[0.22]'
                }`}
              >
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    <div className="flex h-7 w-7 items-center justify-center rounded-md bg-amber-500/15 text-amber-400">
                      <Database className="h-4 w-4" />
                    </div>
                    <div>
                      <div className="text-xs font-semibold text-white">Storage Binding</div>
                      <div className="font-mono text-[10px] text-zinc-500">
                        {conn ? `${conn.name} (${conn.provider})` : 's3'}
                      </div>
                    </div>
                  </div>
                  <span className="h-2 w-2 rounded-full bg-emerald-400" />
                </div>
                <div className="mt-3 space-y-1 border-t border-white/[0.06] pt-2.5 font-mono text-[11px] text-zinc-400">
                  <div className="flex justify-between gap-2">
                    <span>Bucket</span>
                    <span className="text-zinc-200 truncate">{app.storage.bucket}</span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span>Prefix</span>
                    <span className="text-zinc-200 truncate">{app.storage.prefix || app.id}</span>
                  </div>
                </div>
              </button>
            </div>

            {/* Node 4: Telemetry */}
            <button
              type="button"
              onClick={() => setSelectedNode('telemetry')}
              className={`w-72 text-left rounded-lg border bg-[#12131a] p-4 shadow-xl transition ${
                selectedNode === 'telemetry'
                  ? 'border-violet-500 ring-2 ring-violet-500/25'
                  : 'border-white/[0.1] hover:border-white/[0.22]'
              }`}
            >
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <div className="flex h-7 w-7 items-center justify-center rounded-md bg-emerald-500/15 text-emerald-400">
                    <Activity className="h-4 w-4" />
                  </div>
                  <div>
                    <div className="text-xs font-semibold text-white">Project Telemetry</div>
                    <div className="font-mono text-[10px] text-zinc-500">Recent requests for {app.id}</div>
                  </div>
                </div>
                <span className="font-mono text-xs text-zinc-300">{metrics.length}</span>
              </div>
            </button>
          </div>
        </div>

        {/* Right Side Inspector Drawer */}
        {selectedNode && (
          <aside className="w-full lg:w-96 shrink-0 rounded-xl border border-white/[0.08] bg-[#111217] flex flex-col">
            <div className="flex items-center justify-between border-b border-white/[0.07] px-4 py-3">
              <span className="text-xs font-semibold uppercase tracking-wider text-zinc-300">
                {selectedNode === 'ingest' && 'Ingest, Rate Limit & Keys'}
                {selectedNode === 'pipeline' && 'Transform Templates'}
                {selectedNode === 'storage' && 'Project Storage Binding'}
                {selectedNode === 'telemetry' && 'Project Telemetry'}
              </span>
              <button
                type="button"
                onClick={() => setSelectedNode(null)}
                className="rounded p-1 text-zinc-500 hover:bg-white/[0.05] hover:text-zinc-200"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>

            <div className="p-4 space-y-4 overflow-y-auto flex-1">
              {selectedNode === 'ingest' && (
                <>
                  <form onSubmit={handleSaveProjectConfig} className="rounded-md border border-white/[0.06] bg-[#0b0b0f] p-3 space-y-2.5">
                    <div className="text-[11px] font-medium text-zinc-400">Rate Limit</div>
                    <div className="grid grid-cols-2 gap-2">
                      <label className="block space-y-1">
                        <span className="text-[10px] text-zinc-500">Req / min</span>
                        <input
                          type="number"
                          value={rpm}
                          onChange={(e) => setRpm(Number(e.target.value))}
                          className="w-full rounded border border-white/[0.1] bg-[#111217] px-2 py-1 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                        />
                      </label>
                      <label className="block space-y-1">
                        <span className="text-[10px] text-zinc-500">Burst</span>
                        <input
                          type="number"
                          value={burst}
                          onChange={(e) => setBurst(Number(e.target.value))}
                          className="w-full rounded border border-white/[0.1] bg-[#111217] px-2 py-1 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                        />
                      </label>
                    </div>
                    <button
                      type="submit"
                      disabled={savingConfig}
                      className="w-full inline-flex items-center justify-center gap-1.5 rounded border border-white/[0.1] bg-white/[0.04] py-1.5 text-xs font-medium text-zinc-200 hover:bg-white/[0.08] disabled:opacity-50"
                    >
                      {savingConfig ? <Loader2 className="h-3 w-3 animate-spin" /> : <Save className="h-3 w-3" />}
                      Save Rate Limit
                    </button>
                  </form>

                  <div className="border-t border-white/[0.06] pt-3 space-y-2.5">
                    <div className="text-[11px] font-medium text-zinc-400">API Keys</div>
                    <form onSubmit={handleCreateKey} className="flex gap-2">
                      <input
                        value={newKeyLabel}
                        onChange={(e) => setNewKeyLabel(e.target.value)}
                        placeholder="Key label"
                        className="flex-1 rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 text-xs text-white focus:border-violet-500 focus:outline-none"
                      />
                      <button
                        type="submit"
                        className="inline-flex items-center gap-1 rounded-md bg-violet-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-violet-500"
                      >
                        <Plus className="h-3.5 w-3.5" />
                        Key
                      </button>
                    </form>

                    {newPlaintextKey && (
                      <div className="flex items-center gap-2 rounded-md border border-emerald-500/25 bg-emerald-500/10 p-2.5 font-mono text-[11px] text-emerald-200">
                        <span className="flex-1 truncate">{newPlaintextKey}</span>
                        <button
                          type="button"
                          onClick={() => {
                            void navigator.clipboard.writeText(newPlaintextKey);
                            setCopied(true);
                            setTimeout(() => setCopied(false), 1500);
                          }}
                          className="rounded bg-[#0b0b0f] px-2 py-0.5 text-zinc-200"
                        >
                          {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
                        </button>
                      </div>
                    )}

                    <div className="space-y-1.5">
                      {keys.map((k) => (
                        <div
                          key={k.id}
                          className="flex items-center justify-between rounded-md border border-white/[0.06] bg-[#0b0b0f] px-3 py-2 text-xs"
                        >
                          <div className="min-w-0">
                            <div className="font-medium text-white truncate">{k.label || 'default'}</div>
                            <div className="font-mono text-[11px] text-zinc-500">{k.key_prefix}</div>
                          </div>
                          <button
                            type="button"
                            onClick={() => void handleRevokeKey(k.id)}
                            className="rounded p-1 text-rose-400 hover:bg-rose-500/10"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      ))}
                      {keys.length === 0 && (
                        <p className="text-xs text-zinc-500 text-center py-3">No API keys yet.</p>
                      )}
                    </div>
                  </div>
                </>
              )}

              {selectedNode === 'pipeline' && (
                <>
                  <div className="space-y-2">
                    {presetEntries.map(([name, p]) => (
                      <div
                        key={name}
                        className="rounded-md border border-white/[0.07] bg-[#0b0b0f] p-3 space-y-1.5"
                      >
                        <div className="flex items-center justify-between">
                          <span className="font-mono text-xs font-medium text-white">{name}</span>
                          <span className="font-mono text-[11px] text-zinc-400">
                            {p.variants?.length ?? 0} variant(s)
                          </span>
                        </div>
                        <div className="flex flex-wrap gap-1.5">
                          {(p.variants ?? []).map((v) => (
                            <span
                              key={v.name}
                              className="rounded bg-white/[0.05] px-1.5 py-0.5 font-mono text-[10px] text-zinc-300"
                            >
                              {v.name}: {v.width}×{v.height} {v.format}
                            </span>
                          ))}
                        </div>
                      </div>
                    ))}
                  </div>
                  <button
                    type="button"
                    onClick={() => onNavigateTab('templates')}
                    className="w-full rounded-md bg-violet-600 py-2 text-xs font-medium text-white hover:bg-violet-500"
                  >
                    Open Transform Pipeline Editor
                  </button>
                </>
              )}

              {selectedNode === 'storage' && (
                <>
                  <InlineConnectionPanel
                    adminToken={adminToken}
                    connection={connections.find((c) => c.id === connId)}
                    providers={providers}
                    apps={apps}
                    currentAppId={app.id}
                    compact
                    onRefresh={onRefresh}
                    onNotify={onNotify}
                  />

                  <form onSubmit={handleSaveProjectConfig} className="space-y-3 border-t border-white/[0.06] pt-3">
                    <label className="block space-y-1">
                      <span className="text-[11px] font-medium text-zinc-400">Storage Connection (Service Pool)</span>
                      <select
                        value={connId}
                        onChange={(e) => {
                          const c = connections.find((item) => item.id === e.target.value);
                          setConnId(e.target.value);
                          if (c?.bucket && !bucket) setBucket(c.bucket);
                          if (c?.public_base_url && !publicBaseUrl) setPublicBaseUrl(c.public_base_url);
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
                      <span className="text-[11px] font-medium text-zinc-400">Bucket</span>
                      <input
                        required
                        value={bucket}
                        onChange={(e) => setBucket(e.target.value)}
                        className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                      />
                    </label>
                    <label className="block space-y-1">
                      <span className="text-[11px] font-medium text-zinc-400">Key Prefix</span>
                      <input
                        required
                        value={prefix}
                        onChange={(e) => setPrefix(e.target.value)}
                        className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                      />
                    </label>
                    <label className="block space-y-1">
                      <span className="text-[11px] font-medium text-zinc-400">Public Base URL (CDN)</span>
                      <input
                        value={publicBaseUrl}
                        onChange={(e) => setPublicBaseUrl(e.target.value)}
                        className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                      />
                    </label>
                    <button
                      type="submit"
                      disabled={savingConfig}
                      className="w-full inline-flex items-center justify-center gap-1.5 rounded-md bg-violet-600 py-2 text-xs font-medium text-white hover:bg-violet-500 disabled:opacity-50"
                    >
                      {savingConfig ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Save className="h-3.5 w-3.5" />}
                      Save Storage Binding
                    </button>
                  </form>

                  <div className="border-t border-white/[0.06] pt-3">
                    <button
                      type="button"
                      onClick={() => onNavigateTab('storage')}
                      className="w-full rounded-md border border-white/[0.1] bg-white/[0.04] py-2 text-xs font-medium text-zinc-300 hover:bg-white/[0.08]"
                    >
                      Manage Global Storage Connections →
                    </button>
                  </div>
                </>
              )}

              {selectedNode === 'telemetry' && (
                <div className="space-y-2">
                  {metrics.length === 0 ? (
                    <p className="text-xs text-zinc-500 text-center py-6">
                      No requests recorded for {app.id} in this session yet.
                    </p>
                  ) : (
                    metrics.slice(0, 12).map((m) => (
                      <div
                        key={m.request_id}
                        className="flex items-center justify-between rounded-md border border-white/[0.06] bg-[#0b0b0f] px-3 py-2 font-mono text-[11px]"
                      >
                        <div>
                          <span className="text-white">{m.preset || 'custom'}</span>
                          <span className="ml-2 text-zinc-500">{formatBytes(m.bytes_in)} → {formatBytes(m.bytes_out)}</span>
                        </div>
                        <span className={m.status < 300 ? 'text-emerald-300' : 'text-rose-300'}>
                          {m.status} · {m.total_ms}ms
                        </span>
                      </div>
                    ))
                  )}
                </div>
              )}
            </div>
          </aside>
        )}
      </div>
    </div>
  );
}

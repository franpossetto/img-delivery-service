import { useEffect, useState } from 'react';
import { Check, Copy, KeyRound, Loader2, RefreshCw, Save, Trash2 } from 'lucide-react';
import { api } from '../api';
import { APIKeyInfo, AppConfig, ProviderProfile, StorageConnection } from '../types';
import { InlineConnectionPanel } from './StorageConnectionEditor';

interface Props {
  adminToken: string;
  apps: AppConfig[];
  providers: ProviderProfile[];
  selectedAppId?: string;
  onSelectApp?: (appId: string) => void;
  connections: StorageConnection[];
  onRefresh: () => Promise<void>;
  onUseAppKey: (token: string, appId: string) => void;
  onNotify: (kind: 'success' | 'error', msg: string) => void;
}

export function AppsKeysView({
  adminToken,
  apps,
  providers,
  selectedAppId: propAppId,
  onSelectApp,
  connections,
  onRefresh,
  onUseAppKey,
  onNotify,
}: Props) {
  const [localAppId, setLocalAppId] = useState(apps[0]?.id ?? '');
  const selectedAppId = propAppId || localAppId;
  const setSelectedAppId = (id: string) => {
    setLocalAppId(id);
    onSelectApp?.(id);
  };

  const activeApp = apps.find((a) => a.id === selectedAppId) ?? apps[0];

  const [keys, setKeys] = useState<APIKeyInfo[]>([]);
  const [newKeyLabel, setNewKeyLabel] = useState('primary');
  const [newPlaintextKey, setNewPlaintextKey] = useState('');
  const [copied, setCopied] = useState(false);

  // Per-project storage binding & rate limit
  const [connId, setConnId] = useState(activeApp?.storage.connection_id ?? '');
  const [bucket, setBucket] = useState(activeApp?.storage.bucket ?? '');
  const [prefix, setPrefix] = useState(activeApp?.storage.prefix ?? '');
  const [publicBaseUrl, setPublicBaseUrl] = useState(activeApp?.storage.public_base_url ?? '');
  const [rpm, setRpm] = useState(activeApp?.rate_limit?.requests_per_minute ?? 120);
  const [burst, setBurst] = useState(activeApp?.rate_limit?.burst ?? 30);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!activeApp) return;
    setConnId(activeApp.storage.connection_id ?? '');
    setBucket(activeApp.storage.bucket ?? '');
    setPrefix(activeApp.storage.prefix ?? '');
    setPublicBaseUrl(activeApp.storage.public_base_url ?? '');
    setRpm(activeApp.rate_limit?.requests_per_minute ?? 120);
    setBurst(activeApp.rate_limit?.burst ?? 30);
  }, [activeApp]);

  async function loadKeysAndMetrics(id: string) {
    try {
      const k = id ? await api.listKeys(adminToken, id) : [];
      setKeys(k);
    } catch {
      // Handled by parent or empty state
    }
  }

  useEffect(() => {
    if (activeApp?.id) {
      void loadKeysAndMetrics(activeApp.id);
    }
  }, [activeApp?.id, adminToken]);

  async function handleSaveSettings(e: React.FormEvent) {
    e.preventDefault();
    if (!activeApp) return;
    setSaving(true);
    try {
      await api.updateApp(adminToken, activeApp.id, {
        storage: {
          connection_id: connId,
          bucket: bucket.trim(),
          prefix: prefix.trim() || activeApp.id,
          public_base_url: publicBaseUrl.trim(),
        },
        rate_limit: { requests_per_minute: Number(rpm), burst: Number(burst) },
      });
      onNotify('success', `Updated settings for "${activeApp.id}"`);
      await onRefresh();
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to update project');
    } finally {
      setSaving(false);
    }
  }

  async function handleDeleteApp(id: string) {
    if (!confirm(`Delete project "${id}" and all its keys/presets?`)) return;
    try {
      await api.deleteApp(adminToken, id);
      onNotify('success', `Deleted project "${id}"`);
      await onRefresh();
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to delete project');
    }
  }

  async function handleCreateKey(e: React.FormEvent) {
    e.preventDefault();
    if (!activeApp) return;
    try {
      const res = await api.createKey(adminToken, activeApp.id, newKeyLabel.trim() || 'default');
      setNewPlaintextKey(res.token);
      onUseAppKey(res.token, activeApp.id);
      onNotify('success', 'Generated new API key (shown once below)');
      await loadKeysAndMetrics(activeApp.id);
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to create API key');
    }
  }

  async function handleRevokeKey(keyId: string) {
    if (!activeApp || !confirm('Revoke this API key?')) return;
    try {
      await api.deleteKey(adminToken, activeApp.id, keyId);
      onNotify('success', 'API key revoked');
      await loadKeysAndMetrics(activeApp.id);
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to revoke key');
    }
  }

  if (!activeApp) {
    return (
      <div className="rounded-lg border border-dashed border-white/[0.1] p-10 text-center text-xs text-zinc-400">
        No project selected. Create or select a project in <strong>Projects</strong> first.
      </div>
    );
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-white/[0.07] pb-4">
        <div>
          <div className="flex items-center gap-2">
            <h1 className="text-lg font-semibold tracking-tight text-white">Settings & Keys</h1>
            <span className="rounded border border-white/[0.08] bg-white/[0.03] px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
              {activeApp.id}
            </span>
          </div>
          <p className="text-xs text-zinc-400 mt-0.5">
            Configure this project&apos;s storage binding, rate limits, API keys, and inspect request telemetry.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <select
            value={activeApp.id}
            onChange={(e) => setSelectedAppId(e.target.value)}
            className="rounded-md border border-white/[0.1] bg-[#111217] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
          >
            {apps.map((a) => (
              <option key={a.id} value={a.id}>
                {a.id}
              </option>
            ))}
          </select>
          <button
            type="button"
            onClick={() => void loadKeysAndMetrics(activeApp.id)}
            className="inline-flex items-center gap-1.5 rounded-md border border-white/[0.08] bg-[#111217] px-3 py-1.5 text-xs font-medium text-zinc-200 hover:border-white/[0.15] hover:bg-white/[0.04]"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            Refresh
          </button>
          <button
            type="button"
            onClick={() => void handleDeleteApp(activeApp.id)}
            className="rounded-md border border-rose-500/25 px-2.5 py-1.5 text-xs text-rose-400 hover:bg-rose-500/10"
          >
            Delete Project
          </button>
        </div>
      </div>

      <div className="grid gap-5 xl:grid-cols-12">
        {/* Project Storage Binding, Connection & Rate Limit */}
        <div className="xl:col-span-5 space-y-4 self-start">
          <div className="rounded-lg border border-white/[0.07] bg-[#111217] p-4 space-y-3">
            <h2 className="border-b border-white/[0.06] pb-3 text-xs font-medium uppercase tracking-wider text-zinc-400">
              Linked Storage Connection
            </h2>
            <InlineConnectionPanel
              adminToken={adminToken}
              connection={connections.find((c) => c.id === connId)}
              providers={providers}
              apps={apps}
              currentAppId={activeApp.id}
              onRefresh={onRefresh}
              onNotify={onNotify}
            />
          </div>

          <form onSubmit={handleSaveSettings} className="rounded-lg border border-white/[0.07] bg-[#111217] p-4 space-y-4">
            <h2 className="border-b border-white/[0.06] pb-3 text-xs font-medium uppercase tracking-wider text-zinc-400">
              Storage Binding & Rate Limit
            </h2>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="block space-y-1 sm:col-span-2">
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
              <label className="block space-y-1 sm:col-span-2">
                <span className="text-[11px] font-medium text-zinc-400">Public Base URL (CDN)</span>
                <input
                  value={publicBaseUrl}
                  onChange={(e) => setPublicBaseUrl(e.target.value)}
                  className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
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
            <button
              type="submit"
              disabled={saving}
              className="inline-flex items-center gap-1.5 rounded-md bg-violet-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-violet-500 disabled:opacity-50"
            >
              {saving ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Save className="h-3.5 w-3.5" />}
              Save Project Settings
            </button>
          </form>
        </div>

        {/* Project API Keys */}
        <div className="xl:col-span-7 rounded-lg border border-white/[0.07] bg-[#111217] p-4 space-y-4 self-start">
          <div className="flex items-center justify-between border-b border-white/[0.06] pb-3">
            <h2 className="text-xs font-medium uppercase tracking-wider text-zinc-400">
              API Keys ({keys.length})
            </h2>
            <span className="text-[11px] text-zinc-500">Supports 2-key zero-downtime rotation</span>
          </div>

          <form onSubmit={handleCreateKey} className="flex items-center gap-2">
            <input
              value={newKeyLabel}
              onChange={(e) => setNewKeyLabel(e.target.value)}
              placeholder="Key label (e.g. prod-primary)"
              className="flex-1 rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 text-xs text-white placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none"
            />
            <button
              type="submit"
              className="inline-flex items-center gap-1.5 rounded-md bg-violet-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-violet-500"
            >
              <KeyRound className="h-3.5 w-3.5" />
              Generate Key
            </button>
          </form>

          {newPlaintextKey && (
            <div className="flex items-center gap-2 rounded-md border border-emerald-500/25 bg-emerald-500/10 px-3 py-2 font-mono text-xs text-emerald-200">
              <span className="flex-1 truncate">{newPlaintextKey}</span>
              <button
                type="button"
                onClick={() => {
                  void navigator.clipboard.writeText(newPlaintextKey);
                  setCopied(true);
                  setTimeout(() => setCopied(false), 1500);
                }}
                className="inline-flex items-center gap-1 rounded border border-white/[0.1] bg-[#0b0b0f] px-2 py-0.5 text-[11px] text-zinc-200"
              >
                {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
                {copied ? 'Copied' : 'Copy'}
              </button>
            </div>
          )}

          <div className="space-y-1.5">
            {keys.length === 0 ? (
              <p className="text-xs text-zinc-500 py-4 text-center">No API keys yet for &quot;{activeApp.id}&quot;.</p>
            ) : (
              keys.map((k) => (
                <div
                  key={k.id}
                  className="flex items-center justify-between rounded-md border border-white/[0.06] bg-[#0b0b0f] px-3 py-2 text-xs"
                >
                  <div className="flex items-center gap-2.5 min-w-0">
                    <span className="font-medium text-white truncate">{k.label || 'default'}</span>
                    <span className="rounded bg-white/[0.04] px-1.5 py-0.5 font-mono text-[11px] text-zinc-400">
                      {k.key_prefix}
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={() => void handleRevokeKey(k.id)}
                    className="rounded p-1 text-rose-400 hover:bg-rose-500/10"
                    title="Revoke key"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              ))
            )}
          </div>
        </div>
      </div>

    </div>
  );
}

import { useState } from 'react';
import {
  CheckCircle2,
  Database,
  HardDrive,
  Loader2,
  Plus,
  RefreshCw,
  Trash2,
  XCircle,
} from 'lucide-react';
import { api } from '../api';
import { ConnectionPayload, ProviderProfile, StorageConnection } from '../types';

interface Props {
  adminToken: string;
  providers: ProviderProfile[];
  connections: StorageConnection[];
  onRefresh: () => Promise<void>;
  onNotify: (kind: 'success' | 'error', msg: string) => void;
}

const FIELD_META: Record<string, { label: string; placeholder: string; secret?: boolean }> = {
  name: { label: 'Connection Name', placeholder: 'e.g. prod-r2-media' },
  endpoint: { label: 'S3 Endpoint URL', placeholder: 'https://<account>.r2.cloudflarestorage.com' },
  region: { label: 'Region', placeholder: 'auto or us-east-1' },
  bucket: { label: 'Default Bucket', placeholder: 'media-assets' },
  public_base_url: { label: 'Public Base URL (CDN)', placeholder: 'https://cdn.example.com' },
  local_root: { label: 'Local Directory Path', placeholder: '/data/local-buckets' },
  access_key_id: { label: 'Access Key ID', placeholder: 'AKIA...' },
  secret_access_key: { label: 'Secret Access Key', placeholder: '••••••••', secret: true },
};

export function StorageView({ adminToken, providers, connections, onRefresh, onNotify }: Props) {
  const [selectedProvider, setSelectedProvider] = useState<string>(providers[0]?.id ?? 'r2');
  const [editingId, setEditingId] = useState<string | null>(null);
  const [form, setForm] = useState<ConnectionPayload>({
    name: '',
    provider: providers[0]?.id ?? 'r2',
    region: providers[0]?.default_region ?? '',
  });
  const [dryWrite, setDryWrite] = useState(false);
  const [testing, setTesting] = useState(false);
  const [saving, setSaving] = useState(false);
  const [testResult, setTestResult] = useState<{ ok: boolean; msg: string } | null>(null);

  const profile = providers.find((p) => p.id === selectedProvider) ?? providers[0];
  const visibleFields = profile
    ? [...profile.required_fields, ...profile.optional_fields]
    : ['name', 'endpoint', 'region', 'bucket', 'access_key_id', 'secret_access_key', 'public_base_url'];

  function selectProfile(id: string) {
    const p = providers.find((item) => item.id === id);
    setSelectedProvider(id);
    setEditingId(null);
    setTestResult(null);
    setForm({
      name: '',
      provider: id,
      region: p?.default_region ?? '',
      endpoint: '',
      bucket: '',
      public_base_url: '',
      local_root: '',
      access_key_id: '',
      secret_access_key: '',
    });
  }

  function startEdit(conn: StorageConnection) {
    setEditingId(conn.id);
    setSelectedProvider(conn.provider);
    setTestResult(null);
    setForm({
      id: conn.id,
      name: conn.name,
      provider: conn.provider,
      endpoint: conn.endpoint ?? '',
      region: conn.region ?? '',
      bucket: conn.bucket ?? '',
      public_base_url: conn.public_base_url ?? '',
      local_root: conn.local_root ?? '',
      access_key_id: '',
      secret_access_key: '',
    });
  }

  async function handleTestUnsaved() {
    setTesting(true);
    setTestResult(null);
    try {
      await api.testUnsavedConnection(adminToken, { ...form, provider: selectedProvider, dry_write: dryWrite });
      setTestResult({ ok: true, msg: dryWrite ? 'Connected + dry write/delete succeeded' : 'Connection verified' });
    } catch (err) {
      setTestResult({ ok: false, msg: err instanceof Error ? err.message : 'Connection failed' });
    } finally {
      setTesting(false);
    }
  }

  async function handleSave(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    try {
      const payload: ConnectionPayload = { ...form, provider: selectedProvider };
      if (editingId) {
        await api.updateConnection(adminToken, editingId, payload);
        onNotify('success', `Updated storage connection "${payload.name}"`);
      } else {
        await api.createConnection(adminToken, payload);
        onNotify('success', `Created storage connection "${payload.name}"`);
      }
      selectProfile(selectedProvider);
      await onRefresh();
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to save connection');
    } finally {
      setSaving(false);
    }
  }

  async function handleDelete(conn: StorageConnection) {
    if (!confirm(`Delete connection "${conn.name}"?`)) return;
    try {
      await api.deleteConnection(adminToken, conn.id);
      onNotify('success', `Deleted "${conn.name}"`);
      await onRefresh();
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to delete connection');
    }
  }

  async function handleTestSaved(conn: StorageConnection) {
    try {
      await api.testConnection(adminToken, conn.id, false);
      onNotify('success', `"${conn.name}" connection is healthy`);
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : `"${conn.name}" test failed`);
    }
  }

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between border-b border-white/[0.07] pb-4">
        <div>
          <div className="flex items-center gap-2">
            <h1 className="text-lg font-semibold tracking-tight text-white">Storage Connections</h1>
            <span className="rounded border border-white/[0.08] bg-white/[0.03] px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
              Service Pool
            </span>
          </div>
          <p className="text-xs text-zinc-400 mt-0.5">
            Reusable S3/R2/MinIO/Local credential profiles encrypted with AES-256-GCM. Projects bind to these connections with their own bucket and prefix.
          </p>
        </div>
        <button
          onClick={() => void onRefresh()}
          className="inline-flex items-center gap-1.5 rounded-md border border-white/[0.08] bg-[#111217] px-3 py-1.5 text-xs font-medium text-zinc-200 hover:border-white/[0.15] hover:bg-white/[0.04]"
        >
          <RefreshCw className="h-3.5 w-3.5" />
          Refresh
        </button>
      </div>

      <div className="grid gap-5 xl:grid-cols-12">
        {/* Form */}
        <div className="xl:col-span-7 rounded-lg border border-white/[0.07] bg-[#111217] p-4 space-y-4">
          <div className="flex items-center justify-between border-b border-white/[0.06] pb-3">
            <h2 className="text-xs font-medium uppercase tracking-wider text-zinc-400">
              {editingId ? 'Edit Connection' : 'Add Connection'}
            </h2>
            {editingId && (
              <button
                type="button"
                onClick={() => selectProfile(selectedProvider)}
                className="text-xs text-violet-400 hover:text-violet-300"
              >
                Cancel edit
              </button>
            )}
          </div>

          <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
            {providers.map((p) => {
              const active = p.id === selectedProvider;
              return (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => selectProfile(p.id)}
                  className={`flex flex-col items-start gap-0.5 rounded-md border p-2.5 text-left transition ${
                    active
                      ? 'border-violet-500/60 bg-violet-500/10 text-white'
                      : 'border-white/[0.07] bg-[#0b0b0f] text-zinc-300 hover:border-white/[0.14]'
                  }`}
                >
                  <div className="flex items-center gap-1.5 text-xs font-medium">
                    {p.kind === 'local' ? <HardDrive className="h-3.5 w-3.5 text-zinc-400" /> : <Database className="h-3.5 w-3.5 text-zinc-400" />}
                    <span>{p.name}</span>
                  </div>
                  <span className="font-mono text-[10px] text-zinc-500 uppercase">{p.kind}</span>
                </button>
              );
            })}
          </div>

          <form onSubmit={handleSave} className="space-y-4">
            <div className="grid gap-3.5 sm:grid-cols-2">
              {visibleFields.map((field) => {
                const meta = FIELD_META[field] ?? { label: field, placeholder: '' };
                const required =
                  profile?.required_fields.includes(field) &&
                  !(editingId && (field === 'access_key_id' || field === 'secret_access_key'));
                const val = (form[field as keyof ConnectionPayload] as string | undefined) ?? '';
                const hint = field === 'endpoint' ? profile?.endpoint_hint : undefined;

                return (
                  <label key={field} className="block space-y-1">
                    <span className="text-[11px] font-medium text-zinc-400">
                      {meta.label}
                      {required ? <span className="text-rose-400"> *</span> : null}
                    </span>
                    <input
                      type={meta.secret ? 'password' : 'text'}
                      required={Boolean(required)}
                      value={val}
                      placeholder={
                        editingId && meta.secret ? 'Leave blank to keep existing' : hint || meta.placeholder
                      }
                      onChange={(e) => setForm((prev) => ({ ...prev, [field]: e.target.value }))}
                      className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none"
                    />
                  </label>
                );
              })}
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-white/[0.06] pt-3">
              <label className="inline-flex items-center gap-2 text-xs text-zinc-400 cursor-pointer">
                <input
                  type="checkbox"
                  checked={dryWrite}
                  onChange={(e) => setDryWrite(e.target.checked)}
                  className="accent-violet-500"
                />
                Dry write/delete check on test
              </label>

              <div className="flex items-center gap-2">
                <button
                  type="button"
                  disabled={testing}
                  onClick={() => void handleTestUnsaved()}
                  className="inline-flex items-center gap-1.5 rounded-md border border-white/[0.1] bg-white/[0.04] px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-white/[0.08] disabled:opacity-50"
                >
                  {testing && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                  Test
                </button>
                <button
                  type="submit"
                  disabled={saving}
                  className="inline-flex items-center gap-1.5 rounded-md bg-violet-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-violet-500 disabled:opacity-50"
                >
                  {saving ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Plus className="h-3.5 w-3.5" />}
                  {editingId ? 'Save Changes' : 'Save Connection'}
                </button>
              </div>
            </div>

            {testResult && (
              <div
                className={`flex items-center gap-2 rounded-md border px-3 py-2 text-xs ${
                  testResult.ok
                    ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-300'
                    : 'border-rose-500/25 bg-rose-500/10 text-rose-300'
                }`}
              >
                {testResult.ok ? <CheckCircle2 className="h-3.5 w-3.5 shrink-0" /> : <XCircle className="h-3.5 w-3.5 shrink-0" />}
                <span>{testResult.msg}</span>
              </div>
            )}
          </form>
        </div>

        {/* Saved connections */}
        <div className="xl:col-span-5 rounded-lg border border-white/[0.07] bg-[#111217] p-4 space-y-3.5 self-start">
          <h2 className="border-b border-white/[0.06] pb-3 text-xs font-medium uppercase tracking-wider text-zinc-400">
            Configured Connections ({connections.length})
          </h2>
          {connections.length === 0 ? (
            <div className="rounded-md border border-dashed border-white/[0.08] p-6 text-center text-xs text-zinc-500">
              No storage connections yet. Create one on the left or use the Setup Wizard.
            </div>
          ) : (
            <div className="space-y-2.5">
              {connections.map((conn) => (
                <div
                  key={conn.id}
                  className="rounded-md border border-white/[0.07] bg-[#0b0b0f] p-3 space-y-1.5"
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="text-xs font-medium text-white truncate">{conn.name}</span>
                        <span className="rounded border border-white/[0.08] bg-white/[0.04] px-1.5 py-0.5 font-mono text-[10px] uppercase text-zinc-300">
                          {conn.provider}
                        </span>
                      </div>
                      <p className="font-mono text-[11px] text-zinc-400 mt-1 truncate">
                        {conn.provider === 'local'
                          ? conn.local_root
                          : `${conn.bucket || '(no bucket)'} · ${conn.endpoint || conn.region || 'aws'}`}
                      </p>
                      {conn.public_base_url && (
                        <p className="font-mono text-[11px] text-violet-400 truncate mt-0.5">{conn.public_base_url}</p>
                      )}
                    </div>
                    <div className="flex items-center gap-1 shrink-0">
                      <button
                        type="button"
                        onClick={() => void handleTestSaved(conn)}
                        className="rounded px-2 py-1 text-[11px] font-medium text-emerald-300 hover:bg-emerald-500/10"
                      >
                        Test
                      </button>
                      <button
                        type="button"
                        onClick={() => startEdit(conn)}
                        className="rounded px-2 py-1 text-[11px] font-medium text-zinc-300 hover:bg-white/[0.06]"
                      >
                        Edit
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleDelete(conn)}
                        className="rounded p-1 text-rose-400 hover:bg-rose-500/10"
                        title="Delete connection"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

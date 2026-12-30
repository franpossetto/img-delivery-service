import { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Database,
  HardDrive,
  Loader2,
  Pencil,
  PlugZap,
  Save,
  X,
  XCircle,
} from 'lucide-react';
import { api } from '../api';
import { AppConfig, ConnectionPayload, ProviderProfile, StorageConnection } from '../types';

export const CONNECTION_FIELD_META: Record<
  string,
  { label: string; placeholder: string; secret?: boolean }
> = {
  name: { label: 'Connection Name', placeholder: 'e.g. prod-r2-media' },
  endpoint: { label: 'S3 Endpoint URL', placeholder: 'https://<account>.r2.cloudflarestorage.com' },
  region: { label: 'Region', placeholder: 'auto or us-east-1' },
  bucket: { label: 'Default Bucket', placeholder: 'media-assets' },
  public_base_url: { label: 'Public Base URL (CDN)', placeholder: 'https://cdn.example.com' },
  local_root: { label: 'Local Directory Path', placeholder: '/data/local-buckets' },
  access_key_id: { label: 'Access Key ID', placeholder: 'AKIA...' },
  secret_access_key: { label: 'Secret Access Key', placeholder: '••••••••', secret: true },
};

interface FieldsProps {
  providers: ProviderProfile[];
  selectedProvider: string;
  onSelectProvider?: (providerId: string) => void;
  form: ConnectionPayload;
  onChange: (updater: (prev: ConnectionPayload) => ConnectionPayload) => void;
  isEditing?: boolean;
  excludeFields?: string[];
  compact?: boolean;
}

export function StorageProviderFields({
  providers,
  selectedProvider,
  onSelectProvider,
  form,
  onChange,
  isEditing = false,
  excludeFields = [],
  compact = false,
}: FieldsProps) {
  const profile = providers.find((p) => p.id === selectedProvider) ?? providers[0];
  const rawFields = profile
    ? [...profile.required_fields, ...profile.optional_fields]
    : ['endpoint', 'region', 'access_key_id', 'secret_access_key'];
  const visibleFields = rawFields.filter((f) => !excludeFields.includes(f));

  return (
    <div className="space-y-3">
      {onSelectProvider && providers.length > 0 && (
        <div className={`grid gap-2 ${compact ? 'grid-cols-2' : 'grid-cols-2 sm:grid-cols-4'}`}>
          {providers.map((p) => {
            const active = p.id === selectedProvider;
            return (
              <button
                key={p.id}
                type="button"
                onClick={() => onSelectProvider(p.id)}
                className={`flex flex-col items-start gap-0.5 rounded-md border p-2 text-left transition ${
                  active
                    ? 'border-violet-500/60 bg-violet-500/10 text-white'
                    : 'border-white/[0.07] bg-[#0b0b0f] text-zinc-300 hover:border-white/[0.14]'
                }`}
              >
                <div className="flex items-center gap-1.5 text-xs font-medium">
                  {p.kind === 'local' ? (
                    <HardDrive className="h-3.5 w-3.5 text-zinc-400" />
                  ) : (
                    <Database className="h-3.5 w-3.5 text-zinc-400" />
                  )}
                  <span className="truncate">{p.name}</span>
                </div>
                <span className="font-mono text-[10px] text-zinc-500 uppercase">{p.kind}</span>
              </button>
            );
          })}
        </div>
      )}

      <div className={`grid gap-3 ${compact ? 'grid-cols-1' : 'sm:grid-cols-2'}`}>
        {visibleFields.map((field) => {
          const meta = CONNECTION_FIELD_META[field] ?? { label: field, placeholder: '' };
          const required =
            Boolean(profile?.required_fields.includes(field)) &&
            !(isEditing && (field === 'access_key_id' || field === 'secret_access_key'));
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
                required={required}
                value={val}
                placeholder={
                  isEditing && (field === 'access_key_id' || field === 'secret_access_key')
                    ? 'Leave blank to keep existing'
                    : hint || meta.placeholder
                }
                onChange={(e) => onChange((prev) => ({ ...prev, [field]: e.target.value }))}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none"
              />
            </label>
          );
        })}
      </div>
    </div>
  );
}

interface InlineCardProps {
  adminToken: string;
  connection: StorageConnection | undefined;
  providers: ProviderProfile[];
  apps: AppConfig[];
  currentAppId: string;
  compact?: boolean;
  onRefresh: () => Promise<void>;
  onNotify: (kind: 'success' | 'error', msg: string) => void;
}

export function InlineConnectionPanel({
  adminToken,
  connection,
  providers,
  apps,
  currentAppId,
  compact = false,
  onRefresh,
  onNotify,
}: InlineCardProps) {
  const [editing, setEditing] = useState(false);
  const [testing, setTesting] = useState(false);
  const [saving, setSaving] = useState(false);
  const [dryWrite, setDryWrite] = useState(false);
  const [testResult, setTestResult] = useState<{ ok: boolean; msg: string } | null>(null);
  const [draft, setDraft] = useState<ConnectionPayload>({
    name: '',
    provider: 'r2',
  });

  useEffect(() => {
    setEditing(false);
    setTestResult(null);
    if (!connection) return;
    setDraft({
      id: connection.id,
      name: connection.name,
      provider: connection.provider,
      endpoint: connection.endpoint ?? '',
      region: connection.region ?? '',
      bucket: connection.bucket ?? '',
      public_base_url: connection.public_base_url ?? '',
      local_root: connection.local_root ?? '',
      access_key_id: '',
      secret_access_key: '',
    });
  }, [connection]);

  if (!connection) {
    return (
      <div className="rounded-md border border-dashed border-white/[0.08] bg-[#0b0b0f] p-3 text-[11px] text-zinc-500">
        No storage connection selected.
      </div>
    );
  }

  const sharedApps = apps.filter((a) => a.storage.connection_id === connection.id);
  const otherApps = sharedApps.filter((a) => a.id !== currentAppId);
  const isShared = sharedApps.length > 1;

  function openEdit() {
    if (!connection) return;
    setDraft({
      id: connection.id,
      name: connection.name,
      provider: connection.provider,
      endpoint: connection.endpoint ?? '',
      region: connection.region ?? '',
      bucket: connection.bucket ?? '',
      public_base_url: connection.public_base_url ?? '',
      local_root: connection.local_root ?? '',
      access_key_id: '',
      secret_access_key: '',
    });
    setTestResult(null);
    setEditing(true);
  }

  async function handleTest() {
    if (!connection) return;
    setTesting(true);
    setTestResult(null);
    try {
      if (editing) {
        await api.testUnsavedConnection(adminToken, {
          ...draft,
          id: connection.id,
          provider: connection.provider,
          dry_write: dryWrite,
        });
      } else {
        await api.testConnection(adminToken, connection.id, dryWrite);
      }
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

  async function handleSave(e: React.FormEvent) {
    e.preventDefault();
    if (!connection) return;
    setSaving(true);
    try {
      await api.updateConnection(adminToken, connection.id, {
        ...draft,
        id: connection.id,
        provider: connection.provider,
      });
      onNotify('success', `Updated connection "${connection.name}"`);
      setEditing(false);
      await onRefresh();
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to update connection');
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="rounded-md border border-white/[0.08] bg-[#0b0b0f] p-3 space-y-2.5">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0 space-y-0.5">
          <div className="flex items-center gap-1.5 flex-wrap">
            <span className="text-xs font-medium text-white truncate">{connection.name}</span>
            <span className="rounded border border-white/[0.08] bg-white/[0.04] px-1.5 py-0.5 font-mono text-[10px] uppercase text-zinc-300">
              {connection.provider}
            </span>
            {isShared && (
              <span className="rounded border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-[10px] font-medium text-amber-300">
                Shared ({sharedApps.length})
              </span>
            )}
          </div>
          <p className="font-mono text-[11px] text-zinc-400 truncate">
            {connection.provider === 'local'
              ? connection.local_root || '(no local root)'
              : [connection.endpoint, connection.region].filter(Boolean).join(' · ') || 'default endpoint'}
          </p>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          {!editing && (
            <button
              type="button"
              disabled={testing}
              onClick={() => void handleTest()}
              className="inline-flex items-center gap-1 rounded border border-white/[0.08] bg-white/[0.04] px-2 py-1 text-[11px] font-medium text-emerald-300 hover:bg-emerald-500/10 disabled:opacity-50"
            >
              {testing ? <Loader2 className="h-3 w-3 animate-spin" /> : <PlugZap className="h-3 w-3" />}
              Test
            </button>
          )}
          <button
            type="button"
            onClick={() => (editing ? setEditing(false) : openEdit())}
            className="inline-flex items-center gap-1 rounded border border-white/[0.08] bg-white/[0.04] px-2 py-1 text-[11px] font-medium text-zinc-300 hover:bg-white/[0.08]"
          >
            {editing ? <X className="h-3 w-3" /> : <Pencil className="h-3 w-3" />}
            {editing ? 'Cancel' : 'Edit'}
          </button>
        </div>
      </div>

      {editing && (
        <form onSubmit={handleSave} className="space-y-3 border-t border-white/[0.06] pt-3">
          {isShared && (
            <div className="flex items-start gap-2 rounded-md border border-amber-500/25 bg-amber-500/10 px-2.5 py-2 text-[11px] text-amber-200">
              <AlertTriangle className="h-3.5 w-3.5 shrink-0 mt-0.5 text-amber-400" />
              <span>
                Shared with{' '}
                <span className="font-mono text-amber-100">{otherApps.map((a) => a.id).join(', ')}</span>.
                Endpoint or credential updates affect all linked projects.
              </span>
            </div>
          )}

          <StorageProviderFields
            providers={providers}
            selectedProvider={connection.provider}
            form={draft}
            onChange={setDraft}
            isEditing
            excludeFields={['name', 'bucket', 'public_base_url']}
            compact={compact}
          />

          <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
            <label className="inline-flex items-center gap-1.5 text-[11px] text-zinc-400 cursor-pointer">
              <input
                type="checkbox"
                checked={dryWrite}
                onChange={(e) => setDryWrite(e.target.checked)}
                className="accent-violet-500"
              />
              Dry write check
            </label>

            <div className="flex items-center gap-1.5">
              <button
                type="button"
                disabled={testing}
                onClick={() => void handleTest()}
                className="inline-flex items-center gap-1 rounded border border-white/[0.1] bg-white/[0.04] px-2.5 py-1 text-[11px] font-medium text-zinc-200 hover:bg-white/[0.08] disabled:opacity-50"
              >
                {testing && <Loader2 className="h-3 w-3 animate-spin" />}
                Test Draft
              </button>
              <button
                type="submit"
                disabled={saving}
                className="inline-flex items-center gap-1 rounded bg-violet-600 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-violet-500 disabled:opacity-50"
              >
                {saving ? <Loader2 className="h-3 w-3 animate-spin" /> : <Save className="h-3 w-3" />}
                Save Connection
              </button>
            </div>
          </div>
        </form>
      )}

      {testResult && (
        <div
          className={`flex items-center gap-1.5 rounded-md border px-2.5 py-1.5 text-[11px] ${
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
          <span className="truncate">{testResult.msg}</span>
        </div>
      )}
    </div>
  );
}

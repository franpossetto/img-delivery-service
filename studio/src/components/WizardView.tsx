import { useState } from 'react';
import { ArrowRight, Check, Copy, Database, KeyRound, Layers, Loader2, Rocket } from 'lucide-react';
import { api } from '../api';
import { ConnectionPayload, ProviderProfile, StorageConnection, VariantSpec } from '../types';

interface Props {
  adminToken: string;
  providers: ProviderProfile[];
  connections: StorageConnection[];
  onRefresh: () => Promise<void>;
  onApiKeyCreated: (token: string) => void;
  onFinish: () => void;
  onNotify: (kind: 'success' | 'error', msg: string) => void;
}

export function WizardView({
  adminToken,
  providers,
  connections,
  onRefresh,
  onApiKeyCreated,
  onFinish,
  onNotify,
}: Props) {
  const [step, setStep] = useState<1 | 2 | 3>(connections.length > 0 ? 2 : 1);
  const [busy, setBusy] = useState(false);

  const [provider, setProvider] = useState('minio');
  const [connName, setConnName] = useState('local-minio');
  const [endpoint, setEndpoint] = useState('http://minio:9000');
  const [region, setRegion] = useState('us-east-1');
  const [bucket, setBucket] = useState('media-assets');
  const [publicBaseUrl, setPublicBaseUrl] = useState('http://localhost:9000/media-assets');
  const [localRoot, setLocalRoot] = useState('/data/local-buckets');
  const [accessKey, setAccessKey] = useState('minioadmin');
  const [secretKey, setSecretKey] = useState('minioadmin');
  const [createdConnId, setCreatedConnId] = useState<string>(connections[0]?.id ?? '');

  const [appId, setAppId] = useState('web-app');
  const [prefix, setPrefix] = useState('web-app');
  const [presetName, setPresetName] = useState('default');
  const [width, setWidth] = useState(1200);
  const [height, setHeight] = useState(1200);
  const [format, setFormat] = useState<VariantSpec['format']>('webp');
  const [quality, setQuality] = useState(82);

  const [generatedToken, setGeneratedToken] = useState('');
  const [copied, setCopied] = useState(false);

  const selectedProfile = providers.find((p) => p.id === provider);

  async function handleStep1(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      const payload: ConnectionPayload = {
        name: connName,
        provider,
        endpoint: selectedProfile?.kind === 's3' ? endpoint : undefined,
        region: selectedProfile?.kind === 's3' ? region : undefined,
        bucket,
        public_base_url: publicBaseUrl,
        local_root: selectedProfile?.kind === 'local' ? localRoot : undefined,
        access_key_id: selectedProfile?.kind === 's3' ? accessKey : undefined,
        secret_access_key: selectedProfile?.kind === 's3' ? secretKey : undefined,
      };
      await api.testUnsavedConnection(adminToken, payload);
      const created = await api.createConnection(adminToken, payload);
      setCreatedConnId(created.id);
      await onRefresh();
      onNotify('success', `Connected "${created.name}"`);
      setStep(2);
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to connect bucket');
    } finally {
      setBusy(false);
    }
  }

  async function handleStep2(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      const connId = createdConnId || connections[0]?.id;
      await api.createApp(adminToken, {
        id: appId,
        storage: {
          connection_id: connId,
          bucket,
          prefix,
          public_base_url: publicBaseUrl,
        },
        rate_limit: { requests_per_minute: 120, burst: 30 },
      });
      await api.upsertPreset(adminToken, appId, presetName, {
        keep_original: false,
        variants: [
          {
            name: 'optimized',
            width,
            height,
            fit: 'inside',
            gravity: 'center',
            format,
            quality,
            strip_metadata: true,
          },
        ],
      });
      const keyRes = await api.createKey(adminToken, appId, 'studio-quickstart');
      setGeneratedToken(keyRes.token);
      onApiKeyCreated(keyRes.token);
      await onRefresh();
      onNotify('success', `Created app "${appId}" and template "${presetName}"`);
      setStep(3);
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to create app & template');
    } finally {
      setBusy(false);
    }
  }

  function copyToken() {
    void navigator.clipboard.writeText(generatedToken);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  }

  return (
    <div className="max-w-3xl space-y-5">
      <div className="border-b border-white/[0.07] pb-4">
        <h1 className="flex items-center gap-2 text-lg font-semibold tracking-tight text-white">
          <Rocket className="h-4 w-4 text-violet-400" />
          Setup Wizard
        </h1>
        <p className="text-xs text-zinc-400 mt-0.5">
          Connect a bucket, create your first template, and generate an API key in three steps.
        </p>
      </div>

      {/* Stepper */}
      <div className="grid grid-cols-3 gap-2.5">
        {[
          { num: 1, title: 'Connect Bucket', icon: Database },
          { num: 2, title: 'Create Template', icon: Layers },
          { num: 3, title: 'Copy API Key', icon: KeyRound },
        ].map((item) => {
          const Icon = item.icon;
          const active = step === item.num;
          const done = step > item.num;
          return (
            <div
              key={item.num}
              className={`flex items-center gap-2.5 rounded-md border px-3 py-2.5 text-xs font-medium ${
                active
                  ? 'border-violet-500/60 bg-violet-500/10 text-white'
                  : done
                    ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-300'
                    : 'border-white/[0.07] bg-[#111217] text-zinc-500'
              }`}
            >
              <div className="flex h-5 w-5 items-center justify-center rounded-full bg-[#0b0b0f] font-mono text-[11px]">
                {done ? <Check className="h-3 w-3" /> : item.num}
              </div>
              <Icon className="h-3.5 w-3.5 shrink-0" />
              <span className="truncate">{item.title}</span>
            </div>
          );
        })}
      </div>

      {step === 1 && (
        <form onSubmit={handleStep1} className="rounded-lg border border-white/[0.07] bg-[#111217] p-5 space-y-4">
          <div className="grid gap-3.5 sm:grid-cols-2">
            <label className="block space-y-1">
              <span className="text-[11px] font-medium text-zinc-400">Storage Provider</span>
              <select
                value={provider}
                onChange={(e) => {
                  const id = e.target.value;
                  setProvider(id);
                  const p = providers.find((item) => item.id === id);
                  if (p?.default_region) setRegion(p.default_region);
                }}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 text-xs text-white focus:border-violet-500 focus:outline-none"
              >
                {providers.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="block space-y-1">
              <span className="text-[11px] font-medium text-zinc-400">Connection Name</span>
              <input
                required
                value={connName}
                onChange={(e) => setConnName(e.target.value)}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 text-xs text-white focus:border-violet-500 focus:outline-none"
              />
            </label>

            {selectedProfile?.kind === 'local' ? (
              <label className="block space-y-1 sm:col-span-2">
                <span className="text-[11px] font-medium text-zinc-400">Local Root Directory</span>
                <input
                  required
                  value={localRoot}
                  onChange={(e) => setLocalRoot(e.target.value)}
                  className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                />
              </label>
            ) : (
              <>
                <label className="block space-y-1">
                  <span className="text-[11px] font-medium text-zinc-400">Endpoint URL</span>
                  <input
                    value={endpoint}
                    onChange={(e) => setEndpoint(e.target.value)}
                    placeholder={selectedProfile?.endpoint_hint}
                    className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                  />
                </label>
                <label className="block space-y-1">
                  <span className="text-[11px] font-medium text-zinc-400">Region</span>
                  <input
                    value={region}
                    onChange={(e) => setRegion(e.target.value)}
                    className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                  />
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
                  <span className="text-[11px] font-medium text-zinc-400">Public Base URL</span>
                  <input
                    value={publicBaseUrl}
                    onChange={(e) => setPublicBaseUrl(e.target.value)}
                    className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                  />
                </label>
                <label className="block space-y-1">
                  <span className="text-[11px] font-medium text-zinc-400">Access Key ID</span>
                  <input
                    required
                    value={accessKey}
                    onChange={(e) => setAccessKey(e.target.value)}
                    className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                  />
                </label>
                <label className="block space-y-1">
                  <span className="text-[11px] font-medium text-zinc-400">Secret Access Key</span>
                  <input
                    type="password"
                    required
                    value={secretKey}
                    onChange={(e) => setSecretKey(e.target.value)}
                    className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                  />
                </label>
              </>
            )}
          </div>

          <div className="flex justify-end border-t border-white/[0.06] pt-3">
            <button
              type="submit"
              disabled={busy}
              className="inline-flex items-center gap-1.5 rounded-md bg-violet-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-violet-500 disabled:opacity-50"
            >
              {busy && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              Verify & Continue
              <ArrowRight className="h-3.5 w-3.5" />
            </button>
          </div>
        </form>
      )}

      {step === 2 && (
        <form onSubmit={handleStep2} className="rounded-lg border border-white/[0.07] bg-[#111217] p-5 space-y-4">
          <div className="grid gap-3.5 sm:grid-cols-2">
            <label className="block space-y-1">
              <span className="text-[11px] font-medium text-zinc-400">App ID</span>
              <input
                required
                value={appId}
                onChange={(e) => {
                  setAppId(e.target.value);
                  setPrefix(e.target.value);
                }}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
              />
            </label>
            <label className="block space-y-1">
              <span className="text-[11px] font-medium text-zinc-400">Storage Key Prefix</span>
              <input
                required
                value={prefix}
                onChange={(e) => setPrefix(e.target.value)}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
              />
            </label>
            <label className="block space-y-1">
              <span className="text-[11px] font-medium text-zinc-400">Template Name</span>
              <input
                required
                value={presetName}
                onChange={(e) => setPresetName(e.target.value)}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
              />
            </label>
            <label className="block space-y-1">
              <span className="text-[11px] font-medium text-zinc-400">Output Format</span>
              <select
                value={format}
                onChange={(e) => setFormat(e.target.value as VariantSpec['format'])}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 text-xs text-white focus:border-violet-500 focus:outline-none"
              >
                <option value="webp">WebP</option>
                <option value="avif">AVIF</option>
                <option value="jpeg">JPEG</option>
                <option value="png">PNG</option>
              </select>
            </label>
            <label className="block space-y-1">
              <span className="text-[11px] font-medium text-zinc-400">Max Width (px)</span>
              <input
                type="number"
                min={1}
                max={10000}
                value={width}
                onChange={(e) => setWidth(Number(e.target.value))}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
              />
            </label>
            <label className="block space-y-1">
              <span className="text-[11px] font-medium text-zinc-400">Max Height (px)</span>
              <input
                type="number"
                min={1}
                max={10000}
                value={height}
                onChange={(e) => setHeight(Number(e.target.value))}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
              />
            </label>
            <label className="block space-y-1 sm:col-span-2">
              <span className="text-[11px] font-medium text-zinc-400">Quality ({quality})</span>
              <input
                type="range"
                min={1}
                max={100}
                value={quality}
                onChange={(e) => setQuality(Number(e.target.value))}
                className="w-full accent-violet-500"
              />
            </label>
          </div>

          <div className="flex justify-end border-t border-white/[0.06] pt-3">
            <button
              type="submit"
              disabled={busy}
              className="inline-flex items-center gap-1.5 rounded-md bg-violet-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-violet-500 disabled:opacity-50"
            >
              {busy && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              Create App & Generate Key
              <ArrowRight className="h-3.5 w-3.5" />
            </button>
          </div>
        </form>
      )}

      {step === 3 && (
        <div className="rounded-lg border border-emerald-500/25 bg-[#111217] p-5 space-y-4">
          <h2 className="text-sm font-semibold text-emerald-300">Pipeline ready</h2>
          <p className="text-xs text-zinc-400">
            Save this Bearer API key now — it is shown only once and has been pre-loaded into your Playground.
          </p>
          <div className="flex items-center gap-2 rounded-md border border-white/[0.1] bg-[#0b0b0f] p-2.5 font-mono text-xs text-amber-300">
            <span className="flex-1 truncate">{generatedToken}</span>
            <button
              type="button"
              onClick={copyToken}
              className="inline-flex items-center gap-1 rounded border border-white/[0.1] bg-[#16171d] px-2.5 py-1 text-[11px] text-zinc-200 hover:text-white"
            >
              {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
              {copied ? 'Copied' : 'Copy'}
            </button>
          </div>
          <div className="flex justify-end">
            <button
              type="button"
              onClick={onFinish}
              className="inline-flex items-center gap-1.5 rounded-md bg-violet-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-violet-500"
            >
              Open Playground
              <ArrowRight className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

import { useEffect, useMemo, useState } from 'react';
import { Check, Code2, Copy, Eye, ImagePlus, Loader2, UploadCloud } from 'lucide-react';
import { api, formatBytes, resolveApiOrigin } from '../api';
import { AppConfig, PresetConfig, PreviewResponse, UploadResponse } from '../types';
import { EncodingControls } from './EncodingControls';

interface Props {
  appKey: string;
  onAppKeyChange: (key: string, forAppId?: string) => void;
  apps: AppConfig[];
  selectedAppId: string;
  onSelectApp: (appId: string) => void;
  onNotify: (kind: 'success' | 'error', msg: string) => void;
}

export function PlaygroundView({ appKey, onAppKeyChange, apps, selectedAppId, onSelectApp, onNotify }: Props) {
  const [file, setFile] = useState<File | null>(null);
  const [origUrl, setOrigUrl] = useState<string>('');
  const [mode, setMode] = useState<'preview' | 'upload'>('preview');
  const [usePreset, setUsePreset] = useState(true);
  const [preset, setPreset] = useState('default');
  const [assetId, setAssetId] = useState('demo-asset');

  const [keepOriginalDims, setKeepOriginalDims] = useState(false);
  const [width, setWidth] = useState('800');
  const [height, setHeight] = useState('');
  const [format, setFormat] = useState<'webp' | 'avif' | 'jpeg' | 'png'>('webp');
  const [fit, setFit] = useState<'inside' | 'cover' | 'contain'>('inside');
  const [quality, setQuality] = useState(80);
  const [effort, setEffort] = useState('');

  const [availablePresets, setAvailablePresets] = useState<string[]>([]);
  const [presetConfigs, setPresetConfigs] = useState<Record<string, PresetConfig>>({});
  const [running, setRunning] = useState(false);
  const [previewRes, setPreviewRes] = useState<PreviewResponse | null>(null);
  const [uploadRes, setUploadRes] = useState<UploadResponse | null>(null);
  const [snippetTab, setSnippetTab] = useState<'curl' | 'fetch' | 'sdk'>('curl');
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const activeApp = apps.find((a) => a.id === selectedAppId) ?? apps[0];

  useEffect(() => {
    if (!appKey) {
      const appPresets = activeApp?.presets ?? {};
      const appPresetNames = Object.keys(appPresets);
      setPresetConfigs(appPresets);
      setAvailablePresets(appPresetNames);
      if (appPresetNames[0]) setPreset(appPresetNames[0]);
      return;
    }
    void api
      .listAppPresets(appKey)
      .then((res) => {
        const presetsMap = res.presets ?? {};
        const names = Object.keys(presetsMap);
        setPresetConfigs(presetsMap);
        setAvailablePresets(names);
        if (names.length > 0 && !names.includes(preset)) {
          setPreset(names[0]);
        }
      })
      .catch(() => {
        const fallbackMap = activeApp?.presets ?? {};
        setPresetConfigs(fallbackMap);
        setAvailablePresets(Object.keys(fallbackMap));
      });
  }, [appKey, activeApp]);

  useEffect(() => {
    if (!file) {
      setOrigUrl('');
      return;
    }
    const url = URL.createObjectURL(file);
    setOrigUrl(url);
    return () => URL.revokeObjectURL(url);
  }, [file]);

  function handleDrop(e: React.DragEvent) {
    e.preventDefault();
    const dropped = e.dataTransfer.files?.[0];
    if (dropped) setFile(dropped);
  }

  async function handleRun(e: React.FormEvent) {
    e.preventDefault();
    if (!file) {
      onNotify('error', 'Select or drop an image first');
      return;
    }
    if (!appKey.trim()) {
      onNotify('error', 'Enter an App Bearer API key first');
      return;
    }

    const fd = new FormData();
    fd.append('file', file);
    if (mode === 'upload' && assetId.trim()) {
      fd.append('asset_id', assetId.trim());
    }
    if (usePreset) {
      fd.append('preset', preset);
    } else {
      if (!keepOriginalDims) {
        if (width.trim() !== '' && Number(width) > 0) fd.append('width', width.trim());
        if (height.trim() !== '' && Number(height) > 0) fd.append('height', height.trim());
        fd.append('fit', fit);
      }
      fd.append('format', format);
      fd.append('quality', String(quality));
      if (effort !== '' && format !== 'jpeg') {
        fd.append('effort', effort);
      }
    }

    setRunning(true);
    setPreviewRes(null);
    setUploadRes(null);
    try {
      if (mode === 'preview') {
        const res = await api.previewImage(appKey.trim(), fd);
        setPreviewRes(res);
        onNotify('success', `Preview ready in ${res.duration_ms} ms`);
      } else {
        const res = await api.uploadImage(appKey.trim(), fd);
        setUploadRes(res);
        onNotify('success', `Uploaded ${res.variants.length} variant(s) in ${res.duration_ms} ms`);
      }
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Transform request failed');
    } finally {
      setRunning(false);
    }
  }

  function copyText(id: string, text: string) {
    void navigator.clipboard.writeText(text);
    setCopiedKey(id);
    setTimeout(() => setCopiedKey(null), 1500);
  }

  const origin = resolveApiOrigin();
  const endpointPath = mode === 'preview' ? '/v1/images/preview' : '/v1/images';

  const snippets = useMemo(() => {
    const customFields: Array<[string, string | number]> = [];
    if (!keepOriginalDims) {
      if (width.trim() !== '' && Number(width) > 0) customFields.push(['width', Number(width)]);
      if (height.trim() !== '' && Number(height) > 0) customFields.push(['height', Number(height)]);
      customFields.push(['fit', fit]);
    }
    customFields.push(['format', format], ['quality', quality]);

    const formLines = usePreset
      ? [`-F "preset=${preset}"`]
      : customFields.map(([k, v]) => `-F "${k}=${v}"`);
    if (mode === 'upload' && assetId.trim()) {
      formLines.push(`-F "asset_id=${assetId.trim()}"`);
    }

    const curl = `curl -X POST "${origin}${endpointPath}" \\
  -H "Authorization: Bearer ${appKey || '<APP_API_KEY>'}" \\
  -F "file=@photo.jpg" \\
  ${formLines.join(' \\\n  ')}`;

    const fetchSnippet = `const form = new FormData();
form.append("file", fileInput.files[0]);
${
  usePreset
    ? `form.append("preset", "${preset}");`
    : customFields.map(([k, v]) => `form.append("${k}", "${v}");`).join('\n')
}

const res = await fetch("${origin}${endpointPath}", {
  method: "POST",
  headers: { Authorization: "Bearer ${appKey || '<APP_API_KEY>'}" },
  body: form,
});
const data = await res.json();`;

    const sdkSnippet = `import { ImgDeliveryClient } from "@img-delivery/sdk";

const client = new ImgDeliveryClient({
  baseUrl: "${origin}",
  apiKey: "${appKey || '<APP_API_KEY>'}",
});

const result = await client.${mode === 'preview' ? 'preview' : 'upload'}({
  file: fileInput.files[0],
  ${
    usePreset
      ? `preset: "${preset}",`
      : customFields
          .map(([k, v]) => `${k}: ${typeof v === 'number' ? v : `"${v}"`},`)
          .join('\n  ')
  }
});`;

    return { curl, fetch: fetchSnippet, sdk: sdkSnippet };
  }, [origin, endpointPath, appKey, usePreset, preset, keepOriginalDims, width, height, format, fit, quality, mode, assetId]);

  const resultVariants = previewRes?.variants ?? uploadRes?.variants ?? [];
  const optimizedVariants = resultVariants.filter((v) => v.name !== 'original');
  const hasOriginalPassthrough = resultVariants.some((v) => v.name === 'original');
  const optimizedOutBytes = optimizedVariants.reduce((acc, v) => acc + v.size_bytes, 0);
  const totalOutBytes = resultVariants.reduce((acc, v) => acc + v.size_bytes, 0);
  const compareOutBytes = optimizedVariants.length > 0 ? optimizedOutBytes : totalOutBytes;
  const origBytes = file?.size ?? 0;
  const savingsPct =
    origBytes > 0 && compareOutBytes > 0 ? Math.round(((origBytes - compareOutBytes) / origBytes) * 100) : null;
  const selectedPresetConfig = presetConfigs[preset];

  function formatVariantDelta(sizeBytes: number, name: string): { label: string; isSavings: boolean; isNeutral: boolean } | null {
    if (name === 'original') {
      return { label: 'passthrough', isSavings: false, isNeutral: true };
    }
    if (origBytes <= 0 || sizeBytes <= 0) return null;
    const pct = Math.round(((origBytes - sizeBytes) / origBytes) * 100);
    return {
      label: pct >= 0 ? `-${pct}%` : `+${Math.abs(pct)}%`,
      isSavings: pct >= 0,
      isNeutral: false,
    };
  }

  return (
    <div className="space-y-5">
      {/* Header Bar */}
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-white/[0.07] pb-4">
        <div>
          <h1 className="text-lg font-semibold tracking-tight text-white">Transform Playground</h1>
          <p className="text-xs text-zinc-400">
            Test presets or custom parameters with dry-run Preview or live bucket Upload.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          {apps.length > 0 && (
            <div className="flex items-center gap-2">
              <span className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">Project</span>
              <select
                value={activeApp?.id ?? ''}
                onChange={(e) => onSelectApp(e.target.value)}
                className="rounded-md border border-white/[0.1] bg-[#111217] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
              >
                {apps.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.id}
                  </option>
                ))}
              </select>
            </div>
          )}

          <div className="flex items-center gap-2">
            <span className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">App Key</span>
            <input
              type="password"
              value={appKey}
              onChange={(e) => onAppKeyChange(e.target.value, activeApp?.id)}
              placeholder="img_... or local-dev-key-app-a"
              className="w-60 rounded-md border border-white/[0.1] bg-[#111217] px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none"
            />
          </div>
        </div>
      </div>

      <div className="grid gap-5 xl:grid-cols-12">
        {/* Controls Panel */}
        <form
          onSubmit={handleRun}
          className="xl:col-span-4 rounded-lg border border-white/[0.07] bg-[#111217] p-4 space-y-4 self-start"
        >
          <div
            onDragOver={(e) => e.preventDefault()}
            onDrop={handleDrop}
            className="relative flex flex-col items-center justify-center rounded-md border border-dashed border-white/[0.14] bg-[#0b0b0f] px-4 py-6 text-center transition hover:border-violet-500/60 cursor-pointer"
          >
            <input
              type="file"
              accept="image/*"
              onChange={(e) => setFile(e.target.files?.[0] ?? null)}
              className="absolute inset-0 opacity-0 cursor-pointer"
            />
            <ImagePlus className="h-6 w-6 text-violet-400 mb-2" />
            <p className="text-xs font-medium text-zinc-200 truncate max-w-full">
              {file ? file.name : 'Drop image or click to browse'}
            </p>
            <p className="text-[11px] text-zinc-500 mt-1 font-mono">
              {file ? formatBytes(file.size) : 'JPEG, PNG, WebP, AVIF, GIF · max 20 MB'}
            </p>
          </div>

          {/* Mode Segmented Control */}
          <div className="grid grid-cols-2 gap-1 rounded-md border border-white/[0.07] bg-[#0b0b0f] p-1">
            <button
              type="button"
              onClick={() => setMode('preview')}
              className={`flex items-center justify-center gap-1.5 rounded py-1.5 text-xs font-medium transition ${
                mode === 'preview' ? 'bg-white/[0.1] text-white' : 'text-zinc-400 hover:text-zinc-200'
              }`}
            >
              <Eye className="h-3.5 w-3.5" />
              Preview
            </button>
            <button
              type="button"
              onClick={() => setMode('upload')}
              className={`flex items-center justify-center gap-1.5 rounded py-1.5 text-xs font-medium transition ${
                mode === 'upload' ? 'bg-white/[0.1] text-white' : 'text-zinc-400 hover:text-zinc-200'
              }`}
            >
              <UploadCloud className="h-3.5 w-3.5" />
              Upload
            </button>
          </div>

          {mode === 'upload' && (
            <label className="block space-y-1">
              <span className="text-[11px] font-medium text-zinc-400">Asset ID</span>
              <input
                value={assetId}
                onChange={(e) => setAssetId(e.target.value)}
                className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
              />
            </label>
          )}

          {/* Preset vs Custom */}
          <div className="flex items-center gap-4 border-t border-white/[0.06] pt-3 text-xs">
            <label className="inline-flex items-center gap-1.5 text-zinc-200 cursor-pointer">
              <input
                type="radio"
                checked={usePreset}
                onChange={() => setUsePreset(true)}
                className="accent-violet-500"
              />
              Preset
            </label>
            <label className="inline-flex items-center gap-1.5 text-zinc-200 cursor-pointer">
              <input
                type="radio"
                checked={!usePreset}
                onChange={() => setUsePreset(false)}
                className="accent-violet-500"
              />
              Custom
            </label>
          </div>

          {usePreset ? (
            <div className="space-y-2">
              <label className="block space-y-1">
                <span className="text-[11px] font-medium text-zinc-400">Preset Name</span>
                {availablePresets.length > 0 ? (
                  <select
                    value={preset}
                    onChange={(e) => setPreset(e.target.value)}
                    className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 text-xs text-white focus:border-violet-500 focus:outline-none"
                  >
                    {availablePresets.map((p) => (
                      <option key={p} value={p}>
                        {p}
                      </option>
                    ))}
                  </select>
                ) : (
                  <input
                    value={preset}
                    onChange={(e) => setPreset(e.target.value)}
                    className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
                  />
                )}
              </label>
              {selectedPresetConfig && (
                <div className="rounded-md border border-white/[0.06] bg-[#0b0b0f] px-2.5 py-2 space-y-1 font-mono text-[11px] text-zinc-400">
                  {(selectedPresetConfig.variants ?? []).map((v) => (
                    <div key={v.name} className="flex items-center justify-between gap-2">
                      <span className="text-zinc-200 truncate">{v.name}</span>
                      <span className="text-zinc-500 shrink-0">
                        {v.width <= 0 && v.height <= 0
                          ? 'original'
                          : `${v.width > 0 ? v.width : 'Auto'}×${v.height > 0 ? v.height : 'Auto'}`}{' '}
                        {v.format} q={v.quality}
                        {v.effort !== undefined ? ` e=${v.effort}` : ''}
                      </span>
                    </div>
                  ))}
                  {selectedPresetConfig.keep_original && (
                    <div className="text-[10px] text-zinc-500">+ keep_original (passthrough)</div>
                  )}
                </div>
              )}
            </div>
          ) : (
            <div className="grid grid-cols-2 gap-2.5">
              <label className="col-span-2 inline-flex items-center gap-2 text-xs text-zinc-300 cursor-pointer">
                <input
                  type="checkbox"
                  checked={keepOriginalDims}
                  onChange={(e) => setKeepOriginalDims(e.target.checked)}
                  className="accent-violet-500"
                />
                Keep original dimensions
              </label>
              <label className="block space-y-1">
                <span className="text-[11px] text-zinc-400">Width</span>
                <input
                  type="number"
                  min={1}
                  placeholder="Auto"
                  disabled={keepOriginalDims}
                  value={keepOriginalDims ? '' : width}
                  onChange={(e) => setWidth(e.target.value)}
                  className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none disabled:opacity-40"
                />
              </label>
              <label className="block space-y-1">
                <span className="text-[11px] text-zinc-400">Height</span>
                <input
                  type="number"
                  min={1}
                  placeholder="Auto"
                  disabled={keepOriginalDims}
                  value={keepOriginalDims ? '' : height}
                  onChange={(e) => setHeight(e.target.value)}
                  className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 font-mono text-xs text-white placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none disabled:opacity-40"
                />
              </label>
              <label className="block space-y-1">
                <span className="text-[11px] text-zinc-400">Format</span>
                <select
                  value={format}
                  onChange={(e) => {
                    const next = e.target.value as typeof format;
                    setFormat(next);
                    if (next === 'avif' && quality === 80) setQuality(60);
                    else if (next === 'webp' && quality === 60) setQuality(80);
                  }}
                  className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 text-xs text-white focus:border-violet-500 focus:outline-none"
                >
                  <option value="webp">WebP</option>
                  <option value="avif">AVIF</option>
                  <option value="jpeg">JPEG</option>
                  <option value="png">PNG</option>
                </select>
              </label>
              <label className="block space-y-1">
                <span className="text-[11px] text-zinc-400">Fit</span>
                <select
                  value={fit}
                  disabled={keepOriginalDims}
                  onChange={(e) => setFit(e.target.value as typeof fit)}
                  className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2.5 py-1.5 text-xs text-white focus:border-violet-500 focus:outline-none disabled:opacity-40"
                >
                  <option value="inside">inside</option>
                  <option value="cover">cover</option>
                  <option value="contain">contain</option>
                </select>
              </label>
              <div className="col-span-2">
                <EncodingControls
                  compact
                  format={format}
                  quality={quality}
                  effort={effort === '' ? undefined : Number(effort)}
                  onQualityChange={setQuality}
                  onEffortChange={(e) => setEffort(e === undefined ? '' : String(e))}
                />
              </div>
            </div>
          )}

          <button
            type="submit"
            disabled={running}
            className="w-full inline-flex items-center justify-center gap-2 rounded-md bg-violet-600 px-3.5 py-2 text-xs font-medium text-white transition hover:bg-violet-500 disabled:opacity-50"
          >
            {running && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            {mode === 'preview' ? 'Run Preview' : 'Process & Upload'}
          </button>
        </form>

        {/* Output & Snippets */}
        <div className="xl:col-span-8 space-y-5">
          {/* Output Comparison */}
          <div className="rounded-lg border border-white/[0.07] bg-[#111217] p-4 space-y-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-white/[0.06] pb-3">
              <h2 className="text-xs font-medium uppercase tracking-wider text-zinc-400">Output & Comparison</h2>
              {(previewRes || uploadRes) && (
                <div className="flex flex-wrap items-center gap-3 font-mono text-xs tabular-nums">
                  <span className="text-zinc-400">
                    In: <strong className="text-zinc-200">{formatBytes(origBytes)}</strong>
                  </span>
                  <span className="text-zinc-400">
                    {optimizedVariants.length > 1 ? 'Variants' : 'Out'}:{' '}
                    <strong className="text-zinc-200">{formatBytes(compareOutBytes)}</strong>
                    {hasOriginalPassthrough && optimizedVariants.length > 0 && (
                      <span className="text-zinc-500"> (+ orig = {formatBytes(totalOutBytes)})</span>
                    )}
                  </span>
                  {savingsPct !== null && (
                    <span
                      className={`rounded px-1.5 py-0.5 text-[11px] font-medium ${
                        savingsPct >= 0
                          ? 'bg-emerald-500/15 text-emerald-300'
                          : 'bg-amber-500/15 text-amber-300'
                      }`}
                    >
                      {savingsPct >= 0 ? `-${savingsPct}%` : `+${Math.abs(savingsPct)}%`}
                    </span>
                  )}
                </div>
              )}
            </div>

            {!previewRes && !uploadRes ? (
              origUrl ? (
                <div className="rounded-md border border-white/[0.07] bg-[#0b0b0f] p-3">
                  <div className="flex items-center justify-between text-[11px] text-zinc-400 mb-2 font-mono">
                    <span>Original</span>
                    <span>{formatBytes(origBytes)}</span>
                  </div>
                  <img src={origUrl} alt="Original" className="max-h-64 w-full object-contain rounded" />
                </div>
              ) : (
                <div className="rounded-md border border-dashed border-white/[0.08] py-12 text-center text-xs text-zinc-500">
                  Select an image and click Run Preview or Process & Upload to inspect output variants.
                </div>
              )
            ) : (
              <div className="grid sm:grid-cols-2 gap-3.5">
                {origUrl && (
                  <div className="rounded-md border border-white/[0.07] bg-[#0b0b0f] p-3 space-y-2">
                    <div className="flex items-center justify-between text-[11px] text-zinc-400 font-mono">
                      <span>original</span>
                      <span>{formatBytes(origBytes)}</span>
                    </div>
                    <img src={origUrl} alt="Original" className="max-h-56 w-full object-contain rounded bg-[#111217]" />
                  </div>
                )}

                {previewRes?.variants.map((v) => {
                  const delta = formatVariantDelta(v.size_bytes, v.name);
                  return (
                    <div key={v.name} className="rounded-md border border-white/[0.07] bg-[#0b0b0f] p-3 space-y-2">
                      <div className="flex items-center justify-between gap-2 text-[11px] font-mono">
                        <span className="font-medium text-white truncate">
                          {v.name} <span className="text-zinc-500">({v.format})</span>
                        </span>
                        <div className="flex items-center gap-1.5 shrink-0 tabular-nums">
                          <span className="text-zinc-300">
                            {v.width}×{v.height} · {formatBytes(v.size_bytes)}
                          </span>
                          {delta && (
                            <span
                              className={`rounded px-1 py-0.5 text-[10px] font-medium ${
                                delta.isNeutral
                                  ? 'bg-white/[0.06] text-zinc-400'
                                  : delta.isSavings
                                    ? 'bg-emerald-500/15 text-emerald-300'
                                    : 'bg-amber-500/15 text-amber-300'
                              }`}
                            >
                              {delta.label}
                            </span>
                          )}
                        </div>
                      </div>
                      <img
                        src={`data:${v.content_type};base64,${v.data_base64}`}
                        alt={v.name}
                        className="max-h-56 w-full object-contain rounded bg-[#111217]"
                      />
                    </div>
                  );
                })}

                {uploadRes?.variants.map((v) => {
                  const delta = formatVariantDelta(v.size_bytes, v.name);
                  return (
                    <div key={v.name} className="rounded-md border border-white/[0.07] bg-[#0b0b0f] p-3 space-y-2 sm:col-span-2">
                      <div className="flex items-center justify-between gap-2 text-[11px] font-mono">
                        <span className="font-medium text-white truncate">
                          {v.name} <span className="text-zinc-500">({v.format})</span>
                        </span>
                        <div className="flex items-center gap-1.5 shrink-0 tabular-nums">
                          <span className="text-zinc-300">
                            {v.width}×{v.height} · {formatBytes(v.size_bytes)}
                          </span>
                          {delta && (
                            <span
                              className={`rounded px-1 py-0.5 text-[10px] font-medium ${
                                delta.isNeutral
                                  ? 'bg-white/[0.06] text-zinc-400'
                                  : delta.isSavings
                                    ? 'bg-emerald-500/15 text-emerald-300'
                                    : 'bg-amber-500/15 text-amber-300'
                              }`}
                            >
                              {delta.label}
                            </span>
                          )}
                        </div>
                      </div>
                      <div className="flex items-center gap-2 rounded border border-white/[0.08] bg-[#111217] px-2.5 py-1.5 font-mono text-xs text-violet-300">
                        <span className="flex-1 truncate">{v.url || v.key}</span>
                        <button
                          type="button"
                          onClick={() => copyText(v.key, v.url || v.key)}
                          className="text-zinc-400 hover:text-white"
                        >
                          {copiedKey === v.key ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>

          {/* Code Snippets */}
          <div className="rounded-lg border border-white/[0.07] bg-[#111217] p-4 space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-xs font-medium uppercase tracking-wider text-zinc-400">
                <Code2 className="h-3.5 w-3.5 text-violet-400" />
                <span>Request Snippet</span>
              </div>
              <div className="flex items-center gap-1 rounded-md border border-white/[0.07] bg-[#0b0b0f] p-0.5 text-[11px]">
                {(['curl', 'fetch', 'sdk'] as const).map((tab) => (
                  <button
                    key={tab}
                    type="button"
                    onClick={() => setSnippetTab(tab)}
                    className={`rounded px-2 py-0.5 font-medium transition ${
                      snippetTab === tab ? 'bg-white/[0.1] text-white' : 'text-zinc-400 hover:text-zinc-200'
                    }`}
                  >
                    {tab === 'sdk' ? 'TS SDK' : tab}
                  </button>
                ))}
              </div>
            </div>
            <div className="relative">
              <pre className="overflow-x-auto rounded-md border border-white/[0.07] bg-[#0b0b0f] p-3 font-mono text-xs leading-relaxed text-zinc-300">
                {snippets[snippetTab]}
              </pre>
              <button
                type="button"
                onClick={() => copyText('snippet', snippets[snippetTab])}
                className="absolute top-2 right-2 rounded border border-white/[0.08] bg-[#16171d] px-2 py-1 text-[11px] text-zinc-300 hover:text-white"
              >
                {copiedKey === 'snippet' ? 'Copied' : 'Copy'}
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}

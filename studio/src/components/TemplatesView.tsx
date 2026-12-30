import { useEffect, useState } from 'react';
import { ArrowRight, Clock, Cpu, Download, HardDrive, ImagePlus, Maximize2, Plus, Save, Trash2, Upload, Loader2 } from 'lucide-react';
import { api, formatBytes } from '../api';
import { AppConfig, PresetConfig, VariantSpec } from '../types';
import { EncodingControls } from './EncodingControls';

interface Props {
  adminToken: string;
  apps: AppConfig[];
  selectedAppId?: string;
  onSelectApp?: (appId: string) => void;
  onRefresh: () => Promise<void>;
  onNotify: (kind: 'success' | 'error', msg: string) => void;
}

const emptyVariant = (idx: number): VariantSpec => ({
  name: idx === 0 ? 'thumb' : `variant-${idx + 1}`,
  width: 800,
  height: 800,
  fit: 'inside',
  gravity: 'center',
  format: 'webp',
  quality: 80,
  strip_metadata: true,
});

const FIT_HINTS: Record<string, string> = {
  inside: 'Fits within W×H preserving aspect ratio (no crop).',
  cover: 'Fills W×H completely, cropping overflow using gravity.',
  contain: 'Fits inside W×H without cropping.',
};

const DEFAULT_QUALITY_BY_FORMAT: Record<VariantSpec['format'], number> = {
  webp: 80,
  avif: 60,
  jpeg: 82,
  png: 80,
};

interface VariantEstimate {
  megapixels: number;
  estBytes: number;
  estMs: number;
}

/**
 * Heuristic estimate for a typical 12 MP photographic source under VIPS_CONCURRENCY=2.
 * Actual size and latency depend on source image entropy, alpha channel, and host CPU.
 */
function formatDimsLabel(width: number, height: number): string {
  const w = Number(width) || 0;
  const h = Number(height) || 0;
  if (w <= 0 && h <= 0) return 'Original size';
  if (w > 0 && h <= 0) return `${w}×Auto`;
  if (w <= 0 && h > 0) return `Auto×${h}`;
  return `${w}×${h}`;
}

function estimateVariant(v: VariantSpec): VariantEstimate {
  const rawW = Number(v.width) || 0;
  const rawH = Number(v.height) || 0;
  let w = rawW;
  let h = rawH;
  if (w <= 0 && h <= 0) {
    w = 1200;
    h = 900;
  } else if (w > 0 && h <= 0) {
    h = Math.max(1, Math.round(w * 0.75));
  } else if (w <= 0 && h > 0) {
    w = Math.max(1, Math.round(h * (4 / 3)));
  }
  const pixels = w * h;
  const megapixels = pixels / 1_000_000;
  const q = Math.min(100, Math.max(1, Number(v.quality) || 80));

  // Approximate bits-per-pixel at quality=80 for photographic content
  const baseBpp: Record<VariantSpec['format'], number> = {
    avif: 0.45,
    webp: 0.72,
    jpeg: 1.05,
    png: 4.8,
  };
  const qFactor = v.format === 'png' ? 0.85 + (q / 100) * 0.3 : 0.35 + Math.pow(q / 80, 1.45) * 0.65;
  const estBytes = Math.max(1024, Math.round((pixels * baseBpp[v.format] * qFactor) / 8));

  // Approximate libvips decode + resize + encode time (ms)
  const defaultEffort: Record<VariantSpec['format'], number> = {
    avif: 4,
    webp: 4,
    jpeg: 0,
    png: 6,
  };
  const eff = v.effort ?? defaultEffort[v.format];
  const baseDecodeMs = 18;
  const encodeMsPerMp: Record<VariantSpec['format'], number> = {
    avif: 140 + eff * 55,
    webp: 24 + eff * 8,
    jpeg: 16,
    png: 35 + eff * 9,
  };
  const estMs = Math.round(baseDecodeMs + Math.max(0.15, megapixels) * encodeMsPerMp[v.format]);

  return { megapixels, estBytes, estMs };
}

export function TemplatesView({ adminToken, apps, selectedAppId: propAppId, onSelectApp, onRefresh, onNotify }: Props) {
  const [localAppId, setLocalAppId] = useState(apps[0]?.id ?? '');
  const selectedAppId = propAppId ?? localAppId;
  const setSelectedAppId = (id: string) => {
    setLocalAppId(id);
    onSelectApp?.(id);
  };
  const [presetName, setPresetName] = useState('default');
  const [keepOriginal, setKeepOriginal] = useState(false);
  const [variants, setVariants] = useState<VariantSpec[]>([emptyVariant(0)]);
  const [saving, setSaving] = useState(false);

  const [yamlOpen, setYamlOpen] = useState(false);
  const [yamlText, setYamlText] = useState('');
  const [yamlReplace, setYamlReplace] = useState(false);

  const activeApp = apps.find((a) => a.id === selectedAppId) ?? apps[0];

  useEffect(() => {
    if (!selectedAppId && apps[0]) {
      setSelectedAppId(apps[0].id);
    }
  }, [apps, selectedAppId]);

  function loadPreset(name: string, preset: PresetConfig) {
    setPresetName(name);
    setKeepOriginal(Boolean(preset.keep_original));
    setVariants(
      (preset.variants ?? []).map((v) => ({
        ...v,
        fit: v.fit ?? 'inside',
        gravity: v.gravity ?? 'center',
        strip_metadata: v.strip_metadata ?? true,
      })),
    );
  }

  function updateVariant(index: number, patch: Partial<VariantSpec>) {
    setVariants((prev) =>
      prev.map((v, i) => {
        if (i !== index) return v;
        const next = { ...v, ...patch };
        if (patch.format && patch.format !== v.format) {
          if (patch.format === 'jpeg') {
            delete next.effort;
          }
          if (patch.quality === undefined && v.quality === DEFAULT_QUALITY_BY_FORMAT[v.format]) {
            next.quality = DEFAULT_QUALITY_BY_FORMAT[patch.format];
          }
        }
        return next;
      }),
    );
  }

  async function handleSavePreset(e: React.FormEvent) {
    e.preventDefault();
    if (!activeApp) return;
    setSaving(true);
    try {
      const cleaned: PresetConfig = {
        keep_original: keepOriginal,
        variants: variants.map((v) => {
          const out: VariantSpec = {
            name: v.name.trim(),
            width: Math.max(0, Number(v.width) || 0),
            height: Math.max(0, Number(v.height) || 0),
            fit: v.fit || 'inside',
            gravity: v.gravity || 'center',
            format: v.format,
            quality: Number(v.quality),
            strip_metadata: v.strip_metadata ?? true,
          };
          if (v.format !== 'jpeg' && v.effort !== undefined && !Number.isNaN(v.effort)) {
            out.effort = Number(v.effort);
          }
          return out;
        }),
      };
      await api.upsertPreset(adminToken, activeApp.id, presetName.trim(), cleaned);
      onNotify('success', `Saved template "${presetName}" on "${activeApp.id}"`);
      await onRefresh();
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to save template');
    } finally {
      setSaving(false);
    }
  }

  async function handleDeletePreset(name: string) {
    if (!activeApp || !confirm(`Delete template "${name}"?`)) return;
    try {
      await api.deletePreset(adminToken, activeApp.id, name);
      onNotify('success', `Deleted template "${name}"`);
      await onRefresh();
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to delete template');
    }
  }

  async function handleExportYAML() {
    if (!activeApp) return;
    try {
      const text = await api.exportPresetsYAML(adminToken, activeApp.id);
      setYamlText(text);
      setYamlOpen(true);
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to export YAML');
    }
  }

  async function handleImportYAML() {
    if (!activeApp) return;
    try {
      const count = await api.importPresetsYAML(adminToken, activeApp.id, yamlText, yamlReplace);
      onNotify('success', `Imported ${count} template(s)`);
      setYamlOpen(false);
      await onRefresh();
    } catch (err) {
      onNotify('error', err instanceof Error ? err.message : 'Failed to import YAML');
    }
  }

  if (apps.length === 0) {
    return (
      <div className="rounded-lg border border-dashed border-white/[0.1] p-8 text-center text-sm text-zinc-400">
        Create an app first in <strong>Apps & Keys</strong> or via the <strong>Setup Wizard</strong>.
      </div>
    );
  }

  const presetEntries = Object.entries(activeApp?.presets ?? {});
  const estimates = variants.map(estimateVariant);
  const totalEstBytes = estimates.reduce((acc, e) => acc + e.estBytes, 0);
  const totalEstMs = estimates.reduce((acc, e) => acc + e.estMs, 0);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-white/[0.07] pb-4">
        <div>
          <h1 className="text-lg font-semibold tracking-tight text-white">Templates</h1>
          <p className="text-xs text-zinc-400 mt-0.5">
            Design multi-variant transformation pipelines with live size and latency estimates.
          </p>
        </div>
        <div className="flex items-center gap-2.5">
          <select
            value={activeApp?.id ?? ''}
            onChange={(e) => setSelectedAppId(e.target.value)}
            className="rounded-md border border-white/[0.1] bg-[#111217] px-3 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
          >
            {apps.map((a) => (
              <option key={a.id} value={a.id}>
                App: {a.id}
              </option>
            ))}
          </select>
          <button
            type="button"
            onClick={() => void handleExportYAML()}
            className="inline-flex items-center gap-1.5 rounded-md border border-white/[0.08] bg-[#111217] px-3 py-1.5 text-xs font-medium text-zinc-200 hover:border-white/[0.15] hover:bg-white/[0.04]"
          >
            <Download className="h-3.5 w-3.5" />
            YAML
          </button>
        </div>
      </div>

      {yamlOpen && (
        <div className="rounded-lg border border-violet-500/35 bg-[#111217] p-5 space-y-3">
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-medium text-white">YAML Presets ({activeApp?.id})</h2>
            <button type="button" onClick={() => setYamlOpen(false)} className="text-xs text-zinc-400 hover:text-white">
              Close
            </button>
          </div>
          <textarea
            rows={10}
            value={yamlText}
            onChange={(e) => setYamlText(e.target.value)}
            className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] p-3 font-mono text-xs text-zinc-200 focus:border-violet-500 focus:outline-none"
          />
          <div className="flex items-center justify-between">
            <label className="inline-flex items-center gap-2 text-xs text-zinc-400 cursor-pointer">
              <input
                type="checkbox"
                checked={yamlReplace}
                onChange={(e) => setYamlReplace(e.target.checked)}
                className="accent-violet-500"
              />
              Replace all existing presets on import
            </label>
            <button
              type="button"
              onClick={() => void handleImportYAML()}
              className="inline-flex items-center gap-1.5 rounded-md bg-violet-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-violet-500"
            >
              <Upload className="h-3.5 w-3.5" />
              Import YAML
            </button>
          </div>
        </div>
      )}

      <div className="grid gap-6 xl:grid-cols-12">
        {/* Saved templates list */}
        <div className="xl:col-span-3 rounded-lg border border-white/[0.07] bg-[#111217] p-4 space-y-3 self-start">
          <div className="flex items-center justify-between border-b border-white/[0.06] pb-3">
            <h2 className="text-xs font-medium uppercase tracking-wider text-zinc-400">
              Saved ({presetEntries.length})
            </h2>
            <button
              type="button"
              onClick={() => {
                setPresetName('new-preset');
                setKeepOriginal(false);
                setVariants([emptyVariant(0)]);
              }}
              className="inline-flex items-center gap-1 text-xs font-medium text-violet-400 hover:text-violet-300"
            >
              <Plus className="h-3.5 w-3.5" />
              New
            </button>
          </div>
          {presetEntries.length === 0 ? (
            <p className="text-xs text-zinc-500 py-4 text-center">No presets yet for this app.</p>
          ) : (
            <div className="space-y-2">
              {presetEntries.map(([name, p]) => (
                <div
                  key={name}
                  className={`flex items-center justify-between rounded-md border px-3 py-2.5 cursor-pointer transition ${
                    presetName === name
                      ? 'border-violet-500/50 bg-violet-500/10 text-white'
                      : 'border-white/[0.06] bg-[#0b0b0f] text-zinc-300 hover:border-white/[0.14]'
                  }`}
                  onClick={() => loadPreset(name, p)}
                >
                  <div className="min-w-0">
                    <div className="text-sm font-medium text-white truncate">{name}</div>
                    <div className="font-mono text-xs text-zinc-500 mt-0.5">
                      {p.variants?.length ?? 0} variant(s){p.keep_original ? ' + orig' : ''}
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      void handleDeletePreset(name);
                    }}
                    className="rounded p-1.5 text-rose-400 hover:bg-rose-500/10"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>

        {/* Visual builder */}
        <form onSubmit={handleSavePreset} className="xl:col-span-9 space-y-5">
          {/* Template Header & Pipeline Estimate */}
          <div className="rounded-lg border border-white/[0.07] bg-[#111217] p-5 space-y-4">
            <div className="flex flex-wrap items-end justify-between gap-4">
              <label className="block space-y-1.5 flex-1 min-w-[220px] max-w-sm">
                <span className="text-xs font-medium text-zinc-300">Template Name</span>
                <input
                  required
                  value={presetName}
                  onChange={(e) => setPresetName(e.target.value)}
                  className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-3 py-2 font-mono text-sm text-white focus:border-violet-500 focus:outline-none"
                />
              </label>

              <label className="inline-flex items-center gap-2 text-sm text-zinc-300 pb-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={keepOriginal}
                  onChange={(e) => setKeepOriginal(e.target.checked)}
                  className="h-4 w-4 accent-violet-500"
                />
                Keep original file (<code className="font-mono text-xs text-zinc-400">keep_original</code>)
              </label>
            </div>

            {/* Railway-style Visual Pipeline Node Graph */}
            <div
              className="rounded-lg border border-white/[0.07] bg-[#09090d] p-4 overflow-x-auto"
              style={{
                backgroundImage: 'radial-gradient(rgba(255, 255, 255, 0.09) 1px, transparent 1px)',
                backgroundSize: '18px 18px',
              }}
            >
              <div className="flex items-center justify-between gap-2 min-w-[640px]">
                <div className="flex-1 rounded-md border border-white/[0.1] bg-[#12131a] p-3">
                  <div className="flex items-center gap-2 text-xs font-medium text-white">
                    <ImagePlus className="h-3.5 w-3.5 text-zinc-400" />
                    <span>Source</span>
                  </div>
                  <div className="mt-1 font-mono text-[11px] text-zinc-500">Magic bytes + 25MP guard</div>
                </div>

                <ArrowRight className="h-4 w-4 shrink-0 text-zinc-600" />

                <div className="flex-1 rounded-md border border-violet-500/40 bg-[#12131a] p-3">
                  <div className="flex items-center gap-2 text-xs font-medium text-white">
                    <Maximize2 className="h-3.5 w-3.5 text-violet-400" />
                    <span>Resize & Crop</span>
                  </div>
                  <div className="mt-1 font-mono text-[11px] text-zinc-400">
                    {variants.length} variant(s){keepOriginal ? ' + original' : ''}
                  </div>
                </div>

                <ArrowRight className="h-4 w-4 shrink-0 text-zinc-600" />

                <div className="flex-1 rounded-md border border-sky-500/40 bg-[#12131a] p-3">
                  <div className="flex items-center gap-2 text-xs font-medium text-white">
                    <Cpu className="h-3.5 w-3.5 text-sky-400" />
                    <span>libvips Encode</span>
                  </div>
                  <div className="mt-1 font-mono text-[11px] text-zinc-400">
                    {Array.from(new Set(variants.map((v) => v.format.toUpperCase()))).join(', ')}
                  </div>
                </div>

                <ArrowRight className="h-4 w-4 shrink-0 text-zinc-600" />

                <div className="flex-1 rounded-md border border-emerald-500/40 bg-[#12131a] p-3">
                  <div className="flex items-center gap-2 text-xs font-medium text-white">
                    <HardDrive className="h-3.5 w-3.5 text-emerald-400" />
                    <span>Output Est.</span>
                  </div>
                  <div className="mt-1 flex items-center gap-2 font-mono text-[11px] tabular-nums">
                    <span className="text-emerald-300">~{formatBytes(totalEstBytes)}</span>
                    <span className="text-zinc-500">·</span>
                    <span className="inline-flex items-center gap-1 text-zinc-300">
                      <Clock className="h-3 w-3 text-zinc-500" />~{totalEstMs}ms
                    </span>
                  </div>
                </div>
              </div>
            </div>
          </div>

          {/* Variants Header */}
          <div className="flex items-center justify-between">
            <h3 className="text-xs font-medium uppercase tracking-wider text-zinc-400">
              Variants ({variants.length}/8)
            </h3>
            {variants.length < 8 && (
              <button
                type="button"
                onClick={() => setVariants((prev) => [...prev, emptyVariant(prev.length)])}
                className="inline-flex items-center gap-1.5 rounded-md border border-white/[0.1] bg-[#111217] px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-white/[0.06]"
              >
                <Plus className="h-3.5 w-3.5" />
                Add Variant
              </button>
            )}
          </div>

          {/* Variant Cards */}
          <div className="space-y-4">
            {variants.map((v, idx) => {
              const est = estimates[idx];

              return (
                <div key={idx} className="rounded-lg border border-white/[0.07] bg-[#111217] overflow-hidden">
                  {/* Variant Card Header */}
                  <div className="flex flex-wrap items-center justify-between gap-2 border-b border-white/[0.06] bg-[#0d0e13] px-5 py-3">
                    <div className="flex items-center gap-3">
                      <span className="rounded bg-violet-500/15 px-2 py-0.5 font-mono text-xs font-semibold text-violet-300">
                        #{idx + 1}
                      </span>
                      <span className="font-mono text-sm font-medium text-white">{v.name || 'unnamed'}</span>
                      <span className="font-mono text-xs text-zinc-500">
                        {formatDimsLabel(v.width, v.height)} · {v.format.toUpperCase()}
                      </span>
                    </div>
                    {variants.length > 1 && (
                      <button
                        type="button"
                        onClick={() => setVariants((prev) => prev.filter((_, i) => i !== idx))}
                        className="text-xs text-rose-400 hover:text-rose-300"
                      >
                        Remove
                      </button>
                    )}
                  </div>

                  {/* Two Clean Sections: Dimensions & Processing */}
                  <div className="grid gap-6 p-5 lg:grid-cols-2">
                    {/* Section 1: Size & Transformation */}
                    <div className="space-y-4">
                      <div className="flex items-center gap-2 text-xs font-medium uppercase tracking-wider text-zinc-400">
                        <Maximize2 className="h-3.5 w-3.5 text-violet-400" />
                        <span>Size & Crop</span>
                      </div>

                      <div className="grid gap-3.5 sm:grid-cols-2">
                        <label className="block space-y-1.5 sm:col-span-2">
                          <span className="text-xs text-zinc-300">Variant Name</span>
                          <input
                            required
                            value={v.name}
                            onChange={(e) => updateVariant(idx, { name: e.target.value })}
                            className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-3 py-2 font-mono text-sm text-white focus:border-violet-500 focus:outline-none"
                          />
                        </label>

                        <label className="inline-flex items-center gap-2 text-xs text-zinc-300 cursor-pointer sm:col-span-2">
                          <input
                            type="checkbox"
                            checked={!v.width && !v.height}
                            onChange={(e) => {
                              if (e.target.checked) {
                                updateVariant(idx, { width: 0, height: 0 });
                              } else {
                                updateVariant(idx, { width: 800, height: 0 });
                              }
                            }}
                            className="h-3.5 w-3.5 accent-violet-500"
                          />
                          Keep original dimensions (no resize)
                        </label>

                        <label className="block space-y-1.5">
                          <span className="text-xs text-zinc-300">Width (px)</span>
                          <input
                            type="number"
                            min={1}
                            max={10000}
                            placeholder="Auto"
                            disabled={!v.width && !v.height}
                            value={v.width > 0 ? v.width : ''}
                            onChange={(e) =>
                              updateVariant(idx, { width: e.target.value === '' ? 0 : Math.max(0, Number(e.target.value)) })
                            }
                            className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-3 py-2 font-mono text-sm text-white placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none disabled:opacity-40"
                          />
                        </label>

                        <label className="block space-y-1.5">
                          <span className="text-xs text-zinc-300">Height (px)</span>
                          <input
                            type="number"
                            min={1}
                            max={10000}
                            placeholder="Auto"
                            disabled={!v.width && !v.height}
                            value={v.height > 0 ? v.height : ''}
                            onChange={(e) =>
                              updateVariant(idx, { height: e.target.value === '' ? 0 : Math.max(0, Number(e.target.value)) })
                            }
                            className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-3 py-2 font-mono text-sm text-white placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none disabled:opacity-40"
                          />
                        </label>

                        <label className="block space-y-1.5">
                          <span className="text-xs text-zinc-300">Fit Mode</span>
                          <select
                            value={v.fit}
                            disabled={!v.width && !v.height}
                            onChange={(e) => updateVariant(idx, { fit: e.target.value as VariantSpec['fit'] })}
                            className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-3 py-2 text-sm text-white focus:border-violet-500 focus:outline-none disabled:opacity-40"
                          >
                            <option value="inside">inside</option>
                            <option value="cover">cover</option>
                            <option value="contain">contain</option>
                          </select>
                        </label>

                        <label className="block space-y-1.5">
                          <span className="text-xs text-zinc-300">Gravity (Crop Focus)</span>
                          <select
                            value={v.gravity}
                            disabled={!v.width && !v.height}
                            onChange={(e) => updateVariant(idx, { gravity: e.target.value as VariantSpec['gravity'] })}
                            className="w-full rounded-md border border-white/[0.1] bg-[#0b0b0f] px-3 py-2 text-sm text-white focus:border-violet-500 focus:outline-none disabled:opacity-40"
                          >
                            <option value="center">center</option>
                            <option value="smart">smart (attention)</option>
                          </select>
                        </label>
                      </div>

                      <p className="text-xs text-zinc-500">
                        {!v.width && !v.height
                          ? 'Keeps original source dimensions and only re-encodes to the target format.'
                          : !v.width || !v.height
                            ? 'Leave one side blank (Auto) to scale proportionally without distortion.'
                            : FIT_HINTS[v.fit || 'inside']}
                      </p>
                    </div>

                    {/* Section 2: Format & Processing */}
                    <div className="space-y-4 lg:border-l lg:border-white/[0.06] lg:pl-6">
                      <div className="flex items-center gap-2 text-xs font-medium uppercase tracking-wider text-zinc-400">
                        <Cpu className="h-3.5 w-3.5 text-violet-400" />
                        <span>Format & Processing</span>
                      </div>

                      <div className="space-y-1.5">
                        <span className="text-xs text-zinc-300">Output Format</span>
                        <div className="grid grid-cols-4 gap-1.5 rounded-md border border-white/[0.08] bg-[#0b0b0f] p-1">
                          {(['webp', 'avif', 'jpeg', 'png'] as const).map((fmt) => (
                            <button
                              key={fmt}
                              type="button"
                              onClick={() => updateVariant(idx, { format: fmt })}
                              className={`rounded py-1.5 font-mono text-xs font-medium uppercase transition ${
                                v.format === fmt ? 'bg-violet-600 text-white' : 'text-zinc-400 hover:text-zinc-200'
                              }`}
                            >
                              {fmt}
                            </button>
                          ))}
                        </div>
                      </div>

                      <EncodingControls
                        format={v.format}
                        quality={v.quality}
                        effort={v.effort}
                        onQualityChange={(q) => updateVariant(idx, { quality: q })}
                        onEffortChange={(e) => updateVariant(idx, { effort: e })}
                      />

                      <label className="inline-flex items-center gap-2 text-xs text-zinc-300 cursor-pointer pt-1">
                        <input
                          type="checkbox"
                          checked={v.strip_metadata ?? true}
                          onChange={(e) => updateVariant(idx, { strip_metadata: e.target.checked })}
                          className="h-4 w-4 accent-violet-500"
                        />
                        Strip EXIF / metadata (<code className="font-mono text-zinc-500">strip_metadata</code>)
                      </label>
                    </div>
                  </div>

                  {/* Section 3: Variant Estimate Footer */}
                  <div className="flex flex-wrap items-center justify-between gap-3 border-t border-white/[0.06] bg-[#0b0b0f]/70 px-5 py-2.5 text-xs">
                    <span className="text-zinc-500">Estimated output (~12 MP photo)</span>
                    <div className="flex flex-wrap items-center gap-4 font-mono tabular-nums">
                      <span className="text-zinc-300">{est.megapixels.toFixed(2)} MP</span>
                      <span className="text-emerald-300">~{formatBytes(est.estBytes)}</span>
                      <span className="text-violet-300">~{est.estMs} ms</span>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>

          <div className="flex justify-end pt-2">
            <button
              type="submit"
              disabled={saving}
              className="inline-flex items-center gap-2 rounded-md bg-violet-600 px-4 py-2 text-sm font-medium text-white hover:bg-violet-500 disabled:opacity-50"
            >
              {saving ? <Loader2 className="h-4 w-4 animate-spin" /> : <Save className="h-4 w-4" />}
              Save Template
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}

import { useState } from 'react';
import { VariantSpec } from '../types';

type Format = VariantSpec['format'];

interface PresetOption {
  label: string;
  value: number;
  hint?: string;
  recommended?: boolean;
}

const QUALITY_PRESETS: Record<Exclude<Format, 'png'>, PresetOption[]> = {
  avif: [
    { label: 'Compact', value: 45, hint: 'Smallest file' },
    { label: 'Web', value: 60, hint: 'Balanced web', recommended: true },
    { label: 'High', value: 75, hint: 'Crisp detail' },
  ],
  webp: [
    { label: 'Compact', value: 65, hint: 'Smallest file' },
    { label: 'Web', value: 80, hint: 'Balanced web', recommended: true },
    { label: 'High', value: 90, hint: 'Crisp detail' },
  ],
  jpeg: [
    { label: 'Compact', value: 65, hint: 'Smallest file' },
    { label: 'Web', value: 82, hint: 'Balanced web', recommended: true },
    { label: 'High', value: 90, hint: 'Crisp detail' },
  ],
};

const EFFORT_PRESETS: Record<Exclude<Format, 'jpeg'>, { min: number; max: number; defaultVal: number; options: PresetOption[] }> = {
  avif: {
    min: 0,
    max: 9,
    defaultVal: 4,
    options: [
      { label: 'Fast', value: 2, hint: 'Quick encode' },
      { label: 'Balanced', value: 4, hint: 'Default speed', recommended: true },
      { label: 'Best', value: 9, hint: 'Smallest size' },
    ],
  },
  webp: {
    min: 0,
    max: 6,
    defaultVal: 4,
    options: [
      { label: 'Fast', value: 2, hint: 'Quick encode' },
      { label: 'Balanced', value: 4, hint: 'Default speed', recommended: true },
      { label: 'Best', value: 6, hint: 'Smallest size' },
    ],
  },
  png: {
    min: 1,
    max: 10,
    defaultVal: 7,
    options: [
      { label: 'Fast', value: 3, hint: 'Quick encode' },
      { label: 'Balanced', value: 7, hint: 'Default speed', recommended: true },
      { label: 'Best', value: 10, hint: 'Smallest size' },
    ],
  },
};

interface Props {
  format: Format;
  quality: number;
  effort?: number;
  onQualityChange: (q: number) => void;
  onEffortChange: (e: number | undefined) => void;
  compact?: boolean;
}

export function EncodingControls({
  format,
  quality,
  effort,
  onQualityChange,
  onEffortChange,
  compact = false,
}: Props) {
  const [customQualityOpen, setCustomQualityOpen] = useState(false);
  const [customEffortOpen, setCustomEffortOpen] = useState(false);

  const qPresets = format === 'png' ? null : QUALITY_PRESETS[format];
  const matchedQPreset = qPresets?.some((p) => p.value === quality) ?? false;
  const showQualitySlider = customQualityOpen || (qPresets !== null && !matchedQPreset);

  const effConfig = format === 'jpeg' ? null : EFFORT_PRESETS[format];
  const activeEffort = effort ?? effConfig?.defaultVal;
  const matchedEffPreset = effConfig?.options.some((p) => p.value === activeEffort) ?? false;
  const showEffortSlider = customEffortOpen || (effConfig !== null && !matchedEffPreset);

  return (
    <div className={compact ? 'space-y-3' : 'space-y-4'}>
      {/* Quality */}
      <div className="space-y-2">
        <div className="flex items-center justify-between text-xs">
          <span className="text-zinc-300">
            Quality <span className="text-zinc-500">(visual fidelity)</span>
          </span>
          <span className="font-mono text-zinc-200 tabular-nums">
            {format === 'png' ? 'Lossless' : `${quality} / 100`}
          </span>
        </div>

        {qPresets ? (
          <>
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-1.5 rounded-md border border-white/[0.08] bg-[#0b0b0f] p-1">
              {qPresets.map((opt) => {
                const active = !customQualityOpen && quality === opt.value;
                const isRec = Boolean(opt.recommended);
                return (
                  <button
                    key={opt.label}
                    type="button"
                    onClick={() => {
                      setCustomQualityOpen(false);
                      onQualityChange(opt.value);
                    }}
                    className={`flex flex-col items-center justify-center rounded border py-2 px-2.5 text-center transition ${
                      active
                        ? isRec
                          ? 'border-emerald-500/60 bg-emerald-600 text-white'
                          : 'border-violet-500/60 bg-violet-600 text-white'
                        : isRec
                          ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300 hover:bg-emerald-500/15'
                          : 'border-transparent text-zinc-300 hover:bg-white/[0.04] hover:text-white'
                    }`}
                  >
                    <span className="text-xs font-medium leading-snug">
                      {opt.label}{' '}
                      <span
                        className={`font-mono ${
                          active
                            ? 'text-white/85'
                            : isRec
                              ? 'text-emerald-400'
                              : 'text-zinc-400'
                        }`}
                      >
                        ({opt.value})
                      </span>
                    </span>
                    {opt.hint && (
                      <span
                        className={`mt-0.5 text-xs leading-snug ${
                          active
                            ? 'text-white/85'
                            : isRec
                              ? 'text-emerald-300/80'
                              : 'text-zinc-500'
                        }`}
                      >
                        {opt.hint}
                      </span>
                    )}
                  </button>
                );
              })}
              <button
                type="button"
                onClick={() => setCustomQualityOpen((v) => !v)}
                className={`flex flex-col items-center justify-center rounded border border-transparent py-2 px-2.5 text-center transition ${
                  showQualitySlider
                    ? 'bg-white/[0.12] text-white'
                    : 'text-zinc-300 hover:bg-white/[0.04] hover:text-white'
                }`}
              >
                <span className="text-xs font-medium leading-snug">Custom</span>
                <span className="mt-0.5 text-xs leading-snug text-zinc-500 font-mono">1–100</span>
              </button>
            </div>
            {showQualitySlider && (
              <div className="flex items-center gap-2.5 pt-1">
                <input
                  type="range"
                  min={1}
                  max={100}
                  value={quality}
                  onChange={(e) => onQualityChange(Number(e.target.value))}
                  className="flex-1 accent-violet-500"
                />
                <span className="w-8 text-right font-mono text-xs text-zinc-300 tabular-nums">{quality}</span>
              </div>
            )}
          </>
        ) : (
          <div className="rounded-md border border-white/[0.06] bg-[#0b0b0f] px-3 py-2 text-xs text-zinc-500">
            PNG is lossless; quality does not apply.
          </div>
        )}
      </div>

      {/* Effort */}
      <div className="space-y-2">
        <div className="flex items-center justify-between text-xs">
          <span className="text-zinc-300">
            Effort <span className="text-zinc-500">(CPU vs size)</span>
          </span>
          {effConfig && (
            <span className="font-mono text-zinc-200 tabular-nums">
              {activeEffort} / {effConfig.max}
            </span>
          )}
        </div>

        {effConfig ? (
          <>
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-1.5 rounded-md border border-white/[0.08] bg-[#0b0b0f] p-1">
              {effConfig.options.map((opt) => {
                const active = !customEffortOpen && activeEffort === opt.value;
                const isRec = Boolean(opt.recommended);
                return (
                  <button
                    key={opt.label}
                    type="button"
                    onClick={() => {
                      setCustomEffortOpen(false);
                      onEffortChange(opt.value);
                    }}
                    className={`flex flex-col items-center justify-center rounded border py-2 px-2.5 text-center transition ${
                      active
                        ? isRec
                          ? 'border-emerald-500/60 bg-emerald-600 text-white'
                          : 'border-violet-500/60 bg-violet-600 text-white'
                        : isRec
                          ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300 hover:bg-emerald-500/15'
                          : 'border-transparent text-zinc-300 hover:bg-white/[0.04] hover:text-white'
                    }`}
                  >
                    <span className="text-xs font-medium leading-snug">
                      {opt.label}{' '}
                      <span
                        className={`font-mono ${
                          active
                            ? 'text-white/85'
                            : isRec
                              ? 'text-emerald-400'
                              : 'text-zinc-400'
                        }`}
                      >
                        ({opt.value})
                      </span>
                    </span>
                    {opt.hint && (
                      <span
                        className={`mt-0.5 text-xs leading-snug ${
                          active
                            ? 'text-white/85'
                            : isRec
                              ? 'text-emerald-300/80'
                              : 'text-zinc-500'
                        }`}
                      >
                        {opt.hint}
                      </span>
                    )}
                  </button>
                );
              })}
              <button
                type="button"
                onClick={() => setCustomEffortOpen((v) => !v)}
                className={`flex flex-col items-center justify-center rounded border border-transparent py-2 px-2.5 text-center transition ${
                  showEffortSlider
                    ? 'bg-white/[0.12] text-white'
                    : 'text-zinc-300 hover:bg-white/[0.04] hover:text-white'
                }`}
              >
                <span className="text-xs font-medium leading-snug">Custom</span>
                <span className="mt-0.5 text-xs leading-snug text-zinc-500 font-mono">
                  {effConfig.min}–{effConfig.max}
                </span>
              </button>
            </div>
            {showEffortSlider && (
              <div className="flex items-center gap-2.5 pt-1">
                <input
                  type="range"
                  min={effConfig.min}
                  max={effConfig.max}
                  value={activeEffort}
                  onChange={(e) => onEffortChange(Number(e.target.value))}
                  className="flex-1 accent-violet-500"
                />
                <span className="w-8 text-right font-mono text-xs text-zinc-300 tabular-nums">{activeEffort}</span>
              </div>
            )}
          </>
        ) : (
          <div className="rounded-md border border-white/[0.06] bg-[#0b0b0f] px-3 py-2 text-xs text-zinc-500">
            Encoder effort is not applicable for JPEG.
          </div>
        )}
      </div>
    </div>
  );
}

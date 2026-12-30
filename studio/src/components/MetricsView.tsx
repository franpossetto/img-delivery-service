import { useEffect, useMemo, useState } from 'react';
import {
  Activity,
  Check,
  ChevronLeft,
  ChevronRight,
  Clock,
  Copy,
  RefreshCw,
  Search,
  X,
} from 'lucide-react';
import { api, formatBytes } from '../api';
import { AppConfig, RequestMetric } from '../types';

interface Props {
  adminToken: string;
  apps: AppConfig[];
  selectedAppId?: string;
  onSelectApp?: (appId: string) => void;
}

type NetworkTab = 'headers' | 'payload' | 'response' | 'timing';
type StatusFilter = 'all' | '2xx' | 'error';

const PAGE_SIZES = [15, 25, 50, 100];

function methodBadgeClass(method?: string): string {
  switch ((method ?? '').toUpperCase()) {
    case 'GET':
      return 'bg-sky-500/15 text-sky-300 border-sky-500/25';
    case 'POST':
      return 'bg-violet-500/15 text-violet-300 border-violet-500/25';
    case 'DELETE':
      return 'bg-rose-500/15 text-rose-300 border-rose-500/25';
    case 'PUT':
      return 'bg-amber-500/15 text-amber-300 border-amber-500/25';
    default:
      return 'bg-white/[0.06] text-zinc-300 border-white/[0.1]';
  }
}

function statusBadgeClass(status: number): string {
  if (status >= 200 && status < 300) {
    return 'bg-emerald-500/15 text-emerald-300';
  }
  if (status >= 400 && status < 500) {
    return 'bg-amber-500/15 text-amber-300';
  }
  return 'bg-rose-500/15 text-rose-300';
}

function statusText(status: number): string {
  const map: Record<number, string> = {
    200: '200 OK',
    400: '400 Bad Request',
    401: '401 Unauthorized',
    404: '404 Not Found',
    413: '413 Payload Too Large',
    415: '415 Unsupported Media Type',
    422: '422 Unprocessable Entity',
    429: '429 Too Many Requests',
    500: '500 Internal Server Error',
    502: '502 Bad Gateway',
    503: '503 Service Unavailable',
    504: '504 Gateway Timeout',
  };
  return map[status] ?? String(status);
}

export function MetricsView({ adminToken, apps, selectedAppId, onSelectApp }: Props) {
  const activeApp = apps.find((a) => a.id === selectedAppId) ?? apps[0];

  const [metrics, setMetrics] = useState<RequestMetric[]>([]);
  const [loading, setLoading] = useState(false);
  const [showAllProjects, setShowAllProjects] = useState(true);
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all');
  const [search, setSearch] = useState('');
  const [pageSize, setPageSize] = useState(25);
  const [page, setPage] = useState(1);

  const [selectedMetric, setSelectedMetric] = useState<RequestMetric | null>(null);
  const [networkTab, setNetworkTab] = useState<NetworkTab>('headers');
  const [copiedId, setCopiedId] = useState(false);

  async function loadMetrics() {
    setLoading(true);
    try {
      const list = await api.listMetrics(adminToken);
      setMetrics(list);
    } catch {
      // Keep existing list on transient error
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void loadMetrics();
  }, [adminToken]);

  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (e.key === 'Escape') {
        setSelectedMetric(null);
      }
    }
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const filteredMetrics = useMemo(() => {
    const q = search.trim().toLowerCase();
    return metrics.filter((m) => {
      if (!showAllProjects && activeApp?.id && m.app_id !== activeApp.id) {
        return false;
      }
      if (statusFilter === '2xx' && (m.status < 200 || m.status >= 300)) {
        return false;
      }
      if (statusFilter === 'error' && m.status < 400) {
        return false;
      }
      if (q) {
        const hay = [
          m.request_id,
          m.app_id ?? '',
          m.method ?? '',
          m.endpoint ?? '',
          m.preset ?? '',
          m.asset_id ?? '',
          m.error_code ?? '',
          String(m.status),
        ]
          .join(' ')
          .toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [metrics, showAllProjects, activeApp?.id, statusFilter, search]);

  const totalPages = Math.max(1, Math.ceil(filteredMetrics.length / pageSize));
  const safePage = Math.min(page, totalPages);

  useEffect(() => {
    setPage(1);
  }, [showAllProjects, activeApp?.id, statusFilter, search, pageSize]);

  const pagedMetrics = useMemo(() => {
    const start = (safePage - 1) * pageSize;
    return filteredMetrics.slice(start, start + pageSize);
  }, [filteredMetrics, safePage, pageSize]);

  const selectedIndex = selectedMetric
    ? filteredMetrics.findIndex((m) => m.request_id === selectedMetric.request_id && m.timestamp === selectedMetric.timestamp)
    : -1;

  function stepSelected(delta: number) {
    if (selectedIndex < 0) return;
    const next = filteredMetrics[selectedIndex + delta];
    if (next) setSelectedMetric(next);
  }

  function copyRequestId(id: string) {
    void navigator.clipboard.writeText(id);
    setCopiedId(true);
    setTimeout(() => setCopiedId(false), 1500);
  }

  const startIdx = filteredMetrics.length === 0 ? 0 : (safePage - 1) * pageSize + 1;
  const endIdx = Math.min(filteredMetrics.length, safePage * pageSize);

  return (
    <div className="space-y-5">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-white/[0.07] pb-4">
        <div>
          <div className="flex items-center gap-2.5">
            <Activity className="h-4 w-4 text-violet-400" />
            <h1 className="text-lg font-semibold tracking-tight text-white">
              Recent Request Metrics ({filteredMetrics.length})
            </h1>
          </div>
          <p className="text-xs text-zinc-400 mt-0.5">
            Inspect API requests, endpoints, timings, and payloads. Click any row to open the Network inspector.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {apps.length > 0 && !showAllProjects && (
            <select
              value={activeApp?.id ?? ''}
              onChange={(e) => onSelectApp?.(e.target.value)}
              className="rounded-md border border-white/[0.1] bg-[#111217] px-2.5 py-1.5 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
            >
              {apps.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.id}
                </option>
              ))}
            </select>
          )}
          <button
            type="button"
            onClick={() => void loadMetrics()}
            disabled={loading}
            className="inline-flex items-center gap-1.5 rounded-md border border-white/[0.08] bg-[#111217] px-3 py-1.5 text-xs font-medium text-zinc-200 hover:border-white/[0.15] hover:bg-white/[0.04] disabled:opacity-50"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            Refresh
          </button>
        </div>
      </div>

      {/* Filters & Controls */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-white/[0.07] bg-[#111217] px-4 py-3">
        <div className="flex flex-wrap items-center gap-3">
          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-500" />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Filter endpoint, preset, request_id..."
              className="w-60 rounded-md border border-white/[0.1] bg-[#0b0b0f] pl-8 pr-3 py-1.5 text-xs text-white placeholder:text-zinc-600 focus:border-violet-500 focus:outline-none"
            />
          </div>

          <div className="inline-flex rounded-md border border-white/[0.08] bg-[#0b0b0f] p-0.5 text-xs">
            {(['all', '2xx', 'error'] as StatusFilter[]).map((f) => (
              <button
                key={f}
                type="button"
                onClick={() => setStatusFilter(f)}
                className={`rounded px-2.5 py-1 font-medium transition ${
                  statusFilter === f
                    ? 'bg-white/[0.1] text-white'
                    : 'text-zinc-400 hover:text-zinc-200'
                }`}
              >
                {f === 'all' ? 'All' : f === '2xx' ? '2xx OK' : 'Errors (4xx/5xx)'}
              </button>
            ))}
          </div>

          <label className="inline-flex items-center gap-2 text-xs text-zinc-300 cursor-pointer">
            <input
              type="checkbox"
              checked={showAllProjects}
              onChange={(e) => setShowAllProjects(e.target.checked)}
              className="accent-violet-500"
            />
            Show all projects
          </label>
        </div>

        <div className="flex items-center gap-2 text-xs text-zinc-400">
          <span>Rows per page</span>
          <select
            value={pageSize}
            onChange={(e) => setPageSize(Number(e.target.value))}
            className="rounded-md border border-white/[0.1] bg-[#0b0b0f] px-2 py-1 font-mono text-xs text-white focus:border-violet-500 focus:outline-none"
          >
            {PAGE_SIZES.map((s) => (
              <option key={s} value={s}>
                {s}
              </option>
            ))}
          </select>
        </div>
      </div>

      {/* Table */}
      <div className="rounded-lg border border-white/[0.07] bg-[#111217] overflow-hidden">
        {filteredMetrics.length === 0 ? (
          <div className="px-4 py-12 text-center text-xs text-zinc-500">
            No matching requests recorded in this server session yet.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs tabular-nums">
              <thead className="border-b border-white/[0.07] bg-[#0d0e13] text-[11px] uppercase tracking-wider text-zinc-500">
                <tr>
                  <th className="py-2.5 pl-4 pr-3 font-medium">Time</th>
                  <th className="py-2.5 pr-3 font-medium">Endpoint</th>
                  <th className="py-2.5 pr-3 font-medium">Status</th>
                  <th className="py-2.5 pr-3 font-medium">Project</th>
                  <th className="py-2.5 pr-3 font-medium">Preset</th>
                  <th className="py-2.5 pr-3 font-medium">Process</th>
                  <th className="py-2.5 pr-3 font-medium">Upload</th>
                  <th className="py-2.5 pr-3 font-medium">Total</th>
                  <th className="py-2.5 pr-3 font-medium">Bytes (In → Out)</th>
                  <th className="py-2.5 pr-4 font-medium">Savings</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-white/[0.05]">
                {pagedMetrics.map((m) => {
                  const saved =
                    m.bytes_in > 0 && m.bytes_out > 0
                      ? Math.round(((m.bytes_in - m.bytes_out) / m.bytes_in) * 100)
                      : null;
                  const isSelected =
                    selectedMetric?.request_id === m.request_id &&
                    selectedMetric?.timestamp === m.timestamp;
                  const method = m.method || 'POST';
                  const endpoint = m.endpoint || '/v1/images';

                  return (
                    <tr
                      key={`${m.request_id}-${m.timestamp}`}
                      onClick={() => setSelectedMetric(m)}
                      className={`cursor-pointer transition-colors ${
                        isSelected
                          ? 'bg-violet-500/12 text-white'
                          : 'text-zinc-200 hover:bg-white/[0.03]'
                      }`}
                    >
                      <td className="py-2.5 pl-4 pr-3 font-mono text-[11px] text-zinc-500 whitespace-nowrap">
                        {new Date(m.timestamp).toLocaleTimeString()}
                      </td>
                      <td className="py-2.5 pr-3 whitespace-nowrap">
                        <div className="inline-flex items-center gap-2 font-mono text-[11px]">
                          <span
                            className={`rounded border px-1.5 py-0.5 text-[10px] font-semibold ${methodBadgeClass(method)}`}
                          >
                            {method}
                          </span>
                          <span className="text-zinc-100">{endpoint}</span>
                        </div>
                      </td>
                      <td className="py-2.5 pr-3 whitespace-nowrap">
                        <span
                          className={`rounded px-1.5 py-0.5 font-mono text-[11px] ${statusBadgeClass(m.status)}`}
                        >
                          {m.status}
                        </span>
                      </td>
                      <td className="py-2.5 pr-3 font-mono text-xs font-medium text-white whitespace-nowrap">
                        {m.app_id || '—'}
                      </td>
                      <td className="py-2.5 pr-3 font-mono text-xs text-zinc-400 whitespace-nowrap">
                        {m.preset || '—'}
                      </td>
                      <td className="py-2.5 pr-3 font-mono text-zinc-300 whitespace-nowrap">
                        {m.process_ms} ms
                      </td>
                      <td className="py-2.5 pr-3 font-mono text-zinc-300 whitespace-nowrap">
                        {m.upload_ms} ms
                      </td>
                      <td className="py-2.5 pr-3 font-mono text-zinc-200 whitespace-nowrap">
                        {m.total_ms} ms
                      </td>
                      <td className="py-2.5 pr-3 font-mono text-zinc-300 whitespace-nowrap">
                        {formatBytes(m.bytes_in)} → {formatBytes(m.bytes_out)}
                      </td>
                      <td className="py-2.5 pr-4 font-mono whitespace-nowrap">
                        {saved !== null ? (
                          <span className={saved >= 0 ? 'text-emerald-300' : 'text-amber-300'}>
                            {saved >= 0 ? `-${saved}%` : `+${Math.abs(saved)}%`}
                          </span>
                        ) : (
                          '—'
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}

        {/* Pagination Footer */}
        {filteredMetrics.length > 0 && (
          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-white/[0.07] bg-[#0d0e13] px-4 py-2.5 text-xs text-zinc-400">
            <span className="font-mono text-[11px]">
              Showing {startIdx}–{endIdx} of {filteredMetrics.length}
            </span>
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                disabled={safePage <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
                className="inline-flex items-center gap-1 rounded border border-white/[0.08] bg-[#111217] px-2.5 py-1 text-xs text-zinc-200 hover:border-white/[0.15] disabled:opacity-40"
              >
                <ChevronLeft className="h-3.5 w-3.5" />
                Prev
              </button>
              <span className="px-2 font-mono text-[11px] text-zinc-300">
                Page {safePage} / {totalPages}
              </span>
              <button
                type="button"
                disabled={safePage >= totalPages}
                onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                className="inline-flex items-center gap-1 rounded border border-white/[0.08] bg-[#111217] px-2.5 py-1 text-xs text-zinc-200 hover:border-white/[0.15] disabled:opacity-40"
              >
                Next
                <ChevronRight className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        )}
      </div>

      {/* Network-style Side Drawer */}
      {selectedMetric && (
        <div className="fixed inset-0 z-40 flex justify-end">
          <div
            className="fixed inset-0 bg-black/50 backdrop-blur-[1px]"
            onClick={() => setSelectedMetric(null)}
          />
          <aside className="relative z-50 flex h-full w-full max-w-xl flex-col border-l border-white/[0.1] bg-[#0e0f14] shadow-2xl">
            {/* Drawer Header */}
            <div className="flex items-center justify-between gap-3 border-b border-white/[0.08] bg-[#111217] px-4 py-3">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span
                    className={`rounded border px-1.5 py-0.5 font-mono text-[10px] font-semibold ${methodBadgeClass(selectedMetric.method || 'POST')}`}
                  >
                    {selectedMetric.method || 'POST'}
                  </span>
                  <span className="truncate font-mono text-xs font-semibold text-white">
                    {selectedMetric.endpoint || '/v1/images'}
                    {selectedMetric.query ? `?${selectedMetric.query}` : ''}
                  </span>
                  <span
                    className={`rounded px-1.5 py-0.5 font-mono text-[11px] ${statusBadgeClass(selectedMetric.status)}`}
                  >
                    {selectedMetric.status}
                  </span>
                </div>
                <div className="mt-1 flex items-center gap-2 font-mono text-[11px] text-zinc-500">
                  <span className="truncate">{selectedMetric.request_id}</span>
                  <button
                    type="button"
                    onClick={() => copyRequestId(selectedMetric.request_id)}
                    className="inline-flex items-center gap-1 rounded px-1 py-0.5 text-zinc-400 hover:bg-white/[0.06] hover:text-white"
                    title="Copy request_id"
                  >
                    {copiedId ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
                  </button>
                </div>
              </div>

              <div className="flex items-center gap-1">
                <button
                  type="button"
                  disabled={selectedIndex <= 0}
                  onClick={() => stepSelected(-1)}
                  className="rounded p-1 text-zinc-400 hover:bg-white/[0.06] hover:text-white disabled:opacity-30"
                  title="Previous request"
                >
                  <ChevronLeft className="h-4 w-4" />
                </button>
                <button
                  type="button"
                  disabled={selectedIndex < 0 || selectedIndex >= filteredMetrics.length - 1}
                  onClick={() => stepSelected(1)}
                  className="rounded p-1 text-zinc-400 hover:bg-white/[0.06] hover:text-white disabled:opacity-30"
                  title="Next request"
                >
                  <ChevronRight className="h-4 w-4" />
                </button>
                <button
                  type="button"
                  onClick={() => setSelectedMetric(null)}
                  className="rounded p-1 text-zinc-400 hover:bg-white/[0.06] hover:text-white"
                  title="Close (Esc)"
                >
                  <X className="h-4 w-4" />
                </button>
              </div>
            </div>

            {/* DevTools-style Tabs */}
            <div className="flex border-b border-white/[0.08] bg-[#111217] px-4 text-xs">
              {(['headers', 'payload', 'response', 'timing'] as NetworkTab[]).map((t) => (
                <button
                  key={t}
                  type="button"
                  onClick={() => setNetworkTab(t)}
                  className={`relative px-3 py-2 font-medium capitalize transition ${
                    networkTab === t ? 'text-violet-300' : 'text-zinc-400 hover:text-zinc-200'
                  }`}
                >
                  {t}
                  {networkTab === t && (
                    <span className="absolute inset-x-1 bottom-0 h-[2px] rounded-full bg-violet-400" />
                  )}
                </button>
              ))}
            </div>

            {/* Drawer Content */}
            <div className="flex-1 overflow-y-auto p-4 space-y-4 text-xs">
              {networkTab === 'headers' && (
                <>
                  <Section title="General">
                    <KVRow label="Request URL" value={`${selectedMetric.endpoint || '/v1/images'}${selectedMetric.query ? `?${selectedMetric.query}` : ''}`} mono />
                    <KVRow label="Request Method" value={selectedMetric.method || 'POST'} mono />
                    <KVRow label="Status Code" value={statusText(selectedMetric.status)} mono />
                    <KVRow label="Request ID" value={selectedMetric.request_id} mono />
                    <KVRow label="App / Project" value={selectedMetric.app_id || '—'} mono />
                    <KVRow label="Timestamp" value={`${new Date(selectedMetric.timestamp).toLocaleString()} (${selectedMetric.timestamp})`} mono />
                    {selectedMetric.remote_addr && (
                      <KVRow label="Remote Address" value={selectedMetric.remote_addr} mono />
                    )}
                  </Section>

                  <Section title="Response Headers">
                    <KVRow label="Content-Type" value="application/json; charset=utf-8" mono />
                    <KVRow label="X-Request-Id" value={selectedMetric.request_id} mono />
                    {(selectedMetric.status === 429 || selectedMetric.status === 503) && (
                      <KVRow label="Retry-After" value="1" mono />
                    )}
                  </Section>

                  <Section title="Request Headers">
                    {selectedMetric.request_headers &&
                    Object.keys(selectedMetric.request_headers).length > 0 ? (
                      Object.entries(selectedMetric.request_headers).map(([k, v]) => (
                        <KVRow key={k} label={k} value={v} mono />
                      ))
                    ) : (
                      <p className="text-[11px] text-zinc-500">
                        No request headers captured for this entry.
                      </p>
                    )}
                  </Section>
                </>
              )}

              {networkTab === 'payload' && (
                <Section title="Request Parameters & Body">
                  <KVRow label="App ID" value={selectedMetric.app_id || '—'} mono />
                  <KVRow label="Preset" value={selectedMetric.preset || '—'} mono />
                  <KVRow label="Asset ID" value={selectedMetric.asset_id || '—'} mono />
                  <KVRow label="Path Prefix" value={selectedMetric.path_prefix || '—'} mono />
                  <KVRow label="Query String" value={selectedMetric.query || '—'} mono />
                  <KVRow label="Content-Type" value={selectedMetric.content_type || '—'} mono />
                  <KVRow
                    label="Bytes In"
                    value={`${formatBytes(selectedMetric.bytes_in)} (${selectedMetric.bytes_in.toLocaleString()} B)`}
                    mono
                  />
                </Section>
              )}

              {networkTab === 'response' && (
                <>
                  {selectedMetric.status >= 400 ? (
                    <Section title="Error Response">
                      <KVRow label="Status" value={statusText(selectedMetric.status)} mono />
                      <KVRow label="Error Code" value={selectedMetric.error_code || '—'} mono />
                      <KVRow label="Message" value={selectedMetric.error_message || '—'} />
                    </Section>
                  ) : (
                    <Section title="Response Summary">
                      <KVRow label="Status" value={statusText(selectedMetric.status)} mono />
                      <KVRow label="Variants" value={String(selectedMetric.variants)} mono />
                      <KVRow
                        label="Bytes Out"
                        value={`${formatBytes(selectedMetric.bytes_out)} (${selectedMetric.bytes_out.toLocaleString()} B)`}
                        mono
                      />
                      <KVRow
                        label="Compression"
                        value={
                          selectedMetric.bytes_in > 0 && selectedMetric.bytes_out > 0
                            ? `${Math.round(((selectedMetric.bytes_in - selectedMetric.bytes_out) / selectedMetric.bytes_in) * 100)}% saved`
                            : '—'
                        }
                        mono
                      />
                    </Section>
                  )}

                  <Section title="Raw Telemetry JSON">
                    <pre className="overflow-x-auto rounded-md border border-white/[0.06] bg-[#090a0e] p-3 font-mono text-[11px] text-zinc-300">
                      {JSON.stringify(selectedMetric, null, 2)}
                    </pre>
                  </Section>
                </>
              )}

              {networkTab === 'timing' && (
                <Section title="Request Timing Waterfall">
                  <TimingWaterfall metric={selectedMetric} />
                </Section>
              )}
            </div>
          </aside>
        </div>
      )}
    </div>
  );
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="rounded-lg border border-white/[0.07] bg-[#111217] p-3.5 space-y-2.5">
      <h3 className="border-b border-white/[0.06] pb-2 text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
        {title}
      </h3>
      <div className="space-y-1.5">{children}</div>
    </div>
  );
}

function KVRow({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="grid grid-cols-12 gap-2 text-xs leading-relaxed">
      <span className="col-span-4 text-zinc-400 truncate">{label}:</span>
      <span className={`col-span-8 break-all text-zinc-100 ${mono ? 'font-mono text-[11px]' : ''}`}>
        {value}
      </span>
    </div>
  );
}

function TimingWaterfall({ metric }: { metric: RequestMetric }) {
  const total = Math.max(metric.total_ms, metric.process_ms + metric.upload_ms, 1);
  const overhead = Math.max(0, metric.total_ms - metric.process_ms - metric.upload_ms);

  const phases = [
    { label: 'Queue / Overhead', ms: overhead, color: 'bg-zinc-400' },
    { label: 'Image Processing (libvips)', ms: metric.process_ms, color: 'bg-violet-500' },
    { label: 'Storage Upload', ms: metric.upload_ms, color: 'bg-emerald-500' },
  ];

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between text-xs text-zinc-300">
        <span className="inline-flex items-center gap-1.5 text-zinc-400">
          <Clock className="h-3.5 w-3.5 text-violet-400" />
          Total Request Duration
        </span>
        <span className="font-mono font-semibold text-white">{metric.total_ms} ms</span>
      </div>

      <div className="space-y-2.5 pt-1">
        {phases.map((p) => {
          const pct = Math.min(100, Math.round((p.ms / total) * 100));
          return (
            <div key={p.label} className="space-y-1">
              <div className="flex items-center justify-between text-[11px]">
                <span className="text-zinc-300">{p.label}</span>
                <span className="font-mono text-zinc-400">
                  {p.ms} ms ({pct}%)
                </span>
              </div>
              <div className="h-2 w-full overflow-hidden rounded-full bg-white/[0.06]">
                <div
                  className={`h-full rounded-full ${p.color}`}
                  style={{ width: `${Math.max(p.ms > 0 ? 3 : 0, pct)}%` }}
                />
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}

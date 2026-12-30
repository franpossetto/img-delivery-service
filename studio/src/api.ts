import {
  APIKeyInfo,
  ApiClientError,
  AppConfig,
  ConnectionPayload,
  PresetConfig,
  PreviewResponse,
  ProviderProfile,
  RequestMetric,
  StorageConnection,
  UploadResponse,
} from './types';

export const API_BASE_URL = (import.meta.env.VITE_API_BASE_URL ?? '').trim().replace(/\/+$/, '');

export function resolveApiOrigin(): string {
  if (API_BASE_URL) return API_BASE_URL;
  return typeof window !== 'undefined' ? window.location.origin : 'http://localhost:8080';
}

function apiUrl(path: string): string {
  if (!API_BASE_URL) return path;
  return `${API_BASE_URL}${path.startsWith('/') ? path : `/${path}`}`;
}

async function requestJSON<T>(
  url: string,
  opts: RequestInit & { token?: string } = {},
): Promise<T> {
  const headers = new Headers(opts.headers);
  if (opts.token) {
    headers.set('Authorization', `Bearer ${opts.token}`);
  }
  if (opts.body && !(opts.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }

  const res = await fetch(apiUrl(url), { ...opts, headers });
  const text = await res.text();
  let data: Record<string, unknown> = {};
  if (text) {
    try {
      data = JSON.parse(text) as Record<string, unknown>;
    } catch {
      if (!res.ok) {
        throw new ApiClientError(res.status, 'HTTP_ERROR', text);
      }
    }
  }

  if (!res.ok) {
    const errObj = data.error as { code?: string; message?: string; request_id?: string } | undefined;
    throw new ApiClientError(
      res.status,
      errObj?.code ?? 'HTTP_ERROR',
      errObj?.message ?? `Request failed with status ${res.status}`,
      errObj?.request_id,
    );
  }
  return data as T;
}

export const api = {
  async readyz(): Promise<{ status: string; reason?: string }> {
    const res = await fetch(apiUrl('/readyz'));
    return res.json();
  },

  async listProviders(adminToken: string): Promise<ProviderProfile[]> {
    const res = await requestJSON<{ providers: ProviderProfile[] }>('/v1/admin/providers', {
      token: adminToken,
    });
    return res.providers ?? [];
  },

  async listConnections(adminToken: string): Promise<StorageConnection[]> {
    const res = await requestJSON<{ connections: StorageConnection[] }>('/v1/admin/connections', {
      token: adminToken,
    });
    return res.connections ?? [];
  },

  async createConnection(adminToken: string, payload: ConnectionPayload): Promise<StorageConnection> {
    const res = await requestJSON<{ connection: StorageConnection }>('/v1/admin/connections', {
      method: 'POST',
      token: adminToken,
      body: JSON.stringify(payload),
    });
    return res.connection;
  },

  async updateConnection(adminToken: string, id: string, payload: ConnectionPayload): Promise<StorageConnection> {
    const res = await requestJSON<{ connection: StorageConnection }>(`/v1/admin/connections/${encodeURIComponent(id)}`, {
      method: 'PUT',
      token: adminToken,
      body: JSON.stringify(payload),
    });
    return res.connection;
  },

  async deleteConnection(adminToken: string, id: string): Promise<void> {
    await requestJSON('/v1/admin/connections/' + encodeURIComponent(id), {
      method: 'DELETE',
      token: adminToken,
    });
  },

  async testUnsavedConnection(adminToken: string, payload: ConnectionPayload): Promise<void> {
    await requestJSON('/v1/admin/connections/test', {
      method: 'POST',
      token: adminToken,
      body: JSON.stringify(payload),
    });
  },

  async testConnection(adminToken: string, id: string, dryWrite = false): Promise<void> {
    await requestJSON(`/v1/admin/connections/${encodeURIComponent(id)}/test?dry_write=${dryWrite}`, {
      method: 'POST',
      token: adminToken,
    });
  },

  async listApps(adminToken: string): Promise<AppConfig[]> {
    const res = await requestJSON<{ apps: AppConfig[] }>('/v1/admin/apps', {
      token: adminToken,
    });
    return res.apps ?? [];
  },

  async createApp(adminToken: string, payload: Omit<AppConfig, 'presets'>): Promise<AppConfig> {
    const res = await requestJSON<{ app: AppConfig }>('/v1/admin/apps', {
      method: 'POST',
      token: adminToken,
      body: JSON.stringify(payload),
    });
    return res.app;
  },

  async updateApp(adminToken: string, id: string, payload: Omit<AppConfig, 'id' | 'presets'>): Promise<AppConfig> {
    const res = await requestJSON<{ app: AppConfig }>(`/v1/admin/apps/${encodeURIComponent(id)}`, {
      method: 'PUT',
      token: adminToken,
      body: JSON.stringify(payload),
    });
    return res.app;
  },

  async deleteApp(adminToken: string, id: string): Promise<void> {
    await requestJSON(`/v1/admin/apps/${encodeURIComponent(id)}`, {
      method: 'DELETE',
      token: adminToken,
    });
  },

  async listKeys(adminToken: string, appId: string): Promise<APIKeyInfo[]> {
    const res = await requestJSON<{ keys: APIKeyInfo[] }>(`/v1/admin/apps/${encodeURIComponent(appId)}/keys`, {
      token: adminToken,
    });
    return res.keys ?? [];
  },

  async createKey(adminToken: string, appId: string, label: string): Promise<{ key: APIKeyInfo; token: string }> {
    return requestJSON(`/v1/admin/apps/${encodeURIComponent(appId)}/keys`, {
      method: 'POST',
      token: adminToken,
      body: JSON.stringify({ label }),
    });
  },

  async deleteKey(adminToken: string, appId: string, keyId: string): Promise<void> {
    await requestJSON(`/v1/admin/apps/${encodeURIComponent(appId)}/keys/${encodeURIComponent(keyId)}`, {
      method: 'DELETE',
      token: adminToken,
    });
  },

  async upsertPreset(adminToken: string, appId: string, name: string, preset: PresetConfig): Promise<void> {
    await requestJSON(`/v1/admin/apps/${encodeURIComponent(appId)}/presets/${encodeURIComponent(name)}`, {
      method: 'PUT',
      token: adminToken,
      body: JSON.stringify(preset),
    });
  },

  async deletePreset(adminToken: string, appId: string, name: string): Promise<void> {
    await requestJSON(`/v1/admin/apps/${encodeURIComponent(appId)}/presets/${encodeURIComponent(name)}`, {
      method: 'DELETE',
      token: adminToken,
    });
  },

  async exportPresetsYAML(adminToken: string, appId: string): Promise<string> {
    const res = await fetch(apiUrl(`/v1/admin/apps/${encodeURIComponent(appId)}/presets/export`), {
      headers: { Authorization: `Bearer ${adminToken}` },
    });
    if (!res.ok) {
      throw new ApiClientError(res.status, 'EXPORT_ERROR', await res.text());
    }
    return res.text();
  },

  async importPresetsYAML(adminToken: string, appId: string, yamlBody: string, replace: boolean): Promise<number> {
    const res = await requestJSON<{ imported: number }>(
      `/v1/admin/apps/${encodeURIComponent(appId)}/presets/import?replace=${replace}`,
      {
        method: 'POST',
        token: adminToken,
        headers: { 'Content-Type': 'application/yaml' },
        body: yamlBody,
      },
    );
    return res.imported;
  },

  async listMetrics(adminToken: string, appId?: string): Promise<RequestMetric[]> {
    const qs = appId ? `?app_id=${encodeURIComponent(appId)}` : '';
    const res = await requestJSON<{ metrics: RequestMetric[] }>(`/v1/admin/metrics${qs}`, {
      token: adminToken,
    });
    return res.metrics ?? [];
  },

  async listAppPresets(appKey: string): Promise<{ app_id: string; presets: Record<string, PresetConfig> }> {
    return requestJSON('/v1/presets', { token: appKey });
  },

  async previewImage(appKey: string, formData: FormData): Promise<PreviewResponse> {
    return requestJSON('/v1/images/preview', {
      method: 'POST',
      token: appKey,
      body: formData,
    });
  },

  async uploadImage(appKey: string, formData: FormData): Promise<UploadResponse> {
    return requestJSON('/v1/images', {
      method: 'POST',
      token: appKey,
      body: formData,
    });
  },
};

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB'];
  let idx = 0;
  let val = bytes;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`;
}

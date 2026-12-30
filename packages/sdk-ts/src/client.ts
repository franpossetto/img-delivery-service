import { ImgDeliveryError } from './errors.js';
import type {
  DeleteAssetOptions,
  DeleteAssetResponse,
  ErrorEnvelope,
  ImageInput,
  ImageTransformOptions,
  ImgDeliveryClientOptions,
  ListPresetsResponse,
  PreviewResponse,
  UploadResponse,
} from './types.js';

function toBlob(input: ImageInput): Blob {
  if (input instanceof Blob) {
    return input;
  }
  if (input instanceof ArrayBuffer) {
    return new Blob([input]);
  }
  if (ArrayBuffer.isView(input)) {
    const copy = new Uint8Array(input.byteLength);
    copy.set(new Uint8Array(input.buffer, input.byteOffset, input.byteLength));
    return new Blob([copy]);
  }
  throw new TypeError('Unsupported file input; expected Blob, File, ArrayBuffer, or Uint8Array');
}

function buildImageFormData(options: ImageTransformOptions): FormData {
  const form = new FormData();
  const blob = toBlob(options.file);
  const filename =
    options.filename ?? (typeof File !== 'undefined' && options.file instanceof File ? options.file.name : 'upload');

  form.append('file', blob, filename);

  if (options.preset !== undefined) form.append('preset', options.preset);
  if (options.variants !== undefined) form.append('variants', JSON.stringify(options.variants));
  if (options.keep_original !== undefined) form.append('keep_original', String(options.keep_original));
  if (options.asset_id !== undefined) form.append('asset_id', options.asset_id);
  if (options.path_prefix !== undefined) form.append('path_prefix', options.path_prefix);
  if (options.name !== undefined) form.append('name', options.name);
  if (options.format !== undefined) form.append('format', options.format);
  if (options.width !== undefined) form.append('width', String(options.width));
  if (options.height !== undefined) form.append('height', String(options.height));
  if (options.fit !== undefined) form.append('fit', options.fit);
  if (options.gravity !== undefined) form.append('gravity', options.gravity);
  if (options.quality !== undefined) form.append('quality', String(options.quality));
  if (options.effort !== undefined) form.append('effort', String(options.effort));
  if (options.strip_metadata !== undefined) form.append('strip_metadata', String(options.strip_metadata));

  return form;
}

export class ImgDeliveryClient {
  private readonly baseUrl: string;
  private readonly apiKey: string;
  private readonly fetchImpl: typeof globalThis.fetch;

  constructor(options: ImgDeliveryClientOptions) {
    if (!options.baseUrl) {
      throw new Error('baseUrl is required');
    }
    if (!options.apiKey) {
      throw new Error('apiKey is required');
    }
    this.baseUrl = options.baseUrl.replace(/\/+$/, '');
    this.apiKey = options.apiKey;
    this.fetchImpl = options.fetch ?? globalThis.fetch;
  }

  /** Transform and upload image variants to configured storage. */
  async upload(options: ImageTransformOptions): Promise<UploadResponse> {
    return this.request<UploadResponse>('/v1/images', {
      method: 'POST',
      body: buildImageFormData(options),
      signal: options.signal,
    });
  }

  /** Dry-run image transformation and return inline base64 variants without uploading. */
  async preview(options: ImageTransformOptions): Promise<PreviewResponse> {
    return this.request<PreviewResponse>('/v1/images/preview', {
      method: 'POST',
      body: buildImageFormData(options),
      signal: options.signal,
    });
  }

  /** List transformation presets configured for the authenticated application. */
  async listPresets(signal?: AbortSignal): Promise<ListPresetsResponse> {
    return this.request<ListPresetsResponse>('/v1/presets', {
      method: 'GET',
      signal,
    });
  }

  /** Delete all stored variants of an asset within the application's prefix. */
  async delete(assetId: string, options: DeleteAssetOptions = {}): Promise<DeleteAssetResponse> {
    if (!assetId) {
      throw new Error('assetId is required');
    }
    const query = options.path_prefix
      ? `?path_prefix=${encodeURIComponent(options.path_prefix)}`
      : '';
    return this.request<DeleteAssetResponse>(
      `/v1/images/${encodeURIComponent(assetId)}${query}`,
      {
        method: 'DELETE',
        signal: options.signal,
      },
    );
  }

  private async request<T>(path: string, init: RequestInit): Promise<T> {
    const headers = new Headers(init.headers);
    headers.set('Authorization', `Bearer ${this.apiKey}`);

    const response = await this.fetchImpl(`${this.baseUrl}${path}`, {
      ...init,
      headers,
    });

    const text = await response.text();
    let parsed: unknown;
    try {
      parsed = text ? JSON.parse(text) : undefined;
    } catch {
      parsed = undefined;
    }

    if (!response.ok) {
      const envelope = parsed as Partial<ErrorEnvelope> | undefined;
      const code = envelope?.error?.code ?? 'http_error';
      const message = envelope?.error?.message ?? `Request failed with status ${response.status}`;
      const requestId = envelope?.error?.request_id;
      throw new ImgDeliveryError(response.status, code, message, requestId);
    }

    return parsed as T;
  }
}

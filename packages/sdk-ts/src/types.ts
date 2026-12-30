export type ImageFormat = 'webp' | 'avif' | 'jpeg' | 'png';
export type ResizeFit = 'cover' | 'contain' | 'inside';
export type ResizeGravity = 'center' | 'smart';

export interface VariantSpec {
  name: string;
  format: ImageFormat;
  width?: number;
  height?: number;
  fit?: ResizeFit;
  gravity?: ResizeGravity;
  quality?: number;
  effort?: number;
  strip_metadata?: boolean;
}

export interface PresetConfig {
  keep_original?: boolean;
  variants: VariantSpec[];
}

export type ImageInput = Blob | File | ArrayBuffer | Uint8Array;

export interface ImageTransformOptions {
  file: ImageInput;
  filename?: string;
  preset?: string;
  variants?: VariantSpec[];
  keep_original?: boolean;
  asset_id?: string;
  path_prefix?: string;
  name?: string;
  format?: ImageFormat;
  width?: number;
  height?: number;
  fit?: ResizeFit;
  gravity?: ResizeGravity;
  quality?: number;
  effort?: number;
  strip_metadata?: boolean;
  signal?: AbortSignal;
}

export interface UploadedVariant {
  name: string;
  key: string;
  url: string;
  format: string;
  width: number;
  height: number;
  size_bytes: number;
}

export interface UploadResponse {
  request_id: string;
  app_id: string;
  preset: string;
  asset_id: string;
  duration_ms: number;
  variants: UploadedVariant[];
}

export interface PreviewVariant {
  name: string;
  format: string;
  width: number;
  height: number;
  size_bytes: number;
  content_type: string;
  data_base64: string;
}

export interface PreviewSourceMeta {
  format: string;
  width: number;
  height: number;
}

export interface PreviewResponse {
  request_id: string;
  app_id: string;
  preset: string;
  duration_ms: number;
  process_ms: number;
  source: PreviewSourceMeta;
  variants: PreviewVariant[];
}

export interface ListPresetsResponse {
  request_id: string;
  app_id: string;
  presets: Record<string, PresetConfig>;
}

export interface DeleteAssetOptions {
  path_prefix?: string;
  signal?: AbortSignal;
}

export interface DeleteAssetResponse {
  request_id: string;
  app_id: string;
  asset_id: string;
  deleted_count: number;
}

export interface ErrorEnvelope {
  error: {
    code: string;
    message: string;
    request_id?: string;
  };
}

export interface ImgDeliveryClientOptions {
  baseUrl: string;
  apiKey: string;
  fetch?: typeof globalThis.fetch;
}

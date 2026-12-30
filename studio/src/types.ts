export interface ProviderProfile {
  id: string;
  name: string;
  kind: 's3' | 'local';
  default_region?: string;
  endpoint_hint?: string;
  required_fields: string[];
  optional_fields: string[];
}

export interface StorageConnection {
  id: string;
  name: string;
  provider: string;
  endpoint?: string;
  region?: string;
  bucket?: string;
  public_base_url?: string;
  local_root?: string;
  has_credentials: boolean;
  created_at: string;
  updated_at: string;
}

export interface ConnectionPayload {
  id?: string;
  name: string;
  provider: string;
  endpoint?: string;
  region?: string;
  bucket?: string;
  public_base_url?: string;
  local_root?: string;
  access_key_id?: string;
  secret_access_key?: string;
  dry_write?: boolean;
}

export interface StorageConfig {
  connection_id?: string;
  bucket: string;
  prefix: string;
  public_base_url: string;
}

export interface RateLimitConfig {
  requests_per_minute: number;
  burst: number;
}

export interface VariantSpec {
  name: string;
  width: number;
  height: number;
  fit: '' | 'cover' | 'contain' | 'inside';
  gravity: '' | 'center' | 'smart';
  format: 'webp' | 'avif' | 'jpeg' | 'png';
  quality: number;
  effort?: number;
  strip_metadata?: boolean;
}

export interface PresetConfig {
  keep_original: boolean;
  variants: VariantSpec[];
}

export interface AppConfig {
  id: string;
  storage: StorageConfig;
  rate_limit: RateLimitConfig;
  presets: Record<string, PresetConfig>;
}

export interface APIKeyInfo {
  id: string;
  app_id: string;
  label: string;
  key_prefix: string;
  created_at: string;
}

export interface RequestMetric {
  request_id: string;
  app_id?: string;
  method?: string;
  endpoint?: string;
  query?: string;
  preset?: string;
  asset_id?: string;
  path_prefix?: string;
  status: number;
  error_code?: string;
  error_message?: string;
  process_ms: number;
  upload_ms: number;
  total_ms: number;
  bytes_in: number;
  bytes_out: number;
  variants: number;
  content_type?: string;
  user_agent?: string;
  remote_addr?: string;
  request_headers?: Record<string, string>;
  timestamp: string;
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

export interface PreviewResponse {
  request_id: string;
  app_id: string;
  preset?: string;
  duration_ms: number;
  process_ms: number;
  source: {
    Format: string;
    Width: number;
    Height: number;
  };
  variants: PreviewVariant[];
}

export interface UploadedVariant {
  name: string;
  key: string;
  url?: string;
  format: string;
  width: number;
  height: number;
  size_bytes: number;
}

export interface UploadResponse {
  request_id: string;
  app_id: string;
  preset?: string;
  asset_id: string;
  duration_ms: number;
  variants: UploadedVariant[];
}

export class ApiClientError extends Error {
  status: number;
  code: string;
  requestId?: string;

  constructor(status: number, code: string, message: string, requestId?: string) {
    super(message);
    this.status = status;
    this.code = code;
    this.requestId = requestId;
  }
}

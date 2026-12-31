# API Reference

**Bottom Line:** `img-delivery-service` exposes four stdlib `net/http` endpoints centered on `POST /v1/images`. Output behavior (`OUTPUT_MODE=response` vs. `storage`) and authentication (`AUTH_MODE=none` vs. `frontend` vs. `backend`) are controlled via environment variables.

---

## 1. Endpoints Overview

| Method & Path | Purpose | Notes |
| :--- | :--- | :--- |
| `GET /healthz` | Process liveness probe | Always `200 OK` |
| `GET /readyz` | Readiness probe (`libvips`) | `200 OK` or `503 Service Unavailable` |
| `GET /v1/presets` | List configured presets and active output mode | Respects `AUTH_MODE` and rate limit |
| `POST /v1/images` | Process an image using a preset or dynamic parameters | Returns images (`response`) or S3/R2 URLs (`storage`) |

---

## 2. `POST /v1/images`

Accepts `multipart/form-data` up to **20 MB** and **25 megapixels** (`width * height <= 25,000,000`).

### Form Fields

| Field | Required | Description |
| :--- | :--- | :--- |
| `file` | Yes | Image binary (`jpeg`, `png`, `webp`, `avif`, or static `gif`). |
| `preset` | One of `preset`, `variants`, `format`, or `keep_original=true` | Preset name from `presets.json`. Cannot be combined with dynamic fields. |
| `variants` | Optional (dynamic) | JSON array of up to 8 `VariantSpec` objects (requires `ALLOW_DYNAMIC_VARIANTS=true`). |
| `format`, `width`, `height`, `fit`, `gravity`, `quality`, `effort`, `strip_metadata`, `name` | Optional (dynamic) | Shorthand for generating a single dynamic variant (requires `ALLOW_DYNAMIC_VARIANTS=true`). |
| `keep_original` | Optional (dynamic) | `"true"` or `"false"`. Includes the original image as an `"original"` variant. |
| `asset_id` | Optional (`storage` mode) | Custom asset ID (`^[a-zA-Z0-9_-]{1,64}$`). Defaults to UUIDv7. |
| `path_prefix` | Optional (`storage` mode) | Slash-delimited safe segments (`^[a-zA-Z0-9_-]+$`, no `..` or leading/trailing `/`). |

### Response in `OUTPUT_MODE=response`

**Default (JSON — works for 1 or N variants):**

```json
{
  "request_id": "0195c8c0-...",
  "mode": "response",
  "preset": "default",
  "duration_ms": 112,
  "process_ms": 108,
  "source": { "format": "jpeg", "width": 1600, "height": 1200 },
  "variants": [
    {
      "name": "thumb",
      "format": "webp",
      "width": 400,
      "height": 400,
      "size_bytes": 14820,
      "content_type": "image/webp",
      "data_base64": "UklGR..."
    }
  ]
}
```

**Raw Binary Shortcut (1 variant + `Accept: image/*`):**

When a request produces **exactly 1 variant** and includes `Accept: image/*` (or a specific `image/<type>`), the response body is the raw encoded image with headers:
- `Content-Type: image/webp` (or `avif`, `jpeg`, `png`, `gif`)
- `X-Image-Width`, `X-Image-Height`, `X-Image-Format`, `X-Request-ID`

### Response in `OUTPUT_MODE=storage`

Object key format: `[STORAGE_PREFIX/][path_prefix/]<asset_id>/<variant_name>.<format>`

```json
{
  "request_id": "0195c8c0-...",
  "mode": "storage",
  "preset": "default",
  "asset_id": "0195c8c0-...",
  "duration_ms": 235,
  "variants": [
    {
      "name": "thumb",
      "key": "uploads/0195c8c0-.../thumb.webp",
      "url": "https://cdn.example.com/uploads/0195c8c0-.../thumb.webp",
      "format": "webp",
      "width": 400,
      "height": 400,
      "size_bytes": 14820
    }
  ]
}
```

If any variant fails to transform or upload, all objects uploaded during that request are rolled back (best-effort batch delete) and the request fails atomically.

---

## 3. Error Envelope & Codes

All errors return a consistent JSON envelope:

```json
{
  "error": {
    "code": "UNAUTHORIZED",
    "message": "Bearer JWT token has expired",
    "request_id": "0195c8c0-..."
  }
}
```

| HTTP Status | Code | Cause |
| :--- | :--- | :--- |
| `400` | `BAD_REQUEST` | Missing `file`, malformed multipart body, invalid `asset_id` / `path_prefix`, or invalid variant params. |
| `401` | `UNAUTHORIZED` | Missing, invalid, expired, or wrong-issuer Bearer JWT. |
| `403` | `ORIGIN_NOT_ALLOWED` / `FORBIDDEN` / `DYNAMIC_VARIANTS_DISABLED` | Disallowed CORS origin, JWT claim mismatch (`preset`/`path_prefix`), or dynamic variants disabled. |
| `404` | `PRESET_NOT_FOUND` | Requested `preset` does not exist in `presets.json`. |
| `413` | `PAYLOAD_TOO_LARGE` | Request body exceeds 20 MB. |
| `415` | `UNSUPPORTED_MEDIA_TYPE` | Magic bytes do not match JPEG, PNG, WebP, AVIF, or GIF. |
| `422` | `UNPROCESSABLE_IMAGE` | Corrupt image, animated GIF, or dimensions exceed 25 MP. |
| `429` | `RATE_LIMIT_EXCEEDED` | Client exceeded `RATE_LIMIT_RPM` / `RATE_LIMIT_BURST`. Includes `Retry-After: 1`. |
| `502` | `STORAGE_UPLOAD_FAILED` | Object storage upload failed. |
| `503` | `SERVICE_OVERLOADED` | Concurrency semaphore full past `MAX_QUEUE_WAIT`. Includes `Retry-After: 1`. |
| `504` | `PROCESSING_TIMEOUT` | Processing exceeded timeout or client cancelled. |

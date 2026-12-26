# API Specification

**Bottom line:** V1 exposes one authenticated processing endpoint (`POST /v1/images`) and two unauthenticated health probes (`GET /healthz`, `GET /readyz`). All generated objects use immutable S3/R2 keys (`Cache-Control: immutable`) and uniform JSON error envelopes. `DELETE` is intentionally omitted in V1.

---

## 1. General Conventions

- **Versioning:** URL path prefix (`/v1/...`). Health endpoints are unversioned.
- **Authentication:** Required on all `/v1/*` routes via `Authorization: Bearer <API_KEY>`.
- **Tracing:** Optional `X-Request-ID` header. If omitted, the service generates a UUIDv7 and echoes it in both the response header `X-Request-ID` and JSON body.
- **Content type:** All responses return `Content-Type: application/json; charset=utf-8`.

---

## 2. Endpoints

### `POST /v1/images`

Validates an uploaded image, generates all variants defined in the app's `preset`, uploads them to S3/R2, and returns variant metadata.

#### Request (`multipart/form-data`)

| Field | Type | Required | Validation Rules |
| :--- | :--- | :---: | :--- |
| `file` | binary | Yes | `JPEG`, `PNG`, `WebP`, `AVIF`, or static `GIF` (verified by magic bytes). Max **20 MB**, max **25 MP**. |
| `preset` | string | Conditional | Must match a preset configured for the authenticated app. Mutually exclusive with `variants` and single-variant fields. |
| `variants` | string (JSON) | Conditional | JSON array of 1–8 variant objects (`name`, `format`, `width`, `height`, `fit`, `gravity`, `quality`, `strip_metadata`). |
| `format` | string | Conditional | Single-variant shortcut (`webp`, `avif`, `jpeg`, `png`). Optional fields: `name` (default `image`), `width`, `height` (`0..10000`), `fit` (`cover`, `contain`, `inside`), `gravity` (`center`, `smart`), `quality` (`0..100`), `strip_metadata` (`true`/`false`). |
| `keep_original` | string | No | `"true"` or `"false"` (default `"false"`). Works with `variants`, `format`, or standalone. |
| `asset_id` | string | No | Regex: `^[a-zA-Z0-9_-]{1,64}$`. Auto-generated UUIDv7 if omitted. |
| `path_prefix` | string | No | Optional relative sub-path (e.g. `catalog/42`). Segments must match `^[a-zA-Z0-9_-]+$` separated by `/`. No `..`, no leading/trailing `/`. |

#### Immutable S3/R2 Key Format

```text
{app_prefix}/{path_prefix?}/{asset_id}/{variant_name}.{ext}
```

Example (`app_prefix=app-a`, `path_prefix=catalog/42`, `asset_id=0193c8a1-7e2b-7c10-9a11-4f8e1a2b3c4d`):
- `app-a/catalog/42/0193c8a1-7e2b-7c10-9a11-4f8e1a2b3c4d/thumb.webp`
- `app-a/catalog/42/0193c8a1-7e2b-7c10-9a11-4f8e1a2b3c4d/hero.avif`

Every uploaded object carries `Cache-Control: public, max-age=31536000, immutable`. Replacing an image generates a new `asset_id`, avoiding manual CDN purges.

#### Example Request

```bash
curl -X POST https://img-service.internal/v1/images \
  -H "Authorization: Bearer img_live_example_token" \
  -H "X-Request-ID: req-0193c8a1" \
  -F "preset=cover" \
  -F "path_prefix=catalog/42" \
  -F "file=@./sample.jpg"
```

#### Response `200 OK`

```json
{
  "request_id": "req-0193c8a1",
  "app_id": "app-a",
  "preset": "cover",
  "asset_id": "0193c8a1-7e2b-7c10-9a11-4f8e1a2b3c4d",
  "duration_ms": 412,
  "variants": [
    {
      "name": "thumb",
      "key": "app-a/catalog/42/0193c8a1-7e2b-7c10-9a11-4f8e1a2b3c4d/thumb.webp",
      "url": "https://cdn.example.com/app-a/catalog/42/0193c8a1-7e2b-7c10-9a11-4f8e1a2b3c4d/thumb.webp",
      "format": "webp",
      "width": 400,
      "height": 300,
      "size_bytes": 18420
    },
    {
      "name": "hero",
      "key": "app-a/catalog/42/0193c8a1-7e2b-7c10-9a11-4f8e1a2b3c4d/hero.avif",
      "url": "https://cdn.example.com/app-a/catalog/42/0193c8a1-7e2b-7c10-9a11-4f8e1a2b3c4d/hero.avif",
      "format": "avif",
      "width": 1600,
      "height": 900,
      "size_bytes": 64110
    }
  ]
}
```

> `url` is included only when `public_base_url` is configured for the app; otherwise it is omitted and clients build URLs from `key`.

---

### `GET /healthz`

Unauthenticated liveness probe for Docker/Railway.

- **`200 OK`:** `{ "status": "ok" }`

---

### `GET /readyz`

Unauthenticated readiness probe. Validates loaded config and `libvips` operational health.

- **`200 OK`:** `{ "status": "ready" }`
- **`503 Service Unavailable`:** `{ "status": "not_ready", "reason": "vips_unavailable" }`

---

## 3. Error Contract

All `4xx` and `5xx` responses use a single envelope:

```json
{
  "error": {
    "code": "UNSUPPORTED_MEDIA_TYPE",
    "message": "Unsupported image format; allowed: jpeg, png, webp, avif, gif",
    "request_id": "req-0193c8a1"
  }
}
```

### Status & Error Code Catalog

| HTTP | `error.code` | Cause | Retryable | Extra Headers |
| :---: | :--- | :--- | :---: | :--- |
| `400` | `BAD_REQUEST` | Missing `file`/`preset`, malformed multipart, invalid `asset_id` or `path_prefix`. | No | — |
| `401` | `UNAUTHORIZED` | Missing/malformed `Authorization` header or unknown API Key. | No | — |
| `404` | `PRESET_NOT_FOUND` | `preset` does not exist for the authenticated app. | No | — |
| `413` | `PAYLOAD_TOO_LARGE` | Upload exceeds hard **20 MB** limit. | No | — |
| `415` | `UNSUPPORTED_MEDIA_TYPE` | Magic bytes do not match an allowed image format. | No | — |
| `422` | `UNPROCESSABLE_IMAGE` | Corrupt image or header dimensions exceed **25 MP**. | No | — |
| `429` | `RATE_LIMIT_EXCEEDED` | Per-app in-memory token bucket exceeded. | Yes | `Retry-After` |
| `502` | `STORAGE_UPLOAD_FAILED` | R2/S3 upload failed (best-effort rollback executed). | Yes | — |
| `503` | `SERVICE_OVERLOADED` | Global semaphore full beyond `MAX_QUEUE_WAIT`. | Yes | `Retry-After` |
| `504` | `PROCESSING_TIMEOUT` | Request exceeded total processing/upload timeout. | Yes | — |
| `500` | `INTERNAL_ERROR` | Unexpected server failure. | Yes | — |

---

## 4. V1 Exclusions & V2 Forward Compatibility

- **No `DELETE /v1/images` in V1:** Asset deletion is handled by client apps directly against their S3/R2 bucket or via bucket lifecycle rules.
- **V2 Async Compatibility:** When Redis + Asynq is introduced, async mode extends the API without breaking V1 (e.g., `POST /v1/images?async=true` or `/v2/images` returning `202 Accepted` + `job_id`, paired with `GET /v1/jobs/{job_id}`).

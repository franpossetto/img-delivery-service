# Requirements

**Bottom line:** V1 delivers a stateless, bounded synchronous image-processing pipeline (zero DB, zero Redis) capable of generating up to 8 variants (including WebP and AVIF) per upload and persisting them atomically to S3/R2 within a 512 MB–1 GB RAM budget. V2 features remain strictly deferred until objective load or tenancy triggers occur.

---

## 1. Functional Requirements — V1 (MVP)

| ID | Requirement | Explicit Specification |
| :--- | :--- | :--- |
| **FR-01** | Declarative config | Load apps, API key hashes, S3 prefixes, and presets from environment-injected YAML/JSON (no database in V1). |
| **FR-02** | Multipart ingest | Accept `POST /v1/images` (`multipart/form-data`) with `file`, `preset`, optional `asset_id`, and optional `path_prefix`. No remote URL fetching in V1. |
| **FR-03** | Input validation | Detect true format via magic bytes (`JPEG`, `PNG`, `WebP`, `AVIF`, static `GIF`). Enforce hard limits: **20 MB** file size, **25 MP** resolution, **8 variants** max per preset. |
| **FR-04** | Transformations | Per variant: `resize` (`width`, `height`, `fit`: `cover`/`contain`/`inside`, no upscale by default), `crop` gravity (`center`, `smart`/attention), `format` (`webp`, `avif`, `jpeg`, `png`), `quality` (`1–100`), auto-orient EXIF, `strip_metadata` (default `true`), and preset-level `keep_original` flag. |
| **FR-05** | Direct S3/R2 upload | Upload all variants directly to the configured S3/R2 bucket under the app's isolated prefix with accurate `Content-Type` and `Cache-Control: public, max-age=31536000, immutable`. |
| **FR-06** | Atomic rollback | All-or-nothing semantics: if any variant fails processing or upload, fail the request and execute best-effort deletion of objects already uploaded in that attempt. |
| **FR-07** | Structured response | Return JSON containing `request_id`, `app_id`, `preset`, `asset_id`, `duration_ms`, and `variants[]` (`name`, `key`, optional `url`, `format`, `width`, `height`, `size_bytes`). |
| **FR-08** | Health probes | Expose unauthenticated `GET /healthz` (liveness) and `GET /readyz` (config + `libvips` readiness). |

---

## 2. Functional Requirements — V2 (Deferred)

| ID | Capability | Activation Trigger |
| :--- | :--- | :--- |
| **FR-V2-01** | Async processing (Redis + Asynq + signed webhooks) | Recurring `503` saturation or AVIF latency exceeding client HTTP budgets. |
| **FR-V2-02** | Batch reprocessing from S3/R2 originals | Preset changes requiring bulk regeneration. |
| **FR-V2-03** | Presigned PUT URLs (zero-credentials mode) | Onboarding untrusted/external clients without storing their S3 keys. |
| **FR-V2-04** | Extended transforms (LQIP/blur, watermarks, bounded overrides) | Concrete product demand after V1 stability. |
| **FR-V2-05** | Safe URL ingest (allowlisted origins + private IP blocking) | Client workflows where source files already live on external hosts. |

---

## 3. Non-Functional Requirements (NFR)

| ID | Dimension | Target / Constraint |
| :--- | :--- | :--- |
| **NFR-01** | Latency (p95, 2–5 MB input) | `< 1.5 s` for 4 WebP/JPEG variants; `< 5.0 s` when preset includes AVIF. |
| **NFR-02** | Memory stability | Stable operation inside **512 MB – 1 GB RAM** (Railway) via global concurrency semaphore (`MAX_CONCURRENT_JOBS`), bounded `VIPS_CONCURRENCY`, disabled vips cache, and explicit `Close()` on all native handles. |
| **NFR-03** | Backpressure | Reject excess load cleanly with `429` (per-app rate limit) or `503` + `Retry-After` (semaphore timeout) rather than risking OOM kills. |
| **NFR-04** | Security & isolation | Mandatory Bearer API Key auth, server-enforced S3 prefix isolation, pre-decode pixel limit (anti-image-bomb), strict path regex, and operation timeouts. |
| **NFR-05** | Statelessness | Zero local persistent disk or database state in V1; release all request buffers before response completion. |
| **NFR-06** | Observability | Structured JSON logs (`log/slog`) capturing `request_id`, `app_id`, `preset`, `status`, `input_bytes`, `variants_count`, `process_ms`, `upload_ms`, and `total_ms`. |
| **NFR-07** | Cost efficiency | Zero web read traffic/egress through Railway; idle footprint minimized. |
| **NFR-08** | Evolvability | Core isolated behind `ImageProcessor`, `StorageUploader`, and `ConfigStore` interfaces so V2 queue/DB/presigned adapters plug in without core rewrites. |

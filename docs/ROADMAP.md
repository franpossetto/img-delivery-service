# Implementation Roadmap

**Bottom line:** Five incremental stages take `img-delivery-service` to a production MVP on Railway at **Stage 2** (including WebP + AVIF), harden memory/concurrency at **Stage 3**, and gate **Stage 4 (V2)** strictly behind real production triggers.

---

## Stage Overview

| Stage | Goal | Deliverable |
| :--- | :--- | :--- |
| **Stage 0** | Bootstrap & Docker | Compiling Go + `vipsgen` container with health probes and CI. |
| **Stage 1** | Image Engine | Validated `vipsgen` pipeline (WebP, AVIF, JPEG, PNG) + RAM benchmarks. |
| **Stage 2** | Storage, API & Deploy (**MVP**) | End-to-end `POST /v1/images` live on Railway writing to R2/S3. |
| **Stage 3** | Production Hardening (V1) | Load/leak verification, graceful shutdown, and fault-injection tests. |
| **Stage 4** | V2 Scale (On Demand) | Redis/Asynq, PostgreSQL `ConfigStore`, Presigned PUT URLs, quotas. |

---

## Stage 0 — Project Bootstrap & Tooling

**Goal:** Reproducible Docker + `libvips` environment from day one.

- Initialize Go module and package skeleton (`cmd/server`, `internal/*`).
- Build multi-stage `Dockerfile` (Debian Bookworm Slim + `libvips` + `vipsgen` + `MALLOC_ARENA_MAX=2` + non-root user).
- Implement `internal/config` loader from env vars (`APP_CONFIG`) with startup schema validation.
- Expose `GET /healthz` and `GET /readyz`.
- Add `.gitignore`, `Makefile`, and minimal CI (`gofmt`, `go vet`, `go test`).

**Exit criteria:** Docker image builds cleanly, boots with `libvips` initialized, and returns `200 OK` on `/healthz` and `/readyz`.

---

## Stage 1 — Core Image Engine

**Goal:** Proven validation and transformation core covering WebP and AVIF with bounded memory.

- Implement magic-byte inspection, **20 MB** guard, and pre-decode dimension probe (`<= 25 MP`).
- Implement `internal/processor/vips` (`ImageProcessor`):
  - `resize` (`cover`, `contain`, `inside`, no upscale by default) and `crop` gravity (`center`, `smart`/attention).
  - Output encoders: `webp`, `avif`, `jpeg`, `png` with configurable quality.
  - EXIF auto-orient, `strip_metadata`, and preset-level `keep_original`.
- Enforce `vips_cache_set_max(0)`, `VIPS_CONCURRENCY`, and `defer img.Close()`.
- Add unit/integration tests with real fixtures and benchmark latency/RAM inside Docker (including AVIF).

**Exit criteria:** All image tests pass inside Docker; RSS memory stays flat across repeated transform loops.

---

## Stage 2 — Storage, HTTP API & First Deploy (MVP)

**Goal:** Working end-to-end service deployed on Railway connected to Cloudflare R2.

- Implement `internal/storage/s3` (`StorageUploader`) with concurrent variant uploads (`Content-Type`, `Cache-Control: immutable`) and best-effort batch rollback on failure.
- Implement Bearer SHA-256 constant-time auth (2-key rotation), per-app in-memory token bucket (`429`), and global concurrency semaphore (`503` + `Retry-After`).
- Implement `POST /v1/images`, strict `asset_id`/`path_prefix` sanitization, and all error responses per [docs/API.md](API.md).
- Add structured JSON logging (`log/slog`) with `process_ms`, `upload_ms`, `total_ms`, and byte metrics.
- Deploy to Railway and verify end-to-end upload → R2 → CDN read.

**Exit criteria:** A client uploads via `POST /v1/images`, receives valid variant metadata, and all generated files load directly from R2/CDN with immutable cache headers.

---

## Stage 3 — V1 Production Hardening

**Goal:** Verify stability under concurrent bursts and edge-case failures inside 512 MB–1 GB RAM.

- Run concurrent burst load tests exceeding `MAX_CONCURRENT_JOBS`; verify clean `503` backpressure and zero OOM kills.
- Run sustained-load soak test verifying zero native `libvips` memory leaks.
- Verify `SIGTERM` graceful shutdown drains in-flight requests cleanly during Railway redeploys.
- Fault-injection tests: corrupt files, spoofed MIME types, `> 25 MP` image bombs, and simulated S3 partial-upload failures (verifying rollback cleanup).

**Exit criteria:** Service passes soak, burst, fault-injection, and zero-downtime redeploy checks.

---

## Stage 4 — V2 Scale (Activated Only by Triggers)

- **Async Queue (Redis + Asynq + signed webhooks):** Triggered by recurring `503`s, batch jobs, or slow AVIF budgets.
- **Multi-Tenant DB (`ConfigStore` on PostgreSQL):** Triggered when external teams/users need self-service app, preset, and API key management.
- **Zero-Credentials (`Presigned PUT URLs`):** Triggered when onboarding untrusted/external buckets.
- **Batch Reprocessing & Monthly Quotas:** Bulk regeneration from originals + Redis-backed usage quotas.
- **Extended Transforms:** LQIP/blur placeholders, watermarks, and allowlisted anti-SSRF URL ingest.

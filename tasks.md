# Tasks

## Stage 0 — Bootstrap & Docker [DONE]
- [x] Go package skeleton (`cmd/server`, `internal/domain`, `internal/config`, `internal/httpapi`, `internal/processor/vips`)
- [x] `internal/config` env loader (`APP_CONFIG`) and validation
- [x] `GET /healthz` and `GET /readyz` handlers
- [x] `Dockerfile`, `Makefile`, `.gitignore`, `.dockerignore`, and CI workflow
- [x] Populate `go.mod` dependencies and generate `go.sum` (`go mod tidy`)
- [x] Verify `docker build`, `go vet`, `go test -race ./...`, and `200 OK` on `/healthz` and `/readyz`

## Stage 1 — Core Image Engine [DONE]
- [x] Magic-byte inspection, 20 MB guard, and `<= 25 MP` dimension probe
- [x] `internal/processor/vips` (`resize`, `crop`, `webp`/`avif`/`jpeg`/`png`, EXIF, `strip_metadata`, `keep_original`)
- [x] Integration tests and memory benchmarks in Docker

## Stage 2 — Storage, API & Deploy (MVP) [DONE]
- [x] `internal/storage/s3` concurrent uploads and batch rollback
- [x] Bearer SHA-256 auth, rate limiter, concurrency semaphore, and `POST /v1/images`
- [x] Structured JSON logging (`log/slog`)
- [x] Railway + R2/MinIO deploy and end-to-end verification
- [x] Local Docker Compose + MinIO dev environment (`compose.yaml`)

## Stage 3 — Production Hardening [DONE]
- [x] Burst, soak, graceful shutdown, and fault-injection tests

---

## V2.0 — Engine & API Polish [DONE]
- [x] **Eliminate duplicate `Probe`:** Pass validated `ImageMeta` into `ImageProcessor.Transform` (or internal helper) so multi-variant requests probe headers once instead of `N+1` times
- [x] **Stream/pipeline variant uploads:** Upload each encoded variant immediately and release its byte slice instead of buffering all variants in memory; avoid duplicating `src` when `keep_original: true`
- [x] **Server deadlines & early rejection:** Configure `http.Server` `WriteTimeout` / `IdleTimeout`, multipart read deadline, and reject `Content-Length > 20 MB` before acquiring the concurrency semaphore
- [x] **Configurable encoder `effort` & `fit: contain`:** Add `effort` to `VariantSpec` (AVIF `0–9`, WebP `0–6`, PNG `1–10`) with defaults and validation; align `fit: contain` letterboxing/padding behavior with spec
- [x] **CORS & Compose profiles:** Add configurable CORS middleware (`ALLOWED_ORIGINS`) and refactor `compose.yaml` with optional `--profile minio` + auto-initialized bucket
- [x] **New V2.0 endpoints:**
  - [x] `GET /v1/presets` — list presets for the authenticated app
  - [x] `POST /v1/images/preview` — transform and return variant metadata/bytes without uploading to S3
  - [x] `DELETE /v1/images/{asset_id}` — delete all variants of an asset within the app's prefix
- [x] **OpenAPI contract & benchmarks:** Publish `openapi.yaml` (OpenAPI 3.1), add V2.0 unit/integration tests, and verify lower RAM/latency vs V1 baseline (`go test -race ./...`, `go vet ./...`, `make dev-up`)

## V2.1 — Dynamic Config (SQLite) & Multi-Bucket Storage [DONE]
- [x] **SQLite `ConfigStore`:** Implement `SQLiteConfigStore` (WAL mode, `/data/img-delivery.db`) selected via `STORAGE_DRIVER=sqlite`, keeping V1 `APP_CONFIG` env mode 100% backward compatible
- [x] **Encryption at rest:** Encrypt/decrypt stored storage credentials with AES-256-GCM using `MASTER_KEY`
- [x] **Multi-provider `UploaderRegistry`:** Resolve per-app `StorageUploader` dynamically with guided S3-compatible profiles (Cloudflare R2, AWS S3, Supabase Storage, Backblaze B2, DigitalOcean Spaces, MinIO/Custom S3) and local filesystem adapter
- [x] **Connection verification:** Implement `TestConnection` (`HeadBucket` + optional dry write/delete check)
- [x] **Admin REST API (`/v1/admin/*`):** Protected by `ADMIN_TOKEN` for CRUD on storage connections, apps, API keys (SHA-256 hash + 2-key rotation), and presets (with YAML import/export)

## V2.2 — Img Studio (Embedded Web App) [DONE]
- [x] **Frontend workspace & embed:** Scaffold `web/` (React + Vite + Tailwind), build in Docker multi-stage, and serve under `/studio` via `go:embed` when `STUDIO_ENABLED=true`
- [x] **First-Run Wizard:** 3-step onboarding (*Connect Bucket → Create Template → Copy API Key*) when no apps/buckets exist
- [x] **Storage Providers & Buckets view:** Provider profile selector, required-fields form, and **Test Connection** action
- [x] **Templates (Presets) view:** Visual variant builder (size, fit, gravity, format, quality, `effort`, `strip_metadata`, `keep_original`) with YAML import/export
- [x] **Transform Playground view:** Drag-and-drop upload, **Preview** vs **Upload** mode, before/after comparison, byte-savings breakdown, copyable URLs, and code snippets (`curl`, `fetch`, TS SDK)
- [x] **Apps & Keys view:** Create/rotate API keys and inspect recent request metrics (`status`, `process_ms`, `upload_ms`, byte savings)

## V2.3 — Distribution, SDK & Online Documentation [DONE]
- [x] **GHCR container publishing:** GitHub Actions workflow for multi-arch (`linux/amd64`, `linux/arm64`) images
- [x] **1-Click Deploy templates:** Add `railway.json` (with volume), `fly.toml`, and `docker-compose.prod.yml`
- [x] **TypeScript SDK (`packages/sdk-ts`):** Zero-dependency `fetch` + `FormData` client typed from `openapi.yaml` (`upload`, `preview`, `listPresets`, `delete`)
- [x] **Online Docs (`docs-site/`):** Starlight (Astro) site with split quickstarts, interactive OpenAPI reference, storage provider guides, and tuning docs

## V2.4 — SaaS Scale *(On Demand)*
- [ ] **PostgreSQL `ConfigStore`:** Multi-replica config store implementation
- [ ] **Presigned PUT URLs:** Zero-credentials upload mode for external tenants
- [ ] **Async Queue:** Redis + Asynq + signed webhooks for batch/heavy workloads
- [ ] **Tenant quotas:** Per-tenant monthly usage tracking and enforcement

# V2 Plan — Product, Studio & Engine Evolution

**Bottom line:** V1 is complete and production-hardened as a stateless image-processing engine (`POST /v1/images` + `libvips` + S3/R2). V2 evolves it into a **dual product**—a **1-click self-hosted template** and a **reusable API service**—delivered in five incremental phases: engine optimizations first, then dynamic config (SQLite), an embedded React web app (**Img Studio**), plug-and-play distribution/docs, and optional multi-tenant SaaS scale.

---

## 1. Current State (V1 Baseline)

All four V1 stages (0–3) in [tasks.md](../tasks.md) are complete.

### What Works Today
- **Core engine:** Go 1.24 + `libvips` (`vipsgen`) handling JPEG, PNG, WebP, AVIF, and static GIF with strict bounds (20 MB upload, 25 MP pixels, `vips_cache_set_max(0)`, `MALLOC_ARENA_MAX=2`).
- **API & safety:** `POST /v1/images` supporting static presets, dynamic `variants` JSON, single-variant shortcuts, and `keep_original`; SHA-256 constant-time Bearer auth, per-app rate limiting, global concurrency semaphore, atomic S3/R2 rollback, and graceful shutdown.
- **Local stack:** `compose.yaml` running the Go service + MinIO (`make dev-up`).
- **Clean boundaries:** `ImageProcessor`, `StorageUploader`, and `ConfigStore` sit behind interfaces in `internal/domain`, enabling V2 adapters without rewriting the core pipeline.

### Concrete V1 Bottlenecks & Gaps to Fix
1. **Redundant header probing:** `pipeline.Service.Process` calls `Probe`, and `vips.Processor.Transform` calls `Probe` again per variant (8 variants = 9 header decodes).
2. **Avoidable RAM peak:** All encoded variants plus a full copy of `src` (when `keep_original: true`) are held in memory simultaneously before any S3 upload starts.
3. **Slow-client semaphore hold:** The concurrency slot is acquired before reading the multipart body, while `http.Server` lacks read/write body deadlines and early `Content-Length` rejection.
4. **Untuned & non-configurable encoder `effort`:** `HeifsaveBuffer` (AVIF), `WebpsaveBuffer`, and `PngsaveBuffer` do not expose an `effort` parameter (CPU vs. compression ratio trade-off) to users, forcing slow defaults on 1–2 vCPU containers with zero flexibility.
5. **`fit: contain` vs `inside` ambiguity:** Both currently map to the same resize behavior without padding/letterboxing.
6. **Integration friction:** No CORS middleware (blocks browser clients), no preset discovery endpoint (`GET /v1/presets`), no dry-run preview mode, and `compose.yaml` couples local runs to MinIO while requiring manual bucket creation.

---

## 2. Target V2 Architecture & Key Decisions

```mermaid
flowchart TB
    subgraph Container["Single Docker Container (img-delivery-service)"]
        Studio["Img Studio SPA (React + Vite + Tailwind via go:embed)"]
        API["Go HTTP API (/v1/images, /v1/presets, /v1/admin)"]
        Pipe["Core Pipeline (internal/pipeline + libvips)"]
        Store["ConfigStore Adapter"]
        Studio -->|"REST + Bearer / Admin Token"| API
        API --> Pipe
        API --> Store
    end

    Vol["Docker Volume: /data/app.db (SQLite)"]
    PG["PostgreSQL (Optional V2.4 SaaS)"]
    R2["S3 / Cloudflare R2 / MinIO (Multi-Bucket)"]

    Store -.->|"Local / Self-Host"| Vol
    Store -.->|"Multi-Replica SaaS"| PG
    Pipe -->|"Streaming PutObject / DeleteObjects"| R2
```

### Persistence Strategy (Docker-First, Zero Extra Containers by Default)

| Mode | Backing Store | How It Runs in Docker | Best For |
| :--- | :--- | :--- | :--- |
| **Stateless (V1)** | `APP_CONFIG` env var | No volume, no DB. | Pure immutable infra / GitOps. |
| **Dynamic Local & Template (V2.1)** | **SQLite** (WAL mode) | **No extra DB container.** A single file persisted on a Docker volume (`/data/img-delivery.db`). | Local usage, Img Studio, 1-click Railway/Docker self-hosting. |
| **Multi-Replica SaaS (V2.4)** | **PostgreSQL** | Managed DB (Railway/Neon/RDS) or Postgres container. | Horizontal scaling (`replicas > 1`) and external tenants. |

- **Secret safety in DB:** Bucket credentials (`S3_ACCESS_KEY_ID` / `S3_SECRET_ACCESS_KEY`) stored dynamically in SQLite/Postgres are encrypted at rest with **AES-256-GCM** using a single `MASTER_KEY` environment variable.
- **Zero-migration core:** Both `SQLiteConfigStore` and `PostgresConfigStore` implement the existing `domain.ConfigStore` interface plus a `ConfigAdminStore` write interface.

### Web App Decision (**Img Studio**)
- **Stack:** React + Vite + Tailwind CSS built into static assets and embedded inside the Go binary using `go:embed` (served under `/studio` when `STUDIO_ENABLED=true`).
- **Benefit:** Zero extra containers to deploy, zero CORS headaches in production, and full local HMR during frontend development.

---

## 3. Detailed Phased Roadmap

Each phase produces a shippable, independently verifiable milestone.

| Phase | Name | Core Output | Primary Value Unlocked |
| :--- | :--- | :--- | :--- |
| **V2.0** | Engine & API Polish | Faster/leaner V1 engine + `preview`, `presets`, `delete`, CORS, OpenAPI 3.1. | Lower RAM/latency; API is ready for browsers, Studio, and SDKs. |
| **V2.1** | Dynamic Config & Multi-Bucket | SQLite persistence (Docker volume) + encrypted multi-bucket support + `/v1/admin/*`. | Change buckets, presets, and keys live without editing YAML or restarting. |
| **V2.2** | Img Studio (Embedded Web App) | Visual console in `/studio` (Buckets, Preset Builder, Playground, Keys, Setup Wizard). | Use and test the service visually—no `curl` or manual YAML required. |
| **V2.3** | Distribution, SDK & Online Docs | Prebuilt GHCR image, 1-click Railway/Docker templates, TypeScript SDK, online docs site. | Anyone can integrate the API or deploy their own instance in under 5 minutes. |
| **V2.4** | SaaS Scale *(On Demand)* | PostgreSQL `ConfigStore`, Presigned PUT URLs, Redis/Asynq async jobs, tenant quotas. | Multi-replica horizontal scale and untrusted external customer onboarding. |

---

### Phase V2.0 — Engine & API Polish

**Goal:** Fix V1 performance/safety gaps and expose the API primitives needed by the Studio and external clients.

- **What we build:**
  - Eliminate duplicate `Probe` calls inside `Transform` (pass validated `ImageMeta`).
  - Stream/pipeline uploads: upload each variant as soon as it encodes and drop its byte slice immediately; remove `src` copy on `keep_original`.
  - Add server `WriteTimeout`/`IdleTimeout`, multipart read deadline, and fast `Content-Length > 20 MB` rejection before acquiring a semaphore slot.
  - Expose user-configurable encoder **`effort`** per variant (presets, dynamic API params, and Studio) with sensible defaults and safety bounds (e.g., AVIF `0–9`, WebP `0–6`, PNG `1–10`) so users choose speed vs. file size per template; align `fit: contain` behavior with the specification.
  - Add configurable CORS middleware (`ALLOWED_ORIGINS`) and refactor `compose.yaml` to use **optional Docker Compose profiles** (`--profile minio` with auto-initialized bucket for offline dev, or standalone service connected directly to the user's own cloud provider).
  - Add new endpoints:
    - `GET /v1/presets` — list presets for the authenticated app.
    - `POST /v1/images/preview` — transform and return variant metadata/bytes without uploading to S3.
    - `DELETE /v1/images/{asset_id}` — delete all variants of an asset inside the app's prefix.
  - Publish `openapi.yaml` (OpenAPI 3.1) as the canonical API contract.
- **Value delivered:** Lower peak RAM, faster AVIF responses, safer backpressure against slow clients, and a complete API ready for UI/SDK consumers.
- **Exit criteria:** Benchmarks show lower RAM/latency vs V1 baseline; `go test -race ./...` passes; `make dev-up` works end-to-end with zero manual MinIO steps.

---

### Phase V2.1 — Dynamic Config (SQLite) & Multi-Bucket Storage

**Goal:** Replace static env-only YAML with live runtime management while keeping V1 env mode 100% backward compatible.

- **What we build:**
  - `SQLiteConfigStore` backed by a mounted Docker volume (`/data/img-delivery.db`), selected automatically when `STORAGE_DRIVER=sqlite` (defaulting to env mode when only `APP_CONFIG` is set).
  - Multi-provider `UploaderRegistry` that resolves per-app storage backends dynamically (instead of one global `S3_*` config), with credentials encrypted at rest using AES-256-GCM (`MASTER_KEY`).
  - First-class **provider profiles** out of the box:
    - **S3-compatible (unified AWS SDK v2 driver with guided templates):** Cloudflare R2, AWS S3, Supabase Storage (S3), Backblaze B2, DigitalOcean Spaces, and MinIO / Custom S3.
    - **Pluggable non-S3 adapters (`StorageUploader` interface):** Local filesystem adapter (for zero-dependency local testing) and future GCS / Azure Blob adapters without touching the core pipeline.
  - Bucket connectivity check (`TestConnection`: `HeadBucket` + optional dry write/delete check).
  - Admin REST API under `/v1/admin/*` protected by `ADMIN_TOKEN`:
    - CRUD for **Storage Connections** (buckets/endpoints).
    - CRUD for **Apps** and **API Keys** (generate plaintext once, store SHA-256 hash, support 2-key rotation).
    - CRUD for **Presets** (transformation templates) + YAML import/export.
- **Value delivered:** You can add buckets, create/tweak transformation templates, and issue API keys live—without redeploying or hand-editing YAML.
- **Exit criteria:** Container restarts preserve all buckets/presets/keys on the Docker volume; credentials are never stored in plaintext or logged; V1 `APP_CONFIG` mode still passes all existing tests.

---

### Phase V2.2 — Img Studio (Embedded Web App)

**Goal:** Deliver an intuitive local-first web interface for daily usage, visual testing, and onboarding.

- **What we build:**
  - `web/` workspace (React + Vite + Tailwind) compiled in the Docker build stage and embedded into the Go binary via `go:embed` at `/studio`.
  - **5 focused views:**
    1. **First-Run Wizard:** Triggered when no apps/buckets exist—3 steps: *Connect Bucket → Create Template → Copy API Key*.
    2. **Storage Providers & Buckets:** Pick a provider profile (Cloudflare R2, AWS S3, Supabase Storage, Backblaze B2, DigitalOcean Spaces, MinIO/Custom S3, or Local Disk), fill only the required fields, and click **Test Connection**.
    3. **Templates (Presets):** Visual builder for variants (size, fit, gravity, WebP/AVIF/JPEG/PNG, quality, **effort**, metadata strip, `keep_original`) with live YAML export/import.
    4. **Transform Playground:** Drag-and-drop image upload, **Preview** (no S3 write) or **Upload** mode, before/after comparison, byte-savings breakdown, copyable URLs, and auto-generated code snippets (`curl`, `fetch`, TS SDK).
    5. **Apps & Keys:** Create/rotate API keys and inspect recent request metrics (status, `process_ms`, `upload_ms`, byte savings).
- **Value delivered:** Immediate usability for both testing and real asset workflows without writing scripts, running inside the same single container.
- **Exit criteria:** Full local workflow (connect MinIO/R2 → create preset → transform image → copy public URL) succeeds purely from the browser on `http://localhost:8080/studio`.

---

### Phase V2.3 — Easy Distribution, SDK & Online Documentation

**Goal:** Make adopting the API or self-hosting the service effortless (< 5 minutes to first transformed image).

- **What we build:**
  - **Prebuilt container publishing:** GitHub Actions workflow publishing multi-arch (`linux/amd64`, `linux/arm64`) images to GHCR (`ghcr.io/<owner>/img-delivery-service`).
  - **1-Click Deploy templates:** `railway.json` (with Railway volume + deploy button), `fly.toml`, and a production-ready `docker-compose.prod.yml`.
  - **Minimal TypeScript SDK (`packages/sdk-ts`):** Zero-dependency wrapper over `fetch` + `FormData` typed directly from `openapi.yaml` (`upload`, `preview`, `listPresets`, `delete`).
  - **Online Docs Site (`docs-site/`):** Starlight (Astro) deployed to Cloudflare Pages with:
    - Split quickstarts (*Use as API* vs *Self-host in 1 click*).
    - Interactive API Reference generated from `openapi.yaml`.
    - Step-by-step storage guides (Cloudflare R2, AWS S3, MinIO) and memory/format tuning guides.
- **Value delivered:** Turns an internal tool into a polished open-source template and developer-ready API product.
- **Exit criteria:** A fresh user can deploy from GHCR or Railway template, open `/studio`, and process an image via the TS SDK or `curl` following only the online docs.

---

### Phase V2.4 — SaaS Scale *(Activated Only by Real Demand)*

**Goal:** Support multi-replica hosting and untrusted third-party customers without core rewrites.

- **What we build (only when triggers hit):**
  - **PostgreSQL `ConfigStore`:** Replaces SQLite when running `> 1` container replica.
  - **Presigned PUT URLs:** Zero-credentials mode where external clients grant temporary upload URLs instead of sharing bucket secrets.
  - **Async Queue (Redis + Asynq + signed webhooks):** Activated if recurring `503`s or large batch jobs appear.
  - **Per-tenant monthly quotas & usage metrics:** Enables offering a hosted/metered SaaS tier.
- **Value delivered:** Clean upgrade path from personal/team template to multi-tenant SaaS without paying for unused infrastructure upfront.
- **Exit criteria:** Horizontal scaling (`2+` replicas) passes concurrent load tests with shared state and zero duplicate processing.

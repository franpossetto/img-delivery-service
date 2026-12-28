# img-delivery-service

**TL;DR:** A centralized, stateless, multi-app image processing microservice built with Go and `libvips` (`vipsgen`). It receives uploaded images, generates configured variants (`WebP`, `AVIF`, `JPEG`, `PNG`), and writes them directly to S3-compatible storage (Cloudflare R2 / AWS S3). Public image delivery happens directly from R2/S3 + CDN, keeping read traffic on this service at zero.

---

## Why It Exists

- **Centralization:** Eliminates duplicate image pipelines across multiple applications.
- **Cost efficiency:** Replaces per-transformation SaaS pricing (Cloudinary, ImageKit) with a single ~\$5–\$10/month Railway container and \$0 egress on Cloudflare R2.
- **Modern formats:** Standardizes WebP and AVIF generation with strict memory bounds.
- **Zero read load:** Never serves end-user browser traffic or stores files persistently.

---

## High-Level Flow

```mermaid
flowchart LR
    App["Client App"] -->|"1. POST /v1/images"| Svc["img-delivery-service (Go + libvips)"]
    Svc -->|"2. Upload variants"| R2["Cloudflare R2 / AWS S3"]
    User["End User"] -->|"3. Read directly ($0 egress)"| CDN["CDN"] --> R2
```

1. Each application defines transformation presets (dimensions, crop, quality, output formats).
2. A client app uploads an image to `POST /v1/images` with its API Key and preset name.
3. The service validates the image, generates all configured variants via `libvips`, and uploads them directly to the app's S3/R2 prefix.
4. The API returns variant keys, dimensions, sizes, and optional public URLs.

---

## Scope

| Phase | Included |
| :--- | :--- |
| **V1 (MVP)** | Authenticated private HTTP API, bounded synchronous processing (Go concurrency semaphore, no Redis/DB), declarative app/preset config via env vars, resize/crop/WebP/AVIF/JPEG/PNG/EXIF-strip, direct S3/R2 upload with atomic rollback, Docker + Railway deployment. |
| **V2 (Scale — On Demand)** | Asynchronous queue (Redis + Asynq) + signed webhooks, DB-backed `ConfigStore` (PostgreSQL) for self-service multi-tenancy, Presigned PUT URLs (zero-credentials mode), batch reprocessing, monthly Redis quotas. |
| **Out of Scope** | On-the-fly URL image proxy, built-in CDN, persistent local storage, admin UI/dashboard, video/audio/PDF processing. |

---

## Tech Stack

| Layer | V1 (MVP) | V2 (Scale) |
| :--- | :--- | :--- |
| Language | Go 1.24+ (`net/http` stdlib) | Go 1.24+ |
| Image Engine | `libvips` via `vipsgen` | `libvips` via `vipsgen` |
| Target Storage | Cloudflare R2 / AWS S3 (`aws-sdk-go-v2`) | Cloudflare R2 / AWS S3 / Presigned PUT |
| Concurrency / Queue | Native Go semaphore | Redis + Asynq |
| Config Store | Env vars (YAML/JSON) | PostgreSQL |
| Packaging / Hosting | Docker (Debian Slim) + Railway | Docker + Railway |

---

## Local Development & Testing

Run the full test suite inside Docker (Go + `libvips`):

```sh
make docker-test
```

Start the local stack (`img-delivery-service` on `:8080` + MinIO on `:9000` / console `:9001`) using [compose.yaml](compose.yaml):

```sh
make dev-up
```

Verify readiness and upload an image using the local-dev-only API key (`local-dev-key-app-a` for `app-a`, preset `default`):

```sh
# 1. Health & readiness probes
curl -i http://localhost:8080/healthz
curl -i http://localhost:8080/readyz

# 2. Upload and process an image (WebP + AVIF)
curl -X POST http://localhost:8080/v1/images \
  -H "Authorization: Bearer local-dev-key-app-a" \
  -F "preset=default" \
  -F "file=@/path/to/image.jpg"

# 3. Fetch any returned variant URL directly from MinIO
curl -I http://localhost:9000/media-assets/<returned-key>
```

Stop the stack and remove local MinIO volumes:

```sh
make dev-down
```

---

## Documentation

- [Requirements](docs/REQUIREMENTS.md) — Functional (`FR-*`) and non-functional (`NFR-*`) requirements.
- [Architecture](docs/ARCHITECTURE.md) — Schemas, components, execution flows, memory controls, and ADRs.
- [API](docs/API.md) — Endpoints, contracts, S3/R2 key format, and error catalog.
- [Security](docs/SECURITY.md) — Secret boundaries, auth, least-privilege storage, input defenses, and rate limits.
- [Infrastructure](docs/INFRASTRUCTURE.md) — Docker build, Railway sizing, env vars, costs, and scaling triggers.
- [Roadmap](docs/ROADMAP.md) — Delivery stages and exit criteria.
- [Agent Guidelines](AGENTS.md) — Coding standards, invariants, and verification rules.

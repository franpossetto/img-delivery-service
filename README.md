# img-delivery-service

Stateless Go + `libvips` image processing microservice. Resize and convert images (`WebP`, `AVIF`, `JPEG`, `PNG`) with bounded memory (512 MB–1 GB RAM), zero databases, flat environment variables (identical in local `.env` and Railway / Fly.io), and reusable presets in [presets.json](presets.json).

---

## Modes

| Variable | Options | Purpose |
| :--- | :--- | :--- |
| `AUTH_MODE` | `none` *(default)* \| `frontend` \| `backend` | `none` (local/private); `frontend` (browser CORS + HS256 JWT); `backend` (server-to-server static Bearer API key). |
| `OUTPUT_MODE` | `response` *(default)* \| `storage` | `response` returns images directly in HTTP; `storage` uploads to S3/R2/MinIO and returns URLs. |

---

## Local Setup & Usage

**1. Start** (zero config — runs with `AUTH_MODE=none`, `OUTPUT_MODE=response`, and [presets.json](presets.json)):

```sh
docker compose up -d --build
```

**2. Process an image** (`multipart/form-data` body):

```sh
# Single WebP file back directly
curl -X POST http://localhost:8080/v1/images \
  -H "Accept: image/*" \
  -F "format=webp" -F "width=800" -F "quality=80" \
  -F "file=@photo.jpg" --output out.webp

# Or use a preset from presets.json (returns JSON with base64 thumb + large)
curl -X POST http://localhost:8080/v1/images \
  -F "preset=default" -F "file=@photo.jpg"
```

**3. Optional — Test `storage` mode locally with MinIO (zero config edits):**

```sh
make dev-up-minio
```

**Commands:** `make dev-up` | `make dev-up-minio` | `make dev-down` | `make docker-test` | [API scripts](scripts/README.md) (`scripts/*.sh`)

---

## Production Setup & Deploy (Railway / Fly.io)

Use the **exact same variables** in local `.env` (copy [.env.sample](.env.sample)) and in your Railway / Fly.io Variables panel. Define reusable image sizes/formats in [presets.json](presets.json) (baked into the Docker image automatically).

### Environment Variables

| Variable | Required? | Default | Purpose |
| :--- | :--- | :--- | :--- |
| `AUTH_MODE` | No | `none` | `none`, `frontend`, or `backend` |
| `AUTH_ALLOWED_ORIGINS` | If `AUTH_MODE=frontend` | — | Comma-separated origins (e.g. `https://your-app.com`) |
| `AUTH_SIGNING_SECRET` | If `AUTH_MODE=frontend` | — | Supabase JWT Secret or `openssl rand -hex 32` |
| `AUTH_REQUIRE_SIGNED_TOKEN` | No | `true` in `frontend` | Set `false` only for unsigned CORS-only mode |
| `AUTH_JWT_ISSUER` | No | — | Optional exact JWT `iss` (e.g. `https://<ref>.supabase.co/auth/v1`) |
| `AUTH_API_KEY` | If `AUTH_MODE=backend` | — | Static Bearer API key(s), comma-separated (`openssl rand -hex 32`) |
| `RATE_LIMIT_RPM` / `RATE_LIMIT_BURST` | No | `60` / `15` | Per-user/IP rate limit (`0` disables) |
| `OUTPUT_MODE` | No | `response` | `response` or `storage` |
| `STORAGE_BUCKET` | If `OUTPUT_MODE=storage` | — | Target R2 / S3 / MinIO bucket name |
| `STORAGE_ENDPOINT` | For R2 / MinIO | — | R2/MinIO URL (leave empty for AWS S3) |
| `STORAGE_REGION` | No | `auto` | `auto` for R2, or AWS region (e.g. `us-east-1`) |
| `STORAGE_ACCESS_KEY_ID` | If `OUTPUT_MODE=storage` | — | R2 / S3 / MinIO access key |
| `STORAGE_SECRET_ACCESS_KEY` | If `OUTPUT_MODE=storage` | — | R2 / S3 / MinIO secret key |
| `STORAGE_PREFIX` | No | `""` | Fixed server-owned key prefix (e.g. `uploads`) |
| `STORAGE_PUBLIC_URL` | No | — | Optional public CDN base URL (e.g. `https://cdn.your-app.com`) |
| `ALLOW_DYNAMIC_VARIANTS` | No | `true` | Set `false` in production to allow presets from [presets.json](presets.json) only |
| `PORT` / `LOG_LEVEL` | No | `8080` / `info` | HTTP port and log level (`debug`, `info`, `warn`, `error`) |
| `VIPS_CONCURRENCY` / `MAX_CONCURRENT_JOBS` | No | `2` / `3` | Memory/CPU caps (defaults fit 512 MB RAM) |

### Example: Railway + Supabase + Cloudflare R2

```env
AUTH_MODE=frontend
AUTH_ALLOWED_ORIGINS=https://your-app.com
AUTH_SIGNING_SECRET=<your-supabase-jwt-secret>
AUTH_JWT_ISSUER=https://<project-ref>.supabase.co/auth/v1

OUTPUT_MODE=storage
STORAGE_BUCKET=your-bucket
STORAGE_PREFIX=uploads
STORAGE_PUBLIC_URL=https://cdn.your-app.com
STORAGE_ENDPOINT=https://<account-id>.r2.cloudflarestorage.com
STORAGE_ACCESS_KEY_ID=<r2-access-key>
STORAGE_SECRET_ACCESS_KEY=<r2-secret-key>

ALLOW_DYNAMIC_VARIANTS=false
```

### Deploy & Smoke Test

```sh
curl -f https://img.your-app.com/healthz
curl -f https://img.your-app.com/readyz
```

---

## Docs

[Testing Guide](docs/TESTING.md) · [API](docs/API.md) · [Security (CORS vs JWT)](docs/SECURITY.md) · [Architecture](docs/ARCHITECTURE.md) · [Infrastructure](docs/INFRASTRUCTURE.md) · [OpenAPI](openapi.yaml)

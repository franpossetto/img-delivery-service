# Infrastructure & Deployment

**Bottom Line:** `img-delivery-service` packages as a minimal Debian Slim Docker image (`~100 MB` runtime footprint) with zero databases, flat environment variables, and [presets.json](../presets.json) baked into `/app/presets.json`. Deploy on Railway, Fly.io, or any container host with 512 MB–1 GB RAM.

---

## 1. Docker Build

[Dockerfile](../Dockerfile) uses a two-stage build:
1. **`builder` (`golang:1.24-trixie`):** Installs `libvips-dev`, `libheif-plugin-aomenc`, `libheif-plugin-dav1d`, and compiles `/out/server` with `CGO_ENABLED=1`.
2. **`runtime` (`debian:trixie-slim`):** Installs only runtime shared libraries (`libvips42` + HEIF/AVIF codecs + `ca-certificates`), runs as non-root `appuser` (`uid 10001`), and exposes port `8080`.

```sh
docker build -t img-delivery-service .
```

---

## 2. Local Development (`compose.yaml`)

- **Standalone (`OUTPUT_MODE=response`, zero config):**
  ```sh
  make dev-up
  ```
- **With local S3-compatible MinIO (`OUTPUT_MODE=storage`):**
  ```sh
  make dev-up-minio
  ```
- **Custom local settings:** copy [.env.sample](../.env.sample) to `.env` and uncomment only the variables you want to override. Both `docker compose up` and `go run ./cmd/server` read `.env` automatically (without overwriting OS environment variables).
- **Teardown:**
  ```sh
  make dev-down
  ```

---

## 3. Production Deployment (Railway / Fly.io)

1. Connect your repository (Railway uses [railway.json](../railway.json), Fly.io uses [fly.toml](../fly.toml)).
2. Set only the environment variables your mode needs (identical to [.env.sample](../.env.sample)):
   - **Auth (`AUTH_MODE=frontend`):** `AUTH_ALLOWED_ORIGINS`, `AUTH_SIGNING_SECRET`, optional `AUTH_JWT_ISSUER`, `RATE_LIMIT_RPM`, `RATE_LIMIT_BURST`.
   - **Auth (`AUTH_MODE=backend`):** `AUTH_API_KEY`, optional `RATE_LIMIT_RPM`, `RATE_LIMIT_BURST`.
   - **Storage (`OUTPUT_MODE=storage`):** `STORAGE_BUCKET`, `STORAGE_ACCESS_KEY_ID`, `STORAGE_SECRET_ACCESS_KEY`, optional `STORAGE_ENDPOINT`, `STORAGE_REGION`, `STORAGE_PREFIX`, `STORAGE_PUBLIC_URL`.
   - **Presets:** edit [presets.json](../presets.json) in Git (baked into the image); optionally set `ALLOW_DYNAMIC_VARIANTS=false`.
   - **Runtime tuning (optional):** `PORT`, `LOG_LEVEL`, `VIPS_CONCURRENCY`, `MAX_CONCURRENT_JOBS`, `MAX_QUEUE_WAIT`.
3. Configure health checks on `GET /healthz` (liveness) and `GET /readyz` (readiness).

---

## 4. Container Sizing Guide

| Container RAM | `VIPS_CONCURRENCY` | `MAX_CONCURRENT_JOBS` | `MALLOC_ARENA_MAX` |
| :--- | :--- | :--- | :--- |
| **512 MB** | `2` | `2`–`3` | `2` |
| **1 GB** | `2` | `4`–`5` | `2` |
| **2 GB+** | `2`–`4` | `8` | `2` |

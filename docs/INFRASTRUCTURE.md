# Infrastructure, Deployment & Costs

**Bottom line:** V1 runs as a single stateless Docker container (Debian Bookworm Slim + `libvips`) on Railway at **~\$5–\$10/month**, writing directly to external Cloudflare R2 / AWS S3 (**\$0 read egress**). Redis and PostgreSQL remain excluded until objective scaling thresholds are crossed.

---

## 1. Deployment Topology (V1)

```mermaid
flowchart LR
    Apps["Client Apps"] -->|"Private Network or HTTPS"| Rail["Railway: 1x Go + libvips Container"]
    Rail -->|"PutObject / DeleteObjects"| R2["Cloudflare R2 / AWS S3"]
    Users["End Users"] -->|"Direct reads ($0 egress)"| CDN["Cloudflare CDN"] --> R2
```

- **1 Railway service**, zero databases, zero caches in V1.
- **Zero read bandwidth** through Railway; all public reads hit R2/S3 + CDN directly.

---

## 2. Docker Specification (Multi-Stage)

Uses **Debian Bookworm Slim (glibc)** instead of Alpine (musl) because `libvips` with CGO and AVIF encoders (`libheif`/`libaom`) have superior stability, performance, and memory predictability on glibc.

- **Stage 1 (`builder`):** `golang:1.24-bookworm`, `libvips-dev`, `pkg-config`, `gcc` (`CGO_ENABLED=1`) compiling the binary with `vipsgen`.
- **Stage 2 (`runtime`):** `debian:bookworm-slim`, `libvips` runtime libraries, `ca-certificates`, non-root user (`appuser`), apt cache stripped.
- **Heap fragmentation control:** Set `MALLOC_ARENA_MAX=2` in container env to prevent glibc per-thread memory bloat under `libvips`.

---

## 3. Railway Runtime Configuration

### Initial Sizing (V1)
- **RAM:** 512 MB – 1 GB (safe headroom for 2–3 concurrent `libvips` jobs).
- **CPU:** 1 – 2 vCPU (AVIF encoding speed scales directly with vCPU).
- **Replicas:** 1 (horizontally scalable at any time because the service is stateless).

### Operations & Networking
- **Healthcheck path:** `GET /readyz`.
- **Graceful shutdown:** Catch `SIGTERM`, stop accepting new connections, drain active jobs before timeout, then invoke `vips.Shutdown()`.
- **Networking:** Use Railway Private Networking (`*.railway.internal`, free) for co-located apps; enable Railway HTTPS domain only when external clients require access.

### Environment Variables

| Variable | Purpose | Default / Example |
| :--- | :--- | :--- |
| `PORT` | HTTP listen port (Railway-injected) | `8080` |
| `APP_CONFIG` | YAML/JSON (or base64) app & preset config | *(Railway secret)* |
| `S3_ENDPOINT` | S3/R2 endpoint URL | `https://<account>.r2.cloudflarestorage.com` |
| `S3_REGION` | Storage region (`auto` for R2) | `auto` |
| `S3_BUCKET` | Default target bucket | `media-assets` |
| `S3_ACCESS_KEY_ID` | Least-privilege S3/R2 key ID | *(Railway secret)* |
| `S3_SECRET_ACCESS_KEY` | Least-privilege S3/R2 secret | *(Railway secret)* |
| `MAX_CONCURRENT_JOBS` | Global semaphore slot count | `3` |
| `MAX_QUEUE_WAIT` | Max semaphore wait before `503` | `5s` |
| `VIPS_CONCURRENCY` | Internal `libvips` worker threads | `2` |
| `MALLOC_ARENA_MAX` | glibc arena cap for memory stability | `2` |
| `LOG_LEVEL` | JSON log level (`debug`, `info`, `warn`, `error`) | `info` |

---

## 4. Cost Estimate

### V1 (MVP)

| Component | Tier / Usage Assumption | Est. Monthly Cost |
| :--- | :--- | :--- |
| **Railway** (1 Go container) | Hobby plan (512 MB–1 GB RAM, upload-only bursts) | **\$5 – \$10** |
| **Cloudflare R2** (Storage + Ops) | Free tier: 10 GB storage, 1M Class A (PUT), 10M Class B | **\$0** *(then \$0.015/GB)* |
| **Cloudflare R2 + CDN** (Egress) | Unlimited public reads | **\$0** |
| **Total V1** | | **~\$5 – \$10 / month** |

### V2 (Optional — Triggered by Scale)

| Component | When Added | Extra Monthly Cost |
| :--- | :--- | :--- |
| **Redis** (Railway / Upstash) | Async queue (Asynq) or distributed quotas | +\$3 – \$10 |
| **PostgreSQL** (Railway) | Self-service multi-tenant `ConfigStore` | +\$5 – \$10 |

---

## 5. Objective Scaling Triggers

| Observed Metric / Need | Action |
| :--- | :--- |
| Sustained RAM `> 75%` under normal traffic | Lower `MAX_CONCURRENT_JOBS` to `2` or raise container RAM to `1–2 GB`. |
| Recurring `503` saturation, batch jobs, or AVIF timeouts | Introduce **V2 Async** (Redis + Asynq + webhooks). |
| External clients need self-service apps/presets/keys | Swap `ConfigStore` to **PostgreSQL** + enable **Presigned PUT URLs**. |

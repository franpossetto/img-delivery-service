---
title: Self-Host in 1 Click
description: Deploy img-delivery-service with SQLite dynamic config and embedded Img Studio.
---

**Bottom line:** Run the multi-arch GHCR image (`linux/amd64`, `linux/arm64`) with a persistent `/data` volume, `STORAGE_DRIVER=sqlite`, `MASTER_KEY`, and `ADMIN_TOKEN`, then open `/studio`.

## Required Environment Variables

| Variable | Example | Purpose |
| :--- | :--- | :--- |
| `STORAGE_DRIVER` | `sqlite` | Enables dynamic projects, encrypted credentials, and Img Studio. |
| `SQLITE_PATH` | `/data/img-delivery.db` | SQLite database file inside the persistent volume. |
| `MASTER_KEY` | 32-byte random hex/base64 | AES-256-GCM key used to encrypt storage credentials at rest. |
| `ADMIN_TOKEN` | strong random token | Bearer token for `/v1/admin/*` and `/studio` login. |
| `STUDIO_ENABLED` | `true` | Serves the embedded Img Studio web app under `/studio`. |

Generate `MASTER_KEY` and `ADMIN_TOKEN` locally:

```bash
openssl rand -hex 32   # MASTER_KEY
openssl rand -base64 32 # ADMIN_TOKEN
```

## Option A: Docker Compose (`docker-compose.prod.yml`)

```bash
export MASTER_KEY="$(openssl rand -hex 32)"
export ADMIN_TOKEN="$(openssl rand -base64 32)"
docker compose -f docker-compose.prod.yml up -d
```

Open `http://localhost:8080/studio` and sign in with `ADMIN_TOKEN`.

## Option B: Railway (`railway.json`)

1. Create a new Railway service from this repository (uses `railway.json` + `Dockerfile`).
2. Attach a persistent volume mounted at `/data`.
3. Set `STORAGE_DRIVER=sqlite`, `SQLITE_PATH=/data/img-delivery.db`, `STUDIO_ENABLED=true`, `MASTER_KEY`, and `ADMIN_TOKEN`.
4. Open `https://<your-app>.up.railway.app/studio`.

## Option C: Fly.io (`fly.toml`)

```bash
fly launch --no-deploy
fly volumes create img_delivery_data --size 1 --region iad
fly secrets set MASTER_KEY="$(openssl rand -hex 32)" ADMIN_TOKEN="$(openssl rand -base64 32)"
fly deploy
```

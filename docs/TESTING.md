# Quick Testing & Deployment Guide

**Bottom Line:** Test locally in **30 seconds** with `docker compose up --build` (no S3 or auth needed). Switch to storage or production using the exact same flat environment variables in `.env` or Railway / Fly.io; edit reusable presets in [presets.json](../presets.json).

---

## 1. Local Testing — Mode 1: Return Images Directly (`OUTPUT_MODE=response`)

No S3 credentials. No database. No tokens. No `.env` required.

### Step 1: Start GoService
```sh
docker compose up --build
```

### Step 2: Check it is alive
```sh
curl http://localhost:8080/healthz
# Expected: {"status":"ok"}

curl http://localhost:8080/readyz
# Expected: {"status":"ready"}
```

### Step 3: Process an image

**Option A — Get a single WebP file back directly:**
```sh
curl -X POST http://localhost:8080/v1/images \
  -H "Accept: image/*" \
  -F "format=webp" \
  -F "width=800" \
  -F "quality=80" \
  -F "file=@/path/to/photo.jpg" \
  --output result.webp
```
Open `result.webp` — it is your resized WebP image.

**Option B — Use the `default` preset from [presets.json](../presets.json) (returns JSON with `thumb` + `large` in base64):**
```sh
curl -X POST http://localhost:8080/v1/images \
  -F "preset=default" \
  -F "file=@/path/to/photo.jpg"
```

---

## 2. Local Testing — Mode 2: Auto-Upload to Storage (`OUTPUT_MODE=storage` + MinIO)

### Step 1: Start GoService + local MinIO (pre-wired via `Makefile`)
```sh
make dev-up-minio
```

### Step 2: Upload and verify
```sh
curl -X POST http://localhost:8080/v1/images \
  -F "preset=default" \
  -F "file=@/path/to/photo.jpg"
```
You get back JSON with `asset_id` and `variants[].url` (e.g., `http://localhost:9000/media-assets/uploads/<asset_id>/thumb.webp`). Open the URL in your browser or inspect MinIO Console at `http://localhost:9001` (`minioadmin` / `minioadmin`).

### Stop everything
```sh
make dev-down
```

---

## 3. Local Testing — Mode 3: `frontend` Auth (CORS + Signed JWT)

### Step 1: Start with `AUTH_MODE=frontend`
```sh
AUTH_MODE=frontend \
AUTH_ALLOWED_ORIGINS="http://localhost:5173" \
AUTH_SIGNING_SECRET="dev-secret-change-me-in-production-32ch" \
docker compose up --build
```
*(Or copy [.env.sample](../.env.sample) to `.env`, uncomment those 3 lines, and run `docker compose up --build`.)*

### Step 2: Verify blocked vs. allowed
```sh
# 1. Without token -> 401 UNAUTHORIZED
curl -i -X POST http://localhost:8080/v1/images \
  -F "preset=default" \
  -F "file=@/path/to/photo.jpg"

# 2. From disallowed browser origin -> 403 ORIGIN_NOT_ALLOWED
curl -i -H "Origin: https://evil.com" http://localhost:8080/v1/presets
```

From your Vite + Supabase app (using the same `AUTH_SIGNING_SECRET` as your Supabase JWT Secret):
```ts
const { data: { session } } = await supabase.auth.getSession();

const form = new FormData();
form.append("preset", "default");
form.append("file", file);

const res = await fetch("http://localhost:8080/v1/images", {
  method: "POST",
  headers: { Authorization: `Bearer ${session.access_token}` },
  body: form,
});
```

---

## 4. Production Deployment & Smoke Test (Railway / Fly.io)

### Step 1: Set environment variables in Railway / Fly.io

| Variable | Example Value | When needed |
| :--- | :--- | :--- |
| `AUTH_MODE` | `frontend` | Recommended for public endpoints |
| `AUTH_ALLOWED_ORIGINS` | `https://your-app.com` | When `AUTH_MODE=frontend` |
| `AUTH_SIGNING_SECRET` | Supabase JWT Secret (or `openssl rand -hex 32`) | When `AUTH_MODE=frontend` (`AUTH_REQUIRE_SIGNED_TOKEN` defaults to `true`) |
| `AUTH_JWT_ISSUER` | `https://<project-ref>.supabase.co/auth/v1` | Optional exact `iss` check |
| `OUTPUT_MODE` | `storage` (or omit for `response`) | Set `storage` to auto-upload to R2 / S3 |
| `STORAGE_BUCKET` | `your-bucket-name` | Only when `OUTPUT_MODE=storage` |
| `STORAGE_PREFIX` | `uploads` | Optional key prefix |
| `STORAGE_PUBLIC_URL` | `https://cdn.your-app.com` | Optional CDN base URL |
| `STORAGE_ENDPOINT` | `https://<account>.r2.cloudflarestorage.com` | R2 / MinIO (leave empty for AWS S3) |
| `STORAGE_REGION` | `auto` (R2) or AWS region (`us-east-1`) | Only when `OUTPUT_MODE=storage` |
| `STORAGE_ACCESS_KEY_ID` | Your R2 / S3 access key | Only when `OUTPUT_MODE=storage` |
| `STORAGE_SECRET_ACCESS_KEY` | Your R2 / S3 secret key | Only when `OUTPUT_MODE=storage` |
| `ALLOW_DYNAMIC_VARIANTS` | `false` | Recommended in production (presets from `presets.json` only) |

### Step 2: Deploy
- **Railway:** Connect repo → Railway auto-detects [Dockerfile](../Dockerfile) and [railway.json](../railway.json) → paste env vars → Deploy.
- **Fly.io:** `fly secrets set AUTH_MODE=frontend AUTH_ALLOWED_ORIGINS=... AUTH_SIGNING_SECRET=... OUTPUT_MODE=storage STORAGE_BUCKET=... STORAGE_ENDPOINT=... STORAGE_ACCESS_KEY_ID=... STORAGE_SECRET_ACCESS_KEY=...` → `fly deploy`.

### Step 3: Production Smoke Test (3 Checks)
```sh
# 1. Service & libvips healthy
curl -f https://img.your-app.com/healthz
curl -f https://img.your-app.com/readyz

# 2. Unauthenticated upload is rejected (expect 401)
curl -i -X POST https://img.your-app.com/v1/images \
  -F "preset=default" \
  -F "file=@/path/to/photo.jpg"

# 3. Authenticated upload succeeds (expect 200)
curl -X POST https://img.your-app.com/v1/images \
  -H "Authorization: Bearer <valid-jwt>" \
  -F "preset=default" \
  -F "file=@/path/to/photo.jpg"
```

---

## 5. Run Automated Tests Anytime

```sh
make docker-test
```
Runs `gofmt`, `go vet ./...`, and `go test -race ./...` inside the Go + `libvips` container.

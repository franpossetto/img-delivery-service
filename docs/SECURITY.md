# Security & Authentication Guide

**Bottom Line:** Choose `AUTH_MODE=frontend` (strict CORS + rate limit + HS256 JWT by default) for browser uploads, `AUTH_MODE=backend` (constant-time SHA-256 Bearer API key) for server-to-server calls, or `AUTH_MODE=none` strictly for local dev / private networks.

---

## 1. Understanding CORS vs. Signed Tokens in `AUTH_MODE=frontend`

| Layer | What It Protects Against | What It Does NOT Protect Against |
| :--- | :--- | :--- |
| **CORS (`AUTH_ALLOWED_ORIGINS`)** | Other websites calling your API from a user's browser. | Scripts (`curl`, Python, bots) forging the `Origin` header. |
| **Rate Limit (`RATE_LIMIT_RPM` / `RATE_LIMIT_BURST`)** | Burst abuse and CPU/RAM exhaustion per user (`sub`) or IP. | Low-volume unauthorized scripts when unsigned. |
| **Preset-only mode (`ALLOW_DYNAMIC_VARIANTS=false`)** | CPU amplification attacks (e.g., requesting 8 huge AVIF variants with max effort). | Unauthorized callers uploading valid preset requests. |
| **Signed HS256 JWT (`AUTH_REQUIRE_SIGNED_TOKEN=true`, default)** | **Unauthenticated callers and scripts.** Only requests carrying a valid, non-expired JWT signed with `AUTH_SIGNING_SECRET` are accepted. | Compromised user accounts (mitigated by per-`sub` rate limiting). |

### Key Security Facts About `AUTH_SIGNING_SECRET`

1. **Fixed secret vs. dynamic token:** `AUTH_SIGNING_SECRET` is configured **once** as a server-side environment variable on `img-delivery-service` during deployment. Your auth provider (e.g., Supabase) signs a fresh short-lived JWT on every user login using that same secret.
2. **Never exposed to browsers:** The secret lives only in `img-delivery-service` and your auth provider/backend—never in Vite (`VITE_*`) and never in Git.
3. **Zero database lookups:** `img-delivery-service` verifies the HMAC-SHA256 signature in constant time (`crypto/subtle.ConstantTimeCompare`), checks `exp`, and optionally enforces `iss` (`AUTH_JWT_ISSUER`) in memory.

---

## 2. Example: Vite + Supabase (No Extra Backend Required)

### Step 1: Set Environment Variables on `img-delivery-service` (Railway / Fly.io / `.env`)

```env
AUTH_MODE=frontend
AUTH_ALLOWED_ORIGINS=https://your-app.example.com
AUTH_SIGNING_SECRET=<your-supabase-jwt-secret>
AUTH_JWT_ISSUER=https://<your-project-ref>.supabase.co/auth/v1
RATE_LIMIT_RPM=60
RATE_LIMIT_BURST=15

OUTPUT_MODE=storage
STORAGE_BUCKET=media-assets
STORAGE_PREFIX=uploads
STORAGE_PUBLIC_URL=https://cdn.example.com
STORAGE_ENDPOINT=https://<account-id>.r2.cloudflarestorage.com
STORAGE_ACCESS_KEY_ID=<r2-access-key>
STORAGE_SECRET_ACCESS_KEY=<r2-secret-key>

ALLOW_DYNAMIC_VARIANTS=false
```

Define your `avatar` preset in [presets.json](../presets.json):

```json
{
  "avatar": {
    "keep_original": false,
    "variants": [
      {
        "name": "small",
        "width": 256,
        "height": 256,
        "fit": "cover",
        "gravity": "smart",
        "format": "webp",
        "quality": 80
      }
    ]
  }
}
```

### Step 2: Upload Directly from Vite

```ts
const { data: { session } } = await supabase.auth.getSession();

const form = new FormData();
form.append("preset", "avatar");
form.append("file", file);

const res = await fetch("https://img.example.com/v1/images", {
  method: "POST",
  headers: {
    Authorization: `Bearer ${session.access_token}`,
  },
  body: form,
});
```

### Optional: Scoped Upload Tokens via Edge Function / Custom Backend

If you sign a custom short-lived HS256 JWT (1–5 min) from an Edge Function or backend, you can embed optional restriction claims:

```json
{
  "sub": "user-42",
  "exp": 1735560000,
  "preset": "avatar",
  "path_prefix": "users/42"
}
```

When present, `img-delivery-service` enforces that the request uses that exact `preset` (blocking dynamic params) and writes strictly under `path_prefix`.

---

## 3. Server-to-Server Mode (`AUTH_MODE=backend`)

For trusted backend services calling `img-delivery-service` directly (no browser CORS needed):

```env
AUTH_MODE=backend
AUTH_API_KEY=<32+-char-random-key>
```

Multiple comma-separated keys are supported for zero-downtime key rotation. Keys are compared in constant time via SHA-256 (`crypto/subtle.ConstantTimeCompare`). Callers pass:

```sh
curl -X POST https://img.example.com/v1/images \
  -H "Authorization: Bearer <your-api-key>" \
  -F "preset=default" -F "file=@photo.jpg"
```

---

## 4. Input & Resource Defenses

- **Upload body cap:** `http.MaxBytesReader` enforces a strict **20 MB** ceiling plus a 15-second upload read timeout.
- **Pre-decode defense:** Magic bytes are checked before invoking `libvips`; header dimensions are capped at **25,000,000 pixels**; animated GIFs are rejected.
- **Path traversal protection:** `asset_id` (`^[a-zA-Z0-9_-]{1,64}$`) and `path_prefix` (`^[a-zA-Z0-9_-]+$` segments only) block `..`, null bytes, and leading/trailing slashes.
- **Server-owned storage prefix:** `STORAGE_PREFIX` is always controlled by the server environment, never overridden by request fields.
- **Zero sensitive logging:** `Authorization` headers, raw JWTs, `AUTH_SIGNING_SECRET`, and `STORAGE_*` credentials are never logged.
- **Least-privilege S3/R2 policy:** Grant `s3:PutObject` and `s3:DeleteObject` (for atomic rollback of failed uploads) scoped to `STORAGE_PREFIX/*`.

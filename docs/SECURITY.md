# Security, Permissions & Quotas

**Bottom line:** The repository is designed to remain **100% public** with zero committed secrets or tenant metadata. V1 enforces constant-time SHA-256 Bearer auth, least-privilege S3/R2 tokens, pre-decode image-bomb defenses, and per-app in-memory rate limits. V2 upgrades cleanly to DB-backed multi-tenancy, Presigned PUT URLs (zero stored client keys), and Redis quotas.

---

## 1. Secret & Configuration Boundaries (Public Repo)

| Artifact | Location | Committed to Git? |
| :--- | :--- | :---: |
| Source code + optional dummy template | This public GitHub repository | Yes |
| Real apps, presets, API key hashes, S3/R2 secrets | Railway environment variables for this service | **Never** |
| Local dev overrides (`config.local.yaml`, `.env`) | Local developer machine (`.gitignore`) | **Never** |
| Individual client API Key | Environment variables of each external client app | **Never** |

---

## 2. Authentication & Key Rotation

- **Key generation:** High-entropy random tokens (`>= 256` bits, e.g. `img_live_<32-byte-base64url>`).
- **Transport:** HTTPS-only `Authorization: Bearer <API_KEY>`. Query-string tokens are forbidden (prevents proxy/access-log leakage).
- **Verification:** Compute `SHA-256(token)` per request and compare against configured app key hashes using `crypto/subtle.ConstantTimeCompare`. Never log raw keys, hashes, or `Authorization` headers.
- **Zero-downtime rotation:** Each app accepts up to **2 active key hashes** simultaneously (`api_key_hashes: [current, next]`).

---

## 3. Storage Least Privilege & Multi-App Isolation

### S3 / R2 Credential Scope
- **AWS S3 (IAM Policy):** Grant **only** `s3:PutObject` and `s3:DeleteObject` (for atomic rollback) scoped strictly to `arn:aws:s3:::<bucket>/*`. Deny `ListBucket` and `GetObject` in V1.
- **Cloudflare R2:** API Token scoped to *Object Read & Write* on the single target bucket only (never account-wide).

### Tenant Path Isolation
- `app_prefix` is resolved exclusively from the authenticated app's configuration—never trusted from client input.
- `asset_id` (`^[a-zA-Z0-9_-]{1,64}$`) and `path_prefix` (`^[a-zA-Z0-9_-]+$` segments) are strictly allowlisted to prevent path traversal (`..`, leading/trailing `/`, null bytes).

---

## 4. Malicious Media & DoS Controls

| Threat | Mandatory Control |
| :--- | :--- |
| Oversized uploads | `http.MaxBytesReader` hard-capped at **20 MB**; aborts stream immediately on overflow. |
| MIME / extension spoofing | Validate true file signature via **magic bytes**; ignore filename and `Content-Type`. |
| Image bombs (decompression DoS) | Probe header dimensions (`width × height <= 25 MP`) **before** full pixel decode. |
| EXIF / metadata leaks & exploits | Auto-orient then strip metadata (`strip_metadata: true` by default). |
| CPU / RAM exhaustion | Global semaphore (`MAX_CONCURRENT_JOBS`), `VIPS_CONCURRENCY=2`, `vips_cache_set_max(0)`, `30s` request timeout. |
| SSRF | Remote URL fetching is completely disabled in V1 (`multipart/form-data` only). |

---

## 5. Rate Limiting & Quotas

### V1 (In-Memory — Zero External State)
- **Per-app token bucket:** `golang.org/x/time/rate` keyed by `app_id` (configurable per app, e.g. `30 req/min`, burst `10`). Prevents one misbehaving client loop from starving other apps. Returns `429 Too Many Requests` + `Retry-After`.
- **Global load shedding:** Concurrency semaphore returns `503 Service Unavailable` + `Retry-After` if `MAX_QUEUE_WAIT` expires.

### V2 (External / Self-Service Scale)
- **DB-backed `ConfigStore` (PostgreSQL):** Register apps, presets, and hashed API keys dynamically without touching Railway env vars.
- **Zero-credentials uploads (*Presigned PUT URLs*):** External clients supply short-lived presigned upload URLs per request so this service never stores their permanent S3 credentials (or encrypts per-tenant credentials with AES-256-GCM / KMS).
- **Distributed quotas (Redis):** Daily/monthly image, variant, or byte quotas enforced across multiple replicas.

---

## 6. Network Exposure

- **TLS mandatory:** All public traffic terminates over HTTPS (managed by Railway).
- **Private networking preferred:** Client apps hosted in the same Railway project MUST connect via `*.railway.internal` (zero public exposure, zero egress cost).
- **Minimal public surface:** Only `/healthz` and `/readyz` are unauthenticated and MUST NOT leak internal versions, config, or stack traces.

# Roadmap

**Bottom Line:** Ship a clean, rock-solid stateless production core first, then layer additional auth and async capabilities strictly on demand without breaking simplicity.

---

## Stage 1 — Production Core (Current)

- Flat environment-variable configuration (`.env` locally = Railway / Fly.io variables) for switching `AUTH_MODE` (`none` | `frontend` | `backend`), `OUTPUT_MODE` (`response` | `storage`), and `STORAGE_*`.
- Reusable image transformation recipes in committed `presets.json` (zero JSON in env vars).
- Stateless HS256 JWT verification (`frontend`), constant-time SHA-256 API keys (`backend`), strict CORS, and bounded per-client rate limiting.
- Dual response support (`JSON base64` + raw binary for single-variant `Accept: image/*`) and atomic S3/R2 storage uploads.
- Pure Go + `libvips` Docker build with full race-enabled unit and integration tests.

---

## Stage 2 — Extended Authentication

- **JWKS support for `AUTH_MODE=frontend`:** Verify asymmetric `RS256` / `ES256` JWTs via cached `/.well-known/jwks.json` (plug-and-play with modern Supabase ECC, Firebase Auth, Clerk, and Auth0 without sharing a symmetric secret).

---

## Stage 3 — Scale & Ecosystem (On Demand)

- Optional asynchronous job queue (Redis + webhooks) for batch/high-throughput workloads.
- Presigned PUT URLs (zero-credentials storage delegation).
- Optional companion SDKs or web UI kept in separate repositories/packages only when the core API stabilizes.

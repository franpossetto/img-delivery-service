# Requirements

**Bottom Line:** `img-delivery-service` delivers fast, bounded-memory image processing with 12-factor environment-variable mode switching and production-grade security for browser and storage workflows.

---

## 1. Functional Requirements (`FR-*`)

| ID | Requirement | Status |
| :--- | :--- | :--- |
| `FR-01` | Process uploaded JPEG, PNG, WebP, AVIF, and static GIF images into WebP, AVIF, JPEG, or PNG variants. | Implemented |
| `FR-02` | Support resize (`inside`, `cover`, `contain`), smart/center crop gravity, quality, effort, EXIF auto-orient, and metadata stripping. | Implemented |
| `FR-03` | Support reusable presets in `presets.json` and optional per-request dynamic variant parameters (`ALLOW_DYNAMIC_VARIANTS`). | Implemented |
| `FR-04` | Support two output modes via `OUTPUT_MODE`: `response` (JSON base64 or raw binary for 1 variant) and `storage` (automatic S3/R2 upload with atomic rollback). | Implemented |
| `FR-05` | Support `AUTH_MODE=none` (testing/private network), `AUTH_MODE=frontend` (strict CORS + rate limit + HS256 JWT), and `AUTH_MODE=backend` (static Bearer API keys with constant-time SHA-256 verification). | Implemented |
| `FR-06` | Support asymmetric JWKS JWT verification (`RS256` / `ES256`) for `AUTH_MODE=frontend`. | Planned |

---

## 2. Non-Functional Requirements (`NFR-*`)

| ID | Requirement | Target |
| :--- | :--- | :--- |
| `NFR-01` | Stateless execution | Zero databases, zero local disk persistence |
| `NFR-02` | Bounded container memory | Stable within 512 MB–1 GB RAM (`vips` cache disabled, `MALLOC_ARENA_MAX=2`) |
| `NFR-03` | Input protection | Hard 20 MB body cap, magic-byte validation, 25 MP pixel limit, safe path segments |
| `NFR-04` | Observability | Structured JSON logs (`log/slog`) with `request_id`, mode, status, and stage timings; zero secret logging |
| `NFR-05` | Portability | Single Go + `libvips` Docker image runnable locally in < 60s without external services |

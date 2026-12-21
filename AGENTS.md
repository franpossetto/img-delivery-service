# Agent & Engineering Guidelines

**Core directive:** This repository builds `img-delivery-service`, a stateless, multi-app Go + `libvips` (`vipsgen`) image processing pipeline. All code, tests, commits, and technical documentation MUST be in **English**, concise, explicit, and structured using the **Minto Pyramid Principle** (conclusion first, MECE supporting points). Prioritize simplicity, bounded memory (512 MB–1 GB RAM), and minimal cost.

---

## 1. Source of Truth

Read the relevant specification before modifying any component. Do not invent behavior that contradicts `docs/`.

| Document | Scope |
| :--- | :--- |
| [README.md](README.md) | Project objective, scope boundaries, and stack summary. |
| [docs/REQUIREMENTS.md](docs/REQUIREMENTS.md) | Functional (`FR-*`) and non-functional (`NFR-*`) requirements. |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | System schemas, package boundaries, concurrency, and ADRs. |
| [docs/API.md](docs/API.md) | HTTP endpoints, request/response contracts, key format, error codes. |
| [docs/SECURITY.md](docs/SECURITY.md) | Secret boundaries, auth, S3 least privilege, validation, rate limits. |
| [docs/INFRASTRUCTURE.md](docs/INFRASTRUCTURE.md) | Docker build, Railway config, env vars, costs, scaling triggers. |
| [docs/ROADMAP.md](docs/ROADMAP.md) | Implementation stages and exit criteria. |

---

## 2. Scope & Architecture Invariants

- **MUST preserve V1 simplicity:** Do NOT add PostgreSQL, SQLite, Redis, Asynq, web frameworks (Gin/Fiber/Echo), or remote URL fetching unless explicitly starting V2.
- **MUST keep layers decoupled:**
  - `internal/domain` and `internal/pipeline` MUST NOT import `net/http`, `aws-sdk-go-v2`, or `vipsgen`.
  - All external dependencies sit behind small interfaces: `ImageProcessor`, `StorageUploader`, `ConfigStore`.
- **MUST stay stateless:** Never persist uploaded images or state to local disk or an embedded database in V1.
- **MUST enforce atomic failure:** If any variant fails to transform or upload, trigger best-effort deletion of objects uploaded in that request and fail the entire request.

---

## 3. Go Coding Standards

- **Toolchain:** Go 1.24+. All code MUST pass `gofmt`, `go vet ./...`, and `golangci-lint run`.
- **HTTP:** Use Go stdlib `net/http` routing (`POST /v1/images`, `GET /healthz`, `GET /readyz`) and small composable middlewares.
- **Logging:** Use `log/slog` with JSON output to `stdout`. Include `request_id`, `app_id`, `preset`, `status`, and timing fields (`process_ms`, `upload_ms`, `total_ms`).
- **Errors:** Return explicit domain errors wrapped with `fmt.Errorf("...: %w", err)`. Never swallow errors or panic on request-path failures.
- **Context:** Pass `context.Context` as the first parameter of all I/O and processing functions; honor cancellation and timeouts strictly.

---

## 4. `vipsgen` / `libvips` Memory & Concurrency Rules

Native C memory is invisible to the Go GC. Violating these rules causes OOM kills on 512 MB–1 GB containers.

- **MUST close native handles:** Call `defer img.Close()` immediately after every `vipsgen` image creation or transformation.
- **MUST disable operation cache:** Initialize with `vips_cache_set_max(0)` at startup.
- **MUST bound concurrency:**
  - Acquire the global semaphore (`MAX_CONCURRENT_JOBS`) **before** reading the full upload into memory.
  - Process variants **sequentially** within a single request; run S3/R2 uploads **concurrently**.
  - Set `VIPS_CONCURRENCY` (default `2`) and `MALLOC_ARENA_MAX=2` in the container.
- **MUST defend before decode:** Verify magic bytes and header dimensions (`width * height <= 25,000,000`) before full pixel decoding.

---

## 5. Security Rules (Public Repository)

- **ZERO secrets or client data in Git:** Never commit API keys, real SHA-256 key hashes, real bucket names, S3 credentials, or real client/project names. Use generic identifiers (`app-a`, `app-b`) in examples and tests.
- **ZERO sensitive logging:** Never log `Authorization` headers, raw API keys, key hashes, or S3 secrets.
- **Constant-time auth:** Validate Bearer tokens via SHA-256 + `crypto/subtle.ConstantTimeCompare`.
- **Strict input boundaries:** Enforce `http.MaxBytesReader` (20 MB) on upload bodies. Validate `asset_id` and `path_prefix` against `^[a-zA-Z0-9_-]+$` segments only (block `..`, leading/trailing `/`, null bytes).
- **Server-owned prefixes:** Always derive `app_prefix` from the authenticated app config, never from request parameters.

---

## 6. Testing & Verification

- **Unit tests:** Table-driven tests across `internal/config`, `internal/pipeline`, and `internal/httpapi` using mocks for `StorageUploader` and `ConfigStore`.
- **Integration tests (`vipsgen`):** Run inside the Docker image with real sample fixtures (JPEG, PNG, WebP, AVIF, static GIF, corrupted file, oversized dimensions).
- **Mandatory checks before finishing any code task:**
  1. `go test -race ./...` passes.
  2. `go vet ./...` passes.
  3. Memory leak sanity check passes when touching `internal/processor/vips`.

---

## 7. Git & Communication Conventions

- **Language:** English for all source code, identifiers, comments, tests, commit messages, and technical documentation.
- **Commits:** Conventional Commits (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`). Keep commits atomic and scoped to one change.
- **Documentation style:** Minto Pyramid Principle — lead with the bottom-line answer, group supporting details cleanly (MECE), prefer tables and schemas over long prose.

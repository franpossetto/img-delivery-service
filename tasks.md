# Tasks

## Stage 0 — Bootstrap & Docker [DONE]
- [x] Go package skeleton (`cmd/server`, `internal/domain`, `internal/config`, `internal/httpapi`, `internal/processor/vips`)
- [x] `internal/config` env loader (`APP_CONFIG`) and validation
- [x] `GET /healthz` and `GET /readyz` handlers
- [x] `Dockerfile`, `Makefile`, `.gitignore`, `.dockerignore`, and CI workflow
- [x] Populate `go.mod` dependencies and generate `go.sum` (`go mod tidy`)
- [x] Verify `docker build`, `go vet`, `go test -race ./...`, and `200 OK` on `/healthz` and `/readyz`

## Stage 1 — Core Image Engine [DONE]
- [x] Magic-byte inspection, 20 MB guard, and `<= 25 MP` dimension probe
- [x] `internal/processor/vips` (`resize`, `crop`, `webp`/`avif`/`jpeg`/`png`, EXIF, `strip_metadata`, `keep_original`)
- [x] Integration tests and memory benchmarks in Docker

## Stage 2 — Storage, API & Deploy (MVP) [DONE]
- [x] `internal/storage/s3` concurrent uploads and batch rollback
- [x] Bearer SHA-256 auth, rate limiter, concurrency semaphore, and `POST /v1/images`
- [x] Structured JSON logging (`log/slog`)
- [x] Railway + R2/MinIO deploy and end-to-end verification
- [x] Local Docker Compose + MinIO dev environment (`compose.yaml`)

## Stage 3 — Production Hardening [DONE]
- [x] Burst, soak, graceful shutdown, and fault-injection tests

# Tasks

## Stage 0 — Bootstrap & Docker [IN PROGRESS]
- [x] Go package skeleton (`cmd/server`, `internal/domain`, `internal/config`, `internal/httpapi`, `internal/processor/vips`)
- [x] `internal/config` env loader (`APP_CONFIG`) and validation
- [x] `GET /healthz` and `GET /readyz` handlers
- [x] `Dockerfile`, `Makefile`, `.gitignore`, `.dockerignore`, and CI workflow
- [ ] Populate `go.mod` dependencies and generate `go.sum` (`go mod tidy`)
- [ ] Verify `docker build`, `go vet`, `go test -race ./...`, and `200 OK` on `/healthz` and `/readyz`

## Stage 1 — Core Image Engine [TODO]
- [ ] Magic-byte inspection, 20 MB guard, and `<= 25 MP` dimension probe
- [ ] `internal/processor/vips` (`resize`, `crop`, `webp`/`avif`/`jpeg`/`png`, EXIF, `strip_metadata`, `keep_original`)
- [ ] Integration tests and memory benchmarks in Docker

## Stage 2 — Storage, API & Deploy (MVP) [TODO]
- [ ] `internal/storage/s3` concurrent uploads and batch rollback
- [ ] Bearer SHA-256 auth, rate limiter, concurrency semaphore, and `POST /v1/images`
- [ ] Structured JSON logging (`log/slog`) and Railway + R2 deploy

## Stage 3 — Production Hardening [TODO]
- [ ] Burst, soak, graceful shutdown, and fault-injection tests

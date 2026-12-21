# syntax=docker/dockerfile:1

FROM golang:1.24-bookworm AS builder

RUN apt-get update && apt-get install -y --no-install-recommends \
    libvips-dev \
    pkg-config \
    gcc \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=1 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM debian:bookworm-slim AS runtime

RUN apt-get update && apt-get install -y --no-install-recommends \
    libvips42 \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 10001 --no-create-home --shell /usr/sbin/nologin appuser

ENV MALLOC_ARENA_MAX=2 \
    PORT=8080 \
    VIPS_CONCURRENCY=2 \
    MAX_CONCURRENT_JOBS=3 \
    MAX_QUEUE_WAIT=5s \
    LOG_LEVEL=info

COPY --from=builder /out/server /usr/local/bin/server

USER appuser
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/server"]

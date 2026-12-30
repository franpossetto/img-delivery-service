# syntax=docker/dockerfile:1

ARG WITH_STUDIO=false

FROM golang:1.24-trixie AS studio-dist-false
RUN mkdir -p /studio/dist

FROM node:22-alpine AS studio-dist-true

WORKDIR /studio

COPY studio/package*.json ./
RUN npm ci

COPY studio/ ./
ENV VITE_BASE_PATH=/studio/
RUN npm run build

FROM studio-dist-${WITH_STUDIO} AS studio-dist

FROM golang:1.24-trixie AS builder

ARG WITH_STUDIO=false

RUN apt-get update && apt-get install -y --no-install-recommends \
    libvips-dev \
    libheif-plugin-aomenc \
    libheif-plugin-dav1d \
    pkg-config \
    gcc \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=studio-dist /studio/dist ./studio/dist

RUN BUILD_TAGS=""; \
    if [ "$WITH_STUDIO" = "true" ]; then BUILD_TAGS="-tags studio"; fi; \
    CGO_ENABLED=1 GOOS=linux go build $BUILD_TAGS -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM debian:trixie-slim AS runtime

RUN apt-get update && apt-get install -y --no-install-recommends \
    libvips42 \
    libheif-plugin-aomenc \
    libheif-plugin-dav1d \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 10001 --no-create-home --shell /usr/sbin/nologin appuser \
    && mkdir -p /data \
    && chown appuser:appuser /data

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

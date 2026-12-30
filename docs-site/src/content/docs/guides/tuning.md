---
title: Memory & Format Tuning
description: Keep RAM bounded on 512 MB–1 GB containers while optimizing latency and file size.
---

**Bottom line:** `img-delivery-service` enforces a 20 MB upload cap, 25 MP dimension limit, disabled `libvips` operation cache, and sequential variant encoding to prevent OOM kills.

## Container Concurrency & Memory

| Environment Variable | Default | Effect |
| :--- | :--- | :--- |
| `VIPS_CONCURRENCY` | `2` | Worker threads per `libvips` operation. Keep at `1–2` on 512 MB–1 GB containers. |
| `MAX_CONCURRENT_JOBS` | `3` | Global semaphore acquired before buffering/decoding uploads. |
| `MAX_QUEUE_WAIT` | `5s` | Maximum wait time for a semaphore slot before returning `503 Service Unavailable`. |
| `MALLOC_ARENA_MAX` | `2` | Limits glibc malloc arenas to reduce RSS fragmentation in C/Go hybrids. |

## Format & `effort` Guidelines

Each `VariantSpec` accepts an optional `effort` integer to trade CPU time for compression ratio:

| Format | `effort` Range | Recommended Default | Notes |
| :--- | :--- | :--- | :--- |
| `webp` | `0–6` | `4` | Fast encoding, broad browser support, great for thumbnails. |
| `avif` | `0–9` | `4` | Best compression; values above `6` increase CPU time sharply. |
| `png` | `1–10` | `6` | Lossless; best for UI screenshots or transparency when WebP/AVIF isn't desired. |
| `jpeg` | — | `quality: 80` | Uses `quality` (`0–100`); `effort` is ignored. |

## Resize Modes (`fit` & `gravity`)

- `cover`: Crops to exact `width x height`. Combine with `gravity: smart` for entropy/attention-based focal cropping.
- `contain`: Fits inside `width x height` and pads remaining area to exact dimensions.
- `inside`: Scales down proportionally to fit within `width x height` without cropping or padding.

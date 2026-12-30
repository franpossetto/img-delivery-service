---
title: Use as API
description: Upload, preview, list presets, and delete image assets in under 5 minutes.
---

**Bottom line:** Authenticate with a project's Bearer API key and send `multipart/form-data` to `POST /v1/images` (or `POST /v1/images/preview` for dry runs).

## 1. Upload & Transform (`curl`)

```bash
curl -X POST https://your-instance.example.com/v1/images \
  -H "Authorization: Bearer YOUR_APP_API_KEY" \
  -F "file=@./photo.jpg" \
  -F "preset=default" \
  -F "asset_id=hero-001" \
  -F "path_prefix=blog/2026"
```

Response (`200 OK`):

```json
{
  "request_id": "req_01J...",
  "app_id": "app-a",
  "preset": "default",
  "asset_id": "hero-001",
  "duration_ms": 84,
  "variants": [
    {
      "name": "thumb",
      "key": "app-a/blog/2026/hero-001/thumb.webp",
      "url": "https://cdn.example.com/app-a/blog/2026/hero-001/thumb.webp",
      "format": "webp",
      "width": 400,
      "height": 400,
      "size_bytes": 18240
    }
  ]
}
```

## 2. Preview Without Uploading

Use `POST /v1/images/preview` to inspect output dimensions, byte savings, and base64-encoded images without writing to S3/R2:

```bash
curl -X POST https://your-instance.example.com/v1/images/preview \
  -H "Authorization: Bearer YOUR_APP_API_KEY" \
  -F "file=@./photo.jpg" \
  -F 'variants=[{"name":"thumb","width":400,"height":400,"fit":"cover","format":"webp","quality":80}]'
```

## 3. List Presets & Delete Assets

```bash
# List presets configured for the authenticated app
curl -H "Authorization: Bearer YOUR_APP_API_KEY" \
  https://your-instance.example.com/v1/presets

# Delete all variants of an asset inside the app prefix
curl -X DELETE -H "Authorization: Bearer YOUR_APP_API_KEY" \
  "https://your-instance.example.com/v1/images/hero-001?path_prefix=blog/2026"
```

---
title: TypeScript SDK
description: Zero-dependency fetch + FormData client typed from openapi.yaml.
---

**Bottom line:** `@img-delivery/sdk` wraps `POST /v1/images`, `POST /v1/images/preview`, `GET /v1/presets`, and `DELETE /v1/images/{asset_id}` with zero runtime dependencies.

## Installation

```bash
npm install @img-delivery/sdk
```

Works in Node.js 18+, Bun, Deno, Cloudflare Workers, and modern browsers.

## Usage

```ts
import { ImgDeliveryClient, ImgDeliveryError } from '@img-delivery/sdk';

const client = new ImgDeliveryClient({
  baseUrl: 'https://img.example.com',
  apiKey: process.env.IMG_DELIVERY_API_KEY!,
});

// List configured presets
const { presets } = await client.listPresets();

// Preview without uploading
const preview = await client.preview({
  file: imageBlob,
  filename: 'photo.jpg',
  preset: 'default',
});

// Upload & transform
try {
  const result = await client.upload({
    file: imageBlob,
    filename: 'photo.jpg',
    preset: 'default',
    asset_id: 'hero-banner',
    path_prefix: 'blog/2026',
  });
  console.log(result.variants);
} catch (err) {
  if (err instanceof ImgDeliveryError) {
    console.error(err.status, err.code, err.message, err.requestId);
  }
}

// Delete all variants of an asset
await client.delete('hero-banner', { path_prefix: 'blog/2026' });
```

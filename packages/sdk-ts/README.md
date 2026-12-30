# `@img-delivery/sdk`

Zero-dependency TypeScript SDK for `img-delivery-service`, using standard `fetch` and `FormData`.

## Usage

```ts
import { ImgDeliveryClient, ImgDeliveryError } from '@img-delivery/sdk';

const client = new ImgDeliveryClient({
  baseUrl: 'https://img.example.com',
  apiKey: process.env.IMG_DELIVERY_API_KEY!,
});

// 1. List configured presets
const { presets } = await client.listPresets();

// 2. Dry-run preview (returns base64 variants without uploading)
const preview = await client.preview({
  file: imageBlob,
  filename: 'photo.jpg',
  preset: 'default',
});

// 3. Transform and upload
const uploaded = await client.upload({
  file: imageBlob,
  filename: 'photo.jpg',
  preset: 'default',
  asset_id: 'hero-banner',
  path_prefix: 'blog/2026',
});

// 4. Delete all variants of an asset
await client.delete('hero-banner', { path_prefix: 'blog/2026' });
```

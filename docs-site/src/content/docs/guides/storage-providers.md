---
title: Storage Providers
description: Configure Cloudflare R2, AWS S3, MinIO, Supabase, B2, Spaces, or local storage.
---

**Bottom line:** Each project (`app`) binds to a storage connection (`connection_id`), `bucket`, `prefix`, and `public_base_url`. Credentials are encrypted at rest with AES-256-GCM (`MASTER_KEY`).

## Supported Providers

| Provider ID | Name | Required Fields | Default Region |
| :--- | :--- | :--- | :--- |
| `r2` | Cloudflare R2 | `endpoint`, `bucket`, `access_key_id`, `secret_access_key` | `auto` |
| `s3` | AWS S3 | `region`, `bucket`, `access_key_id`, `secret_access_key` | `us-east-1` |
| `supabase` | Supabase Storage | `endpoint`, `region`, `bucket`, `access_key_id`, `secret_access_key` | `us-east-1` |
| `b2` | Backblaze B2 | `endpoint`, `region`, `bucket`, `access_key_id`, `secret_access_key` | `us-west-004` |
| `spaces` | DigitalOcean Spaces | `endpoint`, `region`, `bucket`, `access_key_id`, `secret_access_key` | `nyc3` |
| `minio` | MinIO / Custom S3 | `endpoint`, `bucket`, `access_key_id`, `secret_access_key` | `us-east-1` |
| `local` | Local Filesystem | `local_root` | — |

## Cloudflare R2

1. Create an R2 bucket and an **Object Read & Write** API token (scoped to that bucket).
2. Use `https://<ACCOUNT_ID>.r2.cloudflarestorage.com` as `endpoint` and `auto` as `region`.
3. Set `public_base_url` to your custom domain or `r2.dev` public URL (e.g. `https://cdn.example.com`).

## AWS S3

1. Create an IAM user/policy restricted to `s3:PutObject`, `s3:DeleteObject`, `s3:ListBucket`, and `s3:HeadBucket` on your bucket.
2. Leave `endpoint` empty and set `region` (e.g. `us-east-1`).
3. Set `public_base_url` to your CloudFront distribution or S3 bucket URL.

## MinIO / Local Development

Use the included `compose.yaml` with `--profile minio`:

```bash
make dev-up
```

MinIO runs on `http://localhost:9000` (console `:9001`) with bucket `media-assets` pre-created.

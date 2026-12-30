---
title: HTTP API Reference
description: Endpoints, authentication, request parameters, and error codes from openapi.yaml.
---

**Bottom line:** Public image endpoints use per-app Bearer API keys (`Authorization: Bearer <app_key>`); management endpoints under `/v1/admin/*` use `ADMIN_TOKEN`.

The canonical machine-readable contract is [`openapi.yaml`](https://github.com/franciscopossetto/img-delivery-service/blob/main/openapi.yaml) (OpenAPI 3.1).

## Health Endpoints

| Method | Path | Auth | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/healthz` | None | Liveness probe (`200 OK`). |
| `GET` | `/readyz` | None | Readiness probe verifying `libvips` initialization (`200` / `503`). |

## Image & Preset Endpoints

| Method | Path | Auth | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/v1/presets` | App Bearer | List presets configured for the authenticated app. |
| `POST` | `/v1/images` | App Bearer | Transform (`multipart/form-data`) and upload variants to storage. |
| `POST` | `/v1/images/preview` | App Bearer | Transform (`multipart/form-data`) and return inline base64 variants. |
| `DELETE` | `/v1/images/{asset_id}` | App Bearer | Delete all variants of `asset_id` (optional `?path_prefix=...`). |

## Admin Endpoints (`STORAGE_DRIVER=sqlite`)

| Method | Path | Description |
| :--- | :--- | :--- |
| `GET` | `/v1/admin/providers` | List supported storage provider profiles. |
| `GET` / `POST` | `/v1/admin/connections` | List or create encrypted storage connections. |
| `POST` | `/v1/admin/connections/test` | Test an unsaved storage connection. |
| `PUT` / `DELETE` | `/v1/admin/connections/{id}` | Update or delete an unused storage connection. |
| `POST` | `/v1/admin/connections/{id}/test` | Test a stored connection (`?dry_write=true`). |
| `GET` / `POST` | `/v1/admin/apps` | List or create projects bound to a storage connection. |
| `PUT` / `DELETE` | `/v1/admin/apps/{id}` | Update or cascade-delete a project. |
| `GET` / `POST` | `/v1/admin/apps/{id}/keys` | List or issue API keys (max 2 active keys per app). |
| `DELETE` | `/v1/admin/apps/{id}/keys/{key_id}` | Revoke an API key. |
| `PUT` / `DELETE` | `/v1/admin/apps/{id}/presets/{name}` | Save or delete a transformation preset. |
| `POST` | `/v1/admin/apps/{id}/presets/import` | Import presets from YAML or JSON. |
| `GET` | `/v1/admin/apps/{id}/presets/export` | Export presets as YAML or JSON. |

## Error Envelope

All error responses return JSON with a stable `code` and `request_id`:

```json
{
  "error": {
    "code": "payload_too_large",
    "message": "upload exceeds 20 MB limit",
    "request_id": "req_01J..."
  }
}
```

# Scripts

One script per endpoint. Put one image in `public/` for `upload.sh`.

| Script | Endpoint | What it does |
| :--- | :--- | :--- |
| `./scripts/healthz.sh` | `GET /healthz` | Check if the server is up. |
| `./scripts/readyz.sh` | `GET /readyz` | Check if `libvips` is ready. |
| `./scripts/presets.sh` | `GET /v1/presets` | List all presets. |
| `./scripts/upload.sh` | `POST /v1/images` | Upload the first image in `public/` (default preset: `default`). |

## Options

- Other preset: `./scripts/upload.sh avatar`
- With auth: `TOKEN=my-key ./scripts/upload.sh`
- Production URL: `URL=https://your-app.com ./scripts/healthz.sh`

---
name: manage-presets
description: >-
  Create, edit, and validate image transformation presets in presets.json
  for img-delivery-service. Use whenever the user asks to add, update, or remove a preset or variant.
---

# Manage Presets Skill

Use this skill whenever the user asks to create, edit, or validate image presets in `img-delivery-service`.

---

## 1. Target File (`presets.json`)

- All reusable presets live in `presets.json` at the repository root.
- `presets.json` is committed to Git and baked into the Docker image at `/app/presets.json` (identical in local and production; no environment variable is needed).
- In local Docker Compose (`compose.yaml`), `./presets.json` is bind-mounted read-only, so changes take effect with `docker compose restart app` (no rebuild needed).
- Preserve all unrelated presets when adding, editing, or removing entries.

---

## 2. Strict Validation Rules (`internal/config/config.go`)

Every preset and variant MUST satisfy these exact constraints before saving:

### Preset Level
- **Preset name:** must match `^[a-zA-Z0-9_-]+$` (no spaces, slashes, or dots).
- **`keep_original`:** boolean (`true` or `false`).
- **`variants`:** 1 to 8 entries (0 variants is valid **only** when `keep_original: true`).
- **Unknown JSON fields:** rejected at startup (`DisallowUnknownFields`).

### Variant Level
| Field | Rule / Allowed Values | Notes |
| :--- | :--- | :--- |
| `name` | Required, `^[a-zA-Z0-9_-]+$`, unique per preset | Used in output filename (`<name>.<format>`) |
| `format` | Required: `webp`, `avif`, `jpeg`, `png` | — |
| `width` | Integer `0..10000` | `0` scales proportionally from `height` |
| `height` | Integer `0..10000` | `0` scales proportionally from `width` |
| `fit` | `inside` (default), `cover`, `contain` | `cover` crops to exact `width` x `height`; `contain` pads |
| `gravity` | `center` (default), `smart` | `smart` uses attention crop (best with `fit: cover`) |
| `quality` | Integer `0..100` | `0` uses engine defaults (`80` webp, `60` avif, `82` jpeg) |
| `effort` | Optional integer, **format-specific** | `webp`: `0..6`, `avif`: `0..9`, `png`: `1..10`, **`jpeg`: NOT allowed** |
| `strip_metadata` | Optional boolean | Defaults to `true` (strips EXIF) |

### Common Mistakes to Prevent
- Do **not** set `effort` on `jpeg` variants (causes startup `ErrInvalidConfig`).
- Do **not** use `fit: cover` without both `width > 0` and `height > 0` (won't crop as expected).
- Do **not** exceed 8 variants per preset or 10,000 px per dimension.

---

## 3. Common Preset Recipes

- **Avatar (square smart-cropped):**
  `{"name": "small", "width": 256, "height": 256, "fit": "cover", "gravity": "smart", "format": "webp", "quality": 80}`
- **Thumbnail + Hero pair:**
  - `{"name": "thumb", "width": 400, "height": 400, "fit": "cover", "gravity": "smart", "format": "webp", "quality": 80}`
  - `{"name": "hero", "width": 1600, "height": 1600, "fit": "inside", "format": "avif", "quality": 75}`
- **E-commerce product (padded square):**
  `{"name": "product", "width": 1000, "height": 1000, "fit": "contain", "format": "webp", "quality": 85}`

---

## 4. Verification After Editing

1. Verify valid formatted JSON and constraints match Section 2.
2. Run `make docker-test` (`TestRepoPresetsJSONIsValid` validates `presets.json` automatically).
3. Summarize the added/updated preset name, variants, and an example `curl` command using `-F "preset=<name>"`.

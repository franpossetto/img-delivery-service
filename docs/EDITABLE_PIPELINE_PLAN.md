# Editable Pipeline, Snippet Extraction & Single-Page Dev Docs Plan

**Bottom line:** Evolve the opaque `Transform Engine` into an explicit, editable **3-stage pipeline** (`Probe & Guard` → `Asset Steps` → `Variant Fan-Out & Delivery`) while preserving `libvips` shrink-on-load and bounded RAM, add **one-click code/cURL snippet extraction** in Img Studio for apps not using the npm SDK, and mount the **single-page Airtable-style developer reference** ([api-reference.html](api-reference.html)) at `GET /docs`. Zero-cost encoding behaviors (`auto_orient`, `strip_metadata`) remain **preset policies** rather than extra decode/re-encode steps; `AssetStep` is reserved for true 1× pre-fan-out operations and provides the clean extension point for future AI/moderation steps.

---

## 1. Current Gap vs. Target Architecture

Today, `PresetConfig` in [domain.go](../internal/domain/domain.go) only holds `KeepOriginal` and `Variants []VariantSpec`, `pipeline.Service.Process` and `Preview` hardcode `Probe → loop(Transform → Upload)`, and Studio's [ProjectCanvasView.tsx](../studio/src/components/ProjectCanvasView.tsx) collapses processing into a single `Transform Engine` node.

| Concern | Current State | Target State |
| :--- | :--- | :--- |
| **Zero-Cost Policies vs. Asset Steps** | `strip_metadata` is per-variant only; `auto_orient` is hardcoded inside `libvips`. | Distinguish **Preset Policy** (zero extra decode/encode: `keep_original`, default `strip_metadata`) from **Asset Steps** (`steps []AssetStep`, runs **1×** after `Probe` when enabled). |
| **Pipeline Visibility** | Studio shows 4 coarse nodes (`Ingest` → `Transform Engine` → `Storage` → `Telemetry`). | Keep a compact 4-column layout (no horizontal overflow on 13"/14" screens) where the `Pipeline` node expands into 3 inspectable sub-stages: **1. Probe & Guard** → **2. Asset Steps (1×)** → **3. Variant Fan-Out (sequential)**. |
| **Future AI / External Step Readiness** | Any new asset-level operation would repeat N times inside `Transform` and block `libvips` CPU slots. | Asset-level operations implement `StepRunner` with per-step `timeout_ms`, `on_error` (`fail`/`skip`), and decoupled execution outside `VariantSpec`, updating `ImageMeta` when bytes mutate. |
| **App Integration (No SDK)** | Developers hand-write `multipart/form-data` calls or install `@img-delivery/sdk`. | Shared snippet generator (`studio/src/lib/snippets.ts`) powers a **Copy Snippet** modal (`cURL`, `fetch`, `Go`, `Python`) using safe `$IMG_DELIVERY_API_KEY` placeholders by default. |
| **Developer Docs** | Multi-page Astro docs (`docs-site/`) + raw `openapi.yaml` + standalone `docs/api-reference.html`. | Mount embedded [api-reference.html](api-reference.html) at `GET /docs` via `docs/embed.go` when `STUDIO_ENABLED=true`, aligned with `openapi.yaml` as canonical contract. |

---

## 2. Core Design Invariants

These invariants prevent performance, memory, and contract regressions on 512 MB–1 GB containers:

1. **Preserve `libvips` shrink-on-load (no redundant decode/re-encode):**
   - `vips.NewThumbnailBuffer` already performs EXIF auto-orientation and JPEG/WebP shrink-on-load, and encoders already strip metadata for free (`vips.KeepNone`).
   - Do **not** implement `auto_orient` or `strip_metadata` as `[]byte`-mutating `AssetStep`s—doing so would decode full 25 MP bitmaps (~100 MB C heap), cause lossy generation loss or destroy shrink-on-load, and risk OOM kills.
   - **Zero-overhead fast path:** When `len(enabledSteps) == 0`, skip the step runner loop completely with zero extra allocations.
2. **Explicit `AssetContext`, `ImageMeta` refresh, and `keep_original` semantics:**
   - Pass `AssetContext{Original []byte, Data []byte, Meta domain.ImageMeta, Mutated bool}` through enabled steps.
   - `keep_original: true` always uploads `Original` (the raw client upload) so destructive steps never lose the source asset.
   - Whenever a step sets `Mutated = true`, release the previous intermediate buffer and re-run `Probe` to refresh `Meta` (e.g., new dimensions or JPEG → PNG alpha conversion) and re-verify the 25 MP pixel bound before fan-out.
3. **Layer decoupling (`AGENTS.md` compliance):**
   - `internal/domain` and `internal/pipeline` MUST NOT import `vipsgen` or `net/http`.
   - `StepRunner` implementations that use `libvips` live in `internal/processor/vips` and are registered via dependency injection in `cmd/`.
4. **Typed step params, bounded timeouts, and semaphore hygiene:**
   - Store per-step `Params` as `json.RawMessage` (validated into typed structs per step `type`), avoiding YAML/JSON `int` vs `float64` ambiguity of `map[string]any`.
   - Enforce per-step `timeout_ms` capped by `defaultProcessingTimeout` (30s) and explicit `on_error` (`fail` default, `skip` optional).
   - Keep `libvips` CPU work behind the `libvips` semaphore so future network/AI `AssetStep`s do not starve local image encoding slots.
5. **Process / Preview parity:**
   - Both `pipeline.Service.Process` and `pipeline.Service.Preview` MUST invoke the same `runAssetSteps` helper so Studio Playground previews match live uploads.

---

## 3. Execution Plan

### Phase 1 — Backend Pipeline Contract, Persistence & Observability

| Step | Files | Changes |
| :--- | :--- | :--- |
| **1.1 Domain Contract** | [domain.go](../internal/domain/domain.go) | Add `AssetStep` (`id`, `type`, `enabled`, `timeout_ms`, `on_error`, `params json.RawMessage`), `AssetContext`, and `StepRunner` interface. Add optional `Steps []AssetStep` to `PresetConfig` (empty by default for 100% backward compatibility). |
| **1.2 Step Registry & Unified Pipeline** | [service.go](../internal/pipeline/service.go) | Inject an optional `map[string]domain.StepRunner` registry into `pipeline.Service`. Extract shared `runAssetSteps(ctx, data, meta, steps)` called by **both** `Process` and `Preview`. Re-probe `Meta` if `Mutated == true`, keep `Original` intact for `keep_original`, and record `StepsMS` in `ProcessResult` and `PreviewResult`. |
| **1.3 Initial Deterministic Steps** | [processor.go](../internal/processor/vips/processor.go) (or `steps.go` in `vips`) | Implement useful, low-overhead built-in steps that justify running 1× before fan-out: e.g., `guard_bounds` (min/max width, height, or aspect ratio validation — zero decode/re-encode) and `max_bounds` (cap oversized masters once when a preset has many variants). Wire runners in `cmd/`. |
| **1.4 Validation & SQLite Migration** | [config.go](../internal/config/config.go), [store.go](../internal/config/sqlite/store.go) | Validate `PresetConfig.Steps` (known `type`, unique `id`, max step count, valid `on_error`, bounded `timeout_ms`, typed param validation) on YAML load, `UpsertPreset`, and `ImportPresets`. Add idempotent SQLite migration (`ALTER TABLE presets ADD COLUMN steps_json TEXT NOT NULL DEFAULT '[]'` via `PRAGMA table_info(presets)`) and update `UpsertPreset`, `ImportPresets`, `reload()`, and YAML export. |
| **1.5 HTTP Observability** | [upload.go](../internal/httpapi/upload.go), [endpoints.go](../internal/httpapi/endpoints.go), [metrics.go](../internal/httpapi/metrics.go) | Surface `steps_ms` in structured `slog` logs and `RequestMetric` alongside `process_ms`, `upload_ms`, and `total_ms`. |

### Phase 2 — Studio Editable Pipeline & Shared Snippet Extractor

| Step | Files | Changes |
| :--- | :--- | :--- |
| **2.1 Compact 3-Substage Pipeline Canvas** | [ProjectCanvasView.tsx](../studio/src/components/ProjectCanvasView.tsx) | Keep the 4-column canvas layout so 13"/14" viewports do not overflow. Expand the `Pipeline` node internally into 3 clickable sub-stages: **1. Probe & Guard** (`25 MP / magic bytes`) → **2. Asset Steps** (`1× per upload`, showing active step count) → **3. Variant Fan-Out** (`sequential libvips` + `parallel upload ×4`). |
| **2.2 Editable Steps & Variants Builder** | [TemplatesView.tsx](../studio/src/components/TemplatesView.tsx), [types.ts](../studio/src/types.ts) | Add `AssetStep` types to `PresetConfig`. Allow adding, toggling, reordering, and configuring `AssetStep` entries above the `VariantSpec` list, clearly separated from preset-level `keep_original` and per-variant encoding controls. |
| **2.3 Shared Copy Snippet Extractor** | New `studio/src/lib/snippets.ts`, `studio/src/components/SnippetModal.tsx` | Centralize code generation (`cURL`, `JavaScript fetch`, `Go net/http`, `Python requests`) for `ProjectCanvasView`, `TemplatesView`, and `PlaygroundView`. Pre-fill base URL, preset, optional `path_prefix`/`asset_id`, and default to safe `$IMG_DELIVERY_API_KEY` placeholders (never auto-exposing secrets without explicit opt-in). |

### Phase 3 — Single-Page Developer Docs Mount

| Step | Files | Changes |
| :--- | :--- | :--- |
| **3.1 Embed Reference Asset** | New `docs/embed.go`, [api-reference.html](api-reference.html) | Export `//go:embed api-reference.html` from package `docs` so `internal/httpapi` can serve it without duplicating the HTML file. Keep examples and field tables synced with [openapi.yaml](../openapi.yaml). |
| **3.2 Mount `GET /docs`** | [router.go](../internal/httpapi/router.go), [studio.go](../internal/httpapi/studio.go) | Serve `api-reference.html` at `GET /docs` when `STUDIO_ENABLED=true` with `Content-Type: text/html; charset=utf-8` and `Cache-Control: no-cache`, and add a subtle link from Img Studio's top bar. |

---

## 4. Verification Criteria

- **Backward compatibility & fast path:** Existing presets without `steps` execute identically with zero extra allocations (`go test -race ./...` and `go vet ./...` pass).
- **SQLite migration safety:** Upgrading an existing SQLite DB without `steps_json` migrates cleanly on startup without data loss.
- **Memory & shrink-on-load safety:** No extra 25 MP decode/re-encode occurs when `steps` is empty; mutating steps release intermediate buffers and re-validate `Meta` before fan-out.
- **Process/Preview parity:** Running a preset with `AssetStep`s via `POST /v1/images/preview` produces the same transformed output and error behavior as `POST /v1/images`.
- **Zero-SDK integration:** Generated `cURL`, `fetch`, `Go`, and `Python` snippets execute cleanly against `POST /v1/images` and `GET /docs` renders cleanly when `STUDIO_ENABLED=true`.

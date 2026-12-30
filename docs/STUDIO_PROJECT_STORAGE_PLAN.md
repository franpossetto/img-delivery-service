# Img Studio: Per-Project Storage & Navigation Plan

**Bottom line:** Refactor Img Studio's frontend UX so each **Project** (`app`) owns its storage creation, testing, and credential updates inline—without requiring any Go backend changes—while hiding the first-run Setup Wizard once at least one project exists.

---

## 1. Current Gap vs. Target Model

The Go backend already isolates storage per project via `app.storage.connection_id`, `bucket`, `prefix`, and `public_base_url`. However, the Studio UI currently splits creation into two separate global tabs:

| Aspect | Current UI | Target UI |
| :--- | :--- | :--- |
| **Create Project** | Requires creating a connection in `Storage Connections` first, then creating the project in `All Projects`. | Single-step **New Project** form with **Dedicated Storage** (default, inline, single `Bucket` / `Public Base URL`) or **Reuse Existing Connection**, with best-effort rollback if app creation fails. |
| **Edit Storage** | Project drawer only edits `connection_id`, `bucket`, `prefix`, and `public_base_url`; credentials require leaving the project. | Project **Canvas** drawer and **Settings & Keys** show the active connection summary, warn when a connection is shared across projects, test saved or draft configs, and update endpoint/credentials inline. |
| **Sidebar Noise** | `Setup Wizard` stays permanently under `Service (Global)` even after onboarding. | `Setup Wizard` is hidden from the sidebar when `apps.length > 0` (remains accessible from `All Projects` or on empty startup). Top-bar `+ New project…` opens the creation form directly. |

---

## 2. Execution Plan (Frontend Only)

| Step | File(s) | Changes |
| :--- | :--- | :--- |
| **1. Shared Storage Connection UI** | [StorageConnectionEditor.tsx](file:///Users/franciscopossetto/source/repos/img-delivery-service/web/src/components/StorageConnectionEditor.tsx) | Extract reusable provider field metadata, dynamic `providers`-driven inputs (including `local`), saved vs. draft connection testing (`testConnection` / `testUnsavedConnection` with `id`), and shared-connection blast-radius warnings. |
| **2. Inline Dedicated Storage on Create** | [ProjectsView.tsx](file:///Users/franciscopossetto/source/repos/img-delivery-service/web/src/components/ProjectsView.tsx) | Add storage mode toggle (`Dedicated` vs. `Reuse Existing`). In `Dedicated` mode, render provider fields dynamically, unify `Bucket` and `Public Base URL`, test via `testUnsavedConnection`, validate `appId` upfront, create `<project-id>-storage` via `createConnection`, and create the app via `createApp` with best-effort `deleteConnection` rollback on failure. |
| **3. In-Project Connection Test & Edit** | [ProjectCanvasView.tsx](file:///Users/franciscopossetto/source/repos/img-delivery-service/web/src/components/ProjectCanvasView.tsx), [AppsKeysView.tsx](file:///Users/franciscopossetto/source/repos/img-delivery-service/web/src/components/AppsKeysView.tsx) | Embed the shared connection summary/test/edit panel alongside app storage binding (`updateApp`), showing a warning banner whenever a connection is shared by more than one project. |
| **4. Sidebar & Props Wiring** | [App.tsx](file:///Users/franciscopossetto/source/repos/img-delivery-service/web/src/App.tsx) | Pass `providers` to `ProjectsView`, `ProjectCanvasView`, and `AppsKeysView`, plus `apps` to `ProjectCanvasView`. Hide `wizard` nav item when `apps.length > 0`. Wire top-bar `+ New project…` to open the creation form directly. |
| **5. Build Verification** | `web/` | Run `cd web && npm run build` (`tsc -b && vite build`) to validate TypeScript types and regenerate `web/dist`. |

---

## 3. Out of Scope (No Backend Changes)

- No changes to SQLite schema, `internal/httpapi/admin.go`, or `internal/storage/registry.go`.
- Deleting a project continues to delete the `app` record only (shared or dedicated `storage_connections` remain manageable in `Storage Connections` to prevent accidental credential loss if reused).

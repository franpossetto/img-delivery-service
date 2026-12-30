dale# Local Setup Guide (`abc.md`)

**Bottom line:** Create a `.env` file with SQLite + Studio credentials, run `make dev-up` to start MinIO and the Go + `libvips` server in Docker, then open `http://localhost:8080` to complete the Setup Wizard.

---

## 1. Create `.env` (Studio + SQLite Mode)

Create `.env` in the repository root and generate two random 32-byte hex keys:

```sh
cat <<EOF > .env
STORAGE_DRIVER=sqlite
STUDIO_ENABLED=true
ADMIN_TOKEN=$(openssl rand -hex 32)
MASTER_KEY=$(openssl rand -hex 32)
EOF
```

**What this does:**
- `STORAGE_DRIVER=sqlite`: Enables persistent SQLite config storage (`/data/img-delivery.db` inside the container) instead of static `APP_CONFIG` env YAML.
- `STUDIO_ENABLED=true`: Serves the embedded Img Studio web UI at `/` and enables `/admin/v1/*` endpoints.
- `ADMIN_TOKEN`: Bearer token used to sign in to Img Studio.
- `MASTER_KEY`: 256-bit key used to encrypt/decrypt stored S3 credentials with AES-256-GCM.

---

## 2. Start the Local Stack

```sh
make dev-up
```

**What this does:** Runs `docker compose --profile minio up -d --build`, which:
1. Starts **MinIO** on `http://localhost:9000` (S3 API) and `http://localhost:9001` (MinIO Console, `minioadmin` / `minioadmin`).
2. Runs **`minio-init`** to create the `media-assets` bucket automatically.
3. Builds the **`web/`** React UI, compiles the **Go + `libvips`** binary, and starts **`app`** on `http://localhost:8080`.

---

## 3. Configure via Img Studio

1. Open `http://localhost:8080` and paste your `ADMIN_TOKEN` from `.env`.
2. Complete the 3-step **Setup Wizard**:
   - **Step 1 (Connect Bucket):** Keep the pre-filled MinIO defaults (`endpoint: http://minio:9000`, `bucket: media-assets`, `public_base_url: http://localhost:9000/media-assets`, `minioadmin` / `minioadmin`) and click **Verify & Continue**.
   - **Step 2 (Create Template):** Set an App ID (e.g. `web-app`) and default image preset, then click **Create App & Generate Key**.
   - **Step 3 (Copy API Key):** Copy the generated `img_...` Bearer key (it is also pre-loaded into your Playground session).

**What this does:** Stores the encrypted MinIO connection, app config, preset, and hashed API key in SQLite so `POST /v1/images` and `POST /v1/images/preview` are ready to use.

---

## 4. Test & Tear Down

- **Test in Playground:** Open the **Playground** tab, drop an image, and run **Preview** (dry-run, no upload) or **Upload** (writes variants to MinIO `media-assets`).
- **Frontend hot-reload (optional):** Run `cd web && npm install && npm run dev` to develop the UI at `http://localhost:5173` against the Docker backend on `:8080`.
- **Stop & reset everything:** Run `make dev-down` (`docker compose down -v`) to stop containers and wipe the local SQLite + MinIO volumes.

---

## Alternative: Stateless Mode (No `.env` Needed)

If you skip Step 1 and run `make dev-up` without `.env`, `compose.yaml` defaults to `STORAGE_DRIVER=env` with a pre-configured `app-a` and API key `local-dev-key-app-a`. You can open `http://localhost:8080`, click **Open Playground with an App API Key**, and test immediately (admin mutations are disabled in this mode).

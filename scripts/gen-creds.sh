#!/usr/bin/env sh
# Generates random credentials for img-delivery-service (sqlite and env modes).
set -eu

if ! command -v openssl >/dev/null 2>&1; then
  echo "error: openssl is required" >&2
  exit 1
fi

MASTER_KEY=$(openssl rand -hex 32)
ADMIN_TOKEN=$(openssl rand -hex 32)
APP_API_KEY="img_$(openssl rand -hex 24)"
APP_API_KEY_HASH=$(printf '%s' "$APP_API_KEY" | openssl dgst -sha256 -r | awk '{print $1}')

cat <<EOF
# --- For STORAGE_DRIVER=sqlite (recommended) ---
MASTER_KEY=${MASTER_KEY}
ADMIN_TOKEN=${ADMIN_TOKEN}

# --- For STORAGE_DRIVER=env (static APP_CONFIG) ---
# API Key (give to your client app; keep secret):
APP_API_KEY=${APP_API_KEY}
# SHA-256 hash (put under apps.<id>.api_key_hashes in APP_CONFIG):
APP_API_KEY_HASH=${APP_API_KEY_HASH}
EOF

#!/usr/bin/env bash
set -e

URL="${URL:-http://localhost:8080}"
if [ -n "$TOKEN" ]; then
  curl -sS -H "Authorization: Bearer $TOKEN" "$URL/v1/presets"
else
  curl -sS "$URL/v1/presets"
fi
echo

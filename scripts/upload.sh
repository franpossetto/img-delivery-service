#!/usr/bin/env bash
set -e

URL="${URL:-http://localhost:8080}"
PRESET="${1:-default}"
IMG="$(find public -maxdepth 1 -type f \( -iname '*.jpg' -o -iname '*.jpeg' -o -iname '*.png' -o -iname '*.webp' -o -iname '*.avif' -o -iname '*.gif' \) | head -n 1)"

if [ -z "$IMG" ]; then
  echo "No image in public/. Put an image there first."
  exit 1
fi

if [ -n "$TOKEN" ]; then
  curl -X POST "$URL/v1/images" -H "Authorization: Bearer $TOKEN" -F "preset=$PRESET" -F "file=@$IMG"
else
  curl -X POST "$URL/v1/images" -F "preset=$PRESET" -F "file=@$IMG"
fi
echo

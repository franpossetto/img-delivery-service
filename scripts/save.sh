#!/usr/bin/env bash
set -euo pipefail

URL="${URL:-http://localhost:8080}"
PRESET="${1:-default}"
IMG="${2:-$(find public -maxdepth 1 -type f ! -name 'out-*' \( -iname '*.jpg' -o -iname '*.jpeg' -o -iname '*.png' -o -iname '*.webp' -o -iname '*.avif' -o -iname '*.gif' \) | head -n 1)}"

if [ -z "$IMG" ] || [ ! -f "$IMG" ]; then
  echo "No source image found in public/. Put an image there or pass a path as 2nd argument."
  exit 1
fi

if [ -n "${TOKEN:-}" ]; then
  RESPONSE=$(curl -sS -X POST "$URL/v1/images" \
    -H "Authorization: Bearer $TOKEN" \
    -F "preset=$PRESET" \
    -F "file=@$IMG")
else
  RESPONSE=$(curl -sS -X POST "$URL/v1/images" \
    -F "preset=$PRESET" \
    -F "file=@$IMG")
fi

echo "$RESPONSE" | python3 -c '
import sys, json, base64, os

data = json.load(sys.stdin)
if "error" in data:
    err = data["error"]
    print("Error ({}): {}".format(err.get("code"), err.get("message")), file=sys.stderr)
    sys.exit(1)

variants = data.get("variants", [])
if not variants:
    print("No variants returned in response.", file=sys.stderr)
    sys.exit(1)

for v in variants:
    filename = "out-{}.{}".format(v["name"], v["format"])
    out_path = os.path.join("public", filename)
    with open(out_path, "wb") as f:
        f.write(base64.b64decode(v["data_base64"]))
    print("Saved {} ({}x{}, {} bytes)".format(out_path, v["width"], v["height"], v["size_bytes"]))
'

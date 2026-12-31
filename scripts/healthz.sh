#!/usr/bin/env bash
set -e

URL="${URL:-http://localhost:8080}"
curl -sS "$URL/healthz"
echo

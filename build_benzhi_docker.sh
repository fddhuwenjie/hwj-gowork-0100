#!/usr/bin/env bash
set -euo pipefail

image_name="${1:-hwj-gowork-0100-benzhi:local}"
platform="${2:-linux/amd64}"
BUILDER="${BUILDER:-default}"

docker buildx build \
  --builder "${BUILDER}" \
  --platform "${platform}" \
  --network none \
  --load \
  -f benzhi.Dockerfile \
  --tag "${image_name}" \
  .

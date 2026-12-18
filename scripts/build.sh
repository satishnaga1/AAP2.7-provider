#!/usr/bin/env bash
# Build the provider image and the Crossplane package (.xpkg).
# Usage: scripts/build.sh [version] [arch]     e.g. scripts/build.sh v0.1.0 amd64
# Needs: docker, and the crossplane CLI (or set CROSSPLANE_CLI to its path).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

VERSION="${1:-v0.1.0}"
ARCH="${2:-amd64}"
CLI="${CROSSPLANE_CLI:-crossplane}"
IMAGE="provider-aap-runtime:${VERSION}-${ARCH}"
OUT="_output/provider-aap-${VERSION}-${ARCH}.xpkg"

command -v "$CLI" >/dev/null || { echo "crossplane CLI not found; install it or set CROSSPLANE_CLI" >&2; exit 1; }
mkdir -p _output
docker build --platform "linux/${ARCH}" --provenance=false -t "$IMAGE" .
docker save "$IMAGE" -o _output/runtime.tar
rm -f "$OUT"
"$CLI" xpkg build --package-root=package --embed-runtime-image-tarball=_output/runtime.tar --package-file="$OUT"
rm -f _output/runtime.tar
echo "Built $OUT"

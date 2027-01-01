#!/usr/bin/env bash
# Stage MyGo's publishable files for the release job.
set -euo pipefail

mkdir -p release-assets
cp build/SHA256SUMS release-assets/

# MyGo lists the installers, archives, deltas and install scripts here.
# Use the build's target order for install scripts shared by several targets.
while read -r _ asset; do
  for target in "$@"; do
    if [[ -f "build/$target/$asset" ]]; then
      cp "build/$target/$asset" "release-assets/$asset"
      break
    fi
  done
  if [[ ! -f "release-assets/$asset" ]]; then
    echo "Missing build artifact: $asset" >&2
    exit 1
  fi
done < build/SHA256SUMS

# MyGo leaves manifests out of SHA256SUMS. Require one per target so a
# build without update signatures cannot reach the release job.
for target in "$@"; do
  cp "build/$target/update-$target.json" release-assets/
done

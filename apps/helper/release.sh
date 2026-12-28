#!/usr/bin/env bash
# Makes the downloads for both kinds of Mac, and release.json with their sums,
# which the line in Terminal checks. Raise the version below first.
# Needs Go. Works on any computer: Go signs what a Mac with an M chip runs.
set -euo pipefail
cd "$(dirname "$0")"
version=1.0.0
out=../../public/api/helper
mkdir -p "$out" ../../src/lib/helper
rm -f "$out"/streamlib-helper-*.gz
sums=()
for arch in arm64 amd64; do
  file="$out/streamlib-helper-$version-$arch.gz"
  bin=$(mktemp)
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$bin" .
  gzip -9nc "$bin" > "$file"
  rm "$bin"
  sums+=("$(sha256sum "$file" | cut -d' ' -f1)")
done
cat > ../../src/lib/helper/release.json <<JSON
{
  "version": "$version",
  "arm64": "${sums[0]}",
  "amd64": "${sums[1]}"
}
JSON
echo "Made $version"

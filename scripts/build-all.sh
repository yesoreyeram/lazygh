#!/usr/bin/env bash
# Cross-compiles lazygh for the platforms we ship. Output: dist/lazygh_<os>_<arch>[.exe]
set -euo pipefail

version="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
mkdir -p dist

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  os="${target%/*}"
  arch="${target#*/}"
  out="dist/lazygh_${os}_${arch}"
  [[ "$os" == "windows" ]] && out+=".exe"
  echo "building ${out}"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags="-s -w -X github.com/yesoreyeram/lazygh/internal/version.Version=${version}" \
    -o "$out" ./cmd/lazygh
done

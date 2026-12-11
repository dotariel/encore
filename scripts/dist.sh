#!/usr/bin/env bash
# Cross-builds encore for every released platform into dist/, one archive each, with a
# checksum file. Everything builds without cgo: the audio library loads the system's
# libraries when it runs. Usage: scripts/dist.sh [version]
set -euo pipefail

version="${1:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
platforms=(darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64)
root="$(cd "$(dirname "$0")/.." && pwd)"
dist="$root/dist"

rm -rf "$dist"
mkdir -p "$dist"
for platform in "${platforms[@]}"; do
  os="${platform%/*}"
  arch="${platform#*/}"
  name="encore_${version}_${os}_${arch}"
  stage="$dist/$name"
  binary="encore"
  [ "$os" = windows ] && binary="encore.exe"
  mkdir -p "$stage"
  (cd "$root/app" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X encore/internal/cli.version=$version" -o "$stage/$binary" ./cmd/encore)
  cp "$root/README.md" "$stage/"
  if [ "$os" = windows ]; then
    (cd "$dist" && zip -qr "$name.zip" "$name")
  else
    tar -C "$dist" -czf "$dist/$name.tar.gz" "$name"
  fi
  rm -rf "$stage"
  echo "built $name"
done

cd "$dist"
if command -v sha256sum >/dev/null; then
  sha256sum encore_* > checksums.txt
else
  shasum -a 256 encore_* > checksums.txt
fi
echo "wrote $(ls encore_* | wc -l | tr -d ' ') archives and checksums.txt to dist/"

#!/usr/bin/env bash

# Build the release archives of every supported platform in dist/archives.

set -euo pipefail

cd "$(dirname "$0")/../.."

version="$(cat VERSION)"

rm -rf dist
mkdir -p dist/archives

for target in \
  linux/amd64 linux/arm64 \
  darwin/amd64 darwin/arm64 \
  windows/amd64 \
  freebsd/amd64 freebsd/arm64 \
  openbsd/amd64 openbsd/arm64; do
  goos="${target%/*}"
  goarch="${target#*/}"

  case "$goos" in
    linux) os="Linux" ;;
    darwin) os="Darwin" ;;
    windows) os="Windows" ;;
    freebsd) os="Freebsd" ;;
    openbsd) os="Openbsd" ;;
  esac
  case "$goarch" in
    amd64) arch="x86_64" ;;
    *) arch="$goarch" ;;
  esac
  ext=""
  if [ "$goos" = "windows" ]; then ext=".exe"; fi

  name="mcpgen_${os}_${arch}"
  mkdir -p "dist/${name}"
  GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X 'main.version=${version}'" -o "dist/${name}/mcpgen${ext}" .
  cp README.md LICENSE CHANGELOG.md "dist/${name}/"

  if [ "$goos" = "windows" ]; then
    (cd dist && zip -qr "archives/${name}.zip" "$name")
  else
    tar -czf "dist/archives/${name}.tar.gz" -C dist "$name"
  fi
done

#!/bin/sh
# Builds Toss-Transfer-mac.zip for Intel and Apple Silicon. Needs Go only, on any system.
set -e
cd "$(dirname "$0")/.."
export CGO_ENABLED=0
mkdir -p "dist/Toss Transfer/Mac" && cp readme/mac.txt "dist/Toss Transfer/Mac/README.txt"
for arch in amd64 arm64; do
  GOOS=darwin GOARCH=$arch go build -trimpath -ldflags "-s -w" -o dist/mac-$arch .
done
go run tools/macpack.go
rm dist/mac-amd64 dist/mac-arm64

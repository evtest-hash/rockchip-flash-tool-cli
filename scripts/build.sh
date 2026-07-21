#!/bin/sh
# Cross-compile amd64+arm64, merge into a universal2 binary with lipo, then ad-hoc sign it.
# Usage: build.sh [version]  (version is stamped into the binary; defaults to "dev")
set -e
mkdir -p dist
NAME=rockchip-flash-tool-cli
VERSION="${1:-dev}"
LDFLAGS="-s -w -X main.version=${VERSION}"
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -ldflags "$LDFLAGS" -o "dist/${NAME}-amd64" .
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags "$LDFLAGS" -o "dist/${NAME}-arm64" .
lipo -create -output "dist/${NAME}" "dist/${NAME}-amd64" "dist/${NAME}-arm64"
rm -f "dist/${NAME}-amd64" "dist/${NAME}-arm64"
codesign -s - --force "dist/${NAME}" # ad-hoc signature, mitigates Gatekeeper
echo "Generated dist/${NAME} (version ${VERSION})"
lipo -info "dist/${NAME}"

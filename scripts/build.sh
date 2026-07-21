#!/bin/sh
# Cross-compile amd64+arm64, merge into a universal2 binary with lipo, then ad-hoc sign it.
set -e
mkdir -p dist
NAME=rockchip-flash-tool-cli
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o "dist/${NAME}-amd64" .
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o "dist/${NAME}-arm64" .
lipo -create -output "dist/${NAME}" "dist/${NAME}-amd64" "dist/${NAME}-arm64"
rm -f "dist/${NAME}-amd64" "dist/${NAME}-arm64"
codesign -s - --force "dist/${NAME}"   # ad-hoc signature, mitigates Gatekeeper
echo "Generated dist/${NAME}"
lipo -info "dist/${NAME}"

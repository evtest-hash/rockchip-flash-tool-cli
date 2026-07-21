#!/bin/sh
# 交叉编译 amd64+arm64 并用 lipo 合成 universal2,再 ad-hoc 签名。
set -e
mkdir -p dist
NAME=rockchip-flash-tool-cli
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o "dist/${NAME}-amd64" .
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o "dist/${NAME}-arm64" .
lipo -create -output "dist/${NAME}" "dist/${NAME}-amd64" "dist/${NAME}-arm64"
rm -f "dist/${NAME}-amd64" "dist/${NAME}-arm64"
codesign -s - --force "dist/${NAME}"   # ad-hoc 签名,缓解 Gatekeeper
echo "已生成 dist/${NAME}"
lipo -info "dist/${NAME}"

#!/bin/sh
# Build on a native Linux host using the system libusb development package.
set -eu
cd "$(dirname "$0")/.."

case "$(uname -s)-$(uname -m)" in
    Linux-aarch64|Linux-arm64) arch=arm64; goarch=arm64 ;;
    Linux-x86_64) arch=x86_64; goarch=amd64 ;;
    *) echo "Expected a Linux arm64 or x86_64 builder" >&2; exit 1 ;;
esac

name=rockchip-flash-tool-cli
version=${1:-dev}
mkdir -p dist
CGO_ENABLED=1 GOOS=linux GOARCH="$goarch" go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o "dist/$name" .

cd dist
archive="$name-linux-$arch.tar.xz"
tar -cJf "$archive" "$name"
sha256sum "$archive" > "$archive.sha256"
echo "Generated dist/$archive (version $version)"

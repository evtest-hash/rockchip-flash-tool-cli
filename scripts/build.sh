#!/bin/sh
# Build a release binary and ad-hoc sign it.
# Usage: build.sh [version]  (version is stamped in; defaults to "dev")
#
# The tool talks to USB through libusb, so cgo is required. Release builds use
# the "staticusb" tag to link libusb from its static archive, producing a binary
# that runs on a machine with no Homebrew installed. (libusb is LGPL-2.1:
# shipping a statically linked binary carries the obligation to make relinking
# possible.)
#
# A universal2 binary needs a libusb archive for BOTH architectures. Homebrew
# installs only the host architecture, so this script emits a universal binary
# when it finds an x86_64 archive and a host-only one otherwise, saying which.
set -e

NAME=rockchip-flash-tool-cli
VERSION="${1:-dev}"
LDFLAGS="-s -w -X main.version=${VERSION}"
# LIBUSB_A: static archive to link; LIBUSB_INCLUDE: its headers. Default to
# Homebrew for local dev; CI overrides both to point at a universal archive.
LIBUSB_A="${LIBUSB_A:-/opt/homebrew/lib/libusb-1.0.a}"
LIBUSB_INCLUDE="${LIBUSB_INCLUDE:-/opt/homebrew/include}"
HOST_ARCH=$(uname -m | sed 's/x86_64/amd64/')

mkdir -p dist

if [ ! -f "$LIBUSB_A" ]; then
	echo "error: libusb static archive not found at $LIBUSB_A" >&2
	echo "       install it with 'brew install libusb', or set LIBUSB_A" >&2
	exit 1
fi

# link_static.go carries only the frameworks; the archive path and headers come
# through cgo's environment, so the same tag links brew's arm64 archive locally
# or a universal archive in CI. clang -arch picks the matching slice from a fat
# archive, so one CGO_LDFLAGS value serves both cross-builds.
export CGO_CFLAGS="-I${LIBUSB_INCLUDE}/libusb-1.0"
export CGO_LDFLAGS="${LIBUSB_A}"

build_arch() {
	arch=$1
	CGO_ENABLED=1 GOOS=darwin GOARCH="$arch" \
		go build -tags staticusb -ldflags "$LDFLAGS" -o "dist/${NAME}-${arch}" .
}

build_arch "$HOST_ARCH"

# Cross-building the other architecture needs a libusb archive containing it.
OTHER=amd64
[ "$HOST_ARCH" = "amd64" ] && OTHER=arm64
OTHER_MACH=x86_64
[ "$OTHER" = "arm64" ] && OTHER_MACH=arm64

if lipo -info "$LIBUSB_A" 2>/dev/null | grep -q "$OTHER_MACH"; then
	build_arch "$OTHER"
	lipo -create -output "dist/${NAME}" "dist/${NAME}-${HOST_ARCH}" "dist/${NAME}-${OTHER}"
	rm -f "dist/${NAME}-${HOST_ARCH}" "dist/${NAME}-${OTHER}"
else
	echo "note: $LIBUSB_A has no ${OTHER_MACH} slice — building ${HOST_ARCH} only." >&2
	echo "      for a universal2 binary, provide a universal libusb archive via LIBUSB_A." >&2
	mv "dist/${NAME}-${HOST_ARCH}" "dist/${NAME}"
fi

codesign -s - --force "dist/${NAME}" # ad-hoc signature, mitigates Gatekeeper
echo "Generated dist/${NAME} (version ${VERSION})"
lipo -info "dist/${NAME}"
otool -L "dist/${NAME}" | grep -qi libusb && {
	echo "error: binary still links libusb dynamically" >&2
	exit 1
}
echo "No external libusb dependency."

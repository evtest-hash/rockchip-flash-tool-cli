#!/bin/sh
# Build a universal (arm64 + x86_64) static libusb archive from source.
#
# Homebrew installs only the host architecture's libusb, so a universal2 binary
# cannot be linked from it. This builds both slices from a pinned source tarball
# and lipos them into one archive, and copies the (arch-independent) headers.
#
# Output (under $OUT, default ./.libusb):
#   $OUT/lib/libusb-1.0.a   universal static archive
#   $OUT/include/libusb-1.0/libusb.h
#
# Point the build at it with:
#   LIBUSB_A=$OUT/lib/libusb-1.0.a LIBUSB_INCLUDE=$OUT/include scripts/build.sh
set -e

VERSION="${LIBUSB_VERSION:-1.0.27}"
OUT="${1:-$(pwd)/.libusb}"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

echo "Building universal libusb $VERSION -> $OUT"
url="https://github.com/libusb/libusb/releases/download/v${VERSION}/libusb-${VERSION}.tar.bz2"
curl -fsSL "$url" | tar -xj -C "$WORK"
src="$WORK/libusb-${VERSION}"

build_slice() {
	arch=$1     # arm64 | x86_64
	host=$2     # aarch64-apple-darwin | x86_64-apple-darwin
	dst="$WORK/build-$arch"
	mkdir -p "$dst"
	( cd "$dst" && "$src/configure" \
		--host="$host" \
		--disable-shared --enable-static --disable-udev \
		CC="clang -arch $arch" \
		>/dev/null )
	make -C "$dst" -j"$(sysctl -n hw.ncpu)" >/dev/null
	echo "$dst/libusb/.libs/libusb-1.0.a"
}

arm=$(build_slice arm64 aarch64-apple-darwin)
x86=$(build_slice x86_64 x86_64-apple-darwin)

mkdir -p "$OUT/lib" "$OUT/include/libusb-1.0"
lipo -create -output "$OUT/lib/libusb-1.0.a" "$arm" "$x86"
cp "$src/libusb/libusb.h" "$OUT/include/libusb-1.0/libusb.h"

echo "Universal archive:"
lipo -info "$OUT/lib/libusb-1.0.a"

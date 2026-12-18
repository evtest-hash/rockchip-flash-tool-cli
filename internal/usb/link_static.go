//go:build darwin && staticusb

package usb

// Release builds link libusb statically so the binary runs on a machine that
// has never seen Homebrew. The darwin backend of libusb sits on IOKit and
// CoreFoundation, which must be linked alongside the archive.
//
// The archive path and headers are NOT hardcoded here: the build passes them
// through CGO_CFLAGS / CGO_LDFLAGS (see scripts/build.sh), so the same tag can
// link Homebrew's arm64 archive for local dev or a hand-built universal archive
// in CI. Only the frameworks — which are the same everywhere — stay here.
//
// Note that libusb is LGPL-2.1: distributing a statically linked binary
// carries the obligation to make relinking possible.

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation -framework Security
*/
import "C"

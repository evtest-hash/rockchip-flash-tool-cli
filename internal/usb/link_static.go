//go:build staticusb

package usb

// Release builds link libusb statically so the binary runs on a machine that
// has never seen Homebrew. The darwin backend of libusb sits on IOKit and
// CoreFoundation, which must be linked alongside the archive.
//
// Note that libusb is LGPL-2.1: distributing a statically linked binary
// carries the obligation to make relinking possible.

/*
#cgo CFLAGS: -I/opt/homebrew/include
#cgo LDFLAGS: /opt/homebrew/lib/libusb-1.0.a -framework IOKit -framework CoreFoundation -framework Security
*/
import "C"

//go:build !staticusb

package usb

// Development builds link libusb dynamically, which needs it installed
// (brew install libusb). Release builds use the staticusb tag instead so the
// shipped binary carries no external dependency.

/*
#cgo CFLAGS: -I/opt/homebrew/include
#cgo LDFLAGS: -L/opt/homebrew/lib -lusb-1.0
*/
import "C"

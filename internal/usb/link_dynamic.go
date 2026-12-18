//go:build !darwin || !staticusb

package usb

// Linux uses the system libusb. macOS development builds use Homebrew.

/*
#cgo linux pkg-config: libusb-1.0
#cgo darwin CFLAGS: -I/opt/homebrew/include/libusb-1.0 -I/usr/local/include/libusb-1.0
#cgo darwin LDFLAGS: -L/opt/homebrew/lib -L/usr/local/lib -lusb-1.0
*/
import "C"

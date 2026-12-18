// Package usb is a minimal cgo binding to the handful of libusb entry points
// this tool needs. It is deliberately not a general-purpose wrapper: keeping
// the surface tiny keeps the C boundary auditable, and avoids depending on a
// third-party binding for something on a production line's critical path.
//
// Devices are addressed by bus number plus USB port chain — the physical
// socket path. Port chains survive re-enumeration, mode switches and replug,
// whereas USB addresses are reassigned and can swap between two identical
// boards. Addresses only guard against a change after selection.
package usb

/*
#include <libusb.h>
*/
import "C"

import (
	"errors"
	"fmt"
	"time"
	"unsafe"
)

// maxPortDepth is the USB spec's limit of 7 tiers, with headroom.
const maxPortDepth = 8

// Info describes one attached device. It holds no C pointers, so it stays
// valid after the underlying libusb device list is freed.
type Info struct {
	Bus     uint8
	Address uint8
	Ports   []uint8
	VID     uint16
	PID     uint16
	BCDUSB  uint16
}

// Maskrom reports whether the device is in maskrom (bootrom) mode rather than
// running a downloaded loader.
//
// Rockchip encodes the stage in bcdUSB's low bit: 0x0200 = maskrom,
// 0x0201 = loader. Verified both against upgrade_tool's own LD output on real
// hardware and against its disassembly, where the wait-for-mode helper maps
// bcdUSB&1==0 to the mode whose progress banner is "Wait For Maskrom Start".
func (i Info) Maskrom() bool { return i.BCDUSB&1 == 0 }

// SamePort reports whether two devices occupy the same physical socket.
func (i Info) SamePort(o Info) bool {
	if i.Bus != o.Bus || len(i.Ports) != len(o.Ports) {
		return false
	}
	for k := range i.Ports {
		if i.Ports[k] != o.Ports[k] {
			return false
		}
	}
	return true
}

func (i Info) sameEnumeration(want Info) bool {
	return i.SamePort(want) && i.VID == want.VID && i.PID == want.PID &&
		i.Address != 0 && i.Address == want.Address && i.BCDUSB == want.BCDUSB
}

type Context struct{ ctx *C.libusb_context }

func NewContext() (*Context, error) {
	var ctx *C.libusb_context
	if rc := C.libusb_init(&ctx); rc != 0 {
		return nil, errf(rc, "libusb_init")
	}
	return &Context{ctx: ctx}, nil
}

func (c *Context) Close() {
	if c.ctx != nil {
		C.libusb_exit(c.ctx)
		c.ctx = nil
	}
}

// List enumerates devices matching vid. A vid of 0 matches everything.
func (c *Context) List(vid uint16) ([]Info, error) {
	var list **C.libusb_device
	n := C.libusb_get_device_list(c.ctx, &list)
	if n < 0 {
		return nil, errf(C.int(n), "libusb_get_device_list")
	}
	defer C.libusb_free_device_list(list, 1)

	var out []Info
	for _, d := range unsafe.Slice(list, int(n)) {
		info, ok := describe(d, vid)
		if ok {
			out = append(out, info)
		}
	}
	return out, nil
}

func describe(d *C.libusb_device, vid uint16) (Info, bool) {
	var desc C.struct_libusb_device_descriptor
	if C.libusb_get_device_descriptor(d, &desc) != 0 {
		return Info{}, false
	}
	if vid != 0 && uint16(desc.idVendor) != vid {
		return Info{}, false
	}
	var ports [maxPortDepth]C.uint8_t
	np := C.libusb_get_port_numbers(d, &ports[0], C.int(maxPortDepth))
	if np <= 0 {
		return Info{}, false // root hubs and anything we cannot address
	}
	chain := make([]uint8, np)
	for i := range chain {
		chain[i] = uint8(ports[i])
	}
	return Info{
		Bus:     uint8(C.libusb_get_bus_number(d)),
		Address: uint8(C.libusb_get_device_address(d)),
		Ports:   chain,
		VID:     uint16(desc.idVendor),
		PID:     uint16(desc.idProduct),
		BCDUSB:  uint16(desc.bcdUSB),
	}, true
}

var ErrNotFound = errors.New("no device at that bus/port")

// Handle is an opened device with its bulk endpoints resolved.
type Handle struct {
	h       *C.libusb_device_handle
	iface   C.int
	claimed bool
	epIn    uint8
	epOut   uint8
	Info    Info
}

// Open checks that the socket still holds the exact enumeration just selected.
// Callers must take a fresh snapshot after an expected mode change.
//
// class/sub/proto select the interface to bind: Rockchip's rockusb interface is
// vendor class 0xFF, subclass 6, protocol 5 in both maskrom and loader mode.
func (c *Context) Open(want Info, class, sub, proto uint8) (*Handle, error) {
	var list **C.libusb_device
	n := C.libusb_get_device_list(c.ctx, &list)
	if n < 0 {
		return nil, errf(C.int(n), "libusb_get_device_list")
	}
	defer C.libusb_free_device_list(list, 1)

	for _, d := range unsafe.Slice(list, int(n)) {
		info, ok := describe(d, 0)
		if !ok || !info.sameEnumeration(want) {
			continue
		}
		return openDevice(d, info, class, sub, proto)
	}
	return nil, ErrNotFound
}

func openDevice(d *C.libusb_device, info Info, class, sub, proto uint8) (*Handle, error) {
	iface, in, out, err := findInterface(d, class, sub, proto)
	if err != nil {
		return nil, err
	}
	var h *C.libusb_device_handle
	if rc := C.libusb_open(d, &h); rc != 0 {
		return nil, errf(rc, "libusb_open")
	}
	return &Handle{h: h, iface: C.int(iface), epIn: in, epOut: out, Info: info}, nil
}

func findInterface(d *C.libusb_device, class, sub, proto uint8) (iface int, in, out uint8, err error) {
	var cfg *C.struct_libusb_config_descriptor
	if rc := C.libusb_get_active_config_descriptor(d, &cfg); rc != 0 {
		return 0, 0, 0, errf(rc, "libusb_get_active_config_descriptor")
	}
	defer C.libusb_free_config_descriptor(cfg)

	for _, itf := range unsafe.Slice(cfg._interface, int(cfg.bNumInterfaces)) {
		for _, a := range unsafe.Slice(itf.altsetting, int(itf.num_altsetting)) {
			if uint8(a.bInterfaceClass) != class ||
				uint8(a.bInterfaceSubClass) != sub ||
				uint8(a.bInterfaceProtocol) != proto {
				continue
			}
			var epIn, epOut uint8
			for _, e := range unsafe.Slice(a.endpoint, int(a.bNumEndpoints)) {
				addr := uint8(e.bEndpointAddress)
				if addr&0x80 != 0 {
					epIn = addr
				} else {
					epOut = addr
				}
			}
			return int(a.bInterfaceNumber), epIn, epOut, nil
		}
	}
	return 0, 0, 0, fmt.Errorf("no interface with class %02X/%02X/%02X", class, sub, proto)
}

// Claim takes the interface. Control transfers work without it, but bulk
// transfers do not.
func (h *Handle) Claim() error {
	if h.claimed {
		return nil
	}
	if rc := C.libusb_claim_interface(h.h, h.iface); rc != 0 {
		return errf(rc, "libusb_claim_interface")
	}
	h.claimed = true
	return nil
}

func (h *Handle) Close() {
	if h.h == nil {
		return
	}
	if h.claimed {
		C.libusb_release_interface(h.h, h.iface)
		h.claimed = false
	}
	C.libusb_close(h.h)
	h.h = nil
}

// Control issues a control transfer and requires the full length to move.
func (h *Handle) Control(reqType, req uint8, value, index uint16, data []byte, timeout time.Duration) error {
	var p *C.uchar
	if len(data) > 0 {
		p = (*C.uchar)(unsafe.Pointer(&data[0]))
	}
	rc := C.libusb_control_transfer(h.h, C.uint8_t(reqType), C.uint8_t(req),
		C.uint16_t(value), C.uint16_t(index), p, C.uint16_t(len(data)), C.uint(ms(timeout)))
	if rc < 0 {
		return errf(rc, "libusb_control_transfer")
	}
	if int(rc) != len(data) {
		return fmt.Errorf("control transfer moved %d of %d bytes", rc, len(data))
	}
	return nil
}

// maxBulkChunk matches xrock's usb_bulk_send, which caps a single transfer at
// 128 KiB and loops.
const maxBulkChunk = 128 * 1024

// BulkOut writes the whole buffer, in transfers of at most maxBulkChunk.
func (h *Handle) BulkOut(data []byte, timeout time.Duration) error {
	for sent := 0; sent < len(data); {
		end := sent + maxBulkChunk
		if end > len(data) {
			end = len(data)
		}
		n, err := h.bulk(h.epOut, data[sent:end], timeout)
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("bulk out stalled with no progress")
		}
		sent += n
	}
	return nil
}

// BulkIn reads exactly len(buf) bytes.
func (h *Handle) BulkIn(buf []byte, timeout time.Duration) error {
	for got := 0; got < len(buf); {
		n, err := h.bulk(h.epIn, buf[got:], timeout)
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("bulk in stalled with no progress")
		}
		got += n
	}
	return nil
}

func (h *Handle) bulk(ep uint8, buf []byte, timeout time.Duration) (int, error) {
	var transferred C.int
	rc := C.libusb_bulk_transfer(h.h, C.uchar(ep),
		(*C.uchar)(unsafe.Pointer(&buf[0])), C.int(len(buf)), &transferred, C.uint(ms(timeout)))
	if rc != 0 {
		return int(transferred), errf(rc, "libusb_bulk_transfer")
	}
	return int(transferred), nil
}

// defaultTimeout backstops a caller that passes a non-positive deadline. libusb
// reads 0 as "wait forever", which turns a device that has stopped answering
// into a silent hang with no output and no error — the one failure mode this
// package must not have. Callers pick their own protocol-appropriate deadline
// (see rkusb); this only guarantees that one exists.
const defaultTimeout = 30 * time.Second

func ms(d time.Duration) int64 {
	if d <= 0 {
		d = defaultTimeout
	}
	return d.Milliseconds()
}

func errf(rc C.int, op string) error {
	return fmt.Errorf("%s: %s (%d)", op, C.GoString(C.libusb_error_name(rc)), int(rc))
}

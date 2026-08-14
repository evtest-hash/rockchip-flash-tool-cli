package device

import (
	"fmt"
	"strconv"
	"strings"
)

// ID is the device identity shared verbatim with the DDR CLI, so a caller can
// pass one opaque string to both tools without translating between addressing
// schemes:
//
//	002-1.4-2207-350E-NA
//	 │   │    │    │   └ serial number ("NA" when the board reports none, as in maskrom)
//	 │   │    │    └ PID
//	 │   │    └ VID
//	 │   └ port chain (hub port path)
//	 └ bus number
//
// The second field is deliberately the PORT CHAIN and not the USB address:
// addresses are reassigned on every re-enumeration, so two boards of the same
// model can swap them and produce identical-looking ids for different hardware.
// A port chain is stable across re-enumeration, across maskrom->loader->Linux
// transitions, and across physical replug into the same socket.
type ID struct {
	Bus    uint8
	Ports  []uint8
	VID    uint16
	PID    uint16
	Serial string // "NA" when the board reports no serial number
}

const noSerial = "NA"

// ParseID parses the shared id format. Every field is validated; there is no
// lenient path, because a mis-parsed id would silently address another board.
func ParseID(s string) (ID, error) {
	f := strings.Split(s, "-")
	if len(f) != 5 {
		return ID{}, fmt.Errorf("device id %q: want 5 dash-separated fields (bus-ports-vid-pid-serial), got %d", s, len(f))
	}

	bus, err := strconv.ParseUint(f[0], 10, 8)
	if err != nil {
		return ID{}, fmt.Errorf("device id %q: bad bus number %q", s, f[0])
	}

	if f[1] == "" {
		return ID{}, fmt.Errorf("device id %q: empty port chain", s)
	}
	var ports []uint8
	for _, p := range strings.Split(f[1], ".") {
		n, err := strconv.ParseUint(p, 10, 8)
		if err != nil {
			return ID{}, fmt.Errorf("device id %q: bad port %q", s, p)
		}
		// USB hub ports are 1-based; a 0 means the chain was built wrong.
		if n == 0 {
			return ID{}, fmt.Errorf("device id %q: port 0 is not a valid hub port", s)
		}
		ports = append(ports, uint8(n))
	}

	vid, err := strconv.ParseUint(f[2], 16, 16)
	if err != nil {
		return ID{}, fmt.Errorf("device id %q: bad VID %q", s, f[2])
	}
	pid, err := strconv.ParseUint(f[3], 16, 16)
	if err != nil {
		return ID{}, fmt.Errorf("device id %q: bad PID %q", s, f[3])
	}

	if f[4] == "" || strings.TrimSpace(f[4]) != f[4] {
		return ID{}, fmt.Errorf("device id %q: bad serial %q", s, f[4])
	}

	return ID{Bus: uint8(bus), Ports: ports, VID: uint16(vid), PID: uint16(pid), Serial: f[4]}, nil
}

func (id ID) String() string {
	ports := make([]string, len(id.Ports))
	for i, p := range id.Ports {
		ports[i] = strconv.Itoa(int(p))
	}
	return fmt.Sprintf("%03d-%s-%04X-%04X-%s",
		id.Bus, strings.Join(ports, "."), id.VID, id.PID, id.Serial)
}

// IDOf renders the shared id for a device.
func IDOf(d Device) ID {
	serial := d.SerialNo
	if serial == "" {
		serial = noSerial
	}
	return ID{Bus: d.Bus, Ports: d.Ports, VID: d.VID, PID: d.PID, Serial: serial}
}

// SamePort reports whether two ids name the same physical socket, ignoring
// which board happens to be plugged into it. Selection matches on this first
// and then confirms VID/PID separately, so "wrong board in the right socket"
// can be reported as exactly that.
func (id ID) SamePort(o ID) bool {
	if id.Bus != o.Bus || len(id.Ports) != len(o.Ports) {
		return false
	}
	for i := range id.Ports {
		if id.Ports[i] != o.Ports[i] {
			return false
		}
	}
	return true
}

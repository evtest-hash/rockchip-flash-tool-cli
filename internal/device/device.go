// Package device describes an attached Rockchip board.
package device

type Mode string

const (
	Maskrom Mode = "Maskrom"
	Loader  Mode = "Loader"
)

type Device struct {
	// Bus and Ports are the physical socket: the USB bus number and the hub
	// port chain leading to the board. This is the addressing key everywhere —
	// it survives re-enumeration and mode switches, whereas USB addresses are
	// reassigned and can swap between two identical boards.
	Bus   uint8
	Ports []uint8

	VID  uint16
	PID  uint16
	Mode Mode
	// SerialNo is empty in maskrom, where the board has no serial to report.
	SerialNo string
}

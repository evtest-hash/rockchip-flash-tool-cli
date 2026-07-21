// Package device parses upgrade_tool's LD device-list output.
package device

import (
	"regexp"
	"strconv"
)

type Mode string

const (
	Maskrom Mode = "Maskrom"
	Loader  Mode = "Loader"
)

type Device struct {
	DevNo int
	VID   uint16
	PID   uint16
	Mode  Mode
}

// Real upgrade_tool LD lines are tab-separated and prefix the mode with
// "Mode=" (e.g. "...LocationID=211\tMode=Maskrom\tSerialNo="); some builds
// omit the "Mode=" prefix. The (?:Mode=)? keeps both forms matching.
var ldRe = regexp.MustCompile(
	`DevNo=(\d+)\s+Vid=0x([0-9a-fA-F]+),\s*Pid=0x([0-9a-fA-F]+),\s*LocationID=\w+\s+(?:Mode=)?(Maskrom|Loader)`)

// ParseLD parses all device lines from LD output. Returns an empty slice if none match.
func ParseLD(output string) []Device {
	var out []Device
	for _, m := range ldRe.FindAllStringSubmatch(output, -1) {
		devNo, _ := strconv.Atoi(m[1])
		vid, _ := strconv.ParseUint(m[2], 16, 16)
		pid, _ := strconv.ParseUint(m[3], 16, 16)
		out = append(out, Device{
			DevNo: devNo,
			VID:   uint16(vid),
			PID:   uint16(pid),
			Mode:  Mode(m[4]),
		})
	}
	return out
}

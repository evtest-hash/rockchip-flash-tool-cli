// Command rockchip-flash-tool-cli: flash a Rockchip board over USB (macOS and Linux).
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"github.com/focalcrest/rockchip-flash-tool-cli/internal/chipdb"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/device"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/image"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/resource"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/rkusb"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/usb"
)

// Exit codes. 0/2/3/5/6 keep the meanings callers already map their verdicts
// onto; new conditions get new codes rather than overloading existing ones.
const (
	exitOK          = 0
	exitInternal    = 1 // usage or internal error
	exitNoDevice    = 2 // nothing attached, or the chip is not supported
	exitBadImage    = 3 // image unreadable
	exitBadFormat   = 4 // image format not supported by this tool
	exitNoLoader    = 5 // no loader for this chip
	exitFlashFailed = 6 // the write itself failed
	// exitDeviceAbsent: a specific board was requested with -device and could
	// not be uniquely addressed. Distinct from exitNoDevice on purpose — "the
	// board at this station is missing" is a station-level fault, while "no
	// boards at all" points at the whole machine.
	exitDeviceAbsent = 8
)

type flasher interface {
	ListDevices() ([]device.Device, error)
	SelectDevice(device.Device) error
	DownloadBoot(chipdb.Entry) error
	Probe() error
	WriteImage(string) error
	Reset() error
}

// options are the only knobs exposed. They exist so an external orchestrator
// can flash several boards concurrently — one process per board. This tool
// itself stays strictly single-device.
type options struct {
	// device is the id of the board to flash (see -list). Empty means "the only
	// attached board"; with more than one attached it is an error rather than an
	// arbitrary choice.
	device string
	// nil means omitted. An empty value supplied by a script must fail closed.
	usbAddress     *string
	selectionError string
	list           bool
	json           bool
	// probe exercises everything up to the loader handoff and one command
	// round-trip, then stops without writing. It answers "can this station
	// talk to this board" without consuming the board.
	probe bool
	debug bool
	// db performs only the loader handoff, like rkdeveloptool's "db". The
	// write path never downloads a loader on its own: "wl" does not, so
	// neither does this.
	db bool
}

func (opts *options) registerFlags(fs *flag.FlagSet) {
	// Finish parsing even on a bad selection so a later -json still applies.
	fs.Func("device", "id of the board to flash (see -list)", func(v string) error {
		if v == "" || opts.device != "" {
			opts.selectionError = "-device requires a nonempty ID and may only be supplied once"
		}
		opts.device = v
		return nil
	})
	fs.Func("usb-address", "expected USB address (1-127)", func(v string) error {
		if opts.usbAddress != nil {
			opts.selectionError = "-usb-address may only be supplied once"
		}
		opts.usbAddress = &v
		return nil
	})
	fs.BoolVar(&opts.list, "list", false, "list attached boards")
	fs.BoolVar(&opts.probe, "probe", false, "check the board responds, without writing anything")
	fs.BoolVar(&opts.debug, "debug", false, "trace every USB operation to stderr")
	fs.BoolVar(&opts.db, "db", false, "hand the board its loader and stop (maskrom only)")
	fs.BoolVar(&opts.json, "json", false, "emit newline-delimited JSON")
}

var version = "dev"

const usageText = `rockchip-flash-tool-cli — flash a Rockchip board over USB (macOS and Linux).

Give it one raw disk image; it detects the board, and if the board is in maskrom
it downloads the matching loader first, then writes the image and resets — all in
one command. Talks the Rockchip USB protocol directly; no external tool required.

Usage:
  rockchip-flash-tool-cli [-device <id> [-usb-address <n>]] [-json] <image>
  rockchip-flash-tool-cli -list [-json]
  rockchip-flash-tool-cli -version | -h

Done automatically:
  - detect the board and identify the chip by USB PID
  - in maskrom, download the matching loader first
  - write the raw image (from LBA 0) and reset

Options:
  -device <id>  board to flash, as bus-portchain-VID-PID-serial
                (e.g. 002-1.4-2207-350E-NA). Required when more than one
                board is attached; the tool never picks one for you.
  -usb-address <n>
                require the selected board's current USB address (decimal 1-127)
                from -list -json or DDR returnedAddress. Requires -device.
  -list         print attached boards, one per line: <id> <chip> <mode>
  -json         emit newline-delimited JSON instead of plain text
  -debug        trace every USB operation to stderr
  -db           only hand the board its loader, then stop (diagnostic)
  -probe        only confirm the board answers a command, then stop (diagnostic)

Concurrency:
  Run one process per board, each with its own -device. Instances share no
  state: loaders come from the embedded filesystem, nothing is written to
  disk, no locks are taken, and the image file is only ever read.

Exit codes:
  0 success                        1 usage/internal error
  2 no device / unsupported chip   3 image unreadable
  4 image format not supported     5 loader not found
  6 flash failed                   8 requested board absent or changed

Example:
  rockchip-flash-tool-cli ./rootfs.img
  rockchip-flash-tool-cli -device 002-1.4-2207-350E-NA ./rootfs.img
`

func main() {
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "-version", "--version", "version":
			fmt.Println("rockchip-flash-tool-cli", version)
			return
		case "-h", "--help", "help":
			fmt.Print(usageText)
			return
		}
	}
	flag.Usage = func() { fmt.Fprint(os.Stderr, usageText) }
	var opts options
	opts.registerFlags(flag.CommandLine)
	flag.Parse()
	if flag.NArg() < 1 && !opts.list && !opts.probe && !opts.db && opts.selectionError == "" {
		flag.Usage()
		os.Exit(exitInternal)
	}

	out := newReporter(os.Stdout, opts.json)
	out.listing = opts.list || opts.probe
	var trace rkusb.Logger
	if opts.debug {
		trace = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "[debug] "+format+"\n", args...)
		}
	}
	tl, err := newNative(out.progress, trace)
	if err != nil {
		out.result(exitInternal, fmt.Sprintf("initialization failed: %v", err))
		os.Exit(exitInternal)
	}
	code := run(flag.Args(), tl, out, opts)
	tl.Close()
	out.result(code, "")
	os.Exit(code)
}

func embeddedRKBin() (fs.FS, error) { return resource.RKBin() }

func run(args []string, tl flasher, out *reporter, opts options) int {
	if opts.selectionError != "" {
		return out.fail(exitInternal, "%s", opts.selectionError)
	}
	var expected uint64
	if opts.usbAddress != nil {
		addr, err := strconv.ParseUint(*opts.usbAddress, 10, 7)
		if err != nil || addr == 0 || opts.device == "" || opts.list {
			return out.fail(exitInternal, "-usb-address requires a decimal address (1-127) and -device, without -list")
		}
		expected = addr
	}
	// Go stops parsing flags at the first positional argument. Reject trailing
	// options so a misplaced -device or -usb-address can never be ignored.
	diagnostic := opts.list || opts.probe || opts.db
	if diagnostic && len(args) != 0 || !diagnostic && len(args) != 1 {
		return out.fail(exitInternal, "place all options before the image path and omit the image for diagnostics")
	}
	if opts.list {
		return listDevices(tl, out)
	}

	var img string
	if !diagnostic {
		img = args[0]
		if _, err := os.Stat(img); err != nil {
			return out.fail(exitBadImage, "image is not readable (%s)", img)
		}
		absImg, err := filepath.Abs(img)
		if err != nil {
			return out.fail(exitBadImage, "could not resolve image path (%s): %v", img, err)
		}
		img = absImg

		// Only raw images are supported: writing an RK firmware container needs
		// partition-table and IDB handling this tool deliberately does not do.
		if format, _ := image.Detect(img); format == image.RK {
			return out.fail(exitBadFormat,
				"%s is an RK firmware container (RKFW/RKAF); this tool writes raw disk images only", img)
		}
	}

	devs, err := tl.ListDevices()
	if err != nil {
		return out.fail(exitNoDevice, "device scan failed: %v", err)
	}
	if len(devs) == 0 {
		return out.fail(exitNoDevice, "no board detected — put it in maskrom or loader mode and check the USB connection")
	}
	dev, code := pickDevice(devs, opts.device, out)
	if code != exitOK {
		return code
	}

	if expected != 0 && dev.Address != uint8(expected) {
		return out.fail(exitDeviceAbsent, "board %s USB address changed (expected %d, found %d)", opts.device, expected, dev.Address)
	}

	chip, ok := chipdb.ByPID(dev.PID)
	if !ok {
		return out.fail(exitNoDevice, "unsupported or unidentifiable chip (PID=0x%04X)", dev.PID)
	}

	if err := tl.SelectDevice(dev); err != nil {
		if errors.Is(err, usb.ErrNotFound) {
			return out.fail(exitDeviceAbsent, "board %s disappeared or changed before open", device.IDOf(dev))
		}
		return out.fail(exitNoDevice, "could not open the board: %v", err)
	}
	out.device(device.IDOf(dev).String(), chip.Name, string(dev.Mode), img, dev.Address)

	// -db and -probe are standalone diagnostic commands that stop early.
	if opts.db {
		if err := tl.DownloadBoot(chip); err != nil {
			return out.fail(exitNoLoader, "loader handoff failed: %v", err)
		}
		out.probed(device.IDOf(dev).String(), chip.Name)
		return exitOK
	}
	if opts.probe {
		// Stop here: the storage has not been touched. Power-cycling returns
		// the board to maskrom.
		if err := tl.Probe(); err != nil {
			return out.fail(exitFlashFailed, "board did not respond to a command: %v", err)
		}
		out.probed(device.IDOf(dev).String(), chip.Name)
		return exitOK
	}

	// Default: the whole flash in one command, as the original tool did. A
	// maskrom board has no flash driver yet, so it is handed the matching loader
	// first; a board already in loader mode is written directly.
	if dev.Mode == device.Maskrom {
		if err := tl.DownloadBoot(chip); err != nil {
			return out.fail(exitNoLoader, "loader handoff failed: %v", err)
		}
	}
	if err := tl.WriteImage(img); err != nil {
		return out.fail(exitFlashFailed, "flash failed: %v", err)
	}
	if err := tl.Reset(); err != nil {
		out.warn("reset command did not succeed: %v", err)
	}
	return exitOK
}

// listDevices prints attached boards so a caller can fan out one process per
// board. Plain output is one tab-separated line each, with no header.
func listDevices(tl flasher, out *reporter) int {
	devs, err := tl.ListDevices()
	if err != nil {
		return out.fail(exitNoDevice, "device scan failed: %v", err)
	}
	for _, d := range devs {
		name := fmt.Sprintf("PID=0x%04X", d.PID)
		if chip, ok := chipdb.ByPID(d.PID); ok {
			name = chip.Name
		}
		out.listed(device.IDOf(d).String(), name, string(d.Mode), d.Address)
	}
	return exitOK
}

// pickDevice resolves which board to flash.
//
// There is deliberately no fallback path: if -device names a board that cannot
// be uniquely identified among those attached, this fails. Falling back to
// "the first device" would, under concurrent invocation, pile every station
// onto whichever board happened to enumerate first — and unlike a bad read, a
// misdirected flash destroys the wrong board's storage.
func pickDevice(devs []device.Device, want string, out *reporter) (device.Device, int) {
	if want == "" {
		if len(devs) > 1 {
			return device.Device{}, out.fail(exitInternal,
				"%d boards attached — pass -device <id> to choose one (-list shows them)", len(devs))
		}
		return devs[0], exitOK
	}

	id, err := device.ParseID(want)
	if err != nil {
		return device.Device{}, out.fail(exitInternal, "%v", err)
	}

	var atPort []device.Device
	for _, d := range devs {
		if device.IDOf(d).SamePort(id) {
			atPort = append(atPort, d)
		}
	}

	switch len(atPort) {
	case 0:
		return device.Device{}, out.fail(exitDeviceAbsent,
			"board %s is not attached — -list shows what is", want)
	case 1:
		if d := atPort[0]; d.VID == id.VID && d.PID == id.PID {
			return d, exitOK
		}
		return device.Device{}, out.fail(exitDeviceAbsent,
			"board %s is not attached: that socket holds VID=%04X PID=%04X, not VID=%04X PID=%04X",
			want, atPort[0].VID, atPort[0].PID, id.VID, id.PID)
	default:
		return device.Device{}, out.fail(exitDeviceAbsent,
			"board %s is not uniquely addressable: %d attached boards share that socket path", want, len(atPort))
	}
}

// reporter renders progress and results as either human text or JSONL.
type reporter struct {
	w      io.Writer
	asJSON bool
	// listing suppresses the trailing PASS banner: -list answers a question,
	// it does not perform an operation whose success needs announcing.
	listing bool
	lastPct int
	failMsg string
}

func newReporter(w io.Writer, asJSON bool) *reporter {
	return &reporter{w: w, asJSON: asJSON, lastPct: -1}
}

func (r *reporter) emit(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	fmt.Fprintf(r.w, "%s\n", b)
}

func (r *reporter) device(id, chip, mode, img string, address uint8) {
	if r.asJSON {
		r.emit(map[string]any{"event": "device", "id": id, "usbAddress": address, "chip": chip, "mode": mode, "image": img})
		return
	}
	fmt.Fprintf(r.w, "Board: %s  Chip: %s  Mode: %s  Image: %s\n", id, chip, mode, img)
}

func (r *reporter) listed(id, chip, mode string, address uint8) {
	if r.asJSON {
		r.emit(map[string]any{"event": "board", "id": id, "usbAddress": address, "chip": chip, "mode": mode})
		return
	}
	fmt.Fprintf(r.w, "%s\t%s\t%s\n", id, chip, mode)
}

// progress reports the write as it advances. Percentages are derived from byte
// counts and emitted only when the whole-number percentage changes, so they are
// monotonic by construction — callers need no high-water mark of their own.
func (r *reporter) progress(written, total int64) {
	if total <= 0 {
		return
	}
	pct := int(written * 100 / total)
	if pct == r.lastPct {
		return
	}
	r.lastPct = pct
	if r.asJSON {
		r.emit(map[string]any{"event": "progress", "written": written, "total": total, "percent": pct})
		return
	}
	fmt.Fprintf(r.w, "\rWriting: %d%% (%d/%d bytes)", pct, written, total)
	if pct == 100 {
		fmt.Fprintln(r.w)
	}
}

func (r *reporter) probed(id, chip string) {
	if r.asJSON {
		r.emit(map[string]any{"event": "probe", "id": id, "chip": chip, "ok": true})
		return
	}
	fmt.Fprintf(r.w, "Board %s (%s) responded; storage untouched.\n", id, chip)
}

func (r *reporter) warn(format string, args ...any) {
	if r.asJSON {
		r.emit(map[string]any{"event": "warning", "message": fmt.Sprintf(format, args...)})
		return
	}
	fmt.Fprintf(r.w, "  warning: "+format+"\n", args...)
}

// failBanner prints the "FAIL" line in text mode. JSON mode carries the reason
// in the final result event instead.
func (r *reporter) failBanner(msg string) {
	if !r.asJSON {
		fmt.Fprintf(r.w, "===== FAIL: %s =====\n", msg)
	}
}

// fail records the reason and returns the exit code, so the final result event
// can carry the message that actually caused it.
func (r *reporter) fail(code int, format string, args ...any) int {
	r.failMsg = fmt.Sprintf(format, args...)
	r.failBanner(r.failMsg)
	return code
}

func (r *reporter) result(code int, msg string) {
	if msg != "" {
		r.failMsg = msg
	}
	if r.asJSON {
		ev := map[string]any{"event": "result", "ok": code == exitOK, "exit": code}
		if r.failMsg != "" {
			ev["error"] = r.failMsg
		}
		r.emit(ev)
		return
	}
	switch {
	case code != exitOK && msg != "":
		r.failBanner(msg) // init failures that bypassed run()/fail()
	case code == exitOK && !r.listing:
		fmt.Fprintln(r.w, "===== PASS =====")
	}
}

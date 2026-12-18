package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/focalcrest/rockchip-flash-tool-cli/internal/chipdb"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/device"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/usb"
)

type fakeTool struct {
	devs     []device.Device
	db, wl   bool
	rd       bool
	selected string // id of the board bound via SelectDevice, "" if never called
	probed   bool
	probeErr error
	openErr  error
}

func (f *fakeTool) ListDevices() ([]device.Device, error) { return f.devs, nil }
func (f *fakeTool) SelectDevice(d device.Device) error {
	f.selected = device.IDOf(d).String()
	return f.openErr
}
func (f *fakeTool) DownloadBoot(chipdb.Entry) error { f.db = true; return nil }
func (f *fakeTool) Probe() error                    { f.probed = true; return f.probeErr }
func (f *fakeTool) WriteImage(string) error         { f.wl = true; return nil }
func (f *fakeTool) Reset() error                    { f.rd = true; return nil }

func (f *fakeTool) touched() bool { return f.selected != "" || f.db || f.wl }

var errProbe = errors.New("no response")

func rawImage(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "raw.img")
	os.WriteFile(p, make([]byte, 4096), 0o644)
	return p
}

// twoBoards models the target rig: two boards in maskrom on two ports of the
// same hub. Different chips make it unmistakable which one was addressed.
func twoBoards() []device.Device {
	return []device.Device{
		{Bus: 2, Ports: []uint8{1, 1}, Address: 3, VID: 0x2207, PID: 0x350b, Mode: device.Maskrom}, // RK3588
		{Bus: 2, Ports: []uint8{1, 4}, Address: 4, VID: 0x2207, PID: 0x350a, Mode: device.Maskrom}, // RK3566
	}
}

const (
	boardA = "002-1.1-2207-350B-NA"
	boardB = "002-1.4-2207-350A-NA"
)

func textOut() (*reporter, *bytes.Buffer) {
	var buf bytes.Buffer
	return newReporter(&buf, false), &buf
}

// TestRun_SingleCommandAutoFlow is the tool's core UX, preserved from the
// original: one image, and a maskrom board is taken all the way through —
// download the loader, write, reset — with no separate steps for the caller.
func TestRun_SingleCommandAutoFlow(t *testing.T) {
	f := &fakeTool{devs: twoBoards()[:1]} // one board, in maskrom
	out, buf := textOut()

	code := run([]string{rawImage(t)}, f, out, options{})

	if code != exitOK {
		t.Fatalf("exit=%d want 0; output:\n%s", code, buf.String())
	}
	if !f.db || !f.wl || !f.rd {
		t.Fatalf("a maskrom board should be downloaded, written and reset in one command; got db=%v wl=%v rd=%v", f.db, f.wl, f.rd)
	}
}

// TestDB_HandsOffLoaderAndStops is the counterpart: -db does the handoff only.
func TestDB_HandsOffLoaderAndStops(t *testing.T) {
	f := &fakeTool{devs: twoBoards()[:1]}
	out, buf := textOut()

	code := run(nil, f, out, options{db: true})

	if code != exitOK {
		t.Fatalf("exit=%d want 0; output:\n%s", code, buf.String())
	}
	if !f.db {
		t.Error("should hand over the loader")
	}
	if f.wl || f.rd {
		t.Fatalf("-db must not write or reset; wl=%v rd=%v", f.wl, f.rd)
	}
}

// A board already running a loader must not be handed another one.
func TestRun_LoaderModeSkipsLoaderDownload(t *testing.T) {
	f := &fakeTool{devs: []device.Device{
		{Bus: 2, Ports: []uint8{1, 1}, VID: 0x2207, PID: 0x350b, Mode: device.Loader},
	}}
	out, _ := textOut()

	if code := run([]string{rawImage(t)}, f, out, options{}); code != exitOK {
		t.Fatalf("exit=%d want 0", code)
	}
	if f.db {
		t.Fatal("must not download a loader to a board already in loader mode")
	}
	if !f.wl {
		t.Fatal("should still write the image")
	}
}

func TestRun_DeviceIDSelectsThatBoard(t *testing.T) {
	f := &fakeTool{devs: twoBoards()}
	out, buf := textOut()

	code := run([]string{rawImage(t)}, f, out, options{device: boardB})

	if code != exitOK {
		t.Fatalf("exit=%d want 0; output:\n%s", code, buf.String())
	}
	if f.selected != boardB {
		t.Fatalf("SelectDevice(%q), want %q", f.selected, boardB)
	}
	if !strings.Contains(buf.String(), "RK3566") {
		t.Fatalf("addressed the wrong board; output:\n%s", buf.String())
	}
}

// "The board I asked for is gone" is a station fault and must be
// distinguishable from "no boards at all".
func TestRun_AbsentBoardUsesDedicatedCode(t *testing.T) {
	f := &fakeTool{devs: twoBoards()}
	out, _ := textOut()

	code := run([]string{rawImage(t)}, f, out, options{device: "002-2.3-2207-350A-NA"})

	if code != exitDeviceAbsent {
		t.Fatalf("exit=%d want %d", code, exitDeviceAbsent)
	}
	if f.touched() {
		t.Fatalf("must not address any board; selected=%q", f.selected)
	}
}

func TestRun_NoBoardsAtAllKeepsCode2(t *testing.T) {
	out, _ := textOut()
	code := run([]string{rawImage(t)}, &fakeTool{}, out, options{device: boardA})
	if code != exitNoDevice {
		t.Fatalf("exit=%d want %d", code, exitNoDevice)
	}
}

// The property that matters most: an id matching nothing must fail rather than
// quietly flashing whichever board enumerated first.
func TestRun_NeverFallsBackToFirstBoard(t *testing.T) {
	f := &fakeTool{devs: twoBoards()}
	out, _ := textOut()

	code := run([]string{rawImage(t)}, f, out, options{device: "002-7.7-2207-350B-NA"})

	if code == exitOK {
		t.Fatal("unmatched id must not succeed")
	}
	if f.touched() {
		t.Fatalf("fell back to another board: selected=%q db=%v wl=%v", f.selected, f.db, f.wl)
	}
}

// The port chain locates the socket, but the board in it must also be the one
// the id describes.
func TestRun_RightSocketWrongChipIsRefused(t *testing.T) {
	f := &fakeTool{devs: twoBoards()}
	out, buf := textOut()

	code := run([]string{rawImage(t)}, f, out, options{device: "002-1.4-2207-350B-NA"})

	if code != exitDeviceAbsent {
		t.Fatalf("exit=%d want %d", code, exitDeviceAbsent)
	}
	if f.touched() {
		t.Fatal("must not flash a board whose VID/PID disagree with the id")
	}
	if !strings.Contains(buf.String(), "350A") {
		t.Fatalf("error should name the PID actually present; got:\n%s", buf.String())
	}
}

// The safety gate belongs in the tool, not in the caller.
func TestRun_AmbiguousWithoutDeviceIDRefuses(t *testing.T) {
	f := &fakeTool{devs: twoBoards()}
	out, buf := textOut()

	code := run([]string{rawImage(t)}, f, out, options{})

	if code == exitOK {
		t.Fatal("must not flash an arbitrary board")
	}
	if f.touched() {
		t.Fatal("must not address any board when the target is ambiguous")
	}
	if !strings.Contains(buf.String(), "-device") {
		t.Fatalf("failure must point at -device; got:\n%s", buf.String())
	}
}

func TestRun_MalformedDeviceIDIsUsageError(t *testing.T) {
	f := &fakeTool{devs: twoBoards()}
	out, _ := textOut()
	if code := run([]string{rawImage(t)}, f, out, options{device: "not-an-id"}); code != exitInternal {
		t.Fatalf("exit=%d want %d", code, exitInternal)
	}
	if f.touched() {
		t.Fatal("must not address any board on a malformed id")
	}
}

func TestRun_MissingImage(t *testing.T) {
	f := &fakeTool{devs: twoBoards()[:1]}
	out, _ := textOut()
	if code := run([]string{"/no/such.img"}, f, out, options{}); code != exitBadImage {
		t.Fatalf("exit=%d want %d", code, exitBadImage)
	}
}

// RK firmware containers need partition-table and IDB handling this tool does
// not implement, so they must be refused clearly rather than written as raw.
func TestRun_RKFirmwareIsRefused(t *testing.T) {
	p := filepath.Join(t.TempDir(), "update.img")
	body := make([]byte, 4096)
	copy(body, "RKFW")
	os.WriteFile(p, body, 0o644)

	f := &fakeTool{devs: twoBoards()[:1]}
	out, buf := textOut()

	code := run([]string{p}, f, out, options{})
	if code != exitBadFormat {
		t.Fatalf("exit=%d want %d", code, exitBadFormat)
	}
	if f.touched() {
		t.Fatal("must not touch the board for an unsupported image")
	}
	if !strings.Contains(buf.String(), "raw") {
		t.Fatalf("error should say what is supported; got:\n%s", buf.String())
	}
}

func TestRun_UnsupportedPID(t *testing.T) {
	f := &fakeTool{devs: []device.Device{
		{Bus: 2, Ports: []uint8{1, 1}, VID: 0x2207, PID: 0x110c, Mode: device.Maskrom},
	}}
	out, _ := textOut()
	if code := run([]string{rawImage(t)}, f, out, options{}); code != exitNoDevice {
		t.Fatalf("exit=%d want %d", code, exitNoDevice)
	}
}

func TestRun_ListPrintsSharedIDs(t *testing.T) {
	f := &fakeTool{devs: twoBoards()}
	out, buf := textOut()
	out.listing = true

	if code := run(nil, f, out, options{list: true}); code != exitOK {
		t.Fatalf("exit=%d want 0", code)
	}
	want := boardA + "\tRK3588\tMaskrom\n" + boardB + "\tRK3566/RK3568\tMaskrom\n"
	if buf.String() != want {
		t.Fatalf("list output =\n%q\nwant\n%q", buf.String(), want)
	}
}

// -list answers a question; appending a PASS banner would corrupt output that
// a caller is expected to parse line by line.
func TestRun_ListEmitsNoPassBanner(t *testing.T) {
	f := &fakeTool{devs: twoBoards()}
	out, buf := textOut()
	out.listing = true

	code := run(nil, f, out, options{list: true})
	out.result(code, "")

	if strings.Contains(buf.String(), "PASS") {
		t.Fatalf("list output must not carry a PASS banner; got:\n%s", buf.String())
	}
}

// --- probe ----------------------------------------------------------------

// TestProbe_OnlyChecksTheBoardAnswers: -probe asks a question, it does not
// act. The handoff belongs to -db.
func TestProbe_OnlyChecksTheBoardAnswers(t *testing.T) {
	f := &fakeTool{devs: twoBoards()[:1]}
	out, buf := textOut()

	code := run(nil, f, out, options{probe: true})

	if code != exitOK {
		t.Fatalf("exit=%d want 0; output:\n%s", code, buf.String())
	}
	if !f.probed {
		t.Error("should confirm the board answers a command")
	}
	if f.db || f.wl || f.rd {
		t.Fatalf("probe must not act; db=%v wl=%v rd=%v", f.db, f.wl, f.rd)
	}
}

// -probe answers a question about the station, so it must not require an image.
func TestProbe_NeedsNoImage(t *testing.T) {
	f := &fakeTool{devs: twoBoards()[:1]}
	out, _ := textOut()
	if code := run(nil, f, out, options{probe: true}); code != exitOK {
		t.Fatalf("exit=%d want 0", code)
	}
}

func TestProbe_ReportsUnresponsiveBoard(t *testing.T) {
	f := &fakeTool{devs: twoBoards()[:1], probeErr: errProbe}
	out, _ := textOut()

	if code := run(nil, f, out, options{probe: true}); code == exitOK {
		t.Fatal("an unresponsive board must not report success")
	}
}

// Selection rules apply to -probe exactly as they do to a flash.
func TestProbe_StillRefusesAmbiguousTarget(t *testing.T) {
	f := &fakeTool{devs: twoBoards()}
	out, _ := textOut()

	if code := run(nil, f, out, options{probe: true}); code == exitOK {
		t.Fatal("must not probe an arbitrary board")
	}
	if f.touched() {
		t.Fatal("must not address any board when the target is ambiguous")
	}
}

// --- structured output ---------------------------------------------------

func jsonEvents(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("line %q is not JSON: %v", line, err)
		}
		out = append(out, ev)
	}
	return out
}

func TestJSONListEmitsOneObjectPerBoard(t *testing.T) {
	f := &fakeTool{devs: twoBoards()}
	var buf bytes.Buffer
	out := newReporter(&buf, true)

	run(nil, f, out, options{list: true})

	evs := jsonEvents(t, &buf)
	if len(evs) != 2 {
		t.Fatalf("got %d events, want 2: %v", len(evs), evs)
	}
	if evs[0]["id"] != boardA || evs[0]["event"] != "board" || evs[0]["usbAddress"] != float64(3) {
		t.Fatalf("unexpected first event: %v", evs[0])
	}
}

// Progress percentages are derived from byte counts and emitted only on change,
// so they are monotonic by construction — callers need no high-water mark.
func TestJSONProgressIsMonotonicAndDeduplicated(t *testing.T) {
	var buf bytes.Buffer
	r := newReporter(&buf, true)

	r.progress(0, 1000)
	r.progress(10, 1000)  // 1%
	r.progress(15, 1000)  // still 1% -> suppressed
	r.progress(500, 1000) // 50%
	r.progress(1000, 1000)

	var pcts []float64
	for _, ev := range jsonEvents(t, &buf) {
		pcts = append(pcts, ev["percent"].(float64))
	}
	want := []float64{0, 1, 50, 100}
	if len(pcts) != len(want) {
		t.Fatalf("percentages = %v, want %v", pcts, want)
	}
	for i := range want {
		if pcts[i] != want[i] {
			t.Fatalf("percentages = %v, want %v", pcts, want)
		}
	}
}

// A failure must surface in the machine-readable result, not only in prose.
func TestJSONResultCarriesFailureReason(t *testing.T) {
	f := &fakeTool{devs: twoBoards()}
	var buf bytes.Buffer
	out := newReporter(&buf, true)

	code := run([]string{rawImage(t)}, f, out, options{device: "002-2.3-2207-350A-NA"})
	out.result(code, "")

	evs := jsonEvents(t, &buf)
	last := evs[len(evs)-1]
	if last["event"] != "result" || last["ok"] != false {
		t.Fatalf("unexpected result event: %v", last)
	}
	if last["exit"].(float64) != float64(exitDeviceAbsent) {
		t.Fatalf("exit=%v want %d", last["exit"], exitDeviceAbsent)
	}
	if s, _ := last["error"].(string); !strings.Contains(s, "not attached") {
		t.Fatalf("result should carry the reason; got %v", last["error"])
	}
}

func TestJSONSuccessResult(t *testing.T) {
	f := &fakeTool{devs: twoBoards()[:1]}
	var buf bytes.Buffer
	out := newReporter(&buf, true)

	code := run([]string{rawImage(t)}, f, out, options{})
	out.result(code, "")

	evs := jsonEvents(t, &buf)
	last := evs[len(evs)-1]
	if last["ok"] != true || last["exit"].(float64) != 0 {
		t.Fatalf("unexpected result: %v", last)
	}
}

func TestRejectEmptyOrRepeatedSelection(t *testing.T) {
	img := rawImage(t)
	for name, args := range map[string][]string{
		"empty device":        {"-device", ""},
		"empty device equals": {"--device="},
		"overridden device":   {"-device", boardB, "--device", boardA},
		"repeated device":     {"-device", boardA, "-device", boardA},
		"overridden address":  {"-device", boardA, "-usb-address", "4", "--usb-address=3"},
		"repeated address":    {"-device", boardA, "-usb-address", "3", "-usb-address", "3"},
	} {
		t.Run(name, func(t *testing.T) {
			fs := flag.NewFlagSet(name, flag.ContinueOnError)
			var opts options
			opts.registerFlags(fs)
			if err := fs.Parse(append(args, "-json", img)); err != nil {
				t.Fatal(err)
			}
			f := &fakeTool{devs: twoBoards()[:1]}
			var buf bytes.Buffer
			out := newReporter(&buf, opts.json)
			code := run(fs.Args(), f, out, opts)
			out.result(code, "")
			if code != exitInternal || f.touched() {
				t.Fatalf("invalid selection reached board or returned wrong code: %+v, exit=%d", f, code)
			}
			events := jsonEvents(t, &buf)
			if len(events) != 1 || events[0]["event"] != "result" || events[0]["exit"] != float64(exitInternal) || events[0]["error"] == nil {
				t.Fatalf("unexpected failure JSON: %s", buf.String())
			}
		})
	}
}

func TestUSBAddressGuard(t *testing.T) {
	img := rawImage(t)
	for _, tc := range []struct {
		id, addr string
		want     int
	}{
		{boardB, "004", exitOK},
		{boardB, "3", exitDeviceAbsent},
		{boardB, "127", exitDeviceAbsent},
		{"", "3", exitInternal},
		{boardB, "", exitInternal},
		{boardB, "0", exitInternal},
		{boardB, "128", exitInternal},
		{boardB, "0x4", exitInternal},
		{boardB, "-1", exitInternal},
	} {
		t.Run(tc.id+"_"+tc.addr, func(t *testing.T) {
			f := &fakeTool{devs: twoBoards()}
			var buf bytes.Buffer
			out := newReporter(&buf, true)
			code := run([]string{img}, f, out, options{device: tc.id, usbAddress: &tc.addr})
			out.result(code, "")
			events := jsonEvents(t, &buf)
			if code != tc.want || events[len(events)-1]["exit"] != float64(tc.want) {
				t.Fatalf("exit=%d want %d: %s", code, tc.want, buf.String())
			}
			if code != exitOK && f.touched() {
				t.Fatal("address mismatch reached board")
			}
			if code == exitOK && (f.selected != boardB || !f.wl || events[0]["usbAddress"] != float64(4)) {
				t.Fatalf("unexpected target: %s", buf.String())
			}
		})
	}
}

func TestUSBAddressGuardDiagnostics(t *testing.T) {
	addr := "5"
	for _, opts := range []options{{db: true}, {probe: true}} {
		opts.device, opts.usbAddress = boardB, &addr
		f := &fakeTool{devs: twoBoards()}
		out, _ := textOut()
		if got := run(nil, f, out, opts); got != exitDeviceAbsent || f.touched() {
			t.Fatalf("unsafe diagnostic, exit=%d", got)
		}
	}
}

func TestUSBAddressChangedBeforeOpen(t *testing.T) {
	f := &fakeTool{devs: twoBoards(), openErr: usb.ErrNotFound}
	out, _ := textOut()
	if got := run([]string{rawImage(t)}, f, out, options{device: boardA}); got != exitDeviceAbsent || f.db || f.wl || f.rd {
		t.Fatalf("expected exit 8 before handoff, got %d", got)
	}
}

func TestTrailingSelectionCannotBeIgnored(t *testing.T) {
	f := &fakeTool{devs: twoBoards()[:1]}
	out, _ := textOut()
	if got := run([]string{rawImage(t), "--device", boardB, "--usb-address", "4"}, f, out, options{}); got != exitInternal || f.touched() {
		t.Fatalf("trailing arguments ignored, exit=%d", got)
	}
}

func TestDownloadDevicesExcludesGadgetsAndKeepsUnknownRockUSB(t *testing.T) {
	infos := []usb.Info{
		{VID: 0x2207, PID: 0x0006, BCDUSB: 0x0201},
		{VID: 0x2207, PID: 0x0006, BCDUSB: 0x0320},
		{VID: 0x2207, PID: 0x0000},
		{VID: 0x2207, PID: 0x0010},
		{VID: 0x2207, PID: 0x0016},
		{VID: 0x0001, PID: 0x350a},
	}
	if got := downloadDevices(infos); len(got) != 0 {
		t.Fatalf("reported non-RockUSB devices: %+v", got)
	}
	infos = append(infos,
		usb.Info{Bus: 1, Ports: []uint8{1, 1}, Address: 6, VID: 0x2207, PID: 0x350a, BCDUSB: 0x0200},
		usb.Info{Bus: 1, Ports: []uint8{1, 2}, Address: 7, VID: 0x2207, PID: 0x110c, BCDUSB: 0x0201})
	got := downloadDevices(infos)
	if len(got) != 2 || got[0].Mode != device.Maskrom || got[0].Address != 6 || got[1].Mode != device.Loader || got[1].PID != 0x110c {
		t.Fatalf("wrong download candidates: %+v", got)
	}
	f := &fakeTool{devs: got}
	out, buf := textOut()
	if code := run(nil, f, out, options{list: true}); code != exitOK || !strings.Contains(buf.String(), "PID=0x110C") {
		t.Fatalf("unknown RockUSB PID missing from list: %s", buf.String())
	}
	if code := run([]string{rawImage(t)}, f, out, options{device: "001-1.2-2207-110C-NA"}); code != exitNoDevice || f.touched() {
		t.Fatalf("unknown PID reached write path, exit=%d", code)
	}
}

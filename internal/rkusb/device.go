// Package rkusb speaks the Rockchip USB download protocol directly: it boots a
// maskrom device with a loader, then writes a raw image over the rockusb
// bulk command channel.
package rkusb

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/focalcrest/rockchip-flash-tool-cli/internal/rkloader"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/usb"
)

// Rockchip exposes the same vendor interface in both maskrom and loader mode.
const (
	ifaceClass    = 0xFF
	ifaceSubClass = 6
	ifaceProtocol = 5
)

// Maskrom code-download parameters, taken from upgrade_tool's DownloadBoot and
// corroborated by rkdeveloptool and xrock.
const (
	vendorRequestType = 0x40 // host-to-device, vendor, device
	vendorRequest     = 0x0C
	codeEntry471      = 0x0471
	codeEntry472      = 0x0472
	downloadChunk     = 4096

	// settleAfterDownload is a short pause after the final loader entry before
	// the readiness poll begins.
	settleAfterDownload = time.Second

	// loaderReadyTimeout bounds the wait for the loader to answer after the
	// handoff. upgrade_tool's DB took ~5s on RK3576; this leaves generous margin.
	loaderReadyTimeout = 20 * time.Second
)

// maxSectorsPerWrite bounds one WriteLBA command.
//
// This matches rkdeveloptool's DEFAULT_RW_LBA. The two reference
// implementations disagree — xrock caps transfers at 16 KiB — so this takes the
// larger, vendor-supplied figure; both are far below the 65535-sector ceiling
// the 16-bit count field allows. Safe to lower if a board proves fussy.
const maxSectorsPerWrite = 128 // 64 KiB, = rkdeveloptool DEFAULT_RW_LBA

// Transfer deadlines. Both references pass 0 here — rkdeveloptool defines
// CMD_TIMEOUT as 0 and hands it to every bulk and control transfer, xrock does
// the same for the maskrom control transfers — and 0 means libusb waits
// forever. That turns any wire-level refusal into a silent hang: a maskrom
// handed a payload it will not accept simply never completes the transfer, and
// the process sits there with no output and no error.
const (
	// controlTimeout bounds one 4096-byte loader chunk. Measured ~3ms per chunk
	// on RK3288, with one ~120ms outlier on an entry's final short chunk.
	controlTimeout = 5 * time.Second

	// bulkTimeout bounds one bulk transfer, which is at most a 64 KiB WriteLBA
	// payload (see maxSectorsPerWrite). Generous because a slow eMMC can stall
	// mid-write while it erases.
	//
	// It exceeds loaderReadyTimeout, so a readiness probe that hangs rather than
	// failing outright can push that wait out to one bulkTimeout. Still bounded,
	// and preferable to shortening the deadline that guards real writes.
	bulkTimeout = 30 * time.Second
)

// Logger receives a trace of every wire operation. nil means no tracing.
type Logger func(format string, args ...any)

// Device is one board, addressed by the physical socket it occupies.
type Device struct {
	ctx    *usb.Context
	target usb.Info
	h      *usb.Handle
	tag    uint32
	log    Logger
}

// SetLogger enables a wire-level trace. It exists so a single hardware run
// yields the whole evidence chain rather than one pass/fail bit.
func (d *Device) SetLogger(l Logger) { d.log = l }

func (d *Device) tracef(format string, args ...any) {
	if d.log != nil {
		d.log(format, args...)
	}
}

// snapshot records what is visible on the bus, so a state change across the
// handoff is observable rather than inferred.
func (d *Device) snapshot(when string) {
	if d.log == nil {
		return
	}
	devs, err := d.ctx.List(0)
	if err != nil {
		d.tracef("  bus snapshot (%s): error: %v", when, err)
		return
	}
	for _, i := range devs {
		mode := "Loader"
		if i.Maskrom() {
			mode = "Maskrom"
		}
		mark := "  "
		if i.SamePort(d.target) {
			mark = "->"
		}
		d.tracef("  %s bus snapshot (%s): bus=%d ports=%v VID=%04X PID=%04X bcdUSB=%04X %s",
			mark, when, i.Bus, i.Ports, i.VID, i.PID, i.BCDUSB, mode)
	}
}

// Open binds to the board in the given socket. The caller keeps owning ctx.
func Open(ctx *usb.Context, target usb.Info) (*Device, error) {
	d := &Device{ctx: ctx, target: target}
	if err := d.bind(target); err != nil {
		return nil, err
	}
	return d, nil
}

// Bind to exactly one enumeration, including its current address and bcdUSB.
func (d *Device) bind(info usb.Info) error {
	h, err := d.ctx.Open(info, ifaceClass, ifaceSubClass, ifaceProtocol)
	if err != nil {
		return err
	}
	// Both references claim the interface in their init, before any transfer:
	// rkdeveloptool's InitializeUsb and xrock's xrock_init.
	if err := h.Claim(); err != nil {
		h.Close()
		return fmt.Errorf("claiming interface: %w", err)
	}
	d.h = h
	return nil
}

var errTargetChanged = errors.New("ambiguous or changed device on the original USB port")

// The loader can change both address and bcdUSB. Rediscover it only at the
// original socket, retaining VID/PID. TestUnitReady establishes readiness.
func loaderCandidate(target usb.Info, list []usb.Info) (usb.Info, error) {
	var found usb.Info
	for _, info := range list {
		if !target.SamePort(info) {
			continue
		}
		if found.VID != 0 || info.VID != target.VID || info.PID != target.PID {
			return usb.Info{}, errTargetChanged
		}
		found = info
	}
	if found.Address == 0 {
		return usb.Info{}, usb.ErrNotFound
	}
	return found, nil
}

func (d *Device) Close() {
	if d.h != nil {
		d.h.Close()
		d.h = nil
	}
}

// DownloadLoader boots a maskrom device by sending the loader's 471 (DDR init)
// and 472 (usbplug) entries, then rebinds to the board once it has come up
// running the loader — the fresh connection each rkdeveloptool command makes.
//
// Entry payloads go out exactly as the container stores them; see
// downloadPayload for why nothing may transform them.
func (d *Device) DownloadLoader(l *rkloader.Loader) error {
	// RKU_DeviceRequest refuses 0x471/0x472 unless the device is in maskrom.
	// Without this guard the request is sent to a running loader, which does
	// not answer it, and the transfer never returns.
	if !d.h.Info.Maskrom() {
		return errors.New("device is not in maskrom; the loader handoff only applies to a maskrom device")
	}
	d.tracef("loader: chip=%s stored-rc4=%v entries: 471=%d 472=%d", l.ChipType, l.RC4Stored, len(l.Code471), len(l.Code472))
	d.snapshot("before download")

	for i, e := range l.Code471 {
		if err := d.sendCode(codeEntry471, e); err != nil {
			return fmt.Errorf("471 entry %d (%s): %w", i, e.Name, err)
		}
	}
	for i, e := range l.Code472 {
		if err := d.sendCode(codeEntry472, e); err != nil {
			return fmt.Errorf("472 entry %d (%s): %w", i, e.Name, err)
		}
	}
	d.tracef("all entries sent; settling %v", settleAfterDownload)
	time.Sleep(settleAfterDownload)
	d.snapshot("after download")
	// Wait until the loader actually answers before returning. rkdeveloptool runs
	// "db" and "wl" as separate commands seconds apart, so the loader is ready by
	// the time "wl" runs; upgrade_tool's DB blocks internally until the loader is
	// up (measured ~5s on RK3576) before returning. This tool merges the two into
	// one command, so it reproduces that wait here — polling rkdeveloptool's own
	// TestUnitReady (RKU_TestDeviceReady). A heavy loader (RK3576's is ~4x
	// RK3568's) is not ready the instant the settle ends and still reports maskrom
	// over bcdUSB, so a fixed delay is not enough; the command response is.
	return d.waitReady(loaderReadyTimeout)
}

// waitReady polls until the freshly-downloaded loader answers TestUnitReady, or
// the timeout elapses. Each round rebinds by port chain: that re-finds the board
// across the re-enumeration the loader triggers and hands back a fresh,
// unstalled handle.
func (d *Device) waitReady(timeout time.Duration) error {
	const poll = 200 * time.Millisecond
	deadline := time.Now().Add(timeout)
	for attempt := 1; ; attempt++ {
		d.Close()
		list, err := d.ctx.List(0)
		if err != nil {
			return err
		}
		candidate, err := loaderCandidate(d.target, list)
		if errors.Is(err, errTargetChanged) {
			return err
		}
		if err == nil {
			err = d.bind(candidate)
		}
		if err == nil {
			err = d.TestUnitReady()
		}
		if err == nil {
			d.tracef("loader ready after %d attempt(s)", attempt)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("loader did not become ready within %v: %w", timeout, err)
		}
		d.tracef("  loader not ready (attempt %d): %v", attempt, err)
		time.Sleep(poll)
	}
}

func (d *Device) sendCode(code uint16, e rkloader.Entry) error {
	if len(e.Data) == 0 {
		return nil
	}
	buf := downloadPayload(e.Data)
	d.tracef("entry %q: raw=%d bytes, on-wire=%d (crc %02X %02X), delay=%dms, trailing-byte=%v",
		e.Name, len(e.Data), len(buf), buf[len(buf)-2], buf[len(buf)-1], e.Delay, needsTrailingByte(len(e.Data)))

	start := time.Now()
	chunks := 0
	for sent := 0; sent < len(buf); {
		n := len(buf) - sent
		if n > downloadChunk {
			n = downloadChunk
		}
		t0 := time.Now()
		if err := d.h.Control(vendorRequestType, vendorRequest, 0, code, buf[sent:sent+n], controlTimeout); err != nil {
			d.tracef("  chunk %d @%d len=%d FAILED after %v: %v", chunks, sent, n, time.Since(t0), err)
			return err
		}
		d.tracef("  chunk %d @%d len=%d ok (%v)", chunks, sent, n, time.Since(t0))
		chunks++
		sent += n
	}
	// A payload that ends exactly on a chunk boundary needs one more byte to
	// close the transfer, sent on its own.
	if needsTrailingByte(len(e.Data)) {
		if err := d.h.Control(vendorRequestType, vendorRequest, 0, code, []byte{0}, controlTimeout); err != nil {
			return err
		}
	}

	d.tracef("entry %q: %d chunks in %v", e.Name, chunks, time.Since(start))
	if e.Delay > 0 {
		time.Sleep(time.Duration(e.Delay) * time.Millisecond)
	}
	return nil
}

// command runs one CBW/CSW exchange, optionally moving a data payload out. The
// interface is already claimed in bind(), as in both reference tools' init.
func (d *Device) command(opcode uint8, lba uint32, sectors uint16, data []byte) error {
	d.tag++
	tag := d.tag

	cbw := encodeCBW(tag, uint32(len(data)), opcode, lba, sectors)
	d.tracef("  cmd %#02x tag=%#x len=%d flags=%#02x cdblen=%d", opcode, tag, len(data), cbw[12], cbw[14])
	if err := d.h.BulkOut(cbw, bulkTimeout); err != nil {
		return fmt.Errorf("sending command %#02x: %w", opcode, err)
	}
	if len(data) > 0 {
		if err := d.h.BulkOut(data, bulkTimeout); err != nil {
			return fmt.Errorf("sending data for command %#02x: %w", opcode, err)
		}
	}
	csw := make([]byte, cswSize)
	if err := d.h.BulkIn(csw, bulkTimeout); err != nil {
		return fmt.Errorf("reading status for command %#02x: %w", opcode, err)
	}
	if err := checkCSW(csw, tag); err != nil {
		// rkdeveloptool drains and re-reads for the no-data commands
		// (RKU_TestDeviceReady, RKU_ResetDevice); WRITE_LBA fails straight away.
		if opcode != opTestUnitReady && opcode != opDeviceReset {
			return err
		}
		if resyncErr := d.resyncCSW(csw, tag); resyncErr != nil {
			return err
		}
	}
	return nil
}

// resyncCSW drains the bulk-in endpoint looking for the status block that
// belongs to tag. Mirrors rkdeveloptool's RKU_ClearBuffer.
func (d *Device) resyncCSW(csw []byte, tag uint32) error {
	const tries = 3
	for i := 0; i < tries; i++ {
		if err := d.h.BulkIn(csw, bulkTimeout); err != nil {
			return err
		}
		if err := checkCSW(csw, tag); err == nil {
			return nil
		}
	}
	return errors.New("could not resynchronise the command stream")
}

// TestUnitReady confirms the loader is answering before anything is written.
func (d *Device) TestUnitReady() error {
	return d.command(opTestUnitReady, 0, 0, nil)
}

// WriteImage writes size bytes from r starting at LBA 0.
//
// r is only ever read, never written or repositioned on disk, so several
// processes may stream the same image file concurrently.
func (d *Device) WriteImage(r io.Reader, size int64, onProgress func(written, total int64)) error {
	buf := make([]byte, maxSectorsPerWrite*sectorSize)
	var written int64
	var lba uint32

	for written < size {
		want := int64(len(buf))
		if remaining := size - written; remaining < want {
			want = remaining
		}
		n, err := io.ReadFull(r, buf[:want])
		if err != nil {
			return fmt.Errorf("reading image at offset %d: %w", written, err)
		}

		// WriteLBA moves whole sectors, so a final partial sector is zero-filled.
		chunk := buf[:n]
		if pad := n % sectorSize; pad != 0 {
			end := n + (sectorSize - pad)
			for i := n; i < end; i++ {
				buf[i] = 0
			}
			chunk = buf[:end]
		}
		sectors := uint16(len(chunk) / sectorSize)

		if err := d.command(opWriteLBA, lba, sectors, chunk); err != nil {
			return fmt.Errorf("writing %d sectors at LBA %d: %w", sectors, lba, err)
		}

		lba += uint32(sectors)
		written += int64(n)
		if onProgress != nil {
			onProgress(written, size)
		}
	}
	return nil
}

// Reset restarts the board. It is an in-protocol command, not a USB bus reset.
func (d *Device) Reset() error {
	return d.command(opDeviceReset, 0, 0, nil)
}

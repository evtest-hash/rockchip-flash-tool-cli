package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"

	"github.com/focalcrest/rockchip-flash-tool-cli/internal/chipdb"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/device"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/loader"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/rkloader"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/rkusb"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/usb"
)

// rockchipVID is the vendor id every Rockchip board in download mode reports.
const rockchipVID = 0x2207

// native drives boards over USB directly, with no external tool involved.
//
// Everything it touches is per-process: a libusb context, one device handle,
// and loaders read out of the embedded filesystem. Nothing is written to disk
// and no lock is taken, so any number of instances can run side by side as long
// as they address different sockets.
type native struct {
	ctx   *usb.Context
	rkbin fs.FS
	dev   *rkusb.Device
	trace rkusb.Logger
	// onProgress receives byte counts during the image write.
	onProgress func(written, total int64)
}

func newNative(onProgress func(written, total int64), trace rkusb.Logger) (*native, error) {
	ctx, err := usb.NewContext()
	if err != nil {
		return nil, err
	}
	rkbin, err := embeddedRKBin()
	if err != nil {
		ctx.Close()
		return nil, err
	}
	return &native{ctx: ctx, rkbin: rkbin, onProgress: onProgress, trace: trace}, nil
}

func (n *native) Close() {
	if n.dev != nil {
		n.dev.Close()
		n.dev = nil
	}
	// A reset can leave Darwin's hotplug thread handling a detach while
	// libusb_exit waits for that thread. Keep this CLI's single context
	// alive until process exit on macOS, as in the DDR tool.
	if runtime.GOOS != "darwin" {
		n.ctx.Close()
	}
}

func (n *native) ListDevices() ([]device.Device, error) {
	infos, err := n.ctx.List(rockchipVID)
	if err != nil {
		return nil, err
	}
	return downloadDevices(infos), nil
}

// Match the DDR CLI's RockUSB PID range before decoding bcdUSB. Running
// systems also use VID 2207 for ADB (0006) and mass storage (0000/0010/0016).
// Keep unknown RockUSB PIDs visible for diagnostics. chipdb gates writes.
func downloadDevices(infos []usb.Info) []device.Device {
	out := make([]device.Device, 0, len(infos))
	for _, info := range infos {
		if info.VID != rockchipVID || info.PID < 0x0100 {
			continue
		}
		mode := device.Loader
		if info.Maskrom() {
			mode = device.Maskrom
		}
		out = append(out, device.Device{
			Bus:     info.Bus,
			Address: info.Address,
			BCDUSB:  info.BCDUSB,
			Ports:   info.Ports,
			VID:     info.VID,
			PID:     info.PID,
			Mode:    mode,
		})
	}
	return out
}

// SelectDevice binds to one physical socket for the rest of the run.
func (n *native) SelectDevice(d device.Device) error {
	dev, err := rkusb.Open(n.ctx, usb.Info{
		Bus: d.Bus, Ports: d.Ports, Address: d.Address, VID: d.VID, PID: d.PID, BCDUSB: d.BCDUSB,
	})
	if err != nil {
		return fmt.Errorf("opening board at bus %d port %v: %w", d.Bus, d.Ports, err)
	}
	dev.SetLogger(n.trace)
	n.dev = dev
	return nil
}

// DownloadBoot hands a maskrom board its loader; DownloadLoader rebinds to the
// board once it comes back up. The loader is chosen from the embedded rkbin by
// chip prefix.
func (n *native) DownloadBoot(chip chipdb.Entry) error {
	name, err := loader.FindFS(n.rkbin, chip.LoaderPrefix)
	if err != nil {
		return err
	}
	raw, err := fs.ReadFile(n.rkbin, name)
	if err != nil {
		return fmt.Errorf("reading embedded loader %s: %w", name, err)
	}
	l, err := rkloader.Parse(raw)
	if err != nil {
		return fmt.Errorf("parsing loader %s: %w", name, err)
	}
	if n.trace != nil {
		n.trace("using embedded loader %s (%d bytes)", name, len(raw))
	}
	if err := n.dev.DownloadLoader(l); err != nil {
		return fmt.Errorf("downloading loader %s: %w", name, err)
	}
	return nil
}

func (n *native) WriteImage(path string) error {
	f, err := os.Open(path) // read-only: the image may be shared with other instances
	if err != nil {
		return err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return err
	}
	return n.dev.WriteImage(io.Reader(f), st.Size(), n.onProgress)
}

// Probe confirms the board answers a command, without touching its storage.
func (n *native) Probe() error { return n.dev.TestUnitReady() }

func (n *native) Reset() error { return n.dev.Reset() }

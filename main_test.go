package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/focalcrest/rockchip-flash-tool-cli/internal/device"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/tool"
)

type fakeTool struct {
	devs       []device.Device
	db, uf, wl bool
	rd         bool
}

func (f *fakeTool) ListDevices() ([]device.Device, error) { return f.devs, nil }
func (f *fakeTool) DownloadBoot(string) error             { f.db = true; return nil }
func (f *fakeTool) UpgradeFirmware(string, tool.ProgressFunc) error {
	f.uf = true
	return nil
}
func (f *fakeTool) WriteImage(string, tool.ProgressFunc) error { f.wl = true; return nil }
func (f *fakeTool) Reset() error                               { f.rd = true; return nil }

func rawImage(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "raw.img")
	os.WriteFile(p, make([]byte, 4096), 0o644)
	return p
}

func TestRun_MaskromRaw_RK3566(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "rk356x_spl_loader_v1.23.114.bin"), []byte{0}, 0o644)
	f := &fakeTool{devs: []device.Device{{DevNo: 1, VID: 0x2207, PID: 0x350a, Mode: device.Maskrom}}}

	code := run([]string{rawImage(t)}, f, dir, &bytes.Buffer{})
	if code != 0 {
		t.Fatalf("exit=%d want 0", code)
	}
	if !f.db || !f.wl || !f.rd {
		t.Fatalf("maskrom+raw path should DB+WL+RD; got db=%v wl=%v rd=%v", f.db, f.wl, f.rd)
	}
	if f.uf {
		t.Fatal("raw image must not use UF")
	}
}

func TestRun_NoDevice(t *testing.T) {
	code := run([]string{rawImage(t)}, &fakeTool{}, t.TempDir(), &bytes.Buffer{})
	if code != 2 {
		t.Fatalf("exit=%d want 2 (no device)", code)
	}
}

func TestRun_MaskromRaw_UnknownPID_NotAutoDetectable(t *testing.T) {
	// PID 0x110c(RV1126/RV1106,现为 --chip-only)不再出现在按 PID 自动识别表中,
	// 因此在到达 ensureLoader 之前就应在芯片识别阶段失败 → 退出码 2(未知芯片,请用 --chip)。
	f := &fakeTool{devs: []device.Device{{DevNo: 1, PID: 0x110c, Mode: device.Maskrom}}}
	code := run([]string{rawImage(t)}, f, t.TempDir(), &bytes.Buffer{})
	if code != 2 {
		t.Fatalf("exit=%d want 2 (chip not auto-detectable, use --chip)", code)
	}
}

func TestRun_MissingImage(t *testing.T) {
	f := &fakeTool{devs: []device.Device{{PID: 0x350a, Mode: device.Maskrom}}}
	code := run([]string{"/no/such.img"}, f, t.TempDir(), &bytes.Buffer{})
	if code != 3 {
		t.Fatalf("exit=%d want 3 (image unreadable)", code)
	}
}

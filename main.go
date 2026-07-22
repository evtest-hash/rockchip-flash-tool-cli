// Command rockchip-flash-tool-cli: flash a Rockchip board with a single command (macOS only).
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/focalcrest/rockchip-flash-tool-cli/internal/chipdb"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/device"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/image"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/loader"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/resource"
	"github.com/focalcrest/rockchip-flash-tool-cli/internal/tool"
)

// Exit codes (see design doc §5)
const (
	exitOK          = 0
	exitInternal    = 1
	exitNoDevice    = 2
	exitBadImage    = 3
	exitBadFormat   = 4 // reserved: currently only RK/Raw is distinguished, never triggered
	exitNoLoader    = 5
	exitFlashFailed = 6
	exitVerify      = 7
)

type flasher interface {
	ListDevices() ([]device.Device, error)
	DownloadBoot(string) error
	UpgradeFirmware(string) error
	WriteImage(string) error
	Reset() error
}

// version is stamped at build time via -ldflags "-X main.version=…".
var version = "dev"

// usageText is the self-describing help — the fastest way for a caller
// (a person or another tool/skill) to learn what this does and how to use it.
const usageText = `rockchip-flash-tool-cli — flash a Rockchip board over USB (macOS only).

Give it one firmware image; it auto-detects the device and chip, picks the right
flashing method and bootloader, and reports PASS/FAIL. The board must be in
Maskrom or Loader (USB download) mode.

Usage:
  rockchip-flash-tool-cli <image>     flash <image> (RK update.img or a raw disk image)
  rockchip-flash-tool-cli -version    print version
  rockchip-flash-tool-cli -h          show this help

Done automatically:
  - detect the connected device and identify the chip by USB PID
  - RK firmware (RKFW/RKAF) -> UF; any other image -> raw write (WL 0)
  - in Maskrom, download the matching loader first; reset after a raw write

Exit codes:
  0 success   2 no device / unsupported chip   3 image unreadable
  5 loader not found   6 flash failed

Supported chips (auto-detected by USB PID):
  RK3566/68, RK3588, RK3528, RK3562, RK3576, RK3506, RK3399, RK3368, RK3308,
  RK3326, RK3366, RK3328, RK3228/29, RK3288, RK3126, RK3128, RK3188, RK3036,
  RK1808, RV1109

Example:
  rockchip-flash-tool-cli ./update.img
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
	flag.Parse()
	if flag.NArg() < 1 {
		flag.Usage()
		os.Exit(exitInternal)
	}

	toolPath, rkbinDir, cleanup, err := resource.Extract()
	if err != nil {
		fmt.Fprintf(os.Stderr, "initialization failed: %v\n", err)
		os.Exit(exitInternal)
	}
	defer cleanup()

	os.Exit(run(flag.Args(), tool.New(toolPath, os.Stdout), rkbinDir, os.Stdout))
}

// fail prints a uniform "===== FAIL: … =====" line and returns the exit code.
func fail(stdout io.Writer, code int, format string, args ...any) int {
	fmt.Fprintf(stdout, "===== FAIL: "+format+" =====\n", args...)
	return code
}

func run(args []string, tl flasher, rkbinDir string, stdout io.Writer) int {
	img := args[0]
	if _, err := os.Stat(img); err != nil {
		return fail(stdout, exitBadImage, "image is not readable (%s)", img)
	}
	// The upgrade_tool subprocess's cwd is set by internal/tool to the directory
	// containing upgrade_tool, so a relative image path would be resolved against
	// that directory instead — it must be converted to an absolute path first.
	absImg, err := filepath.Abs(img)
	if err != nil {
		return fail(stdout, exitBadImage, "could not resolve image path (%s): %v", img, err)
	}
	img = absImg

	devs, err := tl.ListDevices()
	if err != nil {
		return fail(stdout, exitNoDevice, "device scan failed: %v", err)
	}
	if len(devs) == 0 {
		return fail(stdout, exitNoDevice, "no device detected — put the board in Loader/Maskrom mode and check the USB connection")
	}
	dev := devs[0]

	// Resolve the chip by its maskrom PID (auto-detect only).
	chip, ok := chipdb.ByPID(dev.PID)
	if !ok {
		return fail(stdout, exitNoDevice, "unsupported or unidentifiable chip (PID=0x%04X)", dev.PID)
	}

	format, _ := image.Detect(img) // Detect only errors when the file is unreadable, and we've already stat'd it above

	fmt.Fprintf(stdout, "Device: %s  Mode: %s  Image: %s\n", chip.Name, dev.Mode, img)

	// Decision: RK format goes straight to UF; otherwise (raw image) maskrom downloads
	// the loader first, then WL. Flashing progress is printed by upgrade_tool itself
	// (internal/tool already passes it straight through to stdout).
	if format == image.RK {
		if err := tl.UpgradeFirmware(img); err != nil {
			return fail(stdout, exitFlashFailed, "flash failed: %v", err)
		}
	} else {
		if dev.Mode == device.Maskrom {
			if code := ensureLoader(tl, chip, rkbinDir, stdout); code != exitOK {
				return code
			}
		}
		if err := tl.WriteImage(img); err != nil {
			return fail(stdout, exitFlashFailed, "flash failed: %v", err)
		}
		if err := tl.Reset(); err != nil {
			// A reset failure doesn't invalidate the flash result, just warn
			fmt.Fprintf(stdout, "  warning: reset command did not succeed: %v\n", err)
		}
	}

	fmt.Fprintln(stdout, "===== PASS =====")
	return exitOK
}

// ensureLoader finds and downloads the chip's loader for maskrom + raw image cases.
func ensureLoader(tl flasher, chip chipdb.Entry, rkbinDir string, stdout io.Writer) int {
	loaderPath, err := loader.Find(rkbinDir, chip.LoaderPrefix)
	if err != nil {
		return fail(stdout, exitNoLoader, "loader for %s not found: %v", chip.Name, err)
	}
	fmt.Fprintf(stdout, "  Downloading loader: %s\n", loaderPath)
	if err := tl.DownloadBoot(loaderPath); err != nil {
		return fail(stdout, exitFlashFailed, "loader download failed: %v", err)
	}
	return exitOK
}

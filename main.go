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

var (
	flagChip   = flag.String("chip", "", "force the chip model (e.g. RK3566), skipping auto-detection")
	flagLoader = flag.String("loader", "", "force a specific loader file path")
	flagTool   = flag.String("tool", "", "use an external upgrade_tool path (defaults to the embedded one)")
)

func main() {
	flag.Parse()
	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "Usage: rockchip-flash-tool-cli <image> [--chip RK3566] [--loader <path>] [--tool <path>]")
		os.Exit(exitInternal)
	}

	toolPath := *flagTool
	rkbinDir := ""
	if toolPath == "" {
		tp, rd, cleanup, err := resource.Extract()
		if err != nil {
			fmt.Fprintf(os.Stderr, "initialization failed: %v\n", err)
			os.Exit(exitInternal)
		}
		defer cleanup()
		toolPath, rkbinDir = tp, rd
	}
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

	// Resolve the chip
	var chip chipdb.Entry
	if *flagChip != "" {
		e, ok := chipdb.ByName(*flagChip)
		if !ok {
			return fail(stdout, exitNoDevice, "unknown chip %q", *flagChip)
		}
		chip = e
	} else {
		e, ok := chipdb.ByPID(dev.PID)
		if !ok {
			return fail(stdout, exitNoDevice, "could not identify chip (PID=0x%04X), specify one with --chip", dev.PID)
		}
		chip = e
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

// ensureLoader determines and downloads the loader for maskrom + raw image cases.
func ensureLoader(tl flasher, chip chipdb.Entry, rkbinDir string, stdout io.Writer) int {
	var loaderPath string
	if *flagLoader != "" {
		abs, err := filepath.Abs(*flagLoader)
		if err != nil {
			return fail(stdout, exitNoLoader, "invalid --loader path: %v", err)
		}
		loaderPath = abs
	} else {
		if chip.LoaderPrefix == "" { // defensive; should not happen with the new table
			return fail(stdout, exitNoLoader, "chip %s has no built-in loader, specify one with --loader", chip.Name)
		}
		lp, err := loader.Find(rkbinDir, chip.LoaderPrefix)
		if err != nil {
			return fail(stdout, exitNoLoader, "loader for %s not found: %v", chip.Name, err)
		}
		loaderPath = lp
	}
	fmt.Fprintf(stdout, "  Downloading loader: %s\n", loaderPath)
	if err := tl.DownloadBoot(loaderPath); err != nil {
		return fail(stdout, exitFlashFailed, "loader download failed: %v", err)
	}
	return exitOK
}

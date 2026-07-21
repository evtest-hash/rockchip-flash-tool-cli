// Package tool wraps upgrade_tool's 5 native commands; success is determined by exit code alone.
// Flashing progress reuses upgrade_tool's own printed output (passed straight through to out) rather than being re-rendered.
package tool

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/creack/pty"

	"github.com/focalcrest/rockchip-flash-tool-cli/internal/device"
)

type Tool struct {
	bin string
	cwd string
	out io.Writer // upgrade_tool's native output passes straight through here (usually os.Stdout)
}

// New creates the wrapper. out is the pass-through target for upgrade_tool's native output; nil means discard.
func New(binPath string, out io.Writer) *Tool {
	// Convert to an absolute path: when exec.Command sets cmd.Dir, a relative Path
	// resolves against Dir rather than the caller's cwd, so a relative binPath
	// would be double-joined and the executable wouldn't be found.
	if abs, err := filepath.Abs(binPath); err == nil {
		binPath = abs
	}
	if out == nil {
		out = io.Discard
	}
	return &Tool{bin: binPath, cwd: filepath.Dir(binPath), out: out}
}

// run executes the command via a pty, streaming the subprocess's native output straight through to w
// while also capturing it for parsing (e.g. LD). Success is determined by exit code alone; timeout is
// enforced via context, and defer cancel() reclaims the timer immediately on return.
func (t *Tool) run(w io.Writer, timeoutSec int, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSec)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, t.bin, args...)
	cmd.Dir = t.cwd
	f, err := pty.Start(cmd)
	if err != nil {
		return "", fmt.Errorf("start %s: %w", t.bin, err)
	}
	defer f.Close()

	// Passed straight through to the user (w) while also being captured into sb; io.Copy returns
	// when the pty closes as the subprocess exits (or is killed on timeout) — the pty returns EIO
	// on subprocess exit, which is safe to ignore.
	var sb strings.Builder
	_, _ = io.Copy(io.MultiWriter(w, &sb), f)

	err = cmd.Wait()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return sb.String(), fmt.Errorf("%s %s timed out after %ds", filepath.Base(t.bin), args[0], timeoutSec)
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return sb.String(), fmt.Errorf("%s %s exited with code %d", filepath.Base(t.bin), args[0], ee.ExitCode())
		}
		if !errors.Is(err, io.EOF) {
			return sb.String(), fmt.Errorf("%s %s: %w", filepath.Base(t.bin), args[0], err)
		}
	}
	return sb.String(), nil
}

func (t *Tool) ListDevices() ([]device.Device, error) {
	out, err := t.run(io.Discard, 30, "LD") // LD is an internal check; output is not passed through, only parsed
	if err != nil {
		return nil, err
	}
	return device.ParseLD(out), nil
}

func (t *Tool) DownloadBoot(loaderPath string) error {
	if _, err := os.Stat(loaderPath); err != nil {
		return fmt.Errorf("loader not found: %s", loaderPath)
	}
	_, err := t.run(t.out, 120, "DB", loaderPath)
	return err
}

func (t *Tool) UpgradeFirmware(img string) error {
	_, err := t.run(t.out, 1200, "UF", img)
	return err
}

func (t *Tool) WriteImage(img string) error {
	_, err := t.run(t.out, 1200, "WL", "0", img)
	return err
}

func (t *Tool) Reset() error {
	_, err := t.run(t.out, 30, "RD")
	return err
}

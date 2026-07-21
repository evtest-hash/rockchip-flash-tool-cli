// Package tool 封装 upgrade_tool 的 5 条原生命令,成功判定只认退出码。
// 烧录过程的输出直接复用 upgrade_tool 自己的打印(直通到 out),不再自行渲染。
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
	out io.Writer // upgrade_tool 原生输出直通到这里(通常 os.Stdout)
}

// New 创建封装。out 为 upgrade_tool 原生输出的直通目标;nil 视为丢弃。
func New(binPath string, out io.Writer) *Tool {
	// 转绝对路径:exec.Command 在设置 cmd.Dir 时,相对 Path 会相对 Dir 解析而非调用者
	// cwd,若 binPath 本身是相对路径会导致二次拼接、找不到可执行文件。
	if abs, err := filepath.Abs(binPath); err == nil {
		binPath = abs
	}
	if out == nil {
		out = io.Discard
	}
	return &Tool{bin: binPath, cwd: filepath.Dir(binPath), out: out}
}

// run 用 pty 执行命令,把子进程原生输出实时直通到 w,同时捕获返回供解析(如 LD)。
// 成功判定只认退出码;超时用 context 控制,defer cancel() 在返回时立即回收计时器。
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

	// 既直通给用户(w),又捕获到 sb;io.Copy 在子进程退出(或超时被 kill)
	// 导致 pty 关闭时返回(pty 在子进程退出时返回 EIO,忽略即可)。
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
	out, err := t.run(io.Discard, 30, "LD") // LD 是内部检测,输出不直通,仅解析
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

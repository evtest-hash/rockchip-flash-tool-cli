// Package tool 封装 upgrade_tool 的 5 条原生命令,成功判定只认退出码。
package tool

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/creack/pty"

	"github.com/focalcrest/rockchip-flash-tool-cli/internal/device"
)

type ProgressFunc func(pct int, line string)

type Tool struct {
	bin string
	cwd string
}

func New(binPath string) *Tool {
	// 转绝对路径:exec.Command 在设置 cmd.Dir 时,相对 Path 会相对 Dir 解析而非调用者
	// cwd,若 binPath 本身是相对路径会导致二次拼接、找不到可执行文件。
	if abs, err := filepath.Abs(binPath); err == nil {
		binPath = abs
	}
	return &Tool{bin: binPath, cwd: filepath.Dir(binPath)}
}

var (
	ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	pctRe  = regexp.MustCompile(`\((\d+)%\)`)
)

// run 用 pty 执行命令,逐行回调进度。exit!=0 或启动失败返回 error;同时返回完整输出。
// 超时通过 context 控制:defer cancel() 在函数返回时立即回收计时器,不会像
// sleep-goroutine 那样常驻到整个 timeoutSec 结束。
func (t *Tool) run(timeoutSec int, onProgress ProgressFunc, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSec)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, t.bin, args...)
	cmd.Dir = t.cwd
	f, err := pty.Start(cmd)
	if err != nil {
		return "", fmt.Errorf("start %s: %w", t.bin, err)
	}
	defer f.Close()

	var sb strings.Builder
	buf := make([]byte, 4096)
	var line strings.Builder
	flush := func() {
		clean := ansiRe.ReplaceAllString(line.String(), "")
		clean = strings.TrimSpace(strings.ReplaceAll(clean, "\x00", ""))
		if clean != "" && onProgress != nil {
			pct := -1
			if m := pctRe.FindStringSubmatch(clean); m != nil {
				pct, _ = strconv.Atoi(m[1])
			}
			onProgress(pct, clean)
		}
		line.Reset()
	}
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			sb.Write(buf[:n])
			for _, b := range buf[:n] {
				if b == '\r' || b == '\n' {
					flush()
				} else {
					line.WriteByte(b)
				}
			}
		}
		if rerr != nil {
			break // pty 在子进程退出时返回 EIO/EOF
		}
	}
	flush()

	err = cmd.Wait()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return sb.String(), fmt.Errorf("%s %s timed out after %ds", filepath.Base(t.bin), args[0], timeoutSec)
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return sb.String(), fmt.Errorf("%s %s exited with code %d", filepath.Base(t.bin), args[0], ee.ExitCode())
		}
		// pty 关闭导致的读错误在子进程正常退出时可忽略;仅当 Wait 报非退出错误才算失败
		if !errors.Is(err, io.EOF) {
			return sb.String(), fmt.Errorf("%s %s: %w", filepath.Base(t.bin), args[0], err)
		}
	}
	return sb.String(), nil
}

func (t *Tool) ListDevices() ([]device.Device, error) {
	out, err := t.run(30, nil, "LD")
	if err != nil {
		return nil, err
	}
	return device.ParseLD(out), nil
}

func (t *Tool) DownloadBoot(loaderPath string) error {
	if _, err := os.Stat(loaderPath); err != nil {
		return fmt.Errorf("loader not found: %s", loaderPath)
	}
	_, err := t.run(120, nil, "DB", loaderPath)
	return err
}

func (t *Tool) UpgradeFirmware(img string, onProgress ProgressFunc) error {
	_, err := t.run(1200, onProgress, "UF", img)
	return err
}

func (t *Tool) WriteImage(img string, onProgress ProgressFunc) error {
	_, err := t.run(1200, onProgress, "WL", "0", img)
	return err
}

func (t *Tool) Reset() error {
	_, err := t.run(30, nil, "RD")
	return err
}

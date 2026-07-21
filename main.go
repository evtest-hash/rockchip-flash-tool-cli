// Command rockchip-flash-tool-cli:一条命令自动烧录 Rockchip 板子(仅 macOS)。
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

// 退出码(见设计文档 §5)
const (
	exitOK          = 0
	exitInternal    = 1
	exitNoDevice    = 2
	exitBadImage    = 3
	exitBadFormat   = 4 // 预留:当前只区分 RK/Raw,不会触发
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
	flagChip   = flag.String("chip", "", "强制芯片型号(如 RK3566),跳过自动识别")
	flagLoader = flag.String("loader", "", "强制指定 loader 文件路径")
	flagTool   = flag.String("tool", "", "使用外部 upgrade_tool 路径(默认用内置)")
)

func main() {
	flag.Parse()
	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "用法: rockchip-flash-tool-cli <镜像路径> [--chip RK3566] [--loader <path>] [--tool <path>]")
		os.Exit(exitInternal)
	}

	toolPath := *flagTool
	rkbinDir := ""
	if toolPath == "" {
		tp, rd, cleanup, err := resource.Extract()
		if err != nil {
			fmt.Fprintf(os.Stderr, "初始化失败: %v\n", err)
			os.Exit(exitInternal)
		}
		defer cleanup()
		toolPath, rkbinDir = tp, rd
	}
	os.Exit(run(flag.Args(), tool.New(toolPath, os.Stdout), rkbinDir, os.Stdout))
}

// fail 打印统一的 "===== FAIL: … =====" 行并返回退出码。
func fail(stdout io.Writer, code int, format string, args ...any) int {
	fmt.Fprintf(stdout, "===== FAIL: "+format+" =====\n", args...)
	return code
}

func run(args []string, tl flasher, rkbinDir string, stdout io.Writer) int {
	img := args[0]
	if _, err := os.Stat(img); err != nil {
		return fail(stdout, exitBadImage, "镜像不可读 (%s)", img)
	}
	// upgrade_tool 子进程的 cwd 被 internal/tool 设为 upgrade_tool 所在目录,
	// 相对路径的镜像会被错误地相对该目录解析,必须转成绝对路径再传入。
	absImg, err := filepath.Abs(img)
	if err != nil {
		return fail(stdout, exitBadImage, "镜像路径无法解析 (%s): %v", img, err)
	}
	img = absImg

	devs, err := tl.ListDevices()
	if err != nil {
		return fail(stdout, exitNoDevice, "设备扫描失败: %v", err)
	}
	if len(devs) == 0 {
		return fail(stdout, exitNoDevice, "未检测到设备,请让板子进入 Loader/Maskrom 模式并插好 USB")
	}
	dev := devs[0]

	// 解析芯片
	var chip chipdb.Entry
	if *flagChip != "" {
		e, ok := chipdb.ByName(*flagChip)
		if !ok {
			return fail(stdout, exitNoDevice, "未知芯片 %q", *flagChip)
		}
		chip = e
	} else {
		e, ok := chipdb.ByPID(dev.PID)
		if !ok {
			return fail(stdout, exitNoDevice, "无法识别芯片 (PID=0x%04X),请用 --chip 指定", dev.PID)
		}
		chip = e
	}

	format, _ := image.Detect(img) // Detect 仅在文件不可读时报错,上面已 stat 过

	fmt.Fprintf(stdout, "设备: %s  模式: %s  镜像: %s\n", chip.Name, dev.Mode, img)

	// 决策:RK 格式直接 UF;否则(裸镜像)maskrom 先下 loader 再 WL。
	// 烧录进度由 upgrade_tool 自己打印(internal/tool 已直通到 stdout)。
	if format == image.RK {
		if err := tl.UpgradeFirmware(img); err != nil {
			return fail(stdout, exitFlashFailed, "烧录失败: %v", err)
		}
	} else {
		if dev.Mode == device.Maskrom {
			if code := ensureLoader(tl, chip, rkbinDir, stdout); code != exitOK {
				return code
			}
		}
		if err := tl.WriteImage(img); err != nil {
			return fail(stdout, exitFlashFailed, "烧录失败: %v", err)
		}
		if err := tl.Reset(); err != nil {
			// 复位失败不推翻烧录结果,仅告警
			fmt.Fprintf(stdout, "  警告: 复位命令未成功: %v\n", err)
		}
	}

	fmt.Fprintln(stdout, "===== PASS =====")
	return exitOK
}

// ensureLoader 在 maskrom+裸镜像时确定并下载 loader。
func ensureLoader(tl flasher, chip chipdb.Entry, rkbinDir string, stdout io.Writer) int {
	var loaderPath string
	if *flagLoader != "" {
		abs, err := filepath.Abs(*flagLoader)
		if err != nil {
			return fail(stdout, exitNoLoader, "--loader 路径无效: %v", err)
		}
		loaderPath = abs
	} else {
		if chip.LoaderPrefix == "" { // defensive; should not happen with the new table
			return fail(stdout, exitNoLoader, "芯片 %s 无内置 loader,请用 --loader 指定", chip.Name)
		}
		lp, err := loader.Find(rkbinDir, chip.LoaderPrefix)
		if err != nil {
			return fail(stdout, exitNoLoader, "未找到 %s 的 loader: %v", chip.Name, err)
		}
		loaderPath = lp
	}
	fmt.Fprintf(stdout, "  下载 loader: %s\n", loaderPath)
	if err := tl.DownloadBoot(loaderPath); err != nil {
		return fail(stdout, exitFlashFailed, "loader 下载失败: %v", err)
	}
	return exitOK
}

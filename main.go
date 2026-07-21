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
	UpgradeFirmware(string, tool.ProgressFunc) error
	WriteImage(string, tool.ProgressFunc) error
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
	os.Exit(run(flag.Args(), tool.New(toolPath), rkbinDir, os.Stdout))
}

func run(args []string, tl flasher, rkbinDir string, stdout io.Writer) int {
	img := args[0]
	if _, err := os.Stat(img); err != nil {
		fmt.Fprintf(stdout, "===== FAIL: 镜像不可读 (%s) =====\n", img)
		return exitBadImage
	}
	// upgrade_tool 子进程的 cwd 被 internal/tool 设为 upgrade_tool 所在目录,
	// 相对路径的镜像会被错误地相对该目录解析,必须转成绝对路径再传入。
	absImg, err := filepath.Abs(img)
	if err != nil {
		fmt.Fprintf(stdout, "===== FAIL: 镜像路径无法解析 (%s): %v =====\n", img, err)
		return exitBadImage
	}
	img = absImg

	devs, err := tl.ListDevices()
	if err != nil {
		fmt.Fprintf(stdout, "===== FAIL: 设备扫描失败: %v =====\n", err)
		return exitNoDevice
	}
	if len(devs) == 0 {
		fmt.Fprintln(stdout, "===== FAIL: 未检测到设备,请让板子进入 Loader/Maskrom 模式并插好 USB =====")
		return exitNoDevice
	}
	dev := devs[0]

	// 解析芯片
	var chip chipdb.Entry
	if *flagChip != "" {
		e, ok := chipdb.ByName(*flagChip)
		if !ok {
			fmt.Fprintf(stdout, "===== FAIL: 未知芯片 %q =====\n", *flagChip)
			return exitNoDevice
		}
		chip = e
	} else {
		e, ok := chipdb.ByPID(dev.PID)
		if !ok {
			fmt.Fprintf(stdout, "===== FAIL: 无法识别芯片 (PID=0x%04X),请用 --chip 指定 =====\n", dev.PID)
			return exitNoDevice
		}
		chip = e
	}

	format, _ := image.Detect(img) // Detect 仅在文件不可读时报错,上面已 stat 过

	fmt.Fprintf(stdout, "设备: %s  模式: %s  镜像: %s\n", chip.Name, dev.Mode, img)

	onProg := func(pct int, line string) {
		if pct >= 0 {
			fmt.Fprintf(stdout, "  烧录中 %d%%\n", pct)
		}
	}

	// 决策:RK 格式直接 UF;否则(裸镜像)maskrom 先下 loader 再 WL
	if format == image.RK {
		if err := tl.UpgradeFirmware(img, onProg); err != nil {
			fmt.Fprintf(stdout, "===== FAIL: 烧录失败: %v =====\n", err)
			return exitFlashFailed
		}
	} else {
		if dev.Mode == device.Maskrom {
			if code := ensureLoader(tl, chip, rkbinDir, stdout); code != exitOK {
				return code
			}
		}
		if err := tl.WriteImage(img, onProg); err != nil {
			fmt.Fprintf(stdout, "===== FAIL: 烧录失败: %v =====\n", err)
			return exitFlashFailed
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
			fmt.Fprintf(stdout, "===== FAIL: loader 路径无法解析 (%s): %v =====\n", *flagLoader, err)
			return exitNoLoader
		}
		loaderPath = abs
	} else {
		if !chip.AutoLoader || chip.LoaderPrefix == "" {
			fmt.Fprintf(stdout, "===== FAIL: 芯片 %s 不支持按 PID 自动选 loader,请用 --chip/--loader 指定 =====\n", chip.Name)
			return exitNoLoader
		}
		lp, err := loader.Find(rkbinDir, chip.LoaderPrefix) // loader.Find 已返回绝对路径
		if err != nil {
			fmt.Fprintf(stdout, "===== FAIL: 未找到 %s 的 loader: %v =====\n", chip.Name, err)
			return exitNoLoader
		}
		loaderPath = lp
	}
	fmt.Fprintf(stdout, "  下载 loader: %s\n", loaderPath)
	if err := tl.DownloadBoot(loaderPath); err != nil {
		fmt.Fprintf(stdout, "===== FAIL: loader 下载失败: %v =====\n", err)
		return exitFlashFailed
	}
	return exitOK
}

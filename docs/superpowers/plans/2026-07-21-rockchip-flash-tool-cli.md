# rockchip-flash-tool-cli Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 一个 macOS 单二进制 CLI,`rockchip-flash-tool-cli <镜像>` 一条命令自动识别设备/芯片/镜像格式并烧录 Rockchip 板子,烧完打印 PASS/FAIL。

**Architecture:** Go 编写,`go:embed` 内嵌官方 `upgrade_tool`(darwin universal2)与 rkbin loader 库,运行时释放到临时目录后 shell 调用。真正烧录全部委托 `upgrade_tool` 的 5 条原生命令(LD/DB/UF/WL/RD);Go 层只做自动编排 + 防呆壳。成功判定统一以 `upgrade_tool` 退出码为准。

**Tech Stack:** Go 1.22+,`github.com/creack/pty`(实时进度),标准库 `embed`/`os/exec`/`regexp`。构建产物为 universal2 单文件。

## Global Constraints

- 平台:仅 macOS(amd64 + arm64,universal2)。不引入 Windows/Linux 分支代码。
- 命令名与产物名:`rockchip-flash-tool-cli`。
- 成功判定:**只认 `upgrade_tool` 退出码**(`exit==0` 成功);关键字/百分比仅用于展示与日志,不作判定门槛。
- 镜像格式:**只区分"是否 RK 格式"**——头部 `RKFW`/`RKAF` → RK(走 UF);其余一律 Raw(走 WL 0)。不做 UNKNOWN 盲试。
- Fail-safe:仅当 PID 命中"允许自动下 loader"的芯片(`AutoLoader==true`)时才自动下 loader;否则要求 `--chip`/`--loader`,报退出码 5,绝不猜 loader。
- loader 版本挑选:精确前缀过滤 + 解析结尾 `vX.Y.Z` 取最高版本。
- 退出码:`0`成功 `1`内部异常 `2`无设备/芯片无法识别 `3`镜像不可读 `4`格式不支持 `5`需要loader但无法确定 `6`烧录失败 `7`校验不过。
- 对操作员不吐 Go 堆栈,只输出单行可读信息;细节进日志。

---

### Task 1: 工程脚手架 + 镜像格式识别 (`internal/image`)

**Files:**
- Create: `go.mod`
- Create: `internal/image/image.go`
- Test: `internal/image/image_test.go`

**Interfaces:**
- Consumes: 无
- Produces:
  - `type Format int` with `const ( RK Format = iota; Raw )`
  - `func Detect(path string) (Format, error)` — 读文件头 4096 字节;头 4 字节 `RKFW` 或 `RKAF` ⇒ `RK`;其余 ⇒ `Raw`;文件不可读 ⇒ error。
  - `func (f Format) String() string` — `"RK"` / `"Raw"`。

- [ ] **Step 1: 初始化 go module**

Run:
```bash
cd /private/tmp/rockchip-flash-tool-cli
go mod init github.com/focalcrest/rockchip-flash-tool-cli
```
Expected: 生成 `go.mod`,内容含 `go 1.22`(或本机版本)。

- [ ] **Step 2: 写失败测试**

Create `internal/image/image_test.go`:
```go
package image

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTemp(t *testing.T, head []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "img.bin")
	buf := make([]byte, 8192)
	copy(buf, head)
	if err := os.WriteFile(p, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name string
		head []byte
		want Format
	}{
		{"rkfw", []byte("RKFW"), RK},
		{"rkaf", []byte("RKAF"), RK},
		{"gpt-raw", []byte{0x00, 0x11, 0x22, 0x33}, Raw},
		{"zero-raw", []byte{}, Raw},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Detect(writeTemp(t, c.head))
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != c.want {
				t.Fatalf("Detect=%v want %v", got, c.want)
			}
		})
	}
}

func TestDetectMissingFile(t *testing.T) {
	if _, err := Detect("/no/such/file"); err == nil {
		t.Fatal("expected error for missing file")
	}
}
```

- [ ] **Step 3: 运行测试确认失败**

Run: `go test ./internal/image/`
Expected: FAIL / build error(`Detect`、`Format`、`RK`、`Raw` 未定义)。

- [ ] **Step 4: 写最小实现**

Create `internal/image/image.go`:
```go
// Package image 判定烧录镜像是否为 Rockchip 固件格式(RKFW/RKAF)。
package image

import (
	"bytes"
	"fmt"
	"os"
)

type Format int

const (
	RK Format = iota // Rockchip 固件 (RKFW/RKAF)，走 upgrade_tool UF
	Raw              // 其余一律按裸镜像，走 upgrade_tool WL 0
)

func (f Format) String() string {
	if f == RK {
		return "RK"
	}
	return "Raw"
}

// Detect 读取文件头判定格式。只区分"是否 RK 格式"。
func Detect(path string) (Format, error) {
	f, err := os.Open(path)
	if err != nil {
		return Raw, fmt.Errorf("open image: %w", err)
	}
	defer f.Close()

	head := make([]byte, 4096)
	n, _ := f.Read(head)
	head = head[:n]

	if bytes.HasPrefix(head, []byte("RKFW")) || bytes.HasPrefix(head, []byte("RKAF")) {
		return RK, nil
	}
	return Raw, nil
}
```

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./internal/image/`
Expected: PASS(ok）。

- [ ] **Step 6: 提交**

```bash
git add go.mod internal/image/
git commit -m "feat(image): RK-format detection + go module scaffold"
```

---

### Task 2: LD 输出解析 (`internal/device`)

**Files:**
- Create: `internal/device/device.go`
- Test: `internal/device/device_test.go`

**Interfaces:**
- Consumes: 无
- Produces:
  - `type Mode string` with `const ( Maskrom Mode = "Maskrom"; Loader Mode = "Loader" )`
  - `type Device struct { DevNo int; VID uint16; PID uint16; Mode Mode }`
  - `func ParseLD(output string) []Device` — 解析 `upgrade_tool LD` 输出的所有设备行(可能为空 slice)。

- [ ] **Step 1: 写失败测试**

Create `internal/device/device_test.go`:
```go
package device

import "testing"

func TestParseLD(t *testing.T) {
	out := "DevNo=1 Vid=0x2207,Pid=0x350a,LocationID=305 Maskrom\r\n"
	devs := ParseLD(out)
	if len(devs) != 1 {
		t.Fatalf("got %d devices, want 1", len(devs))
	}
	d := devs[0]
	if d.DevNo != 1 || d.VID != 0x2207 || d.PID != 0x350a || d.Mode != Maskrom {
		t.Fatalf("bad parse: %+v", d)
	}
}

func TestParseLDLoaderMode(t *testing.T) {
	out := "DevNo=1 Vid=0x2207,Pid=0x350a,LocationID=104 Loader"
	devs := ParseLD(out)
	if len(devs) != 1 || devs[0].Mode != Loader {
		t.Fatalf("bad parse: %+v", devs)
	}
}

func TestParseLDNone(t *testing.T) {
	if devs := ParseLD("no devices found\n"); len(devs) != 0 {
		t.Fatalf("want 0 devices, got %d", len(devs))
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/device/`
Expected: FAIL(未定义 `ParseLD` 等)。

- [ ] **Step 3: 写最小实现**

Create `internal/device/device.go`:
```go
// Package device 解析 upgrade_tool LD 的设备列表输出。
package device

import (
	"regexp"
	"strconv"
)

type Mode string

const (
	Maskrom Mode = "Maskrom"
	Loader  Mode = "Loader"
)

type Device struct {
	DevNo int
	VID   uint16
	PID   uint16
	Mode  Mode
}

var ldRe = regexp.MustCompile(
	`DevNo=(\d+)\s+Vid=0x([0-9a-fA-F]+),\s*Pid=0x([0-9a-fA-F]+),\s*LocationID=\w+\s+(Maskrom|Loader)`)

// ParseLD 解析 LD 输出的所有设备行。无匹配返回空 slice。
func ParseLD(output string) []Device {
	var out []Device
	for _, m := range ldRe.FindAllStringSubmatch(output, -1) {
		devNo, _ := strconv.Atoi(m[1])
		vid, _ := strconv.ParseUint(m[2], 16, 16)
		pid, _ := strconv.ParseUint(m[3], 16, 16)
		out = append(out, Device{
			DevNo: devNo,
			VID:   uint16(vid),
			PID:   uint16(pid),
			Mode:  Mode(m[4]),
		})
	}
	return out
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/device/`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/device/
git commit -m "feat(device): parse upgrade_tool LD output"
```

---

### Task 3: 芯片表 (`internal/chipdb`)

**Files:**
- Create: `internal/chipdb/chipdb.go`
- Test: `internal/chipdb/chipdb_test.go`

**Interfaces:**
- Consumes: 无
- Produces:
  - `type Entry struct { PID uint16; Name string; Match []string; LoaderPrefix string; AutoLoader bool }`
    - `Name`:展示名(如 `"RK3566/RK3568"`)。`Match`:`--chip` 可接受的小写名。`LoaderPrefix`:rkbin 文件名前缀(无则空串)。`AutoLoader`:是否允许按 PID 自动下 loader。
  - `func ByPID(pid uint16) (Entry, bool)`
  - `func ByName(name string) (Entry, bool)` — 大小写不敏感,匹配 `Match`。

- [ ] **Step 1: 写失败测试**

Create `internal/chipdb/chipdb_test.go`:
```go
package chipdb

import "testing"

func TestByPID_RK3566(t *testing.T) {
	e, ok := ByPID(0x350a)
	if !ok || e.LoaderPrefix != "rk356x_spl_loader" || !e.AutoLoader {
		t.Fatalf("RK3566 lookup wrong: %+v ok=%v", e, ok)
	}
}

func TestByPID_RV11xx_NoAutoLoader(t *testing.T) {
	e, ok := ByPID(0x110c)
	if !ok {
		t.Fatal("0x110c should be recognized")
	}
	if e.AutoLoader {
		t.Fatal("0x110c (RV1126/RV1106 collision) must NOT auto-load loader")
	}
}

func TestByPID_Unknown(t *testing.T) {
	if _, ok := ByPID(0xffff); ok {
		t.Fatal("0xffff should be unknown")
	}
}

func TestByName(t *testing.T) {
	e, ok := ByName("rk3528")
	if !ok || e.PID != 0x350c || e.LoaderPrefix != "rk3528_spl_loader" {
		t.Fatalf("ByName rk3528 wrong: %+v ok=%v", e, ok)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/chipdb/`
Expected: FAIL(未定义)。

- [ ] **Step 3: 写实现(表来自 spec §7)**

Create `internal/chipdb/chipdb.go`:
```go
// Package chipdb 提供 PID -> 芯片/loader 的合并查找表(见设计文档 §7)。
package chipdb

import "strings"

type Entry struct {
	PID          uint16
	Name         string
	Match        []string // 小写,供 --chip 匹配
	LoaderPrefix string   // rkbin 文件名前缀;空串表示无
	AutoLoader   bool     // 是否允许按 PID 自动下载 loader
}

// table:AutoLoader=true 者可按 PID 自动下 loader;false 者需 --chip。
var table = []Entry{
	{0x350a, "RK3566/RK3568", []string{"rk3566", "rk3568"}, "rk356x_spl_loader", true},
	{0x350b, "RK3588", []string{"rk3588", "rk3582", "rk3583"}, "rk3588_spl_loader", true},
	{0x350c, "RK3528", []string{"rk3528"}, "rk3528_spl_loader", true}, // 推断(排除法)
	{0x350d, "RK3562", []string{"rk3562"}, "rk3562_spl_loader", true}, // 推断(xrock)
	{0x350e, "RK3576", []string{"rk3576"}, "rk3576_spl_loader", true},
	{0x350f, "RK3506", []string{"rk3506"}, "rk3506_spl_loader", true},
	{0x330c, "RK3399", []string{"rk3399"}, "rk3399_loader", true},
	{0x330a, "RK3368", []string{"rk3368"}, "rk3368_loader", true},
	{0x330e, "RK3308", []string{"rk3308"}, "rk3308_loader", true},
	{0x330d, "RK3326/PX30", []string{"rk3326", "px30"}, "rk3326_loader", true},
	{0x320c, "RK3328", []string{"rk3328"}, "rk3328_loader", true},
	{0x320b, "RK3228/RK3229", []string{"rk3228", "rk3229"}, "rk322x_loader", true},
	{0x320a, "RK3288", []string{"rk3288"}, "rk3288_loader", true},
	{0x310d, "RK3126", []string{"rk3126"}, "rk3126_loader", true},
	{0x310c, "RK3128", []string{"rk3128"}, "rk3128_loader", true},
	{0x310b, "RK3188", []string{"rk3188"}, "rk3188_loader", true},
	{0x301a, "RK3036", []string{"rk3036"}, "rk3036_loader", true},
	{0x180a, "RK1808", []string{"rk1808"}, "rk1808_loader", true},

	// 可识别但禁止 PID 自动下 loader(撞 PID / loader 缺失)——需 --chip
	{0x110c, "RV1126/RV1106", []string{"rv1126", "rv1106"}, "", false},
	{0x110b, "RV1109", []string{"rv1109"}, "rv110x_loader", false},
	{0x330b, "RK3366", []string{"rk3366"}, "rk3366_loader", false},
	{0x310a, "RK3066B", []string{"rk3066b"}, "", false},
	{0x300a, "RK3066", []string{"rk3066"}, "", false},
	{0x300b, "RK3168", []string{"rk3168"}, "", false},
}

func ByPID(pid uint16) (Entry, bool) {
	for _, e := range table {
		if e.PID == pid {
			return e, true
		}
	}
	return Entry{}, false
}

func ByName(name string) (Entry, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, e := range table {
		for _, m := range e.Match {
			if m == n {
				return e, true
			}
		}
	}
	return Entry{}, false
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/chipdb/`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/chipdb/
git commit -m "feat(chipdb): merged PID->chip/loader table with fail-safe flags"
```

---

### Task 4: loader 挑选 (`internal/loader`)

**Files:**
- Create: `internal/loader/loader.go`
- Test: `internal/loader/loader_test.go`

**Interfaces:**
- Consumes: 无
- Produces:
  - `func Find(dir, prefix string) (string, error)` — 在 `dir` 内找文件名以 `prefix` 开头(其后紧跟 `_` 或 `.`)、扩展名 `.bin` 的文件,按结尾 `vX.Y.Z` 版本取最高,返回绝对路径;无匹配返回 error。

- [ ] **Step 1: 写失败测试**

Create `internal/loader/loader_test.go`:
```go
package loader

import (
	"os"
	"path/filepath"
	"testing"
)

func touch(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte{0}, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindHighestVersion(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "rk356x_spl_loader_v1.9.111.bin")
	touch(t, dir, "rk356x_spl_loader_v1.23.114.bin") // 应选这个(语义版本最高)
	touch(t, dir, "rk3588_spl_loader_v1.19.113.bin") // 前缀不符,忽略

	got, err := Find(dir, "rk356x_spl_loader")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "rk356x_spl_loader_v1.23.114.bin" {
		t.Fatalf("got %s, want v1.23.114", filepath.Base(got))
	}
}

func TestFindPrefixNoBleed(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "rk322x_loader_at_v1.10.256.bin") // 不应被 "rk322x_loader" 误命中
	if _, err := Find(dir, "rk322x_loader"); err == nil {
		t.Fatal("expected no match (prefix must be followed by _<digit> or .)")
	}
}

func TestFindNone(t *testing.T) {
	if _, err := Find(t.TempDir(), "rk356x_spl_loader"); err == nil {
		t.Fatal("expected error when no loader present")
	}
}
```

> 注:`rk322x_loader_at` 的下一段是 `at`(非版本号),按"前缀后须紧跟 `_v<数字>` 或 `.`"规则应排除;而正牌 `rk322x_loader_v1.10.256.bin` 前缀后是 `_v1`,命中。测试用例只放了 `_at` 变体,故期望无匹配。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/loader/`
Expected: FAIL(未定义 `Find`)。

- [ ] **Step 3: 写实现**

Create `internal/loader/loader.go`:
```go
// Package loader 在 rkbin 目录中按前缀+最高版本挑选 loader 文件。
package loader

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// verRe 捕获结尾 vX.Y.Z(允许 .bin 后缀)。
var verRe = regexp.MustCompile(`_v(\d+)\.(\d+)\.(\d+)\.bin$`)

// Find 返回 dir 中前缀匹配且版本最高的 loader 绝对路径。
func Find(dir, prefix string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read rkbin dir: %w", err)
	}
	best := ""
	var bestVer [3]int
	for _, ent := range entries {
		name := ent.Name()
		if !strings.HasSuffix(name, ".bin") {
			continue
		}
		// 前缀后必须紧跟 "_<数字>" 或 "."(避免 rk322x_loader 误命中 rk322x_loader_at)
		rest := strings.TrimPrefix(name, prefix)
		if rest == name {
			continue // 无此前缀
		}
		if !(strings.HasPrefix(rest, ".") ||
			(strings.HasPrefix(rest, "_v") && len(rest) > 2 && rest[2] >= '0' && rest[2] <= '9')) {
			continue
		}
		m := verRe.FindStringSubmatch(name)
		if m == nil {
			// 无版本号但前缀精确匹配 "<prefix>.bin" 也接受(版本视为 0.0.0)
			if rest == ".bin" && best == "" {
				best = name
			}
			continue
		}
		var v [3]int
		v[0], _ = strconv.Atoi(m[1])
		v[1], _ = strconv.Atoi(m[2])
		v[2], _ = strconv.Atoi(m[3])
		if best == "" || less(bestVer, v) {
			best, bestVer = name, v
		}
	}
	if best == "" {
		return "", fmt.Errorf("no loader matching prefix %q in %s", prefix, dir)
	}
	return filepath.Join(dir, best), nil
}

func less(a, b [3]int) bool {
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/loader/`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/loader/
git commit -m "feat(loader): semver-highest loader picker with exact-prefix guard"
```

---

### Task 5: upgrade_tool 封装 (`internal/tool`)

**Files:**
- Create: `internal/tool/tool.go`
- Test: `internal/tool/tool_test.go`
- Test fixture: `internal/tool/testdata/mock_upgrade_tool.sh`

**Interfaces:**
- Consumes: `internal/device`(`device.Device`, `device.ParseLD`)
- Produces:
  - `type ProgressFunc func(pct int, line string)`
  - `type Tool struct { ... }`
  - `func New(binPath string) *Tool`
  - `func (t *Tool) ListDevices() ([]device.Device, error)`
  - `func (t *Tool) DownloadBoot(loaderPath string) error`
  - `func (t *Tool) UpgradeFirmware(img string, onProgress ProgressFunc) error`
  - `func (t *Tool) WriteImage(img string, onProgress ProgressFunc) error`
  - `func (t *Tool) Reset() error`
  - 语义:所有命令 `exit==0` 返回 nil;否则返回含退出码的 error。

- [ ] **Step 1: 加 pty 依赖**

Run:
```bash
go get github.com/creack/pty@latest
```
Expected: `go.mod` 增加 `github.com/creack/pty`。

- [ ] **Step 2: 写 mock upgrade_tool 夹具**

Create `internal/tool/testdata/mock_upgrade_tool.sh`:
```sh
#!/bin/sh
# 模拟 upgrade_tool:按第一个参数打印预置输出并返回预置退出码。
case "$1" in
  LD)
    echo "DevNo=1 Vid=0x2207,Pid=0x350a,LocationID=305 Maskrom"
    exit 0
    ;;
  WL)
    i=1
    while [ "$i" -le 100 ]; do
      printf 'Write LBA from file (%d%%)\r\n' "$i"
      i=$((i + 1))
    done
    exit 0
    ;;
  FAILCMD)
    echo "some error happened"
    exit 3
    ;;
  *)
    echo "$1 ok."
    exit 0
    ;;
esac
```
然后:
```bash
chmod +x internal/tool/testdata/mock_upgrade_tool.sh
```

- [ ] **Step 3: 写失败测试**

Create `internal/tool/tool_test.go`:
```go
package tool

import "testing"

const mock = "testdata/mock_upgrade_tool.sh"

func TestListDevices(t *testing.T) {
	devs, err := New(mock).ListDevices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 || devs[0].PID != 0x350a {
		t.Fatalf("bad devices: %+v", devs)
	}
}

func TestWriteImageProgressAndSuccess(t *testing.T) {
	maxPct := 0
	err := New(mock).WriteImage("dummy.img", func(pct int, line string) {
		if pct > maxPct {
			maxPct = pct
		}
	})
	if err != nil {
		t.Fatalf("WriteImage err: %v", err)
	}
	if maxPct != 100 {
		t.Fatalf("progress reached %d%%, want 100%%", maxPct)
	}
}

func TestNonZeroExitIsError(t *testing.T) {
	// 直接用内部 run 触发 FAILCMD:退出码 3 必须成 error。
	_, err := New(mock).run(10, nil, "FAILCMD")
	if err == nil {
		t.Fatal("exit code 3 must be reported as error")
	}
}
```

- [ ] **Step 4: 运行测试确认失败**

Run: `go test ./internal/tool/`
Expected: FAIL(未定义)。

- [ ] **Step 5: 写实现**

Create `internal/tool/tool.go`:
```go
// Package tool 封装 upgrade_tool 的 5 条原生命令,成功判定只认退出码。
package tool

import (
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
	return &Tool{bin: binPath, cwd: filepath.Dir(binPath)}
}

var (
	ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	pctRe  = regexp.MustCompile(`\((\d+)%\)`)
)

// run 用 pty 执行命令,逐行回调进度。exit!=0 或启动失败返回 error;同时返回完整输出。
func (t *Tool) run(timeoutSec int, onProgress ProgressFunc, args ...string) (string, error) {
	cmd := exec.Command(t.bin, args...)
	cmd.Dir = t.cwd
	f, err := pty.Start(cmd)
	if err != nil {
		return "", fmt.Errorf("start %s: %w", t.bin, err)
	}
	defer f.Close()

	done := make(chan struct{})
	go func() {
		time.Sleep(time.Duration(timeoutSec) * time.Second)
		select {
		case <-done:
		default:
			_ = cmd.Process.Kill()
		}
	}()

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
	close(done)

	err = cmd.Wait()
	if err != nil {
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
```

- [ ] **Step 6: 运行测试确认通过**

Run: `go test ./internal/tool/`
Expected: PASS(进度到 100%、非零退出成 error)。

- [ ] **Step 7: 提交**

```bash
git add go.mod go.sum internal/tool/
git commit -m "feat(tool): upgrade_tool wrapper (pty progress, exit-code-only success)"
```

---

### Task 6: 内嵌资源释放 (`internal/resource`)

**Files:**
- Create: `internal/resource/resource.go`
- Create: `internal/resource/assets/.gitkeep`(占位;真资源构建时放入)
- Test: `internal/resource/resource_test.go`

**Interfaces:**
- Consumes: 无
- Produces:
  - `func Extract() (toolPath string, rkbinDir string, cleanup func() error, err error)` — 把内嵌的 `assets/upgrade_tool` 与 `assets/rkbin/*` 释放到临时目录,`upgrade_tool` 置可执行位;返回两路径与清理函数。若内嵌资源缺失返回 error。

> 说明:`go:embed` 要求被嵌入文件在构建时存在。本任务用一个 **构建标签隔离的测试替身**验证释放逻辑,不依赖真二进制;真资源在 Task 8 打包时注入。

- [ ] **Step 1: 建占位资源目录**

Run:
```bash
mkdir -p internal/resource/assets/rkbin
printf 'MOCKTOOL' > internal/resource/assets/upgrade_tool
printf 'x' > internal/resource/assets/rkbin/rk356x_spl_loader_v1.23.114.bin
touch internal/resource/assets/.gitkeep
```

> 占位文件让 `go:embed` 与测试可跑;Task 8 打包脚本会用真文件覆盖它们。占位 `upgrade_tool` 不入库(见 .gitignore),但测试需要它存在——测试运行前由本步骤生成。

- [ ] **Step 2: 写失败测试**

Create `internal/resource/resource_test.go`:
```go
package resource

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtract(t *testing.T) {
	toolPath, rkbinDir, cleanup, err := Extract()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	fi, err := os.Stat(toolPath)
	if err != nil {
		t.Fatalf("tool not extracted: %v", err)
	}
	if fi.Mode()&0o100 == 0 {
		t.Fatal("upgrade_tool must be executable")
	}
	if _, err := os.Stat(filepath.Join(rkbinDir, "rk356x_spl_loader_v1.23.114.bin")); err != nil {
		t.Fatalf("rkbin not extracted: %v", err)
	}
}

func TestCleanupRemoves(t *testing.T) {
	toolPath, _, cleanup, err := Extract()
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	if _, err := os.Stat(toolPath); !os.IsNotExist(err) {
		t.Fatal("cleanup should remove extracted files")
	}
}
```

- [ ] **Step 3: 运行测试确认失败**

Run: `go test ./internal/resource/`
Expected: FAIL(未定义 `Extract`)。

- [ ] **Step 4: 写实现**

Create `internal/resource/resource.go`:
```go
// Package resource 将内嵌的 upgrade_tool 与 rkbin 释放到临时目录供运行时调用。
package resource

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed assets/upgrade_tool assets/rkbin/*
var assets embed.FS

// Extract 释放资源到临时目录,返回 upgrade_tool 路径、rkbin 目录、清理函数。
func Extract() (string, string, func() error, error) {
	tmp, err := os.MkdirTemp("", "rkflash-*")
	if err != nil {
		return "", "", nil, err
	}
	cleanup := func() error { return os.RemoveAll(tmp) }

	// upgrade_tool
	data, err := assets.ReadFile("assets/upgrade_tool")
	if err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("embedded upgrade_tool missing: %w", err)
	}
	toolPath := filepath.Join(tmp, "upgrade_tool")
	if err := os.WriteFile(toolPath, data, 0o755); err != nil {
		cleanup()
		return "", "", nil, err
	}

	// rkbin/*
	rkbinDir := filepath.Join(tmp, "rkbin")
	if err := os.MkdirAll(rkbinDir, 0o755); err != nil {
		cleanup()
		return "", "", nil, err
	}
	err = fs.WalkDir(assets, "assets/rkbin", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, e := assets.ReadFile(p)
		if e != nil {
			return e
		}
		return os.WriteFile(filepath.Join(rkbinDir, filepath.Base(p)), b, 0o644)
	})
	if err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("extract rkbin: %w", err)
	}
	return toolPath, rkbinDir, cleanup, nil
}
```

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./internal/resource/`
Expected: PASS。

- [ ] **Step 6: 更新 .gitignore(真资源不入库,保留占位结构说明)**

Edit `.gitignore`,追加:
```
# 打包时注入的真二进制/loader(勿入库);占位由构建脚本或测试生成
internal/resource/assets/upgrade_tool
internal/resource/assets/rkbin/*.bin
```

- [ ] **Step 7: 提交**

```bash
git add internal/resource/resource.go internal/resource/resource_test.go internal/resource/assets/.gitkeep .gitignore
git commit -m "feat(resource): embed + extract upgrade_tool and rkbin to tempdir"
```

---

### Task 7: 编排入口 (`main.go`)

**Files:**
- Create: `main.go`
- Test: `main_test.go`

**Interfaces:**
- Consumes: `internal/image`, `internal/device`, `internal/chipdb`, `internal/loader`, `internal/tool`, `internal/resource`
- Produces:
  - `func run(args []string, tl flasher, rkbinDir string, stdout io.Writer) int` — 纯逻辑编排,返回退出码;`tl` 为接口便于测试注入。
  - `type flasher interface { ListDevices() ([]device.Device, error); DownloadBoot(string) error; UpgradeFirmware(string, tool.ProgressFunc) error; WriteImage(string, tool.ProgressFunc) error; Reset() error }`
  - 退出码遵循 Global Constraints。

- [ ] **Step 1: 写失败测试(用假 flasher 注入)**

Create `main_test.go`:
```go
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

func TestRun_MaskromRaw_NoAutoLoader(t *testing.T) {
	// PID 0x110c(RV11xx 撞车)禁止自动下 loader → 退出码 5
	f := &fakeTool{devs: []device.Device{{DevNo: 1, PID: 0x110c, Mode: device.Maskrom}}}
	code := run([]string{rawImage(t)}, f, t.TempDir(), &bytes.Buffer{})
	if code != 5 {
		t.Fatalf("exit=%d want 5 (no auto loader)", code)
	}
}

func TestRun_MissingImage(t *testing.T) {
	f := &fakeTool{devs: []device.Device{{PID: 0x350a, Mode: device.Maskrom}}}
	code := run([]string{"/no/such.img"}, f, t.TempDir(), &bytes.Buffer{})
	if code != 3 {
		t.Fatalf("exit=%d want 3 (image unreadable)", code)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test .`
Expected: FAIL(未定义 `run`/`flasher`)。

- [ ] **Step 3: 写实现**

Create `main.go`:
```go
// Command rockchip-flash-tool-cli:一条命令自动烧录 Rockchip 板子(仅 macOS)。
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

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

	fmt.Fprintf(stdout, "设备: %s  模式: %s  镜像: %s\n", chip.Name, dev.Mode, img)

	fmt := image.Format(0) // 占位避免遮蔽,见下方真正调用
	_ = fmt
	format, _ := image.Detect(img) // Detect 仅在文件不可读时报错,上面已 stat 过

	onProg := func(pct int, line string) {
		if pct >= 0 {
			printfln(stdout, "  烧录中 %d%%", pct)
		}
	}

	// 决策:RK 格式直接 UF;否则(裸镜像)maskrom 先下 loader 再 WL
	if format == image.RK {
		if err := tl.UpgradeFirmware(img, onProg); err != nil {
			return fail(stdout, exitFlashFailed, err)
		}
	} else {
		if dev.Mode == device.Maskrom {
			if code := ensureLoader(tl, chip, rkbinDir, stdout); code != exitOK {
				return code
			}
		}
		if err := tl.WriteImage(img, onProg); err != nil {
			return fail(stdout, exitFlashFailed, err)
		}
		if err := tl.Reset(); err != nil {
			// 复位失败不推翻烧录结果,仅告警
			printfln(stdout, "  警告: 复位命令未成功: %v", err)
		}
	}

	fmt2fprintln(stdout, "===== PASS =====")
	return exitOK
}

// ensureLoader 在 maskrom+裸镜像时确定并下载 loader。
func ensureLoader(tl flasher, chip chipdb.Entry, rkbinDir string, stdout io.Writer) int {
	var loaderPath string
	if *flagLoader != "" {
		loaderPath = *flagLoader
	} else {
		if !chip.AutoLoader || chip.LoaderPrefix == "" {
			printfln(stdout, "===== FAIL: 芯片 %s 不支持按 PID 自动选 loader,请用 --chip/--loader 指定 =====", chip.Name)
			return exitNoLoader
		}
		lp, err := loader.Find(rkbinDir, chip.LoaderPrefix)
		if err != nil {
			printfln(stdout, "===== FAIL: 未找到 %s 的 loader: %v =====", chip.Name, err)
			return exitNoLoader
		}
		loaderPath = lp
	}
	printfln(stdout, "  下载 loader: %s", loaderPath)
	if err := tl.DownloadBoot(loaderPath); err != nil {
		printfln(stdout, "===== FAIL: loader 下载失败: %v =====", err)
		return exitFlashFailed
	}
	return exitOK
}

func fail(stdout io.Writer, code int, err error) int {
	printfln(stdout, "===== FAIL: 烧录失败: %v =====", err)
	return code
}
```

> 注:上面为使意图清晰而写了 `printfln`/`fmt2fprintln` 辅助;实际实现里请**统一用标准库 `fmt.Fprintf/Fprintln`**,并删掉 `fmt` 占位那两行(`fmt := image.Format(0)` 及 `_ = fmt`)——它们只是防止评审误以为遗漏。下一步给出清理后的最终 `main.go`。

- [ ] **Step 4: 用清理后的最终版覆盖 main.go**

Replace `main.go` 中 `run`/`ensureLoader`/`fail` 之后的辅助区,并移除占位。最终 `run` 主体中的打印统一改为 `fmt.Fprintf`/`fmt.Fprintln`。完整替换 `run` 函数体内 `fmt := image.Format(0)` 到函数结尾为:
```go
	format, _ := image.Detect(img)

	fmt.Fprintf(stdout, "设备: %s  模式: %s  镜像: %s\n", chip.Name, dev.Mode, img)

	onProg := func(pct int, line string) {
		if pct >= 0 {
			fmt.Fprintf(stdout, "  烧录中 %d%%\n", pct)
		}
	}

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
			fmt.Fprintf(stdout, "  警告: 复位命令未成功: %v\n", err)
		}
	}

	fmt.Fprintln(stdout, "===== PASS =====")
	return exitOK
}

func ensureLoader(tl flasher, chip chipdb.Entry, rkbinDir string, stdout io.Writer) int {
	var loaderPath string
	if *flagLoader != "" {
		loaderPath = *flagLoader
	} else {
		if !chip.AutoLoader || chip.LoaderPrefix == "" {
			fmt.Fprintf(stdout, "===== FAIL: 芯片 %s 不支持按 PID 自动选 loader,请用 --chip/--loader 指定 =====\n", chip.Name)
			return exitNoLoader
		}
		lp, err := loader.Find(rkbinDir, chip.LoaderPrefix)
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
```
并删除临时的 `printfln`、`fmt2fprintln`、`fail` 及 `fmt := image.Format(0)`/`_ = fmt` 相关代码。确保 `import` 中保留 `"fmt"`。

- [ ] **Step 5: 运行测试确认通过**

Run: `go test .`
Expected: PASS(4 个用例:maskrom+raw 走 DB+WL+RD;无设备=2;撞车 PID=5;缺镜像=3)。

- [ ] **Step 6: 全量测试 + vet**

Run:
```bash
go vet ./...
go test ./...
```
Expected: 全部 PASS,vet 无告警。

- [ ] **Step 7: 提交**

```bash
git add main.go main_test.go
git commit -m "feat(main): orchestration, flags, PASS/FAIL and exit codes"
```

---

### Task 8: universal2 打包 + Gatekeeper 签名

**Files:**
- Create: `scripts/build.sh`
- Create: `scripts/fetch_assets.sh`
- Modify: `docs/superpowers/plans/2026-07-21-rockchip-flash-tool-cli.md`(记录冒烟步骤;可选)

**Interfaces:**
- Consumes: 全部 internal 包 + `main.go`
- Produces: `dist/rockchip-flash-tool-cli`(universal2,已 ad-hoc 签名)

- [ ] **Step 1: 写资源注入脚本**

Create `scripts/fetch_assets.sh`:
```sh
#!/bin/sh
# 从参考仓库拷入真 upgrade_tool(darwin)与 rkbin loader 到 embed 目录。
set -e
SRC="${1:?用法: fetch_assets.sh <rockchip-flash-tool 仓库路径>}"
DST="internal/resource/assets"
mkdir -p "$DST/rkbin"
cp "$SRC/tools/darwin/upgrade_tool" "$DST/upgrade_tool"
cp "$SRC"/rkbin/*.bin "$DST/rkbin/"
chmod +x "$DST/upgrade_tool"
echo "assets 注入完成: $(ls "$DST") ; rkbin 文件数 $(ls "$DST/rkbin" | wc -l)"
```
```bash
chmod +x scripts/fetch_assets.sh
```

- [ ] **Step 2: 写 universal2 构建脚本**

Create `scripts/build.sh`:
```sh
#!/bin/sh
# 交叉编译 amd64+arm64 并用 lipo 合成 universal2,再 ad-hoc 签名。
set -e
mkdir -p dist
NAME=rockchip-flash-tool-cli
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o "dist/${NAME}-amd64" .
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o "dist/${NAME}-arm64" .
lipo -create -output "dist/${NAME}" "dist/${NAME}-amd64" "dist/${NAME}-arm64"
rm -f "dist/${NAME}-amd64" "dist/${NAME}-arm64"
codesign -s - --force "dist/${NAME}"   # ad-hoc 签名,缓解 Gatekeeper
echo "已生成 dist/${NAME}"
lipo -info "dist/${NAME}"
```

> 注:`creack/pty` 为纯 Go,`CGO_ENABLED=0` 可交叉编译。若后续引入 CGO,则改为在对应架构机器上分别 `go build` 后再 `lipo`。

```bash
chmod +x scripts/build.sh
```

- [ ] **Step 3: 注入真资源并构建**

Run(用你本地的参考仓库 clone 路径):
```bash
./scripts/fetch_assets.sh /private/tmp/claude-501/-private-tmp/290a4e8f-6726-4c60-8a86-2d003ce5a274/scratchpad/rockchip-flash-tool
./scripts/build.sh
```
Expected: `dist/rockchip-flash-tool-cli` 生成;`lipo -info` 显示 `x86_64 arm64`。

- [ ] **Step 4: 冒烟——无设备时的行为**

Run(不插板子):
```bash
./dist/rockchip-flash-tool-cli /path/to/any-raw.img ; echo "exit=$?"
```
Expected: 打印 `未检测到设备...`,`exit=2`。

- [ ] **Step 5: 硬件冒烟(有 RK3566 真板时)**

手动:板子进 maskrom,插 USB,`./dist/rockchip-flash-tool-cli <AZ07-raw.img>`。
Expected:依次 `下载 loader` → `烧录中 NN%` → `===== PASS =====`,`exit=0`。与 `wl_live_trace.txt` 行为一致。
若首次被 Gatekeeper 拦:`xattr -dr com.apple.quarantine ./dist/rockchip-flash-tool-cli` 后重试。

- [ ] **Step 6: 提交**

```bash
git add scripts/
git commit -m "build: universal2 build + asset injection + ad-hoc codesign"
```

---

## Self-Review

**Spec coverage:**
- §4 架构/文件结构 → Tasks 1–8 覆盖(image/device/chipdb/loader/tool/resource/main/打包)。
- §5 CLI 行为/退出码/参数 → Task 7(run + flags + 退出码常量)。
- §6 烧录逻辑(2 决策 5 命令)→ Task 7 决策 + Task 5 命令封装。
- §7 芯片表 + fail-safe → Task 3(`AutoLoader` 标志)+ Task 7(`ensureLoader` 拒绝非 AutoLoader)。
- §8 成功判定只认退出码 → Task 5(`run` 仅凭 exit code 返回 error)。
- §9 loader 版本挑选 → Task 4(semver + 精确前缀)。
- §11 打包/Gatekeeper → Task 8(lipo universal2 + codesign + quarantine 说明)。
- §12 测试(单测 + mock upgrade_tool + 硬件冒烟)→ 各任务 TDD + Task 5 mock + Task 8 Step 5。
- 非目标 deep-verify / 批量 → 未实现,符合。`--deep-verify`/`--json`/`--timeout`/`-v` 为 spec 可选项,本期未纳入 Task(YAGNI;如需后续追加,不影响主链路)。

**Placeholder scan:** 无 TBD/TODO;Task 7 的两步显式说明了"先写含占位的版本、再用清理版覆盖"以保证评审可读,最终代码无占位。

**Type consistency:** `flasher` 接口方法签名与 `tool.Tool` 方法一致(`ListDevices/DownloadBoot/UpgradeFirmware/WriteImage/Reset` + `tool.ProgressFunc`);`chipdb.Entry` 字段(`PID/Name/Match/LoaderPrefix/AutoLoader`)在 Task 3 定义、Task 7 消费一致;`device.Device`/`device.Mode` 跨 Task 2/5/7 一致;`image.Format`/`image.RK` 跨 Task 1/7 一致。

> 备注(可选项遗留):spec §5 列出的 `--deep-verify/--json/--timeout/-v` 未进本计划,按 YAGNI 留待需要时新增独立任务。

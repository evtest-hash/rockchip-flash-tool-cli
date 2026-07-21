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
		// 前缀后必须紧跟 "_v<数字>" 或 "."(避免 rk322x_loader 误命中 rk322x_loader_at)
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
	return filepath.Abs(filepath.Join(dir, best))
}

func less(a, b [3]int) bool {
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

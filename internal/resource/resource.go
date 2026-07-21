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

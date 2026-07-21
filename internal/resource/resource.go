// Package resource extracts the embedded upgrade_tool and rkbin into a temp directory for runtime use.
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

// Extract unpacks the resources to a temp directory, returning the upgrade_tool path, the rkbin dir, and a cleanup func.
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

	// rkbin/* — os.CopyFS creates the directory and recursively copies the whole embedded subtree (Go 1.23+).
	rkbinDir := filepath.Join(tmp, "rkbin")
	sub, err := fs.Sub(assets, "assets/rkbin")
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	if err := os.CopyFS(rkbinDir, sub); err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("extract rkbin: %w", err)
	}
	return toolPath, rkbinDir, cleanup, nil
}

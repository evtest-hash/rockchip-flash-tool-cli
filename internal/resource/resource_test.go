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

package resource

import (
	"io/fs"
	"testing"
)

// TestRKBinIsReadableWithoutExtraction guards the property that makes parallel
// instances safe: loaders come out of the binary itself, so there is no
// per-process temporary directory to collide over.
func TestRKBinIsReadableWithoutExtraction(t *testing.T) {
	fsys, err := RKBin()
	if err != nil {
		t.Fatalf("RKBin: %v", err)
	}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("no loaders embedded")
	}
	b, err := fs.ReadFile(fsys, "rk3588_spl_loader_v1.19.113.bin")
	if err != nil {
		t.Fatalf("read rk3588 loader: %v", err)
	}
	if string(b[:4]) != "LDR " {
		t.Fatalf("loader tag = %q, want \"LDR \"", b[:4])
	}
}

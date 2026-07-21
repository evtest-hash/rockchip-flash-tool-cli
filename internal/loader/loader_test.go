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
	touch(t, dir, "rk356x_spl_loader_v1.23.114.bin") // this should be picked (highest semantic version)
	touch(t, dir, "rk3588_spl_loader_v1.19.113.bin") // prefix mismatch, ignored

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
	touch(t, dir, "rk322x_loader_at_v1.10.256.bin") // must not be falsely matched by "rk322x_loader"
	if _, err := Find(dir, "rk322x_loader"); err == nil {
		t.Fatal("expected no match (prefix must be followed by _<digit> or .)")
	}
}

func TestFindNone(t *testing.T) {
	if _, err := Find(t.TempDir(), "rk356x_spl_loader"); err == nil {
		t.Fatal("expected error when no loader present")
	}
}

func TestFindReturnsAbsolutePath(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "rk356x_spl_loader_v1.23.114.bin")

	// Save current working directory and change to parent
	oldCwd := os.Getenv("PWD")
	defer func() {
		if err := os.Chdir(oldCwd); err != nil {
			t.Fatalf("restore cwd: %v", err)
		}
	}()

	parent := filepath.Dir(dir)
	if err := os.Chdir(parent); err != nil {
		t.Fatalf("chdir to parent: %v", err)
	}

	// Call Find with relative directory name
	relDir := filepath.Base(dir)
	got, err := Find(relDir, "rk356x_spl_loader")
	if err != nil {
		t.Fatal(err)
	}

	// Assert the returned path is absolute
	if !filepath.IsAbs(got) {
		t.Fatalf("got relative path %q, want absolute path", got)
	}
}

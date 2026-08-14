package loader

import (
	"testing"
	"testing/fstest"
)

// fsWith builds an in-memory rkbin directory from the given filenames.
func fsWith(names ...string) fstest.MapFS {
	m := fstest.MapFS{}
	for _, n := range names {
		m[n] = &fstest.MapFile{Data: []byte{0}}
	}
	return m
}

func TestFindHighestVersion(t *testing.T) {
	fsys := fsWith(
		"rk356x_spl_loader_v1.9.111.bin",
		"rk356x_spl_loader_v1.23.114.bin", // highest semantic version — should win
		"rk3588_spl_loader_v1.19.113.bin", // prefix mismatch, ignored
	)
	got, err := FindFS(fsys, "rk356x_spl_loader")
	if err != nil {
		t.Fatal(err)
	}
	if got != "rk356x_spl_loader_v1.23.114.bin" {
		t.Fatalf("got %s, want v1.23.114", got)
	}
}

func TestFindPrefixNoBleed(t *testing.T) {
	// "rk322x_loader_at_..." must not be matched by prefix "rk322x_loader".
	fsys := fsWith("rk322x_loader_at_v1.10.256.bin")
	if _, err := FindFS(fsys, "rk322x_loader"); err == nil {
		t.Fatal("expected no match (prefix must be followed by _<digit> or .)")
	}
}

func TestFindNone(t *testing.T) {
	if _, err := FindFS(fsWith(), "rk356x_spl_loader"); err == nil {
		t.Fatal("expected error when no loader present")
	}
}

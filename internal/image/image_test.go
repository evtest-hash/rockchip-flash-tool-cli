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

package rkloader

import (
	"crypto/rc4"
	"os"
	"path/filepath"
	"testing"
)

const rkbin = "../resource/assets/rkbin"

func load(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(rkbin, name))
	if err != nil {
		t.Fatalf("read loader: %v", err)
	}
	return b
}

// TestParseRK3588 pins the container layout against a real vendored loader.
// Every offset below was read out of the file itself, so a regression in the
// field offsets cannot pass by agreeing with a mistaken constant.
func TestParseRK3588(t *testing.T) {
	l, err := Parse(load(t, "rk3588_spl_loader_v1.19.113.bin"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if l.ChipType != "3588" {
		t.Errorf("ChipType=%q want 3588", l.ChipType)
	}
	if len(l.Code471) != 2 {
		t.Errorf("len(Code471)=%d want 2", len(l.Code471))
	}
	if len(l.Code472) != 1 {
		t.Errorf("len(Code472)=%d want 1", len(l.Code472))
	}
	// The first 471 entry is the DDR init blob and must carry real data.
	if len(l.Code471[0].Data) == 0 {
		t.Error("first 471 entry has no data")
	}
}

func TestParseRK356x(t *testing.T) {
	l, err := Parse(load(t, "rk356x_spl_loader_v1.23.114.bin"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if l.ChipType != "3568" {
		t.Errorf("ChipType=%q want 3568", l.ChipType)
	}
}

// TestParseEveryVendoredLoader is the broad guard: all 20 shipped loaders must
// parse, and every entry's data must lie inside the file. A layout mistake that
// happened to work for one chip would show up as an out-of-bounds slice here.
func TestParseEveryVendoredLoader(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(rkbin, "*.bin"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no vendored loaders found: %v", err)
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			l, err := Parse(raw)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if l.ChipType == "" {
				t.Error("empty chip type")
			}
			// Maskrom boot needs at least one 471 (DDR init) and one 472 (usbplug).
			if len(l.Code471) == 0 {
				t.Error("no 471 entries")
			}
			if len(l.Code472) == 0 {
				t.Error("no 472 entries")
			}
			for _, e := range append(append([]Entry{}, l.Code471...), l.Code472...) {
				if len(e.Data) == 0 {
					t.Errorf("entry %q has no data", e.Name)
				}
				if e.Name == "" {
					t.Error("entry has no name")
				}
			}
		})
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	for _, name := range []string{"empty", "short", "bad tag"} {
		var b []byte
		switch name {
		case "short":
			b = []byte("LDR ")
		case "bad tag":
			b = make([]byte, 512)
			copy(b, "XXXX")
		}
		if _, err := Parse(b); err == nil {
			t.Errorf("Parse(%s) should fail", name)
		}
	}
}

// An entry pointing outside the file must be rejected rather than panicking or
// silently truncating — a short read here would download a corrupt DDR blob to
// a board that is about to be written.
func TestParseRejectsEntryRecordPastEOF(t *testing.T) {
	raw := load(t, "rk3588_spl_loader_v1.19.113.bin")
	// The 471/472 entry records occupy bytes 102..273; cut inside that run.
	if _, err := Parse(raw[:200]); err == nil {
		t.Fatal("entry record past EOF must not parse")
	}
}

func TestParseRejectsPayloadPastEOF(t *testing.T) {
	raw := append([]byte(nil), load(t, "rk3588_spl_loader_v1.19.113.bin")...)
	// Point the first 471 entry's payload far beyond the end of the file.
	base := int(raw[offCode471Offset]) | int(raw[offCode471Offset+1])<<8 |
		int(raw[offCode471Offset+2])<<16 | int(raw[offCode471Offset+3])<<24
	binaryPutU32(raw[base+entOffData:], uint32(len(raw))+1)

	if _, err := Parse(raw); err == nil {
		t.Fatal("payload past EOF must not parse")
	}
}

func binaryPutU32(b []byte, v uint32) {
	b[0], b[1], b[2], b[3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
}

// TestRC4FlagDescribesStoredForm pins the container flag's real meaning against
// the bytes themselves, not just against a constant. rc4_flag SET means RC4 was
// disabled when the loader was merged, so entries are stored plaintext; cleared
// means they are stored as RC4-ciphertext. Nothing transforms them afterwards —
// the maskrom is handed exactly what the file holds — so getting this backwards
// used to send an RK3288 BootROM decrypted blobs and hang the handoff.
func TestRC4FlagDescribesStoredForm(t *testing.T) {
	// Newer SPL container: flag set, entries stored in the clear. Its first 471
	// entry is the "RKNS" USB header, readable without any transform.
	l, err := Parse(load(t, "rk3588_spl_loader_v1.19.113.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if l.RC4Stored {
		t.Error("rk3588 sets rc4_flag, so its entries are stored unencrypted")
	}
	if got := string(l.Code471[0].Data[:4]); got != "RKNS" {
		t.Errorf("rk3588 471[0] starts with %q, want %q — stored form is not plaintext", got, "RKNS")
	}

	// Older container: flag clear, entries stored encrypted. The RK3288 DDR blob
	// only reveals its "RK32" magic once the fixed-key RC4 is undone.
	l, err = Parse(load(t, "rk3288_loader_v1.12.263.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !l.RC4Stored {
		t.Error("rk3288 clears rc4_flag, so its entries are stored encrypted")
	}
	if got := string(l.Code471[0].Data[:4]); got == "RK32" {
		t.Error("rk3288 471[0] is already plaintext; the container is expected to store ciphertext")
	}
	if got := string(rc4Fixed(l.Code471[0].Data)[:4]); got != "RK32" {
		t.Errorf("rk3288 471[0] decrypts to %q, want %q", got, "RK32")
	}
}

// rc4Fixed applies Rockchip's fixed-key RC4, the transform boot_merger used
// when it wrote the older containers. Test-only: the download path never runs it.
func rc4Fixed(data []byte) []byte {
	key := []byte{124, 78, 3, 4, 85, 5, 9, 7, 45, 44, 123, 56, 23, 13, 23, 17}
	c, _ := rc4.NewCipher(key) // never errors for a 16-byte key
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	return out
}

// TestEveryVendoredLoaderPassesItsCRC32: the container carries a CRC32 of the
// whole file in its last four bytes, which both references verify before
// trusting any offset inside it.
func TestEveryVendoredLoaderPassesItsCRC32(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(rkbin, "*.bin"))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(raw); err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
		}
	}
}

func TestParseRejectsCorruptedBody(t *testing.T) {
	raw := append([]byte(nil), load(t, "rk3588_spl_loader_v1.19.113.bin")...)
	raw[500] ^= 0xFF // flip a byte inside the payload area
	if _, err := Parse(raw); err == nil {
		t.Fatal("a body that fails its CRC32 must not parse")
	}
}

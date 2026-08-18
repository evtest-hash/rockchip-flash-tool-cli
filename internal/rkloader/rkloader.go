// Package rkloader parses Rockchip loader (.bin) containers — the "LDR " files
// shipped in rkbin that carry the DDR init and usbplug blobs a maskrom device
// needs before it can accept a flash write.
//
// Field offsets below were confirmed by reading the vendored loaders directly
// rather than by mirroring a C struct: the reference definition is packed, so
// trusting compiler layout would be trusting an assumption. Everything is read
// at explicit offsets instead.
package rkloader

import (
	"encoding/binary"
	"fmt"
	"unicode/utf16"
)

// Container layout (all little-endian unless noted).
const (
	// Two container generations ship with the same layout and differ only in
	// the tag: "BOOT" on the older per-chip loaders, "LDR " on the newer SPL
	// ones. Both were verified byte-for-byte against the vendored files.
	magicBoot  = "BOOT"
	magicLDR   = "LDR "
	headerSize = 102 // matches the size field in every vendored loader
	entrySize  = 57

	offSize          = 4
	offChipType      = 21
	offCode471Num    = 25
	offCode471Offset = 26
	offCode471Size   = 30
	offCode472Num    = 31
	offCode472Offset = 32
	offCode472Size   = 36
	offRC4Flag       = 44

	// Entry field offsets.
	entOffType  = 1
	entOffName  = 5
	entNameLen  = 20 // UTF-16 code units
	entOffData  = 45
	entOffDSize = 49
	entOffDelay = 53
)

// Entry is one downloadable blob inside the container.
type Entry struct {
	Type  uint32
	Name  string
	Data  []byte
	Delay uint32 // milliseconds to wait after downloading this entry
}

// Loader is a parsed container. Code471 holds the DDR init blobs and Code472
// the usbplug blobs; maskrom boot downloads them in that order.
type Loader struct {
	ChipType string // e.g. "3588"
	// RC4Stored reports how the entry payloads are stored in this container:
	// true means they are already RC4-ciphertext, false means plaintext. It is
	// the INVERSE of the container's rc4_flag, the flag being set meaning RC4
	// was disabled when the loader was merged.
	//
	// It describes storage only; nothing acts on it.
	RC4Stored bool
	Code471   []Entry
	Code472   []Entry
}

func Parse(raw []byte) (*Loader, error) {
	if len(raw) < headerSize {
		return nil, fmt.Errorf("loader too short: %d bytes, need at least %d", len(raw), headerSize)
	}
	if tag := string(raw[:4]); tag != magicLDR && tag != magicBoot {
		return nil, fmt.Errorf("not a Rockchip loader: tag %q, want %q or %q", tag, magicLDR, magicBoot)
	}
	if got := binary.LittleEndian.Uint16(raw[offSize:]); got != headerSize {
		return nil, fmt.Errorf("unexpected header size %d, want %d", got, headerSize)
	}

	// The last four bytes hold a CRC32 of everything before them. Both
	// references verify it before trusting any offset inside the file, so a
	// truncated or corrupted loader is rejected rather than half-downloaded.
	if err := verifyCRC32(raw); err != nil {
		return nil, err
	}

	l := &Loader{
		ChipType:  chipType(raw[offChipType : offChipType+4]),
		RC4Stored: raw[offRC4Flag] == 0,
	}

	var err error
	if l.Code471, err = entries(raw, offCode471Num, offCode471Offset, offCode471Size); err != nil {
		return nil, fmt.Errorf("471 entries: %w", err)
	}
	if l.Code472, err = entries(raw, offCode472Num, offCode472Offset, offCode472Size); err != nil {
		return nil, fmt.Errorf("472 entries: %w", err)
	}
	return l, nil
}

// entries reads a run of fixed-size entry records and slices out each payload.
func entries(raw []byte, offNum, offOffset, offEntSize int) ([]Entry, error) {
	n := int(raw[offNum])
	if n == 0 {
		return nil, nil
	}
	base := int(binary.LittleEndian.Uint32(raw[offOffset:]))
	size := int(raw[offEntSize])
	if size != entrySize {
		return nil, fmt.Errorf("unexpected entry size %d, want %d", size, entrySize)
	}

	out := make([]Entry, 0, n)
	for i := 0; i < n; i++ {
		start := base + i*size
		if start < 0 || start+size > len(raw) {
			return nil, fmt.Errorf("entry %d at offset %d runs past end of file (%d bytes)", i, start, len(raw))
		}
		rec := raw[start : start+size]

		dataOff := int(binary.LittleEndian.Uint32(rec[entOffData:]))
		dataLen := int(binary.LittleEndian.Uint32(rec[entOffDSize:]))
		if dataOff < 0 || dataLen < 0 || dataOff+dataLen > len(raw) {
			return nil, fmt.Errorf("entry %d payload [%d,%d) runs past end of file (%d bytes)", i, dataOff, dataOff+dataLen, len(raw))
		}

		out = append(out, Entry{
			Type:  binary.LittleEndian.Uint32(rec[entOffType:]),
			Name:  utf16Name(rec[entOffName : entOffName+entNameLen*2]),
			Data:  raw[dataOff : dataOff+dataLen],
			Delay: binary.LittleEndian.Uint32(rec[entOffDelay:]),
		})
	}
	return out, nil
}

// chipType renders the chip number, which is stored as its four ASCII digits
// in reverse ("8853" on disk means 3588).
func chipType(b []byte) string {
	out := make([]byte, 0, 4)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] != 0 {
			out = append(out, b[i])
		}
	}
	return string(out)
}

// utf16Name decodes a NUL-terminated UTF-16LE entry name.
func utf16Name(b []byte) string {
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u := binary.LittleEndian.Uint16(b[i:])
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	return string(utf16.Decode(units))
}

// crc32Poly is Rockchip's variant: MSB-first, initial value 0, no reflection
// and no final xor. Note the polynomial is 0x04C10DB7 — one bit away from the
// standard 0x04C11DB7, so a stock CRC-32 will not match.
const crc32Poly = 0x04C10DB7

var crc32Table = func() (t [256]uint32) {
	for i := range t {
		c := uint32(i) << 24
		for b := 0; b < 8; b++ {
			if c&0x80000000 != 0 {
				c = c<<1 ^ crc32Poly
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return
}()

func crc32Sum(b []byte) uint32 {
	var c uint32
	for _, x := range b {
		c = c<<8 ^ crc32Table[byte(c>>24)^x]
	}
	return c
}

func verifyCRC32(raw []byte) error {
	if len(raw) < 4 {
		return fmt.Errorf("loader too short to carry a checksum")
	}
	body := raw[:len(raw)-4]
	want := binary.LittleEndian.Uint32(raw[len(raw)-4:])
	if got := crc32Sum(body); got != want {
		return fmt.Errorf("loader checksum mismatch: computed %#08x, file says %#08x", got, want)
	}
	return nil
}

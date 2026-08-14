package rkusb

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// TestCRC16MatchesCCITTFalse pins the variant: polynomial 0x1021, initial
// value 0xFFFF, no reflection, no final xor (CRC-16/CCITT-FALSE). 0x29B1 for
// "123456789" is that variant's standard check value, so a wrong polynomial or
// initial value cannot pass.
func TestCRC16MatchesCCITTFalse(t *testing.T) {
	if got := crc16([]byte("123456789")); got != 0x29B1 {
		t.Fatalf("crc16 = %#04x, want 0x29B1", got)
	}
}

func TestCRC16OfEmptyIsInitialValue(t *testing.T) {
	if got := crc16(nil); got != 0xFFFF {
		t.Fatalf("crc16(nil) = %#04x, want 0xFFFF", got)
	}
}

// TestCBWLayout pins the wire format field by field. The CBW is a packed
// 31-byte structure and mixes endianness — the mass-storage header is little
// endian while Rockchip's command block stores the LBA and sector count big
// endian — so a single byte out of place writes to the wrong offset on disk.
func TestCBWLayout(t *testing.T) {
	const (
		tag     = 0xDEADBEEF
		lba     = 0x00112233
		sectors = 0x0140
	)
	cbw := encodeCBW(tag, sectors*sectorSize, opWriteLBA, lba, sectors)

	if len(cbw) != cbwSize {
		t.Fatalf("len(cbw) = %d, want %d", len(cbw), cbwSize)
	}
	if got := string(cbw[0:4]); got != "USBC" {
		t.Errorf("signature = %q, want USBC", got)
	}
	if got := binary.LittleEndian.Uint32(cbw[4:]); got != tag {
		t.Errorf("tag = %#x, want %#x", got, uint32(tag))
	}
	if got := binary.LittleEndian.Uint32(cbw[8:]); got != sectors*sectorSize {
		t.Errorf("transfer length = %d, want %d", got, sectors*sectorSize)
	}
	if cbw[12] != dirOut {
		t.Errorf("flags = %#02x, want %#02x", cbw[12], dirOut)
	}
	if cbw[13] != 0 {
		t.Errorf("LUN = %d, want 0", cbw[13])
	}
	if cbw[14] != 10 {
		t.Errorf("CB length = %d, want 10 for WRITE_LBA", cbw[14])
	}
	if cbw[15] != opWriteLBA {
		t.Errorf("opcode = %#02x, want %#02x", cbw[15], opWriteLBA)
	}
	// LBA and sector count are big endian inside the command block.
	if got := binary.BigEndian.Uint32(cbw[17:]); got != lba {
		t.Errorf("LBA = %#x, want %#x (must be big endian)", got, uint32(lba))
	}
	if got := binary.BigEndian.Uint16(cbw[22:]); got != sectors {
		t.Errorf("sector count = %#x, want %#x (must be big endian)", got, uint16(sectors))
	}
}

func TestParseCSWAcceptsMatchingReply(t *testing.T) {
	csw := make([]byte, cswSize)
	copy(csw, "USBS")
	binary.LittleEndian.PutUint32(csw[4:], 0x1234)
	csw[12] = 0 // success

	if err := checkCSW(csw, 0x1234); err != nil {
		t.Fatalf("checkCSW: %v", err)
	}
}

// A reply carrying another command's tag means the stream has desynchronised;
// treating it as this command's result would report someone else's success.
func TestParseCSWRejectsWrongTag(t *testing.T) {
	csw := make([]byte, cswSize)
	copy(csw, "USBS")
	binary.LittleEndian.PutUint32(csw[4:], 0x9999)

	if err := checkCSW(csw, 0x1234); err == nil {
		t.Fatal("mismatched tag must be rejected")
	}
}

func TestParseCSWRejectsBadSignature(t *testing.T) {
	csw := bytes.Repeat([]byte{0}, cswSize)
	if err := checkCSW(csw, 0); err == nil {
		t.Fatal("bad signature must be rejected")
	}
}

func TestParseCSWRejectsFailureStatus(t *testing.T) {
	csw := make([]byte, cswSize)
	copy(csw, "USBS")
	binary.LittleEndian.PutUint32(csw[4:], 7)
	csw[12] = 1 // command failed

	if err := checkCSW(csw, 7); err == nil {
		t.Fatal("non-zero status must be reported as failure")
	}
}

// TestDownloadPayloadLeavesLoaderImageUntouched is a regression test for a bug
// that bricked every entry after the first.
//
// Loader entries are subslices of the whole loader file, so they carry spare
// capacity reaching to the end of it. Appending the CRC with append() therefore
// wrote into the file's own backing array — and because entries are stored
// back-to-back, those two bytes landed on the FIRST TWO BYTES OF THE NEXT
// ENTRY. The first blob went out intact and every later one was corrupt, which
// the bootrom reported only as "please check ddr".
func TestDownloadPayloadLeavesLoaderImageUntouched(t *testing.T) {
	// Mimic a loader file with two back-to-back entries.
	file := make([]byte, 4096)
	for i := range file {
		file[i] = 0xAA
	}
	first := file[0:2048] // entry 0, with capacity running past its end
	second := file[2048:] // entry 1, starts exactly where entry 0 ends
	want := append([]byte(nil), second...)

	downloadPayload(first, false)

	if !bytes.Equal(second, want) {
		t.Fatalf("preparing entry 0 corrupted entry 1: first bytes now % x, want % x",
			second[:4], want[:4])
	}
}

func TestDownloadPayloadAppendsBigEndianCRC(t *testing.T) {
	data := []byte("123456789")
	got := downloadPayload(data, false)

	if len(got) != len(data)+2 {
		t.Fatalf("len = %d, want %d", len(got), len(data)+2)
	}
	if !bytes.Equal(got[:len(data)], data) {
		t.Fatalf("payload altered: % x", got[:len(data)])
	}
	// CRC-16/CCITT-FALSE of "123456789" is 0x29B1, stored high byte first.
	if got[len(data)] != 0x29 || got[len(data)+1] != 0xB1 {
		t.Fatalf("CRC bytes = %02x %02x, want 29 b1", got[len(data)], got[len(data)+1])
	}
}

// A payload sized 4095 mod 4096 is padded with one zero byte before the CRC is
// taken, so the trailing transfer is never a lone byte. Matches upgrade_tool.
func TestDownloadPayloadPadsAt4095(t *testing.T) {
	data := make([]byte, 4095)
	got := downloadPayload(data, false)

	if len(got) != 4098 {
		t.Fatalf("len = %d, want 4098 (4095 + 1 pad + 2 CRC)", len(got))
	}
	if got[4095] != 0 {
		t.Fatalf("pad byte = %02x, want 00", got[4095])
	}
	// The CRC must cover the padding too.
	sum := crc16(make([]byte, 4096))
	if got[4096] != byte(sum>>8) || got[4097] != byte(sum) {
		t.Fatal("CRC must be taken over the padded payload")
	}
}

// TestCBWDirectionAndLengthPerOpcode pins rkdeveloptool's InitializeCBW table.
// Direction and CDB length are NOT the same for every command: TEST_UNIT_READY
// is IN with a 6-byte CDB, RESET is OUT/6, and only WRITE_LBA is OUT/10.
// Sending 10 where the device expects 6 misdeclares the command block.
func TestCBWDirectionAndLengthPerOpcode(t *testing.T) {
	for _, tc := range []struct {
		name   string
		opcode uint8
		flags  uint8
		cdbLen uint8
	}{
		{"TestUnitReady", opTestUnitReady, dirIn, 6},
		{"DeviceReset", opDeviceReset, dirOut, 6},
		{"WriteLBA", opWriteLBA, dirOut, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cbw := encodeCBW(1, 0, tc.opcode, 0, 0)
			if cbw[12] != tc.flags {
				t.Errorf("flags = %#02x, want %#02x", cbw[12], tc.flags)
			}
			if cbw[14] != tc.cdbLen {
				t.Errorf("CDB length = %d, want %d", cbw[14], tc.cdbLen)
			}
		})
	}
}

// TestRC4RoundTrips: Rockchip's obfuscation is plain RC4 with a fixed key, so
// applying it twice returns the original bytes.
func TestRC4RoundTrips(t *testing.T) {
	orig := []byte("the quick brown fox jumps over the lazy dog")
	buf := append([]byte(nil), orig...)

	rc4Crypt(buf)
	if bytes.Equal(buf, orig) {
		t.Fatal("RC4 did not transform the data")
	}
	rc4Crypt(buf)
	if !bytes.Equal(buf, orig) {
		t.Fatal("RC4 is not self-inverse with a fixed key")
	}
}

// TestDownloadPayloadAppliesRC4WhenEnabled checks the transform lands before
// the CRC, matching xrock: rc4_crypt() runs on the payload, then the CRC is
// taken over the transformed bytes.
func TestDownloadPayloadAppliesRC4WhenEnabled(t *testing.T) {
	data := []byte("0123456789abcdef")

	plain := downloadPayload(data, false)
	scrambled := downloadPayload(data, true)

	if bytes.Equal(plain[:len(data)], scrambled[:len(data)]) {
		t.Fatal("RC4 was not applied to the payload")
	}
	// The CRC must cover the transformed payload, not the original.
	want := crc16(scrambled[:len(data)])
	if scrambled[len(data)] != byte(want>>8) || scrambled[len(data)+1] != byte(want) {
		t.Fatal("CRC must be taken after the RC4 transform")
	}
}

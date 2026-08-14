package rkusb

import (
	"crypto/rc4"
	"encoding/binary"
	"fmt"
)

// Wire constants for the rockusb command protocol, a USB mass-storage-style
// CBW/CSW exchange with a Rockchip-specific command block.
const (
	cbwSignature = "USBC"
	cswSignature = "USBS"
	cbwSize      = 31
	cswSize      = 13
	sectorSize   = 512

	// CBW flags: bit 7 set means data flows device-to-host.
	dirOut = 0x00
	dirIn  = 0x80

	// Command opcodes — only the three the raw-image path issues.
	opTestUnitReady = 0x00
	opWriteLBA      = 0x15
	opDeviceReset   = 0xFF
)

// cbwShape is rkdeveloptool's InitializeCBW table: each command declares its
// own transfer direction and CDB length. The short commands declare a 6-byte
// command block rather than 10 — declaring 10 for all of them misstates how
// many CDB bytes are valid.
var cbwShape = map[uint8]struct {
	flags  uint8
	cdbLen uint8
}{
	opTestUnitReady: {dirIn, 6},
	opDeviceReset:   {dirOut, 6},
	opWriteLBA:      {dirOut, 10},
}

// encodeCBW builds the 31-byte command block.
//
// The mass-storage header (signature, tag, transfer length) is little endian,
// but Rockchip's command block stores the LBA and sector count big endian.
// Fields are written at explicit offsets rather than via a struct so the layout
// does not depend on compiler packing.
func encodeCBW(tag, transferLen uint32, opcode uint8, lba uint32, sectors uint16) []byte {
	shape, ok := cbwShape[opcode]
	if !ok {
		shape.flags, shape.cdbLen = dirOut, 10
	}
	b := make([]byte, cbwSize)
	copy(b[0:4], cbwSignature)
	binary.LittleEndian.PutUint32(b[4:], tag)
	binary.LittleEndian.PutUint32(b[8:], transferLen)
	b[12] = shape.flags
	b[13] = 0 // LUN
	b[14] = shape.cdbLen
	b[15] = opcode
	b[16] = 0 // subcode — always 0 on the raw-image path
	binary.BigEndian.PutUint32(b[17:], lba)
	binary.BigEndian.PutUint16(b[22:], sectors)
	return b
}

// checkCSW validates a status block against the tag of the command it answers.
func checkCSW(b []byte, tag uint32) error {
	if len(b) < cswSize {
		return fmt.Errorf("short CSW: %d bytes, want %d", len(b), cswSize)
	}
	if got := string(b[0:4]); got != cswSignature {
		return fmt.Errorf("bad CSW signature %q, want %q", got, cswSignature)
	}
	// A reply carrying a different tag means the bulk stream has lost sync;
	// accepting it would report another command's outcome as this one's.
	if got := binary.LittleEndian.Uint32(b[4:]); got != tag {
		return fmt.Errorf("CSW tag %#x does not match command tag %#x", got, tag)
	}
	if status := b[12]; status != 0 {
		return fmt.Errorf("device reported command failure (CSW status %d)", status)
	}
	return nil
}

// crc16 is CRC-16/CCITT-FALSE: polynomial 0x1021, initial value 0xFFFF, no
// input/output reflection and no final xor. The maskrom code-download path
// appends it, big endian, to each entry payload.
func crc16(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// downloadPayload builds the exact byte sequence for one maskrom code entry:
// the payload, optionally padded, followed by its CRC-16 high byte then low byte.
//
// It ALWAYS allocates, and that is the point. Entry payloads are subslices of
// the loader file and carry spare capacity running to the end of it, so
// appending the CRC in place writes into the file's own backing array. Because
// entries are stored back-to-back, those two bytes land on the first two bytes
// of the next entry — the first blob goes out intact and every later one is
// silently corrupt.
func downloadPayload(data []byte, rc4 bool) []byte {
	n := len(data)
	// upgrade_tool pads a payload sized 4095 mod 4096 with a single zero byte so
	// that appending the CRC never leaves a lone trailing byte to transfer.
	if n%downloadChunk == downloadChunk-1 {
		n++
	}
	buf := make([]byte, n+2)
	copy(buf, data)
	// The transform runs before padding and before the CRC, so the checksum
	// covers exactly the bytes that go on the wire.
	if rc4 {
		rc4Crypt(buf[:len(data)])
	}
	sum := crc16(buf[:n])
	buf[n] = byte(sum >> 8)
	buf[n+1] = byte(sum)
	return buf
}

// needsTrailingByte reports whether the transfer must be followed by a separate
// one-byte control transfer. upgrade_tool does this for a payload sized 4094
// mod 4096, where payload+CRC lands exactly on a 4096 boundary.
func needsTrailingByte(payloadLen int) bool {
	return payloadLen%downloadChunk == downloadChunk-2
}

// Rockchip obfuscates maskrom payloads with RC4 under a fixed key. Whether it
// is applied is decided by the loader container, not by this layer.
var rc4Key = [16]byte{124, 78, 3, 4, 85, 5, 9, 7, 45, 44, 123, 56, 23, 13, 23, 17}

// rc4Crypt transforms buf in place. RC4 is its own inverse, so the same call
// both obfuscates a plaintext payload and recovers an obfuscated one; a fresh
// cipher per call keeps the transform stateless from the caller's view.
func rc4Crypt(buf []byte) {
	c, _ := rc4.NewCipher(rc4Key[:]) // never errors for a 16-byte key
	c.XORKeyStream(buf, buf)
}

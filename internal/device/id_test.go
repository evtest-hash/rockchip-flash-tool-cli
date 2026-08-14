package device

import "testing"

// The id format is shared verbatim with the DDR CLI so a caller can carry one
// opaque string across both tools without maintaining a second addressing
// scheme: bus-portchain-VID-PID-serial, e.g. "002-1.4-2207-350E-NA".

func TestParseID(t *testing.T) {
	id, err := ParseID("002-1.4-2207-350E-NA")
	if err != nil {
		t.Fatalf("ParseID: %v", err)
	}
	if id.Bus != 2 {
		t.Errorf("Bus=%d want 2", id.Bus)
	}
	if len(id.Ports) != 2 || id.Ports[0] != 1 || id.Ports[1] != 4 {
		t.Errorf("Ports=%v want [1 4]", id.Ports)
	}
	if id.VID != 0x2207 || id.PID != 0x350E {
		t.Errorf("VID/PID=%04X/%04X want 2207/350E", id.VID, id.PID)
	}
	if id.Serial != "NA" {
		t.Errorf("Serial=%q want NA", id.Serial)
	}
}

func TestIDRoundTrips(t *testing.T) {
	const s = "002-1.4-2207-350E-NA"
	id, err := ParseID(s)
	if err != nil {
		t.Fatalf("ParseID: %v", err)
	}
	if got := id.String(); got != s {
		t.Fatalf("String()=%q want %q", got, s)
	}
}

// TestIDFromDeviceReconstructs lets -list report the same key the DDR CLI
// produces.
func TestIDFromDeviceReconstructs(t *testing.T) {
	d := Device{Bus: 2, Ports: []uint8{1, 1}, VID: 0x2207, PID: 0x350b, Mode: Maskrom}
	if got := IDOf(d).String(); got != "002-1.1-2207-350B-NA" {
		t.Fatalf("IDOf=%q want %q", got, "002-1.1-2207-350B-NA")
	}
}

// A board that reports a serial (loader mode) must carry it instead of NA.
func TestIDFromDeviceKeepsSerial(t *testing.T) {
	d := Device{Bus: 2, Ports: []uint8{1, 4}, VID: 0x2207, PID: 0x350b, SerialNo: "abc123", Mode: Loader}
	if got := IDOf(d).String(); got != "002-1.4-2207-350B-abc123" {
		t.Fatalf("IDOf=%q want %q", got, "002-1.4-2207-350B-abc123")
	}
}

func TestParseIDRejectsMalformed(t *testing.T) {
	for _, s := range []string{
		"",
		"002-1.4-2207-350E",      // too few fields
		"002-1.4-2207-350E-NA-x", // too many fields
		"xx-1.4-2207-350E-NA",    // bus not a number
		"002--2207-350E-NA",      // empty port chain
		"002-1.4-ZZZZ-350E-NA",   // vid not hex
		"002-1.4-2207-350E-NA\n", // stray whitespace must not be accepted silently
		"002-1.0-2207-350E-NA",   // port 0 does not exist (1-based)
	} {
		if _, err := ParseID(s); err == nil {
			t.Errorf("ParseID(%q) should fail", s)
		}
	}
}

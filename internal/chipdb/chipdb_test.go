package chipdb

import "testing"

func TestByPID_RK3566(t *testing.T) {
	e, ok := ByPID(0x350a)
	if !ok || e.Name != "RK3566/RK3568" || e.LoaderPrefix != "rk356x_spl_loader" {
		t.Fatalf("RK3566 lookup wrong: %+v ok=%v", e, ok)
	}
}

func TestByPID_Unknown(t *testing.T) {
	if _, ok := ByPID(0xffff); ok {
		t.Fatal("0xffff should be unknown")
	}
}

// TestByPID_CollidingOrUnknownNotSupported: PIDs that collide between chips
// (e.g. RV1126/RV1106 both report 0x110c in maskrom) are intentionally absent
// — they cannot be auto-distinguished, so ByPID must miss rather than guess.
func TestByPID_CollidingOrUnknownNotSupported(t *testing.T) {
	if _, ok := ByPID(0x110c); ok {
		t.Fatal("0x110c (RV1126/RV1106 collision) must not be auto-detected")
	}
}

func TestTable_AllHaveLoaderAndUniquePID(t *testing.T) {
	seen := map[uint16]bool{}
	for _, e := range table {
		if e.PID == 0 {
			t.Fatalf("entry %q has PID 0; only auto-detectable chips belong here", e.Name)
		}
		if e.LoaderPrefix == "" {
			t.Fatalf("entry %q has empty LoaderPrefix", e.Name)
		}
		if seen[e.PID] {
			t.Fatalf("duplicate PID 0x%04X in table", e.PID)
		}
		seen[e.PID] = true
	}
}

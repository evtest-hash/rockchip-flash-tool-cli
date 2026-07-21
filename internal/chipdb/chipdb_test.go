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

func TestByPID_Zero_NotFound(t *testing.T) {
	// PID 0 marks --chip-only entries in the table; it must never be treated
	// as a real maskrom PID match even though several entries carry PID: 0.
	if _, ok := ByPID(0); ok {
		t.Fatal("PID 0 must never match (it denotes --chip-only entries, not a real device PID)")
	}
}

func TestByName_RK3528(t *testing.T) {
	e, ok := ByName("rk3528")
	if !ok || e.PID != 0x350c || e.LoaderPrefix != "rk3528_spl_loader" {
		t.Fatalf("ByName rk3528 wrong: %+v ok=%v", e, ok)
	}
}

func TestByPID_RV1126_NotAutoDetected(t *testing.T) {
	// RV1126/RV1106 no longer share a colliding auto-detect PID; they are
	// --chip-only now (PID: 0 in the table), so ByPID must miss for 0x110c.
	if _, ok := ByPID(0x110c); ok {
		t.Fatal("0x110c should not be auto-detected; RV1126/RV1106 are --chip-only")
	}
}

func TestByName_RV1126(t *testing.T) {
	e, ok := ByName("rv1126")
	if !ok || e.PID != 0 || e.LoaderPrefix != "rv1126_spl_loader" {
		t.Fatalf("ByName rv1126 wrong: %+v ok=%v", e, ok)
	}
}

func TestByName_RK3358(t *testing.T) {
	e, ok := ByName("rk3358")
	if !ok || e.PID != 0 || e.LoaderPrefix != "rk3358_loader" {
		t.Fatalf("ByName rk3358 wrong: %+v ok=%v", e, ok)
	}
}

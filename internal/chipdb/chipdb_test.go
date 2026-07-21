package chipdb

import "testing"

func TestByPID_RK3566(t *testing.T) {
	e, ok := ByPID(0x350a)
	if !ok || e.LoaderPrefix != "rk356x_spl_loader" || !e.AutoLoader {
		t.Fatalf("RK3566 lookup wrong: %+v ok=%v", e, ok)
	}
}

func TestByPID_RV11xx_NoAutoLoader(t *testing.T) {
	e, ok := ByPID(0x110c)
	if !ok {
		t.Fatal("0x110c should be recognized")
	}
	if e.AutoLoader {
		t.Fatal("0x110c (RV1126/RV1106 collision) must NOT auto-load loader")
	}
}

func TestByPID_Unknown(t *testing.T) {
	if _, ok := ByPID(0xffff); ok {
		t.Fatal("0xffff should be unknown")
	}
}

func TestByName(t *testing.T) {
	e, ok := ByName("rk3528")
	if !ok || e.PID != 0x350c || e.LoaderPrefix != "rk3528_spl_loader" {
		t.Fatalf("ByName rk3528 wrong: %+v ok=%v", e, ok)
	}
}

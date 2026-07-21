package device

import "testing"

func TestParseLD(t *testing.T) {
	out := "DevNo=1 Vid=0x2207,Pid=0x350a,LocationID=305 Maskrom\r\n"
	devs := ParseLD(out)
	if len(devs) != 1 {
		t.Fatalf("got %d devices, want 1", len(devs))
	}
	d := devs[0]
	if d.DevNo != 1 || d.VID != 0x2207 || d.PID != 0x350a || d.Mode != Maskrom {
		t.Fatalf("bad parse: %+v", d)
	}
}

func TestParseLDLoaderMode(t *testing.T) {
	out := "DevNo=1 Vid=0x2207,Pid=0x350a,LocationID=104 Loader"
	devs := ParseLD(out)
	if len(devs) != 1 || devs[0].Mode != Loader {
		t.Fatalf("bad parse: %+v", devs)
	}
}

func TestParseLDNone(t *testing.T) {
	if devs := ParseLD("no devices found\n"); len(devs) != 0 {
		t.Fatalf("want 0 devices, got %d", len(devs))
	}
}

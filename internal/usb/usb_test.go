package usb

import "testing"

func TestSameEnumeration(t *testing.T) {
	rom := Info{Bus: 1, Ports: []uint8{1, 1}, Address: 6, VID: 0x2207, PID: 0x350a, BCDUSB: 0x0200}
	if !rom.sameEnumeration(rom) {
		t.Fatal("same enumeration rejected")
	}
	for name, change := range map[string]func(*Info){
		"bus":    func(i *Info) { i.Bus++ },
		"socket": func(i *Info) { i.Ports = []uint8{1, 2} },
		"replug": func(i *Info) { i.Address++ },
		"vendor": func(i *Info) { i.VID++ },
		"chip":   func(i *Info) { i.PID++ },
		"stage":  func(i *Info) { i.BCDUSB++ },
	} {
		v := rom
		change(&v)
		if v.sameEnumeration(rom) {
			t.Error(name, "changed but matched")
		}
	}
	rom.Address = 0
	if rom.sameEnumeration(rom) {
		t.Fatal("unassigned address matched")
	}
}

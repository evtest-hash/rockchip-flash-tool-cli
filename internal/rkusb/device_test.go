package rkusb

import (
	"errors"
	"reflect"
	"testing"

	"github.com/focalcrest/rockchip-flash-tool-cli/internal/usb"
)

func TestLoaderCandidate(t *testing.T) {
	rom := usb.Info{Bus: 1, Address: 7, Ports: []uint8{1, 2}, VID: 0x2207, PID: 0x350a, BCDUSB: 0x0200}
	loader := rom
	loader.Address = 8
	loader.BCDUSB = 0x0201
	pending := loader
	pending.Address = 0
	adjacent := loader
	adjacent.Ports = []uint8{1, 3}
	adjacent.Address = rom.Address
	hub := loader
	hub.Ports = []uint8{1}
	otherBus := loader
	otherBus.Bus++
	wrongChip := loader
	wrongChip.PID++
	wrongVendor := loader
	wrongVendor.VID++

	for _, tc := range []struct {
		name string
		bus  []usb.Info
		want usb.Info
		err  error
	}{
		{"loader after re-enumeration", []usb.Info{adjacent, loader, otherBus}, loader, nil},
		{"mode flag pending", []usb.Info{rom, adjacent}, rom, nil},
		{"absent", nil, usb.Info{}, usb.ErrNotFound},
		{"no assigned address yet", []usb.Info{pending}, usb.Info{}, usb.ErrNotFound},
		{"same PID in another socket", []usb.Info{adjacent}, usb.Info{}, usb.ErrNotFound},
		{"prefix only", []usb.Info{hub}, usb.Info{}, usb.ErrNotFound},
		{"different bus", []usb.Info{otherBus}, usb.Info{}, usb.ErrNotFound},
		{"wrong VID", []usb.Info{wrongVendor}, usb.Info{}, errTargetChanged},
		{"wrong PID", []usb.Info{wrongChip, adjacent}, usb.Info{}, errTargetChanged},
		{"duplicate", []usb.Info{loader, loader}, usb.Info{}, errTargetChanged},
		{"overlapping stages", []usb.Info{rom, loader}, usb.Info{}, errTargetChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := loaderCandidate(rom, tc.bus)
			if !errors.Is(err, tc.err) || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, %v; want %+v, %v", got, err, tc.want, tc.err)
			}
		})
	}
}

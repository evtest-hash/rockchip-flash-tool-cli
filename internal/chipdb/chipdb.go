// Package chipdb maps a Rockchip maskrom USB PID to its chip and loader.
// Only SoCs with a unique maskrom PID (auto-detectable) and a bundled loader
// are listed; chips whose PID collides with another or is unknown are out of
// scope (there is no way to auto-distinguish them safely).
package chipdb

type Entry struct {
	PID          uint16
	Name         string
	LoaderPrefix string // rkbin filename prefix; always non-empty
}

// Every entry has a unique maskrom PID and a loader that exists in bundled rkbin.
var table = []Entry{
	{PID: 0x350a, Name: "RK3566/RK3568", LoaderPrefix: "rk356x_spl_loader"},
	{PID: 0x350b, Name: "RK3588", LoaderPrefix: "rk3588_spl_loader"},
	{PID: 0x350c, Name: "RK3528", LoaderPrefix: "rk3528_spl_loader"},
	{PID: 0x350d, Name: "RK3562", LoaderPrefix: "rk3562_spl_loader"},
	{PID: 0x350e, Name: "RK3576", LoaderPrefix: "rk3576_spl_loader"},
	{PID: 0x350f, Name: "RK3506", LoaderPrefix: "rk3506_spl_loader"},
	{PID: 0x330c, Name: "RK3399", LoaderPrefix: "rk3399_loader"},
	{PID: 0x330a, Name: "RK3368", LoaderPrefix: "rk3368_loader"},
	{PID: 0x330e, Name: "RK3308", LoaderPrefix: "rk3308_loader"},
	{PID: 0x330d, Name: "RK3326", LoaderPrefix: "rk3326_loader"},
	{PID: 0x330b, Name: "RK3366", LoaderPrefix: "rk3366_loader"},
	{PID: 0x320c, Name: "RK3328", LoaderPrefix: "rk3328_loader"},
	{PID: 0x320b, Name: "RK3228/RK3229", LoaderPrefix: "rk322x_loader"},
	{PID: 0x320a, Name: "RK3288", LoaderPrefix: "rk3288_loader"},
	{PID: 0x310d, Name: "RK3126", LoaderPrefix: "rk3126_loader"},
	{PID: 0x310c, Name: "RK3128", LoaderPrefix: "rk3128_loader"},
	{PID: 0x310b, Name: "RK3188", LoaderPrefix: "rk3188_loader"},
	{PID: 0x301a, Name: "RK3036", LoaderPrefix: "rk3036_loader"},
	{PID: 0x180a, Name: "RK1808", LoaderPrefix: "rk1808_loader"},
	{PID: 0x110b, Name: "RV1109", LoaderPrefix: "rv110x_loader"},
}

// ByPID looks up an Entry by its maskrom PID.
func ByPID(pid uint16) (Entry, bool) {
	for _, e := range table {
		if e.PID == pid {
			return e, true
		}
	}
	return Entry{}, false
}

// Package chipdb provides the merged PID -> chip/loader lookup table (see design doc §7).
package chipdb

import "strings"

type Entry struct {
	PID          uint16 // 0 = no maskrom auto-detect (reachable only via --chip)
	Name         string
	Match        []string // lowercase names accepted by --chip
	LoaderPrefix string   // rkbin filename prefix; always non-empty (every entry has a loader)
}

// Every entry maps to a loader that exists in the bundled rkbin.
// PID != 0: unique maskrom PID → auto-detected by ByPID.
// PID == 0: no reliable unique maskrom PID → selectable only via --chip (ByName).
var table = []Entry{
	// --- auto-detected by unique maskrom PID ---
	{PID: 0x350a, Name: "RK3566/RK3568", Match: []string{"rk3566", "rk3568"}, LoaderPrefix: "rk356x_spl_loader"},
	{PID: 0x350b, Name: "RK3588", Match: []string{"rk3588"}, LoaderPrefix: "rk3588_spl_loader"},
	{PID: 0x350c, Name: "RK3528", Match: []string{"rk3528"}, LoaderPrefix: "rk3528_spl_loader"},
	{PID: 0x350d, Name: "RK3562", Match: []string{"rk3562"}, LoaderPrefix: "rk3562_spl_loader"},
	{PID: 0x350e, Name: "RK3576", Match: []string{"rk3576"}, LoaderPrefix: "rk3576_spl_loader"},
	{PID: 0x350f, Name: "RK3506", Match: []string{"rk3506"}, LoaderPrefix: "rk3506_spl_loader"},
	{PID: 0x330c, Name: "RK3399", Match: []string{"rk3399"}, LoaderPrefix: "rk3399_loader"},
	{PID: 0x330a, Name: "RK3368", Match: []string{"rk3368"}, LoaderPrefix: "rk3368_loader"},
	{PID: 0x330e, Name: "RK3308", Match: []string{"rk3308"}, LoaderPrefix: "rk3308_loader"},
	{PID: 0x330d, Name: "RK3326", Match: []string{"rk3326"}, LoaderPrefix: "rk3326_loader"},
	{PID: 0x330b, Name: "RK3366", Match: []string{"rk3366"}, LoaderPrefix: "rk3366_loader"},
	{PID: 0x320c, Name: "RK3328", Match: []string{"rk3328"}, LoaderPrefix: "rk3328_loader"},
	{PID: 0x320b, Name: "RK3228/RK3229", Match: []string{"rk3228", "rk3229"}, LoaderPrefix: "rk322x_loader"},
	{PID: 0x320a, Name: "RK3288", Match: []string{"rk3288"}, LoaderPrefix: "rk3288_loader"},
	{PID: 0x310d, Name: "RK3126", Match: []string{"rk3126"}, LoaderPrefix: "rk3126_loader"},
	{PID: 0x310c, Name: "RK3128", Match: []string{"rk3128"}, LoaderPrefix: "rk3128_loader"},
	{PID: 0x310b, Name: "RK3188", Match: []string{"rk3188"}, LoaderPrefix: "rk3188_loader"},
	{PID: 0x301a, Name: "RK3036", Match: []string{"rk3036"}, LoaderPrefix: "rk3036_loader"},
	{PID: 0x180a, Name: "RK1808", Match: []string{"rk1808"}, LoaderPrefix: "rk1808_loader"},
	{PID: 0x110b, Name: "RV1109", Match: []string{"rv1109"}, LoaderPrefix: "rv110x_loader"},
	// --- --chip only (no reliable unique maskrom PID; loader exists in rkbin) ---
	{PID: 0, Name: "RV1126", Match: []string{"rv1126"}, LoaderPrefix: "rv1126_spl_loader"},
	{PID: 0, Name: "RV1106", Match: []string{"rv1106"}, LoaderPrefix: "rv1106_download"},
	{PID: 0, Name: "PX30", Match: []string{"px30"}, LoaderPrefix: "px30_loader"},
	{PID: 0, Name: "RK3128X", Match: []string{"rk3128x"}, LoaderPrefix: "rk3128x_loader"},
	{PID: 0, Name: "RK3358", Match: []string{"rk3358"}, LoaderPrefix: "rk3358_loader"},
	{PID: 0, Name: "RK3032", Match: []string{"rk3032"}, LoaderPrefix: "rk3032_loader"},
	{PID: 0, Name: "PX5", Match: []string{"px5"}, LoaderPrefix: "px5_loader"},
	{PID: 0, Name: "PX3SE", Match: []string{"px3se"}, LoaderPrefix: "px3se_loader"},
	{PID: 0, Name: "RV1103B", Match: []string{"rv1103b"}, LoaderPrefix: "rv1103b_download"},
	{PID: 0, Name: "RKNPU_LION", Match: []string{"rknpu_lion"}, LoaderPrefix: "rknpu_lion_loader"},
	{PID: 0, Name: "RK3582", Match: []string{"rk3582"}, LoaderPrefix: "rk3582_spl_loader"},
	{PID: 0, Name: "RK3583", Match: []string{"rk3583"}, LoaderPrefix: "rk3583_spl_loader"},
	{PID: 0, Name: "RK3368H", Match: []string{"rk3368h"}, LoaderPrefix: "rk3368h_loader"},
	{PID: 0, Name: "RK3399PRO", Match: []string{"rk3399pro"}, LoaderPrefix: "rk3399pro_loader"},
}

// ByPID looks up an Entry by its unique maskrom PID. PID 0 denotes
// --chip-only entries (no reliable unique maskrom PID) and is never a real
// device PID, so a pid==0 query is rejected up front; that guarantee alone
// keeps those entries from ever matching.
func ByPID(pid uint16) (Entry, bool) {
	if pid == 0 {
		return Entry{}, false
	}
	for _, e := range table {
		if e.PID == pid {
			return e, true
		}
	}
	return Entry{}, false
}

func ByName(name string) (Entry, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, e := range table {
		for _, m := range e.Match {
			if m == n {
				return e, true
			}
		}
	}
	return Entry{}, false
}

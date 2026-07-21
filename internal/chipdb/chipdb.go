// Package chipdb 提供 PID -> 芯片/loader 的合并查找表(见设计文档 §7)。
package chipdb

import "strings"

type Entry struct {
	PID          uint16
	Name         string
	Match        []string // 小写,供 --chip 匹配
	LoaderPrefix string   // rkbin 文件名前缀;空串表示无
	AutoLoader   bool     // 是否允许按 PID 自动下载 loader
}

// table:AutoLoader=true 者可按 PID 自动下 loader;false 者需 --chip。
var table = []Entry{
	{0x350a, "RK3566/RK3568", []string{"rk3566", "rk3568"}, "rk356x_spl_loader", true},
	{0x350b, "RK3588", []string{"rk3588", "rk3582", "rk3583"}, "rk3588_spl_loader", true},
	{0x350c, "RK3528", []string{"rk3528"}, "rk3528_spl_loader", true}, // 推断(排除法)
	{0x350d, "RK3562", []string{"rk3562"}, "rk3562_spl_loader", true}, // 推断(xrock)
	{0x350e, "RK3576", []string{"rk3576"}, "rk3576_spl_loader", true},
	{0x350f, "RK3506", []string{"rk3506"}, "rk3506_spl_loader", true},
	{0x330c, "RK3399", []string{"rk3399"}, "rk3399_loader", true},
	{0x330a, "RK3368", []string{"rk3368"}, "rk3368_loader", true},
	{0x330e, "RK3308", []string{"rk3308"}, "rk3308_loader", true},
	{0x330d, "RK3326/PX30", []string{"rk3326", "px30"}, "rk3326_loader", true},
	{0x320c, "RK3328", []string{"rk3328"}, "rk3328_loader", true},
	{0x320b, "RK3228/RK3229", []string{"rk3228", "rk3229"}, "rk322x_loader", true},
	{0x320a, "RK3288", []string{"rk3288"}, "rk3288_loader", true},
	{0x310d, "RK3126", []string{"rk3126"}, "rk3126_loader", true},
	{0x310c, "RK3128", []string{"rk3128"}, "rk3128_loader", true},
	{0x310b, "RK3188", []string{"rk3188"}, "rk3188_loader", true},
	{0x301a, "RK3036", []string{"rk3036"}, "rk3036_loader", true},
	{0x180a, "RK1808", []string{"rk1808"}, "rk1808_loader", true},

	// 可识别但禁止 PID 自动下 loader(撞 PID / loader 缺失)——需 --chip
	{0x110c, "RV1126/RV1106", []string{"rv1126", "rv1106"}, "", false},
	{0x110b, "RV1109", []string{"rv1109"}, "rv110x_loader", false},
	{0x330b, "RK3366", []string{"rk3366"}, "rk3366_loader", false},
	{0x310a, "RK3066B", []string{"rk3066b"}, "", false},
	{0x300a, "RK3066", []string{"rk3066"}, "", false},
	{0x300b, "RK3168", []string{"rk3168"}, "", false},
}

func ByPID(pid uint16) (Entry, bool) {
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

// Package image 判定烧录镜像是否为 Rockchip 固件格式(RKFW/RKAF)。
package image

import (
	"bytes"
	"fmt"
	"os"
)

type Format int

const (
	RK Format = iota // Rockchip 固件 (RKFW/RKAF)，走 upgrade_tool UF
	Raw              // 其余一律按裸镜像，走 upgrade_tool WL 0
)

func (f Format) String() string {
	if f == RK {
		return "RK"
	}
	return "Raw"
}

// Detect 读取文件头判定格式。只区分"是否 RK 格式"。
func Detect(path string) (Format, error) {
	f, err := os.Open(path)
	if err != nil {
		return Raw, fmt.Errorf("open image: %w", err)
	}
	defer f.Close()

	head := make([]byte, 4096)
	n, _ := f.Read(head)
	head = head[:n]

	if bytes.HasPrefix(head, []byte("RKFW")) || bytes.HasPrefix(head, []byte("RKAF")) {
		return RK, nil
	}
	return Raw, nil
}

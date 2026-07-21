// Package image determines whether a flash image is Rockchip firmware format (RKFW/RKAF).
package image

import (
	"bytes"
	"fmt"
	"os"
)

type Format int

const (
	RK  Format = iota // Rockchip firmware (RKFW/RKAF), goes through upgrade_tool UF
	Raw               // everything else is treated as a raw image, goes through upgrade_tool WL 0
)

func (f Format) String() string {
	if f == RK {
		return "RK"
	}
	return "Raw"
}

// Detect reads the file header to determine the format. It only distinguishes "RK format or not".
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

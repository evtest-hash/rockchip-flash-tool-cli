// Package resource holds the loaders embedded into the binary.
//
// Nothing is extracted to disk: loaders are read straight out of the embedded
// filesystem, so concurrent instances of this tool share no temporary
// directory, no lock file, and no mutable state of any kind.
package resource

import (
	"embed"
	"io/fs"
)

//go:embed assets/rkbin/*
var assets embed.FS

// RKBin returns the embedded loader directory.
func RKBin() (fs.FS, error) {
	return fs.Sub(assets, "assets/rkbin")
}

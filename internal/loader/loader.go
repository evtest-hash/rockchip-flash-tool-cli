// Package loader selects a loader file in the rkbin directory by prefix and highest version.
package loader

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// verRe captures a trailing vX.Y.Z (before the .bin suffix).
var verRe = regexp.MustCompile(`_v(\d+)\.(\d+)\.(\d+)\.bin$`)

// Find returns the absolute path of the loader in dir with the matching prefix and highest version.
func Find(dir, prefix string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read rkbin dir: %w", err)
	}
	best := ""
	var bestVer [3]int
	for _, ent := range entries {
		name := ent.Name()
		if !strings.HasSuffix(name, ".bin") {
			continue
		}
		// The prefix must be immediately followed by "_v<digit>" or "." (to avoid
		// rk322x_loader falsely matching rk322x_loader_at)
		rest := strings.TrimPrefix(name, prefix)
		if rest == name {
			continue // prefix not present
		}
		if !(strings.HasPrefix(rest, ".") ||
			(strings.HasPrefix(rest, "_v") && len(rest) > 2 && rest[2] >= '0' && rest[2] <= '9')) {
			continue
		}
		m := verRe.FindStringSubmatch(name)
		if m == nil {
			// No version number, but an exact prefix match on "<prefix>.bin" is also accepted (version treated as 0.0.0)
			if rest == ".bin" && best == "" {
				best = name
			}
			continue
		}
		var v [3]int
		v[0], _ = strconv.Atoi(m[1])
		v[1], _ = strconv.Atoi(m[2])
		v[2], _ = strconv.Atoi(m[3])
		if best == "" || slices.Compare(bestVer[:], v[:]) < 0 {
			best, bestVer = name, v
		}
	}
	if best == "" {
		return "", fmt.Errorf("no loader matching prefix %q in %s", prefix, dir)
	}
	return filepath.Abs(filepath.Join(dir, best))
}

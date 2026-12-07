package format

import (
	"path/filepath"
	"strings"
)

// TildePath replaces a leading home directory with "~".
func TildePath(p, home string) string {
	if home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	prefix := home + string(filepath.Separator)
	if strings.HasPrefix(p, prefix) {
		return "~" + string(filepath.Separator) + p[len(prefix):]
	}
	return p
}

// ExpandTilde expands a leading "~" to home.
func ExpandTilde(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(home, p[2:])
	}
	return p
}

// Truncate shortens s to at most n display cells (ASCII-oriented) by
// eliding the middle, which keeps both ends of a path visible.
func Truncate(s string, n int) string {
	r := []rune(s)
	if n <= 0 {
		return ""
	}
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return "…"
	}
	head := (n - 1) / 3
	tail := n - 1 - head
	return string(r[:head]) + "…" + string(r[len(r)-tail:])
}

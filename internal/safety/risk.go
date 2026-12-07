// Package safety holds risk tiers and the guards that stand between a
// selection and an irreversible deletion.
package safety

import (
	"fmt"
	"strings"
)

// Risk classifies how safe an item is to remove.
type Risk int

const (
	// Safe items regenerate automatically (caches, build output).
	Safe Risk = iota
	// Caution items must be re-downloaded or may hold something wanted.
	Caution
	// Info items cannot or should not be removed by Storeman directly.
	Info
)

func (r Risk) String() string {
	switch r {
	case Safe:
		return "safe"
	case Caution:
		return "caution"
	default:
		return "info"
	}
}

// ParseRisk parses "safe", "caution" or "info".
func ParseRisk(s string) (Risk, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "safe", "":
		return Safe, nil
	case "caution":
		return Caution, nil
	case "info":
		return Info, nil
	}
	return Safe, fmt.Errorf("unknown risk %q (use safe, caution or info)", s)
}

// MarshalText implements encoding.TextMarshaler.
func (r Risk) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

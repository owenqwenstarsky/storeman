//go:build !darwin && !linux && !windows

package disk

import "errors"

// Stat is unsupported on this platform.
func Stat(string) (Stats, error) { return Stats{}, errors.New("disk stats unsupported") }

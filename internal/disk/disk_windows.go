//go:build windows

package disk

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Stat returns stats for the volume containing path.
func Stat(path string) (Stats, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return Stats{}, err
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return Stats{}, err
	}
	return Stats{
		ID:    strings.ToUpper(filepath.VolumeName(path)),
		Total: int64(total),
		Free:  int64(free),
	}, nil
}

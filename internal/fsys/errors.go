package fsys

import (
	"errors"
	"syscall"
)

// ErrCrossDevice is returned by Mem.Rename across devices; IsCrossDevice
// also recognizes the real EXDEV error.
var ErrCrossDevice = errors.New("cross-device link")

// ErrMountPoint is returned when a removal would cross into another file
// system.
var ErrMountPoint = errors.New("refusing to cross into another file system")

var errNoExclusiveRename = errors.New("exclusive rename unsupported")

// IsCrossDevice reports whether err indicates a rename across file systems.
func IsCrossDevice(err error) bool {
	if errors.Is(err, ErrCrossDevice) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return isEXDEV(errno)
	}
	return false
}

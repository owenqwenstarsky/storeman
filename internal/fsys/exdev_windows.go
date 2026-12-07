//go:build windows

package fsys

import "syscall"

// ERROR_NOT_SAME_DEVICE
const errorNotSameDevice syscall.Errno = 17

func isEXDEV(e syscall.Errno) bool { return e == errorNotSameDevice }

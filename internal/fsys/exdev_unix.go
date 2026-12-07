//go:build unix

package fsys

import "syscall"

func isEXDEV(e syscall.Errno) bool { return e == syscall.EXDEV }

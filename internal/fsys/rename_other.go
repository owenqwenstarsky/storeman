//go:build !darwin && !linux

package fsys

func renameExclusive(oldpath, newpath string) error { return errNoExclusiveRename }

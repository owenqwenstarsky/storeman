//go:build windows

package fsys

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

// removeAllOS uses os.RemoveAll, which removes junctions, mount points and
// symlinks as links without descending into them. If read-only files block
// deletion, their read-only attribute is cleared (inside the tree only) and
// the removal is retried.
func removeAllOS(path string) error {
	err := os.RemoveAll(path)
	if err == nil || !errors.Is(err, fs.ErrPermission) {
		return err
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return nil
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		u, perr := syscall.UTF16PtrFromString(p)
		if perr != nil {
			return nil
		}
		attrs, aerr := syscall.GetFileAttributes(u)
		if aerr != nil {
			return nil
		}
		if attrs&fileAttributeReparsePoint != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if attrs&fileAttributeReadonly != 0 {
			_ = syscall.SetFileAttributes(u, attrs&^fileAttributeReadonly)
		}
		return nil
	})
	return os.RemoveAll(path)
}

func renameExclusiveWindows(oldpath, newpath string) error {
	from, err := windows.UTF16PtrFromString(oldpath)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(newpath)
	if err != nil {
		return err
	}
	// Without MOVEFILE_REPLACE_EXISTING, MoveFileEx fails if newpath exists.
	return windows.MoveFileEx(from, to, 0)
}

func renameNoReplace(oldpath, newpath string) error {
	if err := renameExclusiveWindows(oldpath, newpath); err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS) {
			return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: os.ErrExist}
		}
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: err}
	}
	return nil
}

// identity returns the volume serial number and file index of path without
// following reparse points.
func (OS) identity(path string) (dev, ino uint64, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, 0, err
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return 0, 0, err
	}
	return uint64(info.VolumeSerialNumber), uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow), nil
}

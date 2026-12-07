//go:build windows

package fsys

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

const (
	fileAttributeReadonly           = 0x1
	fileAttributeReparsePoint       = 0x400
	fileAttributeOffline            = 0x1000
	fileAttributeRecallOnOpen       = 0x40000
	fileAttributeRecallOnDataAccess = 0x400000
)

func fromOS(fi fs.FileInfo) FileInfo {
	out := FileInfo{
		Name:    fi.Name(),
		Mode:    fi.Mode(),
		Size:    fi.Size(),
		Disk:    fi.Size(),
		ModTime: fi.ModTime(),
		Link:    fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0,
	}
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		attrs := d.FileAttributes
		// Junctions, mount points, symlinks and cloud placeholders are all
		// reparse points; never traverse into them.
		if attrs&fileAttributeReparsePoint != 0 {
			out.Link = true
		}
		// Online-only cloud files (OneDrive etc.) occupy no local space.
		if attrs&(fileAttributeOffline|fileAttributeRecallOnOpen|fileAttributeRecallOnDataAccess) != 0 {
			out.Disk = 0
		}
	}
	return out
}

// removeOS clears the read-only attribute and retries, since Windows refuses
// to delete read-only files (common inside .git and node_modules).
func removeOS(path string) error {
	err := os.Remove(path)
	if err == nil || !errors.Is(err, fs.ErrPermission) {
		return err
	}
	p, perr := syscall.UTF16PtrFromString(path)
	if perr != nil {
		return err
	}
	attrs, aerr := syscall.GetFileAttributes(p)
	if aerr != nil || attrs&fileAttributeReadonly == 0 {
		return err
	}
	if serr := syscall.SetFileAttributes(p, attrs&^fileAttributeReadonly); serr != nil {
		return err
	}
	return os.Remove(path)
}

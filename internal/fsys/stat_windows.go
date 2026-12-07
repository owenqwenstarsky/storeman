//go:build windows

package fsys

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modkernel32                = windows.NewLazySystemDLL("kernel32.dll")
	procGetCompressedFileSizeW = modkernel32.NewProc("GetCompressedFileSizeW")
)

func fromOS(path string, fi fs.FileInfo) FileInfo {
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
		switch {
		case isOnlineOnly(attrs):
			// Online-only cloud files (OneDrive etc.) occupy no local space.
			out.Disk = 0
		case wantsAllocatedSize(attrs, out.Mode, out.Size):
			// Compressed and sparse files can use far less than their
			// length. On failure keep the length (an overestimate).
			if n, err := allocatedSize(path); err == nil {
				out.Disk = n
			}
		}
	}
	return out
}

// allocatedSize returns the bytes a compressed or sparse file actually
// occupies on disk.
func allocatedSize(path string) (int64, error) {
	p, err := windows.UTF16PtrFromString(extendedPath(path))
	if err != nil {
		return 0, err
	}
	var high uint32
	r, _, callErr := procGetCompressedFileSizeW.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&high)))
	low := uint32(r)
	// INVALID_FILE_SIZE is also a valid low word, so the last error decides.
	if low == 0xFFFFFFFF {
		if errno, ok := callErr.(syscall.Errno); ok && errno != 0 {
			return 0, errno
		}
	}
	return int64(high)<<32 | int64(low), nil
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

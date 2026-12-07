//go:build windows && (amd64 || arm64)

package trash

import (
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

var (
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	procSHFileOperatnW   = shell32.NewProc("SHFileOperationW")
	procSHQueryRecycleBn = shell32.NewProc("SHQueryRecycleBinW")
)

// shQueryRBInfo mirrors SHQUERYRBINFO for 64-bit Windows.
type shQueryRBInfo struct {
	cbSize      uint32
	i64Size     int64
	i64NumItems int64
}

const (
	foDelete           = 0x3
	fofSilent          = 0x4
	fofNoConfirmation  = 0x10
	fofAllowUndo       = 0x40
	fofNoErrorUI       = 0x400
	fofWantNukeWarning = 0x4000
)

// shFileOpStructW mirrors SHFILEOPSTRUCTW for 64-bit Windows. (On 32-bit
// Windows the struct is byte-packed, so this file is limited to 64-bit
// builds; see new_windows_other.go.)
type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

// Windows moves items to the Recycle Bin via SHFileOperationW.
type Windows struct{}

// New returns the trash for this OS.
func New(fsys.FS) Trasher { return Windows{} }

// Name implements Trasher.
func (Windows) Name() string { return "Recycle Bin" }

// Trash implements Trasher. FOF_WANTNUKEWARNING makes Windows warn instead
// of silently deleting permanently when an item is too big for the bin.
func (Windows) Trash(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := hasRecycleBin(abs); err != nil {
		return err
	}
	u, err := windows.UTF16FromString(abs)
	if err != nil {
		return err
	}
	from := append(u, 0) // pFrom must be double-NUL terminated
	op := shFileOpStructW{
		wFunc:  foDelete,
		pFrom:  &from[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofSilent | fofNoErrorUI | fofWantNukeWarning,
	}
	r, _, _ := procSHFileOperatnW.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 {
		return fmt.Errorf("recycle %s: SHFileOperation error 0x%x", abs, r)
	}
	if op.fAnyOperationsAborted != 0 {
		return fmt.Errorf("recycle %s: operation aborted", abs)
	}
	return nil
}

// hasRecycleBin reports ErrUnavailable when the volume holding path has no
// Recycle Bin (network shares, some removable drives), where recycling
// would otherwise turn into a permanent delete.
func hasRecycleBin(abs string) error {
	vol := filepath.VolumeName(abs)
	if vol == "" {
		return fmt.Errorf("%w: %s has no volume", ErrUnavailable, abs)
	}
	root, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return err
	}
	info := shQueryRBInfo{cbSize: uint32(unsafe.Sizeof(shQueryRBInfo{}))}
	r, _, _ := procSHQueryRecycleBn.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&info)))
	if r != 0 { // HRESULT other than S_OK
		return fmt.Errorf("%w: no Recycle Bin on %s", ErrUnavailable, vol)
	}
	return nil
}

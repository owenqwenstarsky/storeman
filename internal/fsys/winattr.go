package fsys

import (
	"io/fs"
	"strings"
)

// Windows file attribute bits (winnt.h). They live in a portable file so the
// decisions built on them are unit-tested on every platform.
const (
	fileAttributeReadonly           = 0x1
	fileAttributeDirectory          = 0x10
	fileAttributeSparseFile         = 0x200
	fileAttributeReparsePoint       = 0x400
	fileAttributeCompressed         = 0x800
	fileAttributeOffline            = 0x1000
	fileAttributeRecallOnOpen       = 0x40000
	fileAttributeRecallOnDataAccess = 0x400000
)

// isOnlineOnly reports a cloud placeholder (OneDrive etc.) whose data is not
// stored locally, so it occupies no disk space.
func isOnlineOnly(attrs uint32) bool {
	return attrs&(fileAttributeOffline|fileAttributeRecallOnOpen|fileAttributeRecallOnDataAccess) != 0
}

// wantsAllocatedSize reports whether a Windows file's length may overstate
// the disk space it uses, so its allocated size should be queried instead:
// NTFS-compressed files, sparse files (WSL and Docker .vhdx disks), and
// non-link reparse-point files such as CompactOS / WOF-compressed files
// (which Go reports as ModeIrregular). Directories, symlinks and online-only
// placeholders are excluded, as are empty files.
func wantsAllocatedSize(attrs uint32, mode fs.FileMode, size int64) bool {
	if size <= 0 || attrs&fileAttributeDirectory != 0 || mode&(fs.ModeDir|fs.ModeSymlink) != 0 || isOnlineOnly(attrs) {
		return false
	}
	if attrs&(fileAttributeCompressed|fileAttributeSparseFile) != 0 {
		return true
	}
	return attrs&fileAttributeReparsePoint != 0 && mode&fs.ModeIrregular != 0
}

// extendedPath returns a Windows path in \\?\ form when it is long enough to
// hit MAX_PATH in Win32 calls that Go does not route through its own
// long-path handling. Only clean, absolute drive (C:\...) and UNC
// (\\server\share\...) paths are rewritten, because \\?\ disables
// normalization; anything else is returned unchanged.
func extendedPath(p string) string {
	const threshold = 248 // MAX_PATH minus room for an 8.3 name, as in Go's os package
	if len(p) < threshold || strings.ContainsRune(p, '/') {
		return p
	}
	for _, part := range strings.Split(p, `\`) {
		if part == "." || part == ".." {
			return p
		}
	}
	switch {
	case strings.HasPrefix(p, `\\?\`), strings.HasPrefix(p, `\\.\`):
		return p
	case strings.HasPrefix(p, `\\`):
		return `\\?\UNC\` + p[2:]
	case len(p) >= 3 && p[1] == ':' && p[2] == '\\' && isDriveLetter(p[0]):
		return `\\?\` + p
	default:
		return p
	}
}

func isDriveLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

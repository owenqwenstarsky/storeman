// Package trash moves files to the operating system's trash / recycle bin.
package trash

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// ErrUnavailable means the item cannot be trashed (e.g. it lives on a
// volume without a usable trash). Callers may offer permanent deletion.
var ErrUnavailable = errors.New("trash is not available for this location")

// Trasher moves paths to the trash.
type Trasher interface {
	Trash(path string) error
	// Name is the user-facing name: "Trash" or "Recycle Bin".
	Name() string
}

// mountPoint returns the top-most ancestor of path on the same device.
func mountPoint(f fsys.FS, path string, dev uint64) string {
	cur := filepath.Clean(path)
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return cur
		}
		pfi, err := f.Lstat(parent)
		if err != nil || pfi.Dev != dev {
			return cur
		}
		cur = parent
	}
}

// uniqueName returns a name in dir that does not exist yet, following the
// Finder convention "name 2", "name 3.ext", ...
func uniqueName(f fsys.FS, dir, base string, isDir bool) (string, error) {
	if !fsys.Exists(f, filepath.Join(dir, base)) {
		return base, nil
	}
	stem, ext := base, ""
	if !isDir {
		if e := filepath.Ext(base); e != "" && e != base {
			stem, ext = strings.TrimSuffix(base, e), e
		}
	}
	for i := 2; i < 100000; i++ {
		name := fmt.Sprintf("%s %d%s", stem, i, ext)
		if !fsys.Exists(f, filepath.Join(dir, name)) {
			return name, nil
		}
	}
	return "", fmt.Errorf("could not find a free name for %s in %s", base, dir)
}

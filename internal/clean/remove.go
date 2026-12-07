package clean

import (
	"errors"
	"io/fs"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// RemoveAll permanently deletes path and everything beneath it. It never
// follows symlinks or junctions (they are removed as links), never crosses
// into another file system, and only changes permissions inside the tree.
// It is deliberately not cancellable: stopping half-way would leave a
// partially deleted (and broken) item behind.
func RemoveAll(f fsys.FS, path string) error {
	if _, err := f.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return f.RemoveAll(path)
}

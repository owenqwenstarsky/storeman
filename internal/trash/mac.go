package trash

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// Mac implements the macOS trash by moving items into ~/.Trash, or into
// <volume>/.Trashes/<uid> for items on other volumes. Items trashed this
// way do not support Finder's "Put Back".
type Mac struct {
	FS   fsys.FS
	Home string
	UID  int
}

// Name implements Trasher.
func (Mac) Name() string { return "Trash" }

// Trash implements Trasher.
func (t Mac) Trash(path string) error {
	path = filepath.Clean(path)
	fi, err := t.FS.Lstat(path)
	if err != nil {
		return err
	}
	dir, err := t.trashDir(path, fi)
	if err != nil {
		return err
	}
	// Pick a free name, then rename without replacing: if something else
	// claims the name in between, try the next one instead of overwriting.
	for attempt := 0; attempt < 100; attempt++ {
		name, err := uniqueName(t.FS, dir, filepath.Base(path), fi.IsDir())
		if err != nil {
			return err
		}
		err = t.FS.RenameNoReplace(path, filepath.Join(dir, name))
		switch {
		case err == nil:
			return nil
		case errors.Is(err, fs.ErrExist):
			continue
		case fsys.IsCrossDevice(err):
			return fmt.Errorf("%w: %s", ErrUnavailable, path)
		default:
			return err
		}
	}
	return fmt.Errorf("could not find a free trash name for %s", path)
}

func (t Mac) trashDir(path string, fi fsys.FileInfo) (string, error) {
	hfi, err := t.FS.Lstat(t.Home)
	if err != nil {
		return "", err
	}
	if fi.Dev == hfi.Dev || fi.Dev == 0 {
		dir := filepath.Join(t.Home, ".Trash")
		if err := t.FS.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		return dir, nil
	}
	top := mountPoint(t.FS, path, fi.Dev)
	dir := filepath.Join(top, ".Trashes", strconv.Itoa(t.UID))
	if err := t.FS.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("%w: %s (%v)", ErrUnavailable, top, err)
	}
	return dir, nil
}

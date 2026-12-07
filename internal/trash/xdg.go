package trash

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// XDG implements the freedesktop.org Trash specification used by Linux and
// other Unix desktops.
type XDG struct {
	FS       fsys.FS
	Home     string
	DataHome string // $XDG_DATA_HOME, default ~/.local/share
	UID      int
	Now      func() time.Time
}

// Name implements Trasher.
func (XDG) Name() string { return "Trash" }

// Trash implements Trasher.
func (t XDG) Trash(path string) error {
	path = filepath.Clean(path)
	fi, err := t.FS.Lstat(path)
	if err != nil {
		return err
	}
	dir, topdir, err := t.trashDir(path, fi)
	if err != nil {
		return err
	}
	files, info := filepath.Join(dir, "files"), filepath.Join(dir, "info")
	for _, d := range []string{files, info} {
		if err := t.FS.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
	}

	recorded := path
	if topdir != "" {
		if rel, err := filepath.Rel(topdir, path); err == nil {
			recorded = rel
		}
	}
	now := time.Now
	if t.Now != nil {
		now = t.Now
	}
	content := "[Trash Info]\nPath=" + escapePath(recorded) +
		"\nDeletionDate=" + now().Format("2006-01-02T15:04:05") + "\n"

	base := filepath.Base(path)
	for i := 1; i < 100000; i++ {
		name := base
		if i > 1 {
			name = base + "." + strconv.Itoa(i)
		}
		infoPath := filepath.Join(info, name+".trashinfo")
		// Claim the name atomically via the .trashinfo file, per the spec.
		err := t.FS.CreateExclusive(infoPath, []byte(content), 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		err = t.FS.RenameNoReplace(path, filepath.Join(files, name))
		if err == nil {
			return nil
		}
		t.FS.Remove(infoPath)
		switch {
		case errors.Is(err, fs.ErrExist):
			continue // a stray file already uses this name
		case fsys.IsCrossDevice(err):
			return fmt.Errorf("%w: %s", ErrUnavailable, path)
		default:
			return err
		}
	}
	return fmt.Errorf("could not find a free trash name for %s", path)
}

// trashDir picks the home trash for items on the home device, otherwise a
// per-volume "top directory" trash. topdir is non-empty for the latter.
func (t XDG) trashDir(path string, fi fsys.FileInfo) (dir, topdir string, err error) {
	dataHome := t.DataHome
	if dataHome == "" {
		dataHome = filepath.Join(t.Home, ".local", "share")
	}
	homeTrash := filepath.Join(dataHome, "Trash")
	// Find the device of the home trash (or its nearest existing ancestor).
	probe := homeTrash
	var hdev uint64
	for {
		if hfi, err := t.FS.Lstat(probe); err == nil {
			hdev = hfi.Dev
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}
	if fi.Dev == hdev || fi.Dev == 0 {
		return homeTrash, "", nil
	}

	top := mountPoint(t.FS, path, fi.Dev)
	uid := strconv.Itoa(t.UID)
	// $topdir/.Trash/$uid if $topdir/.Trash is a real sticky directory.
	shared := filepath.Join(top, ".Trash")
	if sfi, err := t.FS.Lstat(shared); err == nil && sfi.IsDir() && sfi.Mode&fs.ModeSticky != 0 {
		d := filepath.Join(shared, uid)
		if err := t.FS.MkdirAll(d, 0o700); err == nil {
			return d, top, nil
		}
	}
	d := filepath.Join(top, ".Trash-"+uid)
	if err := t.FS.MkdirAll(d, 0o700); err != nil {
		return "", "", fmt.Errorf("%w: %s (%v)", ErrUnavailable, top, err)
	}
	return d, top, nil
}

func escapePath(p string) string {
	u := url.URL{Path: filepath.ToSlash(p)}
	s := u.EscapedPath()
	// EscapedPath may leave some reserved characters; the spec wants them
	// percent-encoded except "/".
	return strings.NewReplacer("+", "%2B", "&", "%26", "=", "%3D", ";", "%3B").Replace(s)
}

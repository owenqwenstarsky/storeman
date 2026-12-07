//go:build unix

package fsys

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// removeAllOS removes a tree using directory file descriptors (openat /
// unlinkat with O_NOFOLLOW), so swapping any directory inside the tree for
// a symlink while deleting cannot redirect the deletion elsewhere.
func removeAllOS(path string) error {
	path = filepath.Clean(path)
	parent, base := filepath.Dir(path), filepath.Base(path)
	pfd, err := unix.Open(parent, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: parent, Err: err}
	}
	defer unix.Close(pfd)
	var st unix.Stat_t
	if err := unix.Fstatat(pfd, base, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return &os.PathError{Op: "lstat", Path: path, Err: err}
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return wrap("unlink", path, unix.Unlinkat(pfd, base, 0))
	}
	if err := emptyDirAt(pfd, base, path, uint64(st.Dev)); err != nil {
		return err
	}
	// The parent is outside the tree: its permissions are never changed.
	return wrap("rmdir", path, unix.Unlinkat(pfd, base, unix.AT_REMOVEDIR))
}

// emptyDirAt deletes everything inside directory name (relative to pfd).
func emptyDirAt(pfd int, name, display string, dev uint64) error {
	const flags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Openat(pfd, name, flags, 0)
	if errors.Is(err, unix.EACCES) {
		// Unreadable directory inside the tree (its type was verified with
		// a no-follow stat just before): make it accessible and retry.
		if cerr := unix.Fchmodat(pfd, name, 0o700, 0); cerr == nil {
			fd, err = unix.Openat(pfd, name, flags, 0)
		}
	}
	if err != nil {
		return &os.PathError{Op: "open", Path: display, Err: err}
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return &os.PathError{Op: "fstat", Path: display, Err: err}
	}
	if uint64(st.Dev) != dev {
		unix.Close(fd)
		return fmt.Errorf("%s: %w", display, ErrMountPoint)
	}
	dir := os.NewFile(uintptr(fd), display) // owns fd from here on
	defer dir.Close()
	// Read the whole listing before deleting so modifying the directory
	// while iterating cannot skip entries.
	entries, rerr := dir.ReadDir(-1)

	writable := false
	unlink := func(child string, flags int) error {
		err := unix.Unlinkat(fd, child, flags)
		if (errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM)) && !writable {
			// This directory (inside the tree) is read-only, e.g. Go's
			// module cache. Make it writable and retry once.
			writable = true
			if cerr := unix.Fchmod(fd, uint32(st.Mode&0o7777)|0o700); cerr == nil {
				err = unix.Unlinkat(fd, child, flags)
			}
		}
		return err
	}

	var firstErr error
	record := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if rerr != nil {
		record(&os.PathError{Op: "readdir", Path: display, Err: rerr})
	}
	for _, e := range entries {
		child := e.Name()
		childPath := filepath.Join(display, child)
		var cst unix.Stat_t
		if err := unix.Fstatat(fd, child, &cst, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			if !errors.Is(err, unix.ENOENT) {
				record(&os.PathError{Op: "lstat", Path: childPath, Err: err})
			}
			continue
		}
		if cst.Mode&unix.S_IFMT == unix.S_IFDIR {
			if err := emptyDirAt(fd, child, childPath, dev); err != nil {
				record(err)
				continue
			}
			record(wrap("rmdir", childPath, unlink(child, unix.AT_REMOVEDIR)))
			continue
		}
		record(wrap("unlink", childPath, unlink(child, 0)))
	}
	return firstErr
}

func wrap(op, path string, err error) error {
	if err == nil || errors.Is(err, unix.ENOENT) {
		return nil
	}
	return &os.PathError{Op: op, Path: path, Err: err}
}

// renameNoReplace renames without overwriting an existing destination.
func renameNoReplace(oldpath, newpath string) error {
	err := renameExclusive(oldpath, newpath)
	if errors.Is(err, errNoExclusiveRename) {
		// Kernel or file system lacks atomic no-replace: best effort.
		if _, serr := os.Lstat(newpath); serr == nil {
			return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: os.ErrExist}
		}
		return os.Rename(oldpath, newpath)
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: err}
	}
	return nil
}

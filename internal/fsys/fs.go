// Package fsys abstracts the handful of file-system operations Storeman
// needs so scanning, detection, deletion and trash logic can be tested
// entirely in memory.
package fsys

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

// FileInfo is the subset of stat data Storeman relies on.
type FileInfo struct {
	Name    string
	Mode    fs.FileMode
	Size    int64 // apparent size in bytes
	Disk    int64 // bytes actually allocated on disk
	ModTime time.Time
	Dev     uint64 // device id; 0 means unknown
	Ino     uint64 // inode / file id; 0 means unknown
	Nlink   uint64 // hard link count; 0 or 1 means not shared
	// Link reports a symlink, junction, mount point or other reparse point
	// that must never be traversed or followed.
	Link bool
}

// IsDir reports whether the entry is a real directory (not a link).
func (fi FileInfo) IsDir() bool { return fi.Mode.IsDir() && !fi.Link }

// SameFile reports whether two infos refer to the same underlying object.
// It returns false when identity information is unavailable.
func SameFile(a, b FileInfo) bool {
	if a.Ino == 0 || b.Ino == 0 {
		return false
	}
	return a.Dev == b.Dev && a.Ino == b.Ino
}

// DirEntry is a directory listing entry. Type holds only the type bits.
type DirEntry struct {
	Name string
	Type fs.FileMode
}

// IsDir reports whether the entry is a directory (links report false).
func (d DirEntry) IsDir() bool { return d.Type.IsDir() }

// FS is the file-system interface used throughout Storeman. Paths are
// absolute and use the host's separators.
type FS interface {
	ReadDir(path string) ([]DirEntry, error)
	Lstat(path string) (FileInfo, error)
	// Remove deletes a file, link, or empty directory.
	Remove(path string) error
	Rename(oldpath, newpath string) error
	MkdirAll(path string, perm fs.FileMode) error
	// CreateExclusive creates path with data, failing with fs.ErrExist if
	// it already exists.
	CreateExclusive(path string, data []byte, perm fs.FileMode) error
	Chmod(path string, mode fs.FileMode) error
	// RenameNoReplace renames atomically, failing with an error matching
	// fs.ErrExist if newpath already exists.
	RenameNoReplace(oldpath, newpath string) error
	// RemoveAll deletes path and everything beneath it. It never follows
	// symlinks or junctions (links are removed, not their targets), never
	// descends into another file system (it fails instead), and makes
	// read-only directories inside the tree writable as needed. It never
	// changes permissions outside the tree.
	RemoveAll(path string) error
}

// identifier is implemented by file systems whose Lstat does not report
// file identity cheaply (Windows).
type identifier interface {
	identity(path string) (dev, ino uint64, err error)
}

// Identity stats path and fills in device/file identity even where Lstat
// does not provide it, so later replacement can be detected.
func Identity(f FS, path string) (FileInfo, error) {
	fi, err := f.Lstat(path)
	if err != nil || fi.Ino != 0 {
		return fi, err
	}
	if id, ok := f.(identifier); ok {
		if dev, ino, ierr := id.identity(path); ierr == nil {
			fi.Dev, fi.Ino = dev, ino
		}
	}
	return fi, nil
}

// ErrNotDir is returned when reading a non-directory.
var ErrNotDir = errors.New("not a directory")

// Exists reports whether path exists (without following links).
func Exists(f FS, path string) bool {
	_, err := f.Lstat(path)
	return err == nil
}

// IsPermission reports whether err is a permission error.
func IsPermission(err error) bool { return errors.Is(err, fs.ErrPermission) }

// Glob expands a pattern whose path components may contain filepath.Match
// metacharacters. Matching never follows links into directories.
func Glob(f FS, pattern string) []string {
	pattern = filepath.Clean(pattern)
	vol := filepath.VolumeName(pattern)
	rest := strings.TrimPrefix(pattern[len(vol):], string(filepath.Separator))
	root := vol + string(filepath.Separator)
	parts := strings.Split(rest, string(filepath.Separator))
	paths := []string{root}
	for i, part := range parts {
		if part == "" {
			continue
		}
		last := i == len(parts)-1
		var next []string
		for _, base := range paths {
			if !hasMeta(part) {
				p := filepath.Join(base, part)
				if fi, err := f.Lstat(p); err == nil && (last || fi.IsDir()) {
					next = append(next, p)
				}
				continue
			}
			entries, err := f.ReadDir(base)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if ok, _ := filepath.Match(part, e.Name); !ok {
					continue
				}
				if !last && !e.IsDir() {
					continue
				}
				next = append(next, filepath.Join(base, e.Name))
			}
		}
		paths = next
		if len(paths) == 0 {
			return nil
		}
	}
	return paths
}

func hasMeta(s string) bool { return strings.ContainsAny(s, `*?[`) }

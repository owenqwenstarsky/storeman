package fsys

import (
	"io/fs"
	"os"
)

// OS is the real file system.
type OS struct{}

// ReadDir lists a directory without sorting (faster than os.ReadDir).
func (OS) ReadDir(path string) ([]DirEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	des, err := f.ReadDir(-1)
	out := make([]DirEntry, 0, len(des))
	for _, d := range des {
		out = append(out, DirEntry{Name: d.Name(), Type: d.Type()})
	}
	return out, err
}

// Lstat stats a path without following links.
func (OS) Lstat(path string) (FileInfo, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return FileInfo{}, err
	}
	return fromOS(path, fi), nil
}

func (OS) Remove(path string) error { return removeOS(path) }

// RemoveAll implements FS.
func (OS) RemoveAll(path string) error { return removeAllOS(path) }

// RenameNoReplace implements FS.
func (OS) RenameNoReplace(oldpath, newpath string) error { return renameNoReplace(oldpath, newpath) }

func (OS) Rename(oldpath, newpath string) error { return os.Rename(oldpath, newpath) }

func (OS) MkdirAll(path string, perm fs.FileMode) error { return os.MkdirAll(path, perm) }

func (OS) CreateExclusive(path string, data []byte, perm fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

func (OS) Chmod(path string, mode fs.FileMode) error { return os.Chmod(path, mode) }

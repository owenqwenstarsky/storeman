package scan

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// Usage summarizes the storage used by a tree.
type Usage struct {
	Disk     int64 // bytes allocated on disk (hard links counted once)
	Apparent int64 // sum of apparent file sizes
	// Shared is the on-disk size of files with more than one hard link.
	// Deleting the tree may not free these bytes (e.g. pnpm stores).
	Shared int64
	Files  int64
	Dirs   int64
	Errors int64
	Newest time.Time // newest modification time seen
}

// Add merges o into u.
func (u *Usage) Add(o Usage) {
	u.Disk += o.Disk
	u.Apparent += o.Apparent
	u.Shared += o.Shared
	u.Files += o.Files
	u.Dirs += o.Dirs
	u.Errors += o.Errors
	if o.Newest.After(u.Newest) {
		u.Newest = o.Newest
	}
}

// Bytes returns Disk or Apparent depending on apparent.
func (u Usage) Bytes(apparent bool) int64 {
	if apparent {
		return u.Apparent
	}
	return u.Disk
}

type inodeKey struct{ dev, ino uint64 }

// inodeSet tracks hard-linked inodes so they are counted once.
type inodeSet struct{ m sync.Map }

// first reports whether this is the first time the inode has been seen.
func (s *inodeSet) first(fi fsys.FileInfo) bool {
	if fi.Nlink <= 1 || fi.Ino == 0 {
		return true
	}
	_, loaded := s.m.LoadOrStore(inodeKey{fi.Dev, fi.Ino}, struct{}{})
	return !loaded
}

// Size computes the usage of the tree rooted at root concurrently. It never
// follows links and honours OneFileSystem/Exclude.
func Size(ctx context.Context, f fsys.FS, root string, opts Options) Usage {
	prog := opts.progress()
	root = filepath.Clean(root)
	rfi, err := f.Lstat(root)
	if err != nil {
		prog.RecordError(root, err)
		return Usage{Errors: 1}
	}
	if !rfi.IsDir() {
		prog.Files.Add(1)
		prog.Bytes.Add(rfi.Disk)
		return Usage{Disk: rfi.Disk, Apparent: rfi.Size, Files: 1, Newest: rfi.ModTime, Shared: sharedBytes(rfi)}
	}

	threads := Threads(opts.Threads)
	perWorker := make([]Usage, threads)
	perWorker[0] = Usage{Disk: rfi.Disk, Dirs: 1, Newest: rfi.ModTime}
	devs := newDevFilter(opts, rfi.Dev)
	var seen inodeSet

	runQueue(ctx, threads, []string{root}, func(w int, dir string, push func(string)) {
		u := &perWorker[w]
		entries, err := f.ReadDir(dir)
		if err != nil {
			u.Errors++
			prog.RecordError(dir, err)
			if entries == nil {
				return
			}
		}
		prog.Dirs.Add(1)
		var bytes, files int64
		for _, e := range entries {
			p := filepath.Join(dir, e.Name)
			fi, err := f.Lstat(p)
			if err != nil {
				u.Errors++
				prog.RecordError(p, err)
				continue
			}
			if fi.ModTime.After(u.Newest) {
				u.Newest = fi.ModTime
			}
			if fi.IsDir() {
				if opts.Exclude.Has(p) || !devs.ok(fi.Dev) {
					continue
				}
				u.Dirs++
				u.Disk += fi.Disk
				bytes += fi.Disk
				push(p)
				continue
			}
			files++
			u.Files++
			if !seen.first(fi) {
				continue
			}
			u.Disk += fi.Disk
			u.Apparent += fi.Size
			u.Shared += sharedBytes(fi)
			bytes += fi.Disk
		}
		prog.Files.Add(files)
		prog.Bytes.Add(bytes)
	})

	var total Usage
	for _, u := range perWorker {
		total.Add(u)
	}
	return total
}

func sharedBytes(fi fsys.FileInfo) int64 {
	if fi.Nlink > 1 {
		return fi.Disk
	}
	return 0
}

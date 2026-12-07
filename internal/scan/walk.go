package scan

import (
	"context"
	"path/filepath"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// VisitFunc is called once per directory with its entries. It returns the
// names of subdirectories to descend into. It may be called concurrently.
type VisitFunc func(dir string, entries []fsys.DirEntry) (descend []string)

// Walk traverses the given roots concurrently, calling visit for every
// directory reached. Links are never followed. Directories that are
// excluded, links, or on another device (with OneFileSystem) are skipped
// before descending.
func Walk(ctx context.Context, f fsys.FS, roots []string, opts Options, visit VisitFunc) {
	prog := opts.progress()
	var seed []string
	var rootDevs []uint64
	for _, r := range roots {
		r = filepath.Clean(r)
		fi, err := f.Lstat(r)
		if err != nil {
			prog.RecordError(r, err)
			continue
		}
		if !fi.IsDir() {
			continue
		}
		seed = append(seed, r)
		rootDevs = append(rootDevs, fi.Dev)
	}
	devs := newDevFilter(opts, rootDevs...)

	runQueue(ctx, Threads(opts.Threads), seed, func(_ int, dir string, push func(string)) {
		entries, err := f.ReadDir(dir)
		if err != nil {
			prog.RecordError(dir, err)
			if entries == nil {
				return
			}
		}
		prog.Dirs.Add(1)
		prog.Files.Add(int64(len(entries)))
		for _, name := range visit(dir, entries) {
			p := filepath.Join(dir, name)
			if opts.Exclude.Has(p) {
				continue
			}
			fi, err := f.Lstat(p)
			if err != nil {
				prog.RecordError(p, err)
				continue
			}
			if !fi.IsDir() || !devs.ok(fi.Dev) {
				continue
			}
			push(p)
		}
	})
}

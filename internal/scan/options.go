package scan

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// Options control a walk.
type Options struct {
	Threads int
	// OneFileSystem prevents descending into directories on a different
	// device than the root (or any device listed in ExtraDevs).
	OneFileSystem bool
	// ExtraDevs are additional device ids treated as "the same file system"
	// (used on macOS where the System and Data volumes are firmlinked).
	ExtraDevs []uint64
	Exclude   *Excludes
	Progress  *Progress
}

func (o Options) progress() *Progress {
	if o.Progress == nil {
		return &Progress{}
	}
	return o.Progress
}

// Excludes is a set of absolute paths never to descend into.
type Excludes struct {
	set      map[string]bool
	foldCase bool
}

// NewExcludes builds an exclusion set. Paths are cleaned; on macOS and
// Windows comparison is case-insensitive.
func NewExcludes(paths ...string) *Excludes {
	e := &Excludes{set: map[string]bool{}, foldCase: runtime.GOOS == "darwin" || runtime.GOOS == "windows"}
	for _, p := range paths {
		e.Add(p)
	}
	return e
}

func (e *Excludes) key(p string) string {
	p = filepath.Clean(p)
	if e.foldCase {
		p = strings.ToLower(p)
	}
	return p
}

// Add adds a path to the set.
func (e *Excludes) Add(p string) {
	if p != "" {
		e.set[e.key(p)] = true
	}
}

// Remove deletes a path from the set.
func (e *Excludes) Remove(p string) { delete(e.set, e.key(p)) }

// Has reports whether p is excluded.
func (e *Excludes) Has(p string) bool {
	if e == nil || len(e.set) == 0 {
		return false
	}
	return e.set[e.key(p)]
}

// Progress holds live counters updated during scanning.
type Progress struct {
	Files  atomic.Int64
	Dirs   atomic.Int64
	Bytes  atomic.Int64
	Errors atomic.Int64

	mu       sync.Mutex
	errPaths []string
}

const maxErrPaths = 50

// RecordError counts an error and remembers the first few paths.
func (p *Progress) RecordError(path string, err error) {
	p.Errors.Add(1)
	p.mu.Lock()
	if len(p.errPaths) < maxErrPaths {
		p.errPaths = append(p.errPaths, path+": "+errString(err))
	}
	p.mu.Unlock()
}

// ErrorSamples returns up to the first 50 recorded errors.
func (p *Progress) ErrorSamples() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.errPaths...)
}

func errString(err error) string {
	if fsys.IsPermission(err) {
		return "permission denied"
	}
	return err.Error()
}

// devFilter decides whether a device id is allowed under OneFileSystem.
type devFilter struct {
	enabled bool
	allowed map[uint64]bool
}

func newDevFilter(o Options, rootDevs ...uint64) devFilter {
	f := devFilter{enabled: o.OneFileSystem, allowed: map[uint64]bool{}}
	for _, d := range append(rootDevs, o.ExtraDevs...) {
		if d != 0 {
			f.allowed[d] = true
		}
	}
	return f
}

func (f devFilter) ok(dev uint64) bool {
	if !f.enabled || dev == 0 || len(f.allowed) == 0 {
		return true
	}
	return f.allowed[dev]
}

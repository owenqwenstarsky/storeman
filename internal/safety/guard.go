package safety

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// ErrProtected is returned when a path may never be deleted.
var ErrProtected = errors.New("protected path")

// ErrChanged is returned when a path no longer matches what was scanned.
var ErrChanged = errors.New("path changed since it was scanned")

// Guard refuses deletion of critical paths.
type Guard struct {
	protected map[string]bool
	paths     []string
	foldCase  bool
	windows   bool
	sep       string

	idOnce sync.Once
	ids    map[[2]uint64]string
}

// NewGuard builds a guard for goos with the user's home directory.
// extra adds more protected paths.
func NewGuard(goos, home string, env func(string) string, extra ...string) *Guard {
	g := &Guard{
		protected: map[string]bool{},
		foldCase:  goos == "darwin" || goos == "windows",
		windows:   goos == "windows",
		sep:       string(filepath.Separator),
	}
	for _, p := range append(protectedPaths(goos, home, env), extra...) {
		if p != "" {
			g.protected[g.key(p)] = true
			g.paths = append(g.paths, p)
		}
	}
	return g
}

func (g *Guard) key(p string) string {
	p = filepath.Clean(p)
	if g.foldCase {
		p = strings.ToLower(p)
	}
	return p
}

// Check returns an error if path must not be deleted. It refuses relative
// paths, paths containing "..", volume roots, top-level directories, and
// exact matches of the protected list. Protected entries match exactly, so
// ~/Library/Caches/foo stays deletable while ~/Library/Caches is not.
func (g *Guard) Check(path string) error {
	if path == "" {
		return fmt.Errorf("%w: empty path", ErrProtected)
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("%w: %q is not absolute", ErrProtected, path)
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".." {
			return fmt.Errorf("%w: %q contains ..", ErrProtected, path)
		}
	}
	if g.windows {
		if err := checkWindowsSpelling(path); err != nil {
			return err
		}
	}
	clean := filepath.Clean(path)
	vol := filepath.VolumeName(clean)
	rest := strings.Trim(clean[len(vol):], `/\`)
	if rest == "" {
		return fmt.Errorf("%w: %q is a volume root", ErrProtected, path)
	}
	// Refuse top-level directories outright (/usr, /Users, C:\Windows, ...).
	if !strings.ContainsAny(rest, `/\`) {
		return fmt.Errorf("%w: %q is a top-level directory", ErrProtected, path)
	}
	if g.protected[g.key(clean)] {
		return fmt.Errorf("%w: %q", ErrProtected, path)
	}
	return nil
}

// CheckIdentity refuses path if it is the same file-system object as a
// protected path (compared by device and file id), whatever its spelling.
func (g *Guard) CheckIdentity(f fsys.FS, path string, fi fsys.FileInfo) error {
	if fi.Ino == 0 {
		return nil
	}
	g.idOnce.Do(func() {
		g.ids = map[[2]uint64]string{}
		for _, p := range g.paths {
			if pfi, err := fsys.Identity(f, p); err == nil && pfi.Ino != 0 {
				g.ids[[2]uint64{pfi.Dev, pfi.Ino}] = p
			}
		}
	})
	if p, ok := g.ids[[2]uint64{fi.Dev, fi.Ino}]; ok {
		return fmt.Errorf("%w: %q is %s", ErrProtected, path, p)
	}
	return nil
}

var shortName = regexp.MustCompile(`~[0-9]+(\.|$)`)

// checkWindowsSpelling rejects path forms that can alias a protected path
// without matching it textually: device/extended prefixes, 8.3 short
// names, and components with trailing dots or spaces (which Windows
// strips).
func checkWindowsSpelling(path string) error {
	if strings.HasPrefix(path, `\\?\`) || strings.HasPrefix(path, `\\.\`) || strings.HasPrefix(path, `//?/`) {
		return fmt.Errorf("%w: %q uses a device path prefix", ErrProtected, path)
	}
	for _, part := range strings.FieldsFunc(path, func(r rune) bool { return r == '\\' || r == '/' }) {
		if strings.HasSuffix(part, ".") && part != "." && part != ".." || strings.HasSuffix(part, " ") {
			return fmt.Errorf("%w: %q has a component ending in a dot or space", ErrProtected, path)
		}
		if shortName.MatchString(part) {
			return fmt.Errorf("%w: %q looks like an 8.3 short name; use the full path", ErrProtected, path)
		}
	}
	return nil
}

// Verify re-stats path immediately before deletion and confirms it is
// still the object that was scanned: not a link, same kind, same identity,
// and not the root of a different mount.
func Verify(f fsys.FS, path string, expected *fsys.FileInfo) (fsys.FileInfo, error) {
	fi, err := fsys.Identity(f, path)
	if err != nil {
		return fi, err
	}
	if expected != nil {
		if expected.Link != fi.Link || expected.IsDir() != fi.IsDir() {
			return fi, fmt.Errorf("%w: %s changed type", ErrChanged, path)
		}
		if expected.Ino != 0 && fi.Ino != 0 && !fsys.SameFile(*expected, fi) {
			return fi, fmt.Errorf("%w: %s was replaced", ErrChanged, path)
		}
	}
	if fi.IsDir() && fi.Dev != 0 {
		if pfi, perr := f.Lstat(filepath.Dir(path)); perr == nil && pfi.Dev != 0 && pfi.Dev != fi.Dev {
			return fi, fmt.Errorf("%w: %s is a mount point", ErrProtected, path)
		}
	}
	return fi, nil
}

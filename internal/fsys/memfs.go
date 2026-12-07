package fsys

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Mem is a thread-safe in-memory FS for tests.
type Mem struct {
	mu      sync.Mutex
	nodes   map[string]*memNode
	nextIno uint64
	// Fail lets tests inject errors: if it returns non-nil for (op, path)
	// that error is returned. ops: readdir, lstat, remove, rename, mkdir,
	// create, chmod.
	Fail func(op, path string) error
}

type memNode struct {
	info     FileInfo
	data     []byte
	children map[string]bool
	target   string // symlink target (informational only)
}

// NewMem returns an empty file system containing only the root directory.
func NewMem() *Mem {
	m := &Mem{nodes: map[string]*memNode{}}
	root := string(filepath.Separator)
	m.nodes[root] = m.newNode(root, fs.ModeDir|0o755, 0, 1)
	return m
}

func (m *Mem) newNode(p string, mode fs.FileMode, size int64, dev uint64) *memNode {
	m.nextIno++
	n := &memNode{info: FileInfo{
		Name:    filepath.Base(p),
		Mode:    mode,
		Size:    size,
		Disk:    roundUp(size),
		ModTime: time.Unix(1_700_000_000, 0),
		Dev:     dev,
		Ino:     m.nextIno,
		Nlink:   1,
	}}
	if mode.IsDir() {
		n.children = map[string]bool{}
		n.info.Disk = 4096
	}
	return n
}

func roundUp(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return (n + 4095) / 4096 * 4096
}

func clean(p string) string { return filepath.Clean(p) }

func (m *Mem) fail(op, p string) error {
	if m.Fail != nil {
		return m.Fail(op, p)
	}
	return nil
}

func (m *Mem) parentDev(p string) uint64 {
	if n, ok := m.nodes[filepath.Dir(p)]; ok {
		return n.info.Dev
	}
	return 1
}

func (m *Mem) mkdirAllLocked(p string, perm fs.FileMode) error {
	p = clean(p)
	if n, ok := m.nodes[p]; ok {
		if !n.info.IsDir() {
			return &fs.PathError{Op: "mkdir", Path: p, Err: ErrNotDir}
		}
		return nil
	}
	parent := filepath.Dir(p)
	if parent != p {
		if err := m.mkdirAllLocked(parent, perm); err != nil {
			return err
		}
	}
	m.nodes[p] = m.newNode(p, fs.ModeDir|perm, 0, m.parentDev(p))
	if parent != p {
		m.nodes[parent].children[filepath.Base(p)] = true
	}
	return nil
}

// --- test helpers -------------------------------------------------------

// AddDir creates a directory (and parents).
func (m *Mem) AddDir(p string) *Mem {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.mkdirAllLocked(p, 0o755); err != nil {
		panic(err)
	}
	return m
}

// AddFile creates a file of the given apparent size (parents created).
func (m *Mem) AddFile(p string, size int64) *Mem {
	m.mu.Lock()
	defer m.mu.Unlock()
	p = clean(p)
	if err := m.mkdirAllLocked(filepath.Dir(p), 0o755); err != nil {
		panic(err)
	}
	m.nodes[p] = m.newNode(p, 0o644, size, m.parentDev(p))
	m.nodes[filepath.Dir(p)].children[filepath.Base(p)] = true
	return m
}

// AddSymlink creates a symlink entry at p.
func (m *Mem) AddSymlink(p, target string) *Mem {
	m.mu.Lock()
	defer m.mu.Unlock()
	p = clean(p)
	if err := m.mkdirAllLocked(filepath.Dir(p), 0o755); err != nil {
		panic(err)
	}
	n := m.newNode(p, fs.ModeSymlink|0o777, int64(len(target)), m.parentDev(p))
	n.info.Link = true
	n.target = target
	m.nodes[p] = n
	m.nodes[filepath.Dir(p)].children[filepath.Base(p)] = true
	return m
}

// AddHardlink makes newPath share the inode of existing (a file).
func (m *Mem) AddHardlink(existing, newPath string) *Mem {
	m.mu.Lock()
	defer m.mu.Unlock()
	src := m.nodes[clean(existing)]
	if src == nil {
		panic("no such file " + existing)
	}
	newPath = clean(newPath)
	if err := m.mkdirAllLocked(filepath.Dir(newPath), 0o755); err != nil {
		panic(err)
	}
	src.info.Nlink++
	cp := *src
	cp.info.Name = filepath.Base(newPath)
	m.nodes[newPath] = &cp
	// Keep link counts in sync across all names for this inode.
	for _, n := range m.nodes {
		if n.info.Ino == src.info.Ino {
			n.info.Nlink = src.info.Nlink
		}
	}
	m.nodes[filepath.Dir(newPath)].children[filepath.Base(newPath)] = true
	return m
}

// SetModTime sets the modification time of p.
func (m *Mem) SetModTime(p string, t time.Time) *Mem {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.nodes[clean(p)]
	if n == nil {
		panic("no such path " + p)
	}
	n.info.ModTime = t
	return m
}

// SetDev marks p (and everything later created beneath it) as living on
// device dev, simulating a mount point.
func (m *Mem) SetDev(p string, dev uint64) *Mem {
	m.mu.Lock()
	defer m.mu.Unlock()
	p = clean(p)
	for path, n := range m.nodes {
		if path == p || strings.HasPrefix(path, p+string(filepath.Separator)) {
			n.info.Dev = dev
		}
	}
	return m
}

// SetMode sets permission bits on p (type bits preserved).
func (m *Mem) SetMode(p string, perm fs.FileMode) *Mem {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.nodes[clean(p)]
	n.info.Mode = n.info.Mode&fs.ModeType | perm&fs.ModePerm | perm&fs.ModeSticky
	return m
}

// ReadFile returns the contents of a file created via CreateExclusive.
func (m *Mem) ReadFile(p string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.nodes[clean(p)]
	if !ok {
		return nil, false
	}
	return append([]byte(nil), n.data...), true
}

// Paths lists every path in the FS, sorted.
func (m *Mem) Paths() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.nodes))
	for p := range m.nodes {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// --- FS implementation --------------------------------------------------

func (m *Mem) ReadDir(p string) ([]DirEntry, error) {
	p = clean(p)
	if err := m.fail("readdir", p); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.nodes[p]
	if !ok {
		return nil, &fs.PathError{Op: "readdir", Path: p, Err: fs.ErrNotExist}
	}
	if !n.info.IsDir() {
		return nil, &fs.PathError{Op: "readdir", Path: p, Err: ErrNotDir}
	}
	out := make([]DirEntry, 0, len(n.children))
	for name := range n.children {
		c := m.nodes[filepath.Join(p, name)]
		out = append(out, DirEntry{Name: name, Type: c.info.Mode.Type()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *Mem) Lstat(p string) (FileInfo, error) {
	p = clean(p)
	if err := m.fail("lstat", p); err != nil {
		return FileInfo{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.nodes[p]
	if !ok {
		return FileInfo{}, &fs.PathError{Op: "lstat", Path: p, Err: fs.ErrNotExist}
	}
	return n.info, nil
}

func (m *Mem) writable(dir string) bool {
	n := m.nodes[dir]
	return n == nil || n.info.Mode.Perm()&0o200 != 0
}

func (m *Mem) Remove(p string) error {
	p = clean(p)
	if err := m.fail("remove", p); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.nodes[p]
	if !ok {
		return &fs.PathError{Op: "remove", Path: p, Err: fs.ErrNotExist}
	}
	if n.info.IsDir() && len(n.children) > 0 {
		return &fs.PathError{Op: "remove", Path: p, Err: fmt.Errorf("directory not empty")}
	}
	parent := filepath.Dir(p)
	if !m.writable(parent) {
		return &fs.PathError{Op: "remove", Path: p, Err: fs.ErrPermission}
	}
	delete(m.nodes, p)
	if pn, ok := m.nodes[parent]; ok {
		delete(pn.children, filepath.Base(p))
	}
	return nil
}

func (m *Mem) Rename(oldp, newp string) error {
	oldp, newp = clean(oldp), clean(newp)
	if err := m.fail("rename", oldp); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.nodes[oldp]
	if !ok {
		return &os.LinkError{Op: "rename", Old: oldp, New: newp, Err: fs.ErrNotExist}
	}
	np, ok := m.nodes[filepath.Dir(newp)]
	if !ok {
		return &os.LinkError{Op: "rename", Old: oldp, New: newp, Err: fs.ErrNotExist}
	}
	if np.info.Dev != n.info.Dev {
		return &os.LinkError{Op: "rename", Old: oldp, New: newp, Err: ErrCrossDevice}
	}
	if _, exists := m.nodes[newp]; exists {
		return &os.LinkError{Op: "rename", Old: oldp, New: newp, Err: fs.ErrExist}
	}
	moved := map[string]*memNode{}
	prefix := oldp + string(filepath.Separator)
	for path, node := range m.nodes {
		if path == oldp {
			moved[newp] = node
		} else if strings.HasPrefix(path, prefix) {
			moved[newp+string(filepath.Separator)+path[len(prefix):]] = node
		}
	}
	for path := range m.nodes {
		if path == oldp || strings.HasPrefix(path, prefix) {
			delete(m.nodes, path)
		}
	}
	for path, node := range moved {
		m.nodes[path] = node
	}
	n.info.Name = filepath.Base(newp)
	delete(m.nodes[filepath.Dir(oldp)].children, filepath.Base(oldp))
	np.children[filepath.Base(newp)] = true
	return nil
}

func (m *Mem) MkdirAll(p string, perm fs.FileMode) error {
	if err := m.fail("mkdir", clean(p)); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mkdirAllLocked(p, perm)
}

func (m *Mem) CreateExclusive(p string, data []byte, perm fs.FileMode) error {
	p = clean(p)
	if err := m.fail("create", p); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.nodes[p]; ok {
		return &fs.PathError{Op: "open", Path: p, Err: fs.ErrExist}
	}
	parent, ok := m.nodes[filepath.Dir(p)]
	if !ok {
		return &fs.PathError{Op: "open", Path: p, Err: fs.ErrNotExist}
	}
	n := m.newNode(p, perm, int64(len(data)), parent.info.Dev)
	n.data = append([]byte(nil), data...)
	m.nodes[p] = n
	parent.children[filepath.Base(p)] = true
	return nil
}

func (m *Mem) Chmod(p string, mode fs.FileMode) error {
	p = clean(p)
	if err := m.fail("chmod", p); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.nodes[p]
	if !ok {
		return &fs.PathError{Op: "chmod", Path: p, Err: fs.ErrNotExist}
	}
	n.info.Mode = n.info.Mode&fs.ModeType | mode&(fs.ModePerm|fs.ModeSticky)
	return nil
}

// RenameNoReplace implements FS (Mem.Rename already refuses to overwrite).
func (m *Mem) RenameNoReplace(oldp, newp string) error { return m.Rename(oldp, newp) }

// RemoveAll implements FS with the same semantics as the OS version: links
// are removed as entries, directories on another device are not entered
// (the removal fails), read-only directories inside the tree are made
// writable, and the root's parent must already be writable.
func (m *Mem) RemoveAll(p string) error {
	p = clean(p)
	if err := m.fail("removeall", p); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	root, ok := m.nodes[p]
	if !ok {
		return nil
	}
	parent := filepath.Dir(p)
	if !m.writable(parent) {
		return &fs.PathError{Op: "unlink", Path: p, Err: fs.ErrPermission}
	}
	var mountErr error
	var remove func(path string, n *memNode) bool // reports whether removed
	remove = func(path string, n *memNode) bool {
		if n.info.Dev != root.info.Dev {
			if mountErr == nil {
				mountErr = fmt.Errorf("%s: %w", path, ErrMountPoint)
			}
			return false
		}
		if n.info.IsDir() {
			names := make([]string, 0, len(n.children))
			for name := range n.children {
				names = append(names, name)
			}
			all := true
			for _, name := range names {
				cp := filepath.Join(path, name)
				if remove(cp, m.nodes[cp]) {
					delete(n.children, name)
				} else {
					all = false
				}
			}
			if !all {
				return false
			}
		}
		delete(m.nodes, path)
		return true
	}
	if remove(p, root) {
		delete(m.nodes[parent].children, filepath.Base(p))
	}
	return mountErr
}

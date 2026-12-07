package scan

import (
	"context"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// Node is a directory or (large) file in an explored tree. Sizes are
// aggregated over the whole subtree and update live while scanning.
type Node struct {
	Name    string
	Parent  *Node
	IsDir   bool
	ModTime time.Time
	Info    fsys.FileInfo // identity captured at scan time

	disk     atomic.Int64
	apparent atomic.Int64
	files    atomic.Int64

	mu       sync.Mutex
	children []*Node
	// Files smaller than the tree's threshold are summarized instead of
	// being stored individually to bound memory on huge trees.
	smallCount int64
	smallDisk  int64
	smallApp   int64
	err        error
	scanned    bool
}

// Path returns the absolute path of the node.
func (n *Node) Path() string {
	if n.Parent == nil {
		return n.Name
	}
	return filepath.Join(n.Parent.Path(), n.Name)
}

// Disk returns the aggregated on-disk size.
func (n *Node) Disk() int64 { return n.disk.Load() }

// Apparent returns the aggregated apparent size.
func (n *Node) Apparent() int64 { return n.apparent.Load() }

// Bytes returns Disk or Apparent.
func (n *Node) Bytes(apparent bool) int64 {
	if apparent {
		return n.Apparent()
	}
	return n.Disk()
}

// FileCount returns the number of files in the subtree.
func (n *Node) FileCount() int64 { return n.files.Load() }

// Children returns a snapshot of the node's children.
func (n *Node) Children() []*Node {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]*Node(nil), n.children...)
}

// Small returns the summarized small files directly in this directory.
func (n *Node) Small() (count, disk, apparent int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.smallCount, n.smallDisk, n.smallApp
}

// Err returns the error encountered reading this directory, if any.
func (n *Node) Err() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.err
}

// Scanned reports whether this directory's own entries have been read.
func (n *Node) Scanned() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.scanned
}

func (n *Node) addUp(disk, apparent, files int64) {
	for p := n; p != nil; p = p.Parent {
		p.disk.Add(disk)
		p.apparent.Add(apparent)
		p.files.Add(files)
	}
}

// Detach removes child from n and subtracts its sizes from all ancestors.
// It is used after a node has been deleted from disk.
func (n *Node) Detach(child *Node) {
	n.mu.Lock()
	idx := -1
	for i, c := range n.children {
		if c == child {
			idx = i
			break
		}
	}
	if idx >= 0 {
		n.children = append(n.children[:idx], n.children[idx+1:]...)
	}
	n.mu.Unlock()
	if idx >= 0 {
		n.addUp(-child.Disk(), -child.Apparent(), -child.FileCount())
	}
}

// SortedChildren returns children sorted by size descending (then name).
func (n *Node) SortedChildren(apparent bool) []*Node {
	cs := n.Children()
	sort.Slice(cs, func(i, j int) bool {
		a, b := cs[i].Bytes(apparent), cs[j].Bytes(apparent)
		if a != b {
			return a > b
		}
		return cs[i].Name < cs[j].Name
	})
	return cs
}

// Tree is an explorable, live-updating directory tree.
type Tree struct {
	Root           *Node
	SmallThreshold int64
	Progress       *Progress
	done           atomic.Bool
	elapsed        atomic.Int64
}

// NewTree prepares a tree for root. Call Scan to populate it.
func NewTree(root string, smallThreshold int64) *Tree {
	return &Tree{
		Root:           &Node{Name: filepath.Clean(root), IsDir: true},
		SmallThreshold: smallThreshold,
		Progress:       &Progress{},
	}
}

// Done reports whether Scan has finished.
func (t *Tree) Done() bool { return t.done.Load() }

// Elapsed returns how long the completed scan took.
func (t *Tree) Elapsed() time.Duration { return time.Duration(t.elapsed.Load()) }

// Scan walks the tree, populating nodes. It blocks until done or cancelled.
func (t *Tree) Scan(ctx context.Context, f fsys.FS, opts Options) {
	start := time.Now()
	defer func() {
		t.elapsed.Store(int64(time.Since(start)))
		t.done.Store(true)
	}()
	opts.Progress = t.Progress
	prog := t.Progress
	root := t.Root
	rfi, err := f.Lstat(root.Name)
	if err != nil {
		root.mu.Lock()
		root.err = err
		root.scanned = true
		root.mu.Unlock()
		prog.RecordError(root.Name, err)
		return
	}
	root.Info = rfi
	root.ModTime = rfi.ModTime
	if !rfi.IsDir() {
		root.IsDir = false
		root.addUp(rfi.Disk, rfi.Size, 1)
		return
	}
	root.addUp(rfi.Disk, 0, 0)
	devs := newDevFilter(opts, rfi.Dev)
	var seen inodeSet

	runQueue(ctx, Threads(opts.Threads), []*Node{root}, func(_ int, node *Node, push func(*Node)) {
		dir := node.Path()
		entries, err := f.ReadDir(dir)
		if err != nil {
			prog.RecordError(dir, err)
		}
		prog.Dirs.Add(1)
		var children []*Node
		var smallCount, smallDisk, smallApp int64
		var disk, apparent, files int64
		for _, e := range entries {
			p := filepath.Join(dir, e.Name)
			fi, lerr := f.Lstat(p)
			if lerr != nil {
				prog.RecordError(p, lerr)
				continue
			}
			if fi.IsDir() {
				if opts.Exclude.Has(p) || !devs.ok(fi.Dev) {
					continue
				}
				child := &Node{Name: e.Name, Parent: node, IsDir: true, ModTime: fi.ModTime, Info: fi}
				child.disk.Store(fi.Disk)
				disk += fi.Disk
				children = append(children, child)
				continue
			}
			files++
			if !seen.first(fi) {
				continue
			}
			disk += fi.Disk
			apparent += fi.Size
			if fi.Disk >= t.SmallThreshold || fi.Size >= t.SmallThreshold {
				c := &Node{Name: e.Name, Parent: node, ModTime: fi.ModTime, Info: fi}
				c.disk.Store(fi.Disk)
				c.apparent.Store(fi.Size)
				c.files.Store(1)
				children = append(children, c)
			} else {
				smallCount++
				smallDisk += fi.Disk
				smallApp += fi.Size
			}
		}
		node.mu.Lock()
		node.children = children
		node.smallCount, node.smallDisk, node.smallApp = smallCount, smallDisk, smallApp
		node.err = err
		node.scanned = true
		node.mu.Unlock()
		// Directory own sizes of children were pre-stored on the child; only
		// propagate them (and file totals) to this node and its ancestors.
		node.addUp(disk, apparent, files)
		prog.Files.Add(files)
		prog.Bytes.Add(disk)
		for _, c := range children {
			if c.IsDir {
				push(c)
			}
		}
	})
}

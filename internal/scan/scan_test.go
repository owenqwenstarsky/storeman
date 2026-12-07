package scan

import (
	"context"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

func sampleFS() *fsys.Mem {
	m := fsys.NewMem()
	m.AddFile("/root/a.txt", 100).
		AddFile("/root/sub/b.bin", 5000).
		AddFile("/root/sub/deep/c.bin", 10_000).
		AddSymlink("/root/link", "/elsewhere").
		AddFile("/elsewhere/huge", 1<<30)
	return m
}

func TestSizeCountsTreeAndSkipsLinks(t *testing.T) {
	m := sampleFS()
	u := Size(context.Background(), m, "/root", Options{Threads: 4})
	// dirs: root, sub, deep = 3*4096; files: 4096 + 8192 + 12288 ; symlink: 4096
	wantDisk := int64(3*4096 + 4096 + 8192 + 12288 + 4096)
	if u.Disk != wantDisk {
		t.Errorf("Disk = %d, want %d", u.Disk, wantDisk)
	}
	if u.Files != 4 || u.Dirs != 3 {
		t.Errorf("Files=%d Dirs=%d", u.Files, u.Dirs)
	}
	if u.Apparent != 100+5000+10_000+int64(len("/elsewhere")) {
		t.Errorf("Apparent = %d", u.Apparent)
	}
}

func TestSizeHardlinksCountedOnce(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/p/x", 8192).AddHardlink("/p/x", "/p/y")
	u := Size(context.Background(), m, "/p", Options{})
	if u.Disk != 4096+8192 {
		t.Errorf("Disk = %d, want one copy", u.Disk)
	}
	if u.Shared != 8192 {
		t.Errorf("Shared = %d, want 8192", u.Shared)
	}
}

func TestSizeOneFileSystemAndExcludes(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/r/keep", 4096).AddFile("/r/mnt/other", 1<<20).AddFile("/r/skip/x", 1<<20)
	m.SetDev("/r/mnt", 9)
	u := Size(context.Background(), m, "/r", Options{OneFileSystem: true, Exclude: NewExcludes("/r/skip")})
	if u.Files != 1 {
		t.Errorf("expected only /r/keep counted, got %d files", u.Files)
	}
}

func TestSizeRecordsErrors(t *testing.T) {
	m := sampleFS()
	m.Fail = func(op, p string) error {
		if op == "readdir" && p == "/root/sub" {
			return fsys.ErrNotDir
		}
		return nil
	}
	prog := &Progress{}
	u := Size(context.Background(), m, "/root", Options{Progress: prog})
	if u.Errors != 1 || prog.Errors.Load() != 1 || len(prog.ErrorSamples()) != 1 {
		t.Errorf("errors not recorded: usage=%d prog=%d", u.Errors, prog.Errors.Load())
	}
}

func TestSizeNewest(t *testing.T) {
	m := sampleFS()
	newest := time.Unix(1_800_000_000, 0)
	m.SetModTime("/root/sub/deep/c.bin", newest)
	u := Size(context.Background(), m, "/root", Options{})
	if !u.Newest.Equal(newest) {
		t.Errorf("Newest = %v", u.Newest)
	}
}

func TestWalkVisitsAndPrunes(t *testing.T) {
	m := fsys.NewMem()
	m.AddDir("/w/a/x").AddDir("/w/b/y").AddDir("/w/c").AddSymlink("/w/l", "/w/a")
	var mu sync.Mutex
	var visited []string
	Walk(context.Background(), m, []string{"/w"}, Options{Threads: 3}, func(dir string, entries []fsys.DirEntry) []string {
		mu.Lock()
		visited = append(visited, dir)
		mu.Unlock()
		var out []string
		for _, e := range entries {
			if e.Name != "b" { // prune b
				out = append(out, e.Name)
			}
		}
		return out
	})
	sort.Strings(visited)
	want := []string{"/w", "/w/a", "/w/a/x", "/w/c"}
	if len(visited) != len(want) {
		t.Fatalf("visited %v, want %v", visited, want)
	}
	for i := range want {
		if visited[i] != filepath.Clean(want[i]) {
			t.Fatalf("visited %v, want %v", visited, want)
		}
	}
}

func TestWalkCancel(t *testing.T) {
	m := fsys.NewMem()
	for i := 0; i < 50; i++ {
		m.AddDir(filepath.Join("/c", string(rune('a'+i%26)), string(rune('a'+i/26))))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n := 0
	Walk(ctx, m, []string{"/c"}, Options{}, func(string, []fsys.DirEntry) []string { n++; return nil })
	if n > 1 {
		t.Errorf("cancelled walk visited %d dirs", n)
	}
}

func TestTree(t *testing.T) {
	m := sampleFS()
	m.AddFile("/root/sub/tiny1", 10).AddFile("/root/sub/tiny2", 10)
	tr := NewTree("/root", 8000)
	tr.Scan(context.Background(), m, Options{Threads: 2})
	if !tr.Done() {
		t.Fatal("tree not done")
	}
	want := Size(context.Background(), m, "/root", Options{})
	if tr.Root.Disk() != want.Disk {
		t.Errorf("tree disk %d != size disk %d", tr.Root.Disk(), want.Disk)
	}
	var sub *Node
	for _, c := range tr.Root.SortedChildren(false) {
		if c.Name == "sub" {
			sub = c
		}
	}
	if sub == nil {
		t.Fatal("sub missing")
	}
	count, _, _ := sub.Small()
	// b.bin occupies 8192 bytes on disk (>= threshold) so it is stored as a
	// node; tiny1 and tiny2 are summarized.
	if count != 2 {
		t.Errorf("small count = %d, want 2", count)
	}
	before := tr.Root.Disk()
	subDisk := sub.Disk()
	tr.Root.Detach(sub)
	if tr.Root.Disk() != before-subDisk {
		t.Errorf("detach did not subtract: %d -> %d (sub %d)", before, tr.Root.Disk(), subDisk)
	}
}

package fsys

import (
	"errors"
	"io/fs"
	"reflect"
	"testing"
)

func TestMemBasics(t *testing.T) {
	m := NewMem()
	m.AddFile("/a/b/c.txt", 10).AddDir("/a/empty").AddSymlink("/a/link", "/a/b")

	fi, err := m.Lstat("/a/b/c.txt")
	if err != nil || fi.Size != 10 || fi.Disk != 4096 {
		t.Fatalf("lstat: %+v %v", fi, err)
	}
	link, _ := m.Lstat("/a/link")
	if !link.Link || link.IsDir() {
		t.Fatalf("symlink should be a non-dir link: %+v", link)
	}
	if err := m.Remove("/a/b"); err == nil {
		t.Fatal("removing non-empty dir should fail")
	}
	if err := m.Rename("/a/b", "/a/moved"); err != nil {
		t.Fatal(err)
	}
	if !Exists(m, "/a/moved/c.txt") || Exists(m, "/a/b/c.txt") {
		t.Fatal("rename did not move children")
	}
	if err := m.CreateExclusive("/a/x", []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.CreateExclusive("/a/x", nil, 0o600); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("expected ErrExist, got %v", err)
	}
}

func TestMemCrossDeviceRename(t *testing.T) {
	m := NewMem()
	m.AddDir("/vol").SetDev("/vol", 7).AddFile("/home/f", 1)
	err := m.Rename("/home/f", "/vol/f")
	if !IsCrossDevice(err) {
		t.Fatalf("expected cross-device error, got %v", err)
	}
}

func TestMemHardlink(t *testing.T) {
	m := NewMem()
	m.AddFile("/store/x", 100).AddHardlink("/store/x", "/proj/x")
	a, _ := m.Lstat("/store/x")
	b, _ := m.Lstat("/proj/x")
	if !SameFile(a, b) || a.Nlink != 2 || b.Nlink != 2 {
		t.Fatalf("hardlink identity broken: %+v %+v", a, b)
	}
}

func TestGlob(t *testing.T) {
	m := NewMem()
	m.AddFile("/s/AppA/Cache/x", 1).AddFile("/s/AppB/Cache/y", 1).AddDir("/s/AppC/Other").
		AddFile("/s/file", 1).AddSymlink("/s/AppL", "/elsewhere")
	got := Glob(m, "/s/*/Cache")
	want := []string{"/s/AppA/Cache", "/s/AppB/Cache"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Glob = %v, want %v", got, want)
	}
	if got := Glob(m, "/s/AppA/Cache"); len(got) != 1 {
		t.Fatalf("literal glob = %v", got)
	}
	if got := Glob(m, "/nope/*"); got != nil {
		t.Fatalf("missing glob = %v", got)
	}
}

func TestMemRemoveAll(t *testing.T) {
	m := NewMem()
	m.AddFile("/keep/target.txt", 1).
		AddFile("/p/a/b/c", 1).
		AddSymlink("/p/a/link", "/keep").
		AddFile("/p/ro/f", 1).SetMode("/p/ro", 0o500)
	if err := m.RemoveAll("/p/a"); err != nil {
		t.Fatal(err)
	}
	if Exists(m, "/p/a") || !Exists(m, "/keep/target.txt") {
		t.Fatalf("link must be removed as an entry, target kept: %v", m.Paths())
	}
	// Read-only directories inside the tree are removed.
	if err := m.RemoveAll("/p/ro"); err != nil || Exists(m, "/p/ro") {
		t.Fatalf("read-only subtree: %v %v", err, m.Paths())
	}
	// A different device inside the tree is never entered.
	m.AddFile("/q/mnt/data", 1).SetDev("/q/mnt", 9).AddFile("/q/other", 1)
	if err := m.RemoveAll("/q"); !errors.Is(err, ErrMountPoint) {
		t.Fatalf("want ErrMountPoint, got %v", err)
	}
	if !Exists(m, "/q/mnt/data") || Exists(m, "/q/other") {
		t.Fatalf("mount data must survive, siblings go: %v", m.Paths())
	}
	// The parent outside the tree is not made writable.
	m.AddFile("/locked/dir/f", 1).SetMode("/locked", 0o500)
	if err := m.RemoveAll("/locked/dir"); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("want permission error, got %v", err)
	}
	// Missing paths are not an error.
	if err := m.RemoveAll("/nope"); err != nil {
		t.Fatal(err)
	}
}

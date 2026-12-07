package trash

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

func TestMacTrashSameVolume(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/Users/me/code/a/node_modules/x", 10).AddFile("/Users/me/code/b/node_modules/y", 10)
	tr := Mac{FS: m, Home: "/Users/me", UID: 501}
	if err := tr.Trash("/Users/me/code/a/node_modules"); err != nil {
		t.Fatal(err)
	}
	if err := tr.Trash("/Users/me/code/b/node_modules"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/Users/me/.Trash/node_modules/x", "/Users/me/.Trash/node_modules 2/y"} {
		if !fsys.Exists(m, p) {
			t.Errorf("missing %s; have %v", p, m.Paths())
		}
	}
	if fsys.Exists(m, "/Users/me/code/a/node_modules") {
		t.Error("source still exists")
	}
}

func TestMacTrashFileNameCollision(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/Users/me/.Trash/a.dmg", 1).AddFile("/Users/me/Downloads/a.dmg", 1)
	tr := Mac{FS: m, Home: "/Users/me", UID: 501}
	if err := tr.Trash("/Users/me/Downloads/a.dmg"); err != nil {
		t.Fatal(err)
	}
	if !fsys.Exists(m, "/Users/me/.Trash/a 2.dmg") {
		t.Errorf("expected 'a 2.dmg'; have %v", m.Paths())
	}
}

func TestMacTrashOtherVolume(t *testing.T) {
	m := fsys.NewMem()
	m.AddDir("/Users/me").AddFile("/Volumes/Ext/proj/target/x", 1).SetDev("/Volumes/Ext", 3)
	tr := Mac{FS: m, Home: "/Users/me", UID: 501}
	if err := tr.Trash("/Volumes/Ext/proj/target"); err != nil {
		t.Fatal(err)
	}
	if !fsys.Exists(m, "/Volumes/Ext/.Trashes/501/target/x") {
		t.Errorf("not in volume trash: %v", m.Paths())
	}
}

func TestMacTrashUnavailable(t *testing.T) {
	m := fsys.NewMem()
	m.AddDir("/Users/me").AddFile("/Volumes/RO/x", 1).SetDev("/Volumes/RO", 4)
	m.Fail = func(op, p string) error {
		if op == "mkdir" && strings.HasPrefix(p, "/Volumes/RO") {
			return errors.New("read-only file system")
		}
		return nil
	}
	err := Mac{FS: m, Home: "/Users/me", UID: 501}.Trash("/Volumes/RO/x")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}

func TestXDGTrashHome(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/home/me/code/my app/node_modules/x", 1).AddFile("/home/me/code/b/node_modules/y", 1)
	now := time.Date(2026, 11, 27, 10, 30, 0, 0, time.UTC)
	tr := XDG{FS: m, Home: "/home/me", UID: 1000, Now: func() time.Time { return now }}
	if err := tr.Trash("/home/me/code/my app/node_modules"); err != nil {
		t.Fatal(err)
	}
	if err := tr.Trash("/home/me/code/b/node_modules"); err != nil {
		t.Fatal(err)
	}
	base := "/home/me/.local/share/Trash"
	if !fsys.Exists(m, base+"/files/node_modules/x") || !fsys.Exists(m, base+"/files/node_modules.2/y") {
		t.Fatalf("files missing: %v", m.Paths())
	}
	info, ok := m.ReadFile(base + "/info/node_modules.trashinfo")
	if !ok {
		t.Fatal("info file missing")
	}
	want := "[Trash Info]\nPath=/home/me/code/my%20app/node_modules\nDeletionDate=2026-11-27T10:30:00\n"
	if string(info) != want {
		t.Errorf("info = %q, want %q", info, want)
	}
}

func TestXDGTrashTopdir(t *testing.T) {
	m := fsys.NewMem()
	m.AddDir("/home/me").AddFile("/mnt/data/proj/target/x", 1).SetDev("/mnt/data", 8)
	tr := XDG{FS: m, Home: "/home/me", UID: 1000}
	if err := tr.Trash("/mnt/data/proj/target"); err != nil {
		t.Fatal(err)
	}
	if !fsys.Exists(m, "/mnt/data/.Trash-1000/files/target/x") {
		t.Fatalf("not in topdir trash: %v", m.Paths())
	}
	info, _ := m.ReadFile("/mnt/data/.Trash-1000/info/target.trashinfo")
	if !strings.Contains(string(info), "Path=proj/target\n") {
		t.Errorf("topdir info should hold relative path: %q", info)
	}
}

func TestXDGTrashSharedStickyTopdir(t *testing.T) {
	m := fsys.NewMem()
	m.AddDir("/home/me").AddDir("/mnt/d/.Trash").AddFile("/mnt/d/f", 1).SetDev("/mnt/d", 8)
	m.Chmod("/mnt/d/.Trash", 0o777|fs.ModeSticky)
	tr := XDG{FS: m, Home: "/home/me", UID: 1000}
	if err := tr.Trash("/mnt/d/f"); err != nil {
		t.Fatal(err)
	}
	if !fsys.Exists(m, "/mnt/d/.Trash/1000/files/f") {
		t.Fatalf("shared trash not used: %v", m.Paths())
	}
}

func TestEscapePath(t *testing.T) {
	if got := escapePath("/a b/c&d+e"); got != "/a%20b/c%26d%2Be" {
		t.Errorf("escapePath = %q", got)
	}
}

func TestMacTrashNeverOverwritesRacingName(t *testing.T) {
	m := fsys.NewMem()
	m.AddDir("/Users/me/.Trash").AddFile("/Users/me/code/x/node_modules/a", 1)
	raced := false
	m.Fail = func(op, p string) error {
		if op == "rename" && !raced {
			raced = true
			// Something else takes the chosen name just before the move.
			m.AddFile("/Users/me/.Trash/node_modules/other", 1)
		}
		return nil
	}
	if err := (Mac{FS: m, Home: "/Users/me", UID: 501}).Trash("/Users/me/code/x/node_modules"); err != nil {
		t.Fatal(err)
	}
	if !fsys.Exists(m, "/Users/me/.Trash/node_modules/other") || !fsys.Exists(m, "/Users/me/.Trash/node_modules 2/a") {
		t.Fatalf("racing entry overwritten or item misplaced: %v", m.Paths())
	}
}

func TestXDGTrashNeverOverwritesStrayFile(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/home/me/code/x/target/a", 1)
	base := "/home/me/.local/share/Trash"
	raced := false
	m.Fail = func(op, p string) error {
		if op == "rename" && !raced {
			raced = true
			m.AddFile(base+"/files/target/stray", 1)
		}
		return nil
	}
	if err := (XDG{FS: m, Home: "/home/me", UID: 1000}).Trash("/home/me/code/x/target"); err != nil {
		t.Fatal(err)
	}
	if !fsys.Exists(m, base+"/files/target/stray") || !fsys.Exists(m, base+"/files/target.2/a") {
		t.Fatalf("stray overwritten or item misplaced: %v", m.Paths())
	}
	if fsys.Exists(m, base+"/info/target.trashinfo") || !fsys.Exists(m, base+"/info/target.2.trashinfo") {
		t.Fatalf("trashinfo bookkeeping wrong: %v", m.Paths())
	}
}

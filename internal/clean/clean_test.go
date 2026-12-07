package clean

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/disk"
	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/safety"
	"github.com/owenqwenstarsky/storeman/internal/trash"
)

type memHistory struct {
	mu      sync.Mutex
	entries []HistoryEntry
}

func (h *memHistory) Append(e HistoryEntry) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = append(h.entries, e)
	return nil
}

type fakeRunner struct {
	installed map[string]bool
	fail      map[string]bool
	calls     []string
}

func (r *fakeRunner) LookPath(name string) (string, error) {
	if r.installed[name] {
		return "/usr/bin/" + name, nil
	}
	return "", errors.New("not found")
}

func (r *fakeRunner) Output(ctx context.Context, name string, args []string, t time.Duration) (string, error) {
	return r.Run(ctx, name, args, t)
}

func (r *fakeRunner) Run(_ context.Context, name string, args []string, _ time.Duration) (string, error) {
	c := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, c)
	if r.fail[c] {
		return "boom\n", errors.New("exit status 1")
	}
	return "ok\n", nil
}

func bigTree() *fsys.Mem {
	m := fsys.NewMem()
	for _, d := range []string{"a", "b", "c"} {
		for _, f := range []string{"1", "2", "3"} {
			m.AddFile("/home/me/p/node_modules/"+d+"/deep/"+f, 100)
		}
	}
	m.AddSymlink("/home/me/p/node_modules/.bin/tool", "/home/me/precious")
	m.AddFile("/home/me/precious", 1)
	return m
}

func TestRemoveAll(t *testing.T) {
	m := bigTree()
	if err := RemoveAll(m, "/home/me/p/node_modules"); err != nil {
		t.Fatal(err)
	}
	if fsys.Exists(m, "/home/me/p/node_modules") {
		t.Fatal("tree still exists")
	}
	if !fsys.Exists(m, "/home/me/precious") {
		t.Fatal("symlink target was deleted")
	}
	if !fsys.Exists(m, "/home/me/p") {
		t.Fatal("parent removed")
	}
}

func TestRemoveAllReadOnlyDirs(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/home/me/go/pkg/mod/x@v1/a.go", 10).AddFile("/home/me/go/pkg/mod/x@v1/sub/b.go", 10)
	m.SetMode("/home/me/go/pkg/mod/x@v1", 0o555).SetMode("/home/me/go/pkg/mod/x@v1/sub", 0o555)
	if err := RemoveAll(m, "/home/me/go/pkg/mod"); err != nil {
		t.Fatal(err)
	}
	if fsys.Exists(m, "/home/me/go/pkg/mod") {
		t.Fatal("read-only tree not removed")
	}
}

func TestRemoveAllStopsAtMountPoints(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/home/me/x/file", 1).AddFile("/home/me/x/mnt/data", 1).SetDev("/home/me/x/mnt", 9)
	err := RemoveAll(m, "/home/me/x")
	if err == nil {
		t.Fatal("expected error because mount point is non-empty")
	}
	if !fsys.Exists(m, "/home/me/x/mnt/data") {
		t.Fatal("data on another mount was deleted")
	}
}

func newExec(m *fsys.Mem, r Runner, h History) *Executor {
	return &Executor{
		FS:      m,
		Trash:   trash.XDG{FS: m, Home: "/home/me", UID: 1000},
		Guard:   safety.NewGuard("linux", "/home/me", nil),
		Runner:  r,
		History: h,
	}
}

func TestExecutorTrashAndPermanent(t *testing.T) {
	m := bigTree()
	m.AddFile("/home/me/q/target/x", 50)
	h := &memHistory{}
	e := newExec(m, nil, h)
	nm, _ := m.Lstat("/home/me/p/node_modules")
	sum := e.Run(context.Background(), []Item{
		{Path: "/home/me/p/node_modules", Expect: &nm, Estimate: 900},
		{Path: "/home/me/p/node_modules/a", Estimate: 300}, // nested: deduped
	}, ModeTrash, nil)
	if sum.Failed != 0 || len(sum.Results) != 1 || sum.Estimated != 900 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if !fsys.Exists(m, "/home/me/.local/share/Trash/files/node_modules/a/deep/1") {
		t.Fatalf("not trashed: %v", m.Paths())
	}
	sum = e.Run(context.Background(), []Item{{Path: "/home/me/q/target"}}, ModePermanent, nil)
	if sum.Failed != 0 || fsys.Exists(m, "/home/me/q/target") {
		t.Fatalf("permanent delete failed: %+v", sum)
	}
	if len(h.entries) != 2 || h.entries[0].Method != MethodTrash || h.entries[1].Method != MethodDelete {
		t.Fatalf("history wrong: %+v", h.entries)
	}
}

func TestExecutorRefusesProtectedAndChanged(t *testing.T) {
	m := bigTree()
	e := newExec(m, nil, nil)
	orig, _ := m.Lstat("/home/me/p/node_modules")
	// Swap the directory for a symlink to something precious.
	if err := RemoveAll(m, "/home/me/p/node_modules"); err != nil {
		t.Fatal(err)
	}
	m.AddSymlink("/home/me/p/node_modules", "/home/me")
	sum := e.Run(context.Background(), []Item{
		{Path: "/home/me", Label: "home"},
		{Path: "/home/me/p/node_modules", Expect: &orig},
	}, ModePermanent, nil)
	if sum.Failed != 2 {
		t.Fatalf("expected both refused: %+v", sum.Results)
	}
	if !errors.Is(sum.Results[0].Err, safety.ErrProtected) {
		t.Errorf("home not protected: %v", sum.Results[0].Err)
	}
	if !errors.Is(sum.Results[1].Err, safety.ErrChanged) {
		t.Errorf("swap not detected: %v", sum.Results[1].Err)
	}
	if !fsys.Exists(m, "/home/me/precious") {
		t.Fatal("precious data deleted")
	}
}

func TestExecutorDryRun(t *testing.T) {
	m := bigTree()
	h := &memHistory{}
	e := newExec(m, nil, h)
	e.DryRun = true
	sum := e.Run(context.Background(), []Item{{Path: "/home/me/p/node_modules"}}, ModePermanent, nil)
	if sum.Failed != 0 || !sum.Results[0].DryRun {
		t.Fatalf("dry run failed: %+v", sum)
	}
	if !fsys.Exists(m, "/home/me/p/node_modules") || len(h.entries) != 0 {
		t.Fatal("dry run modified state")
	}
}

func TestExecutorPermanentOnly(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/home/me/.local/share/Trash/files/old/x", 10)
	e := newExec(m, nil, nil)
	sum := e.Run(context.Background(), []Item{{Path: "/home/me/.local/share/Trash/files/old", PermanentOnly: true}}, ModeTrash, nil)
	if sum.Failed != 0 || sum.Results[0].Method != MethodDelete {
		t.Fatalf("PermanentOnly not honoured: %+v", sum.Results)
	}
}

func TestExecutorNative(t *testing.T) {
	m := fsys.NewMem()
	r := &fakeRunner{installed: map[string]bool{"brew": true, "docker": true}, fail: map[string]bool{"docker info": true}}
	h := &memHistory{}
	e := newExec(m, r, h)
	items := []Item{
		{Label: "Homebrew", Native: &Command{Name: "brew", Args: []string{"cleanup", "-s"}}},
		{Label: "Homebrew dup", Native: &Command{Name: "brew", Args: []string{"cleanup", "-s"}}},
		{Label: "Docker", Native: &Command{Name: "docker", Args: []string{"system", "prune", "-f"}, Check: []string{"docker", "info"}, CheckHint: "start Docker"}},
		{Label: "pnpm", Native: &Command{Name: "pnpm", Args: []string{"store", "prune"}}},
	}
	sum := e.Run(context.Background(), items, ModeTrash, nil)
	if len(sum.Results) != 3 {
		t.Fatalf("duplicate command not deduped: %d results", len(sum.Results))
	}
	if !sum.Results[0].OK() {
		t.Errorf("brew failed: %v", sum.Results[0].Err)
	}
	if err := sum.Results[1].Err; err == nil || !strings.Contains(err.Error(), "start Docker") {
		t.Errorf("docker precondition: %v", err)
	}
	if !errors.Is(sum.Results[2].Err, ErrNotInstalled) {
		t.Errorf("pnpm should be not installed: %v", sum.Results[2].Err)
	}
	want := []string{"brew cleanup -s", "docker info"}
	if strings.Join(r.calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls = %v", r.calls)
	}
	if h.entries[0].Command != "brew cleanup -s" {
		t.Errorf("history command = %q", h.entries[0].Command)
	}
}

func TestExecutorMeasuresFreeSpace(t *testing.T) {
	m := bigTree()
	e := newExec(m, nil, nil)
	free := int64(1000)
	e.StatDisk = func(string) (disk.Stats, error) {
		return disk.Stats{ID: "v", Free: free}, nil
	}
	sum := e.Run(context.Background(), []Item{{Path: "/home/me/p/node_modules"}}, ModePermanent,
		func(done, total int, r Result) { free += 5000 })
	if !sum.MeasuredOK || sum.Measured != 5000 {
		t.Fatalf("measured = %d ok=%v", sum.Measured, sum.MeasuredOK)
	}
}

func TestDedupe(t *testing.T) {
	got := Dedupe([]Item{{Path: "/a/b/c"}, {Path: "/a/b"}, {Path: "/a/bc"}, {Path: "/a/b"}})
	if len(got) != 2 || got[0].Path != "/a/b" || got[1].Path != "/a/bc" {
		t.Fatalf("Dedupe = %+v", got)
	}
}

func TestCommandString(t *testing.T) {
	c := Command{Name: "powershell", Args: []string{"-Command", "Clear-RecycleBin -Force"}}
	if got := c.String(); got != "powershell -Command 'Clear-RecycleBin -Force'" {
		t.Errorf("String = %q", got)
	}
}

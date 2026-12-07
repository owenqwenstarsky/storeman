package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/owenqwenstarsky/storeman/internal/app"
	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/config"
	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/safety"
	"github.com/owenqwenstarsky/storeman/internal/trash"
)

const home = "/Users/me"

type memHistory struct {
	mu sync.Mutex
	e  []clean.HistoryEntry
}

func (h *memHistory) Append(e clean.HistoryEntry) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.e = append(h.e, e)
	return nil
}

type fakeRunner struct {
	mu        sync.Mutex
	installed map[string]bool
	calls     []string
}

func (r *fakeRunner) LookPath(n string) (string, error) {
	if r.installed[n] {
		return "/bin/" + n, nil
	}
	return "", errors.New("missing")
}

func (r *fakeRunner) Output(ctx context.Context, name string, args []string, t time.Duration) (string, error) {
	return r.Run(ctx, name, args, t)
}

func (r *fakeRunner) Run(_ context.Context, name string, args []string, _ time.Duration) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, strings.Join(append([]string{name}, args...), " "))
	return "", errors.New("no output")
}

func testApp(t *testing.T, m *fsys.Mem, r *fakeRunner) (*app.App, *memHistory) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	cfg := config.Default()
	cfg.Hunt.Roots = []string{home}
	cfg.General.Threads = 4
	h := &memHistory{}
	if r == nil {
		r = &fakeRunner{}
	}
	return &app.App{
		Cfg:     cfg,
		FS:      m,
		GOOS:    "darwin",
		Home:    home,
		Guard:   safety.NewGuard("darwin", home, nil),
		Trash:   trash.Mac{FS: m, Home: home, UID: 501},
		Runner:  r,
		History: h,
		Threads: 4,
	}, h
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "space":
		return tea.KeyPressMsg{Code: ' ', Text: " "}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

// drive sends msg and then executes returned commands until none remain,
// feeding each resulting message back into the screen.
func drive(t *testing.T, s screen, msg tea.Msg) screen {
	t.Helper()
	var cmd tea.Cmd
	s, cmd = s.Update(msg)
	for i := 0; cmd != nil && i < 1000; i++ {
		m := cmd()
		if m == nil {
			break
		}
		s, cmd = s.Update(m)
	}
	return s
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for condition")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

var old = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

func projectsFS() *fsys.Mem {
	m := fsys.NewMem()
	m.AddFile(home+"/code/web/package.json", 10).
		AddFile(home+"/code/web/node_modules/react/index.js", 5<<20).
		AddFile(home+"/code/api/Cargo.toml", 10).
		AddFile(home+"/code/api/target/debug/app", 3<<20).
		AddFile(home+"/code/py/requirements.txt", 1).
		AddFile(home+"/code/py/.venv/pyvenv.cfg", 1).
		AddFile(home+"/code/py/.venv/bin/python", 1).
		AddFile(home+"/code/py/.venv/lib/big.so", 2<<20)
	for _, p := range []string{"/code/web/package.json", "/code/api/Cargo.toml", "/code/py/requirements.txt"} {
		m.SetModTime(home+p, old)
	}
	return m
}

func TestHuntScreenSelectAndTrash(t *testing.T) {
	m := projectsFS()
	a, hist := testApp(t, m, nil)
	hs, err := newHuntScreen(a, app.HuntRequest{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var s screen = hs
	s.Init()
	waitFor(t, hs.h.Done)
	s = drive(t, s, tickMsg(time.Now()))
	view := s.View(120, 40)
	for _, want := range []string{"3 projects", "~/code/web", "~/code/api", "~/code/py"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}
	// Sorted by size: web (5MiB) first. Select it and delete to trash.
	if hs.projects[0].Root != home+"/code/web" {
		t.Fatalf("unexpected order: %s", hs.projects[0].Root)
	}
	s = drive(t, s, key("space"))
	if !hs.selected[home+"/code/web/node_modules"] {
		t.Fatal("space did not select the project's artifacts")
	}
	s = drive(t, s, key("d"))
	if !hs.Capturing() || !strings.Contains(s.View(120, 40), "move to Trash") {
		t.Fatalf("confirm dialog not shown:\n%s", s.View(120, 40))
	}
	s = drive(t, s, key("t"))
	if hs.del.phase != delSummary {
		t.Fatalf("expected summary phase, got %v", hs.del.phase)
	}
	if !fsys.Exists(m, home+"/.Trash/node_modules/react/index.js") || fsys.Exists(m, home+"/code/web/node_modules") {
		t.Fatal("node_modules was not moved to the trash")
	}
	if !strings.Contains(s.View(120, 40), "Cleaned 1 item") {
		t.Fatalf("summary missing:\n%s", s.View(120, 40))
	}
	s = drive(t, s, key("enter"))
	if hs.Capturing() {
		t.Fatal("summary not dismissed")
	}
	for _, p := range hs.projects {
		if p.Root == home+"/code/web" {
			t.Fatal("deleted project still listed")
		}
	}
	if len(hist.e) != 1 || hist.e[0].Method != clean.MethodTrash {
		t.Fatalf("history = %+v", hist.e)
	}
}

func TestHuntScreenCautionNeedsDoublePermanent(t *testing.T) {
	m := projectsFS()
	a, _ := testApp(t, m, nil)
	hs, _ := newHuntScreen(a, app.HuntRequest{Only: []string{"python"}}, nil, nil)
	var s screen = hs
	s.Init()
	waitFor(t, hs.h.Done)
	s = drive(t, s, tickMsg(time.Now()))
	if len(hs.projects) != 1 {
		t.Fatalf("expected only the python project, got %d", len(hs.projects))
	}
	s = drive(t, s, key("space"))
	s = drive(t, s, key("d"))
	s = drive(t, s, key("p"))
	if hs.del.phase != delConfirm || !hs.del.armed {
		t.Fatal("first p on caution items must only arm")
	}
	if !fsys.Exists(m, home+"/code/py/.venv") {
		t.Fatal("deleted before second confirmation")
	}
	s = drive(t, s, key("p"))
	if fsys.Exists(m, home+"/code/py/.venv") {
		t.Fatal(".venv not permanently deleted")
	}
	if fsys.Exists(m, home+"/.Trash/.venv") {
		t.Fatal("permanent delete went to trash")
	}
}

func TestHuntScreenEscCancelsAndFilter(t *testing.T) {
	m := projectsFS()
	a, _ := testApp(t, m, nil)
	hs, _ := newHuntScreen(a, app.HuntRequest{}, nil, nil)
	var s screen = hs
	s.Init()
	waitFor(t, hs.h.Done)
	s = drive(t, s, tickMsg(time.Now()))
	s = drive(t, s, key("space"))
	s = drive(t, s, key("d"))
	s = drive(t, s, key("esc"))
	if hs.Capturing() || !fsys.Exists(m, home+"/code/web/node_modules") {
		t.Fatal("esc should cancel without deleting")
	}
	s = drive(t, s, key("/"))
	for _, c := range "rust" {
		s = drive(t, s, key(string(c)))
	}
	if len(hs.projects) != 1 || hs.projects[0].Root != home+"/code/api" {
		t.Fatalf("filter failed: %d projects", len(hs.projects))
	}
	s = drive(t, s, key("enter"))
	if hs.Capturing() {
		t.Fatal("enter should leave filter mode")
	}
	// Idle threshold: everything is old, so raising to a year keeps all.
	hs.filter.OlderThan = 0
	s = drive(t, s, key("+"))
	if hs.filter.OlderThan != 24*time.Hour {
		t.Fatalf("+ stepped to %v", hs.filter.OlderThan)
	}
	_ = s
}

func sweepFS() *fsys.Mem {
	m := fsys.NewMem()
	m.AddFile(home+"/.npm/_cacache/content/x", 1<<20).
		AddFile(home+"/Library/Developer/Xcode/DerivedData/App-1/x", 2<<20).
		AddFile(home+"/Library/Developer/Xcode/DerivedData/App-2/x", 2<<20).
		AddFile(home+"/Library/Developer/Xcode/Archives/2025-01-01/a.xcarchive", 1<<20).
		AddFile(home+"/.ollama/models/blobs/b", 1<<20)
	return m
}

func TestSweepScreenSelectSafeAndClean(t *testing.T) {
	m := sweepFS()
	r := &fakeRunner{installed: map[string]bool{"npm": true}}
	a, _ := testApp(t, m, r)
	ss := newSweepScreen(a)
	var s screen = ss
	s.Init()
	waitFor(t, ss.sw.Done)
	s = drive(t, s, tickMsg(time.Now()))
	view := s.View(120, 50)
	for _, want := range []string{"npm cache", "Xcode DerivedData", "Xcode Archives", "Ollama models", "cmd"} {
		if !strings.Contains(view, want) {
			t.Fatalf("sweep view missing %q:\n%s", want, view)
		}
	}
	s = drive(t, s, key("S"))
	n, _ := ss.selectionTotal()
	if n != 3 { // npm + 2 DerivedData entries; Archives (caution) and Ollama (info) excluded
		t.Fatalf("select-all-safe picked %d entries", n)
	}
	s = drive(t, s, key("d"))
	if !strings.Contains(s.View(120, 50), "npm cache clean --force") {
		t.Fatalf("confirm should list the command:\n%s", s.View(120, 50))
	}
	s = drive(t, s, key("p"))
	if ss.del.phase != delSummary {
		t.Fatalf("expected summary, got phase %v", ss.del.phase)
	}
	if fsys.Exists(m, home+"/Library/Developer/Xcode/DerivedData/App-1") {
		t.Fatal("DerivedData child not deleted")
	}
	if !fsys.Exists(m, home+"/Library/Developer/Xcode/Archives/2025-01-01") {
		t.Fatal("caution item deleted without being selected")
	}
	r.mu.Lock()
	calls := strings.Join(r.calls, "|")
	r.mu.Unlock()
	if !strings.Contains(calls, "npm cache clean --force") {
		t.Fatalf("npm command not run: %v", calls)
	}
}

func TestSweepScreenInfoNotSelectable(t *testing.T) {
	m := sweepFS()
	a, _ := testApp(t, m, nil)
	ss := newSweepScreen(a)
	var s screen = ss
	s.Init()
	waitFor(t, ss.sw.Done)
	s = drive(t, s, tickMsg(time.Now()))
	for i, r := range ss.rows {
		if r.kind == rowGroup && ss.groups[r.g].Loc.ID == "ollama-models" {
			ss.list.cursor = i
		}
	}
	s = drive(t, s, key("space"))
	if n, _ := ss.selectionTotal(); n != 0 {
		t.Fatal("info item was selected")
	}
	if !strings.Contains(s.View(120, 50), "ollama rm") {
		t.Fatalf("hint not shown:\n%s", s.View(120, 50))
	}
}

func TestExploreScreenNavigateAndDelete(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile(home+"/big/movie.mov", 50<<20).AddFile(home+"/big/keep.txt", 10).AddFile(home+"/small/x", 2<<20)
	a, _ := testApp(t, m, nil)
	es := newExploreScreen(a, home)
	var s screen = es
	s.Init()
	waitFor(t, es.tree.Done)
	s = drive(t, s, tickMsg(time.Now()))
	if es.children[0].Name != "big" {
		t.Fatalf("expected big first, got %s", es.children[0].Name)
	}
	s = drive(t, s, key("enter"))
	if es.cur.Name != "big" || es.children[0].Name != "movie.mov" {
		t.Fatalf("navigation failed: in %s", es.cur.Name)
	}
	before := es.tree.Root.Disk()
	s = drive(t, s, key("d"))
	s = drive(t, s, key("p"))
	if es.del.phase == delConfirm {
		// explorer items are caution: confirm again
		s = drive(t, s, key("p"))
	}
	if fsys.Exists(m, home+"/big/movie.mov") {
		t.Fatal("file not deleted")
	}
	if es.tree.Root.Disk() >= before {
		t.Fatal("tree sizes not updated after delete")
	}
	s = drive(t, s, key("enter")) // dismiss summary
	s = drive(t, s, key("backspace"))
	if es.cur != es.tree.Root {
		t.Fatal("backspace did not go up")
	}
	_ = s
}

func TestExploreRefusesProtected(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile(home+"/Library/x", 10).AddFile(home+"/Documents/y", 10)
	a, _ := testApp(t, m, nil)
	es := newExploreScreen(a, home)
	var s screen = es
	s.Init()
	waitFor(t, es.tree.Done)
	s = drive(t, s, tickMsg(time.Now()))
	s = drive(t, s, key("d"))
	if es.del.active() || !strings.Contains(es.status, "Refusing") {
		t.Fatalf("protected folder should be refused; status=%q", es.status)
	}
	_ = s
}

func TestRootNavigation(t *testing.T) {
	m := fsys.NewMem()
	m.AddDir(home)
	a, _ := testApp(t, m, nil)
	r := &root{a: a, stack: []screen{newHomeScreen(a)}}
	r.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	_, cmd := r.Update(key("e"))
	if cmd == nil {
		t.Fatal("e should push explore")
	}
	r.Update(cmd())
	if len(r.stack) != 2 {
		t.Fatalf("stack = %d", len(r.stack))
	}
	if v := r.View(); !v.AltScreen || !strings.Contains(v.Content, "Explore") {
		t.Fatal("explore view not rendered in alt screen")
	}
	r.Update(key("esc"))
	if len(r.stack) != 1 {
		t.Fatal("esc did not pop")
	}
	_, cmd = r.Update(key("q"))
	if cmd == nil {
		t.Fatal("q on home should quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q did not produce QuitMsg")
	}
}

func TestStepThreshold(t *testing.T) {
	day := 24 * time.Hour
	cases := []struct {
		cur  time.Duration
		dir  int
		want time.Duration
	}{
		{14 * day, 1, 30 * day},
		{14 * day, -1, 7 * day},
		{21 * day, 1, 30 * day},
		{21 * day, -1, 14 * day},
		{0, -1, 0},
		{365 * day, 1, 365 * day},
	}
	for _, c := range cases {
		if got := stepThreshold(c.cur, c.dir); got != c.want {
			t.Errorf("stepThreshold(%v,%d) = %v, want %v", c.cur, c.dir, got, c.want)
		}
	}
}

func TestListStateSkip(t *testing.T) {
	headers := map[int]bool{0: true, 3: true}
	skip := func(i int) bool { return headers[i] }
	l := listState{cursor: 1}
	l.navKey("down", 6, 10, skip)
	l.navKey("down", 6, 10, skip)
	if l.cursor != 4 {
		t.Fatalf("cursor = %d, want 4 (skipping header 3)", l.cursor)
	}
	l.navKey("home", 6, 10, skip)
	if l.cursor != 1 {
		t.Fatalf("home cursor = %d, want 1", l.cursor)
	}
	l.navKey("end", 6, 3, skip)
	if l.cursor != 5 || l.offset != 3 {
		t.Fatalf("end: cursor=%d offset=%d", l.cursor, l.offset)
	}
}

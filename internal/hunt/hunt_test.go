package hunt

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/scan"
)

var (
	old    = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	recent = time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	now    = time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
)

func fixture() *fsys.Mem {
	m := fsys.NewMem()
	// Stale JS monorepo with nested package node_modules + .next.
	m.AddFile("/home/me/code/mono/.git/HEAD", 10).
		AddFile("/home/me/code/mono/package.json", 10).
		AddFile("/home/me/code/mono/node_modules/react/index.js", 50_000).
		AddFile("/home/me/code/mono/node_modules/react/node_modules/x/i.js", 1000).
		AddFile("/home/me/code/mono/packages/web/package.json", 10).
		AddFile("/home/me/code/mono/packages/web/node_modules/a/b.js", 20_000).
		AddFile("/home/me/code/mono/packages/web/.next/cache/c", 30_000)
	for _, p := range []string{"/home/me/code/mono/.git/HEAD", "/home/me/code/mono/package.json",
		"/home/me/code/mono/packages/web/package.json", "/home/me/code/mono/node_modules/react/index.js"} {
		m.SetModTime(p, old)
	}
	// Fresh Rust project; target has a recent file but that must not count.
	m.AddFile("/home/me/code/rusty/Cargo.toml", 10).
		AddFile("/home/me/code/rusty/src/main.rs", 10).
		AddFile("/home/me/code/rusty/target/debug/bin", 100_000)
	m.SetModTime("/home/me/code/rusty/Cargo.toml", old).SetModTime("/home/me/code/rusty/src/main.rs", recent).
		SetModTime("/home/me/code/rusty/target/debug/bin", now)
	m.SetModTime("/home/me/code/mono/packages/web/.next/cache/c", now).
		SetModTime("/home/me/code/mono/packages/web/node_modules/a/b.js", now)
	// Python venv (any name, detected by pyvenv.cfg) and caches.
	m.AddFile("/home/me/code/py/requirements.txt", 1).
		AddFile("/home/me/code/py/env3/pyvenv.cfg", 1).
		AddFile("/home/me/code/py/env3/lib/site.py", 9000).
		AddFile("/home/me/code/py/env3/bin/python", 10).
		AddFile("/home/me/code/py/pkg/__pycache__/m.pyc", 500)
	m.SetModTime("/home/me/code/py/requirements.txt", old)
	// A "target" dir without Cargo.toml / pom.xml must not match.
	m.AddFile("/home/me/code/notes/target/keep.txt", 10)
	// A node_modules without package.json must not match.
	m.AddFile("/home/me/random/node_modules/x", 10)
	// Excluded area.
	m.AddFile("/home/me/Library/proj/package.json", 1).AddFile("/home/me/Library/proj/node_modules/x", 1)
	// Home is a dotfiles repo: must not become the project root.
	m.AddFile("/home/me/.git/HEAD", 1)
	return m
}

func run(t *testing.T, m *fsys.Mem) *Hunter {
	t.Helper()
	h := New(m, Options{
		Roots:   []string{"/home/me"},
		Rules:   Select(DefaultRules(), nil, nil, nil),
		Exclude: scan.NewExcludes("/home/me/Library"),
		Home:    "/home/me",
		Threads: 4,
	})
	h.Run(context.Background())
	if !h.Done() {
		t.Fatal("not done")
	}
	return h
}

func byRoot(ps []Project) map[string]Project {
	out := map[string]Project{}
	for _, p := range ps {
		out[p.Root] = p
	}
	return out
}

func artifactPaths(p Project) []string {
	var out []string
	for _, a := range p.Artifacts {
		out = append(out, a.Path)
	}
	sort.Strings(out)
	return out
}

func TestHuntDiscovery(t *testing.T) {
	h := run(t, fixture())
	ps := byRoot(h.Snapshot())
	if len(ps) != 3 {
		t.Fatalf("want 3 projects, got %d: %v", len(ps), keys(ps))
	}
	mono := ps["/home/me/code/mono"]
	want := []string{
		"/home/me/code/mono/node_modules",
		"/home/me/code/mono/packages/web/.next",
		"/home/me/code/mono/packages/web/node_modules",
	}
	if got := artifactPaths(mono); !equal(got, want) {
		t.Errorf("mono artifacts = %v, want %v", got, want)
	}
	py := ps["/home/me/code/py"]
	if got := artifactPaths(py); !equal(got, []string{"/home/me/code/py/env3", "/home/me/code/py/pkg/__pycache__"}) {
		t.Errorf("py artifacts = %v", got)
	}
	if _, ok := ps["/home/me/code/notes"]; ok {
		t.Error("target without marker matched")
	}
	for _, p := range ps {
		if !p.Sized() || !p.ActivityDone {
			t.Errorf("%s not finished: sized=%v activity=%v", p.Root, p.Sized(), p.ActivityDone)
		}
	}
	// Nested node_modules must not be separately reported.
	if mono.Bytes(false) <= 0 {
		t.Error("mono size is zero")
	}
}

func TestHuntActivityIgnoresArtifacts(t *testing.T) {
	h := run(t, fixture())
	ps := byRoot(h.Snapshot())
	if got := ps["/home/me/code/rusty"].LastActivity; !got.Equal(recent) {
		t.Errorf("rusty activity = %v, want %v", got, recent)
	}
	// mono's artifacts were modified "now", but its own newest file is old.
	if got := ps["/home/me/code/mono"].LastActivity; !got.Equal(old) {
		t.Errorf("mono activity = %v, want %v", got, old)
	}
}

func TestFilter(t *testing.T) {
	h := run(t, fixture())
	all := h.Snapshot()
	f := Filter{OlderThan: 14 * 24 * time.Hour}
	got := byRoot(f.Apply(all, now))
	if _, ok := got["/home/me/code/rusty"]; ok {
		t.Error("recently active project should be filtered out")
	}
	if _, ok := got["/home/me/code/mono"]; !ok {
		t.Error("stale project missing")
	}
	big := Filter{MinSize: 60_000}.Apply(all, now)
	for _, p := range big {
		if p.Bytes(false) < 60_000 {
			t.Errorf("%s below min size", p.Root)
		}
	}
	txt := Filter{Text: "python"}.Apply(all, now)
	if len(txt) != 1 || txt[0].Root != "/home/me/code/py" {
		t.Errorf("text filter by ecosystem failed: %v", txt)
	}
	sorted := Filter{Sort: SortSize}.Apply(all, now)
	for i := 1; i < len(sorted); i++ {
		if sorted[i-1].Bytes(false) < sorted[i].Bytes(false) {
			t.Error("not sorted by size")
		}
	}
}

func TestMarkRemoved(t *testing.T) {
	h := run(t, fixture())
	h.MarkRemoved("/home/me/code/rusty/target")
	if _, ok := byRoot(h.Snapshot())["/home/me/code/rusty"]; ok {
		t.Error("project with all artifacts removed should disappear")
	}
}

func TestSelect(t *testing.T) {
	rules := DefaultRules()
	def := Select(rules, nil, nil, nil)
	for _, r := range def {
		if r.ID == "dist" {
			t.Error("dist should be disabled by default")
		}
	}
	withDist := Select(rules, []string{"dist"}, nil, nil)
	found := false
	for _, r := range withDist {
		found = found || r.ID == "dist"
	}
	if !found {
		t.Error("enable dist failed")
	}
	only := Select(rules, nil, []string{"python-cache"}, []string{"python"})
	if len(only) != 1 || only[0].ID != "python-venv" {
		t.Errorf("only/disable = %v", only)
	}
	for _, r := range rules {
		if err := r.Validate(); err != nil {
			t.Error(err)
		}
	}
	if err := (Rule{ID: "x"}).Validate(); err == nil {
		t.Error("rule without names/markers should be invalid")
	}
}

func keys(m map[string]Project) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestHuntNeverMatchesProjectAsArtifact(t *testing.T) {
	m := fsys.NewMem()
	// In-source CMake build: the project root itself has CMakeCache.txt.
	m.AddFile("/home/me/code/cpp/CMakeLists.txt", 1).
		AddFile("/home/me/code/cpp/CMakeCache.txt", 1).
		AddFile("/home/me/code/cpp/CMakeFiles/x", 1).
		AddFile("/home/me/code/cpp/src/main.cpp", 1)
	// A repo whose root holds pyvenv.cfg (venv created in place).
	m.AddFile("/home/me/code/inplace/.git/HEAD", 1).
		AddFile("/home/me/code/inplace/pyvenv.cfg", 1).
		AddFile("/home/me/code/inplace/bin/python", 1).
		AddFile("/home/me/code/inplace/lib/x.py", 1).
		AddFile("/home/me/code/inplace/main.py", 1)
	// pyvenv.cfg alone (no bin/lib) is not a venv.
	m.AddFile("/home/me/code/odd/stuff/pyvenv.cfg", 1)
	// A real out-of-source build dir is still found.
	m.AddFile("/home/me/code/cpp2/CMakeLists.txt", 1).
		AddFile("/home/me/code/cpp2/build/CMakeCache.txt", 1).
		AddFile("/home/me/code/cpp2/build/CMakeFiles/y", 100)
	h := run(t, m)
	var got []string
	for _, p := range h.Snapshot() {
		got = append(got, artifactPaths(p)...)
	}
	sort.Strings(got)
	if !equal(got, []string{"/home/me/code/cpp2/build"}) {
		t.Errorf("artifacts = %v, want only cpp2/build", got)
	}
}

func TestHuntIgnoresHomeChildren(t *testing.T) {
	m := fsys.NewMem()
	// A stray package.json / build.gradle in home must not turn global
	// tool folders into artifacts.
	m.AddFile("/home/me/package.json", 1).
		AddFile("/home/me/build.gradle", 1).
		AddFile("/home/me/.expo/state.json", 1).
		AddFile("/home/me/.gradle/gradle.properties", 1).
		AddFile("/home/me/node_modules/x/i.js", 1)
	// Projects below home are still found.
	m.AddFile("/home/me/code/app/package.json", 1).
		AddFile("/home/me/code/app/node_modules/y/i.js", 1)
	h := run(t, m)
	var got []string
	for _, p := range h.Snapshot() {
		got = append(got, artifactPaths(p)...)
	}
	if !equal(got, []string{"/home/me/code/app/node_modules"}) {
		t.Errorf("artifacts = %v", got)
	}
}

func TestFilterStrict(t *testing.T) {
	ps := []Project{
		{Root: "/known", ActivityDone: true, LastActivity: old},
		{Root: "/approx", ActivityDone: true, ActivityApprox: true, LastActivity: old},
		{Root: "/pending", LastActivity: old},
		{Root: "/undated", ActivityDone: true},
	}
	roots := func(ps []Project) []string {
		var out []string
		for _, p := range ps {
			out = append(out, p.Root)
		}
		sort.Strings(out)
		return out
	}
	loose := Filter{OlderThan: 14 * 24 * time.Hour, Sort: SortPath}
	if got := roots(loose.Apply(ps, now)); len(got) != 4 {
		t.Errorf("loose = %v", got)
	}
	strict := loose
	strict.Strict = true
	if got := roots(strict.Apply(ps, now)); !equal(got, []string{"/known"}) {
		t.Errorf("strict = %v", got)
	}
	strict.OlderThan = 0
	if got := roots(strict.Apply(ps, now)); len(got) != 4 {
		t.Errorf("strict without age = %v", got)
	}
}

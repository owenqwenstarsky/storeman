package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/safety"
	"github.com/owenqwenstarsky/storeman/internal/scan"
)

var testNow = time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)

func macEnv(m *fsys.Mem, tools map[string]bool, outputs map[string]string) Env {
	return Env{
		GOOS: "darwin",
		FS:   m,
		Now:  func() time.Time { return testNow },
		Vars: map[string]string{
			"home":     "/Users/me",
			"cache":    "/Users/me/Library/Caches",
			"config":   "/Users/me/Library/Application Support",
			"xdgcache": "/Users/me/.cache",
			"data":     "/Users/me/.local/share",
			"hfhub":    "/Users/me/.cache/huggingface/hub",
		},
		LookPath: func(n string) bool { return tools[n] },
		Run: func(_ context.Context, name string, args []string) (string, error) {
			k := strings.Join(append([]string{name}, args...), " ")
			if out, ok := outputs[k]; ok {
				return out, nil
			}
			return "", errors.New("unknown command " + k)
		},
	}
}

func groupsByID(gs []Group) map[string]Group {
	out := map[string]Group{}
	for _, g := range gs {
		out[g.Loc.ID] = g
	}
	return out
}

func TestSweepResolveAndSize(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/Users/me/.npm/_cacache/content/x", 50_000).
		AddFile("/Users/me/Library/Caches/Homebrew/downloads/a.tar.gz", 100_000).
		AddFile("/Users/me/Library/Caches/com.spotify.client/data", 30_000).
		AddFile("/Users/me/Library/Caches/go-build/aa/bb", 1000).
		AddFile("/Users/me/Library/Developer/Xcode/DerivedData/App-abc/Build/x", 9000).
		AddFile("/Users/me/Library/Developer/Xcode/DerivedData/Other-def/x", 9000).
		AddFile("/Users/me/Library/Application Support/Slack/Cache/data_1", 7000).
		AddFile("/Users/me/Library/Application Support/Slack/Code Cache/js/x", 7000).
		AddFile("/Users/me/Downloads/old.dmg", 10_000_000).
		AddFile("/Users/me/Downloads/new.dmg", 10_000_000).
		AddFile("/Users/me/Downloads/notes.txt", 10).
		AddFile("/Users/me/.Trash/thing", 10).
		AddFile("/Users/me/.Trash/.DS_Store", 10).
		AddFile("/Users/me/.ollama/models/blobs/sha", 1_000_000).
		AddFile("/Users/me/.cache/huggingface/hub/models--org--name/blob", 5000).
		AddFile("/Users/me/.cache/huggingface/hub/version.txt", 1)
	m.SetModTime("/Users/me/Downloads/old.dmg", testNow.Add(-60*day)).
		SetModTime("/Users/me/Downloads/new.dmg", testNow.Add(-2*day))

	env := macEnv(m, map[string]bool{"brew": true, "npm": true},
		map[string]string{"brew --cache": "/Users/me/Library/Caches/Homebrew\n"})
	s := NewSweeper(env, Builtin(), 4)
	s.Run(context.Background())
	if !s.Done() || !s.Resolved() {
		t.Fatal("sweep not done")
	}
	gs := groupsByID(s.Snapshot())

	npm := gs["npm-cache"]
	if len(npm.Entries) != 1 || npm.Method() != MethodCommand || !npm.Sized() || npm.Bytes(false) == 0 {
		t.Errorf("npm group wrong: %+v", npm)
	}
	brew := gs["homebrew-cache"]
	if len(brew.Entries) != 1 || brew.Entries[0].Path != "/Users/me/Library/Caches/Homebrew" || brew.Method() != MethodCommand {
		t.Errorf("brew lookup wrong: %+v", brew.Entries)
	}
	// go isn't installed: falls back to deleting files directly with a note.
	gob := gs["go-buildcache"]
	if gob.Method() != MethodDelete || !strings.Contains(gob.Entries[0].Note, "not found") {
		t.Errorf("go fallback wrong: %+v", gob.Entries)
	}
	dd := gs["xcode-deriveddata"]
	if len(dd.Entries) != 2 || dd.Entries[0].Label != "App-abc" {
		t.Errorf("deriveddata children wrong: %+v", dd.Entries)
	}
	// Generic ~/Library/Caches must not repeat Homebrew or go-build.
	for _, e := range gs["user-caches"].Entries {
		if e.Label == "Homebrew" || e.Label == "go-build" {
			t.Errorf("generic overlap kept %s", e.Label)
		}
	}
	if len(gs["user-caches"].Entries) != 1 {
		t.Errorf("user caches = %+v", gs["user-caches"].Entries)
	}
	if len(gs["electron-app-caches"].Entries) != 2 {
		t.Errorf("electron caches = %+v", gs["electron-app-caches"].Entries)
	}
	inst := gs["old-installers"]
	if len(inst.Entries) != 1 || inst.Entries[0].Label != "old.dmg" {
		t.Errorf("old installers = %+v", inst.Entries)
	}
	tr := gs["trash"]
	if len(tr.Entries) != 1 || tr.Entries[0].Label != "thing" || !tr.Loc.PermanentOnly {
		t.Errorf("trash = %+v", tr.Entries)
	}
	if gs["ollama-models"].Method() != MethodInfo {
		t.Error("ollama should be info")
	}
	if hf := gs["huggingface-hub"]; len(hf.Entries) != 1 || hf.Entries[0].Label != "models--org--name" {
		t.Errorf("hf = %+v", hf.Entries)
	}
	if _, ok := gs["docker"]; ok {
		t.Error("docker shown without docker installed")
	}
	if _, ok := gs["apt-cache"]; ok {
		t.Error("linux location on darwin")
	}
}

func TestSweepDockerEstimateAndItems(t *testing.T) {
	m := fsys.NewMem()
	m.AddDir("/Users/me")
	env := macEnv(m, map[string]bool{"docker": true}, map[string]string{
		"docker system df --format {{.Reclaimable}}": "1.5GB (40%)\n0B (0%)\n500MB (100%)\n",
	})
	s := NewSweeper(env, Builtin(), 2)
	s.Run(context.Background())
	g := groupsByID(s.Snapshot())["docker"]
	if len(g.Entries) != 1 || !g.Entries[0].HasEstimate || g.Bytes(false) != 2_000_000_000 {
		t.Fatalf("docker estimate wrong: %+v", g.Entries)
	}
	items := Items(g, g.Entries, false)
	if len(items) != 1 || items[0].Native == nil || items[0].Native.Check == nil {
		t.Fatalf("docker items wrong: %+v", items)
	}
}

func TestItemsAggregatesCommandsAndSkipsInfo(t *testing.T) {
	loc := &Location{ID: "x", Name: "X"}
	c := &clean.Command{Name: "tool", Args: []string{"clean"}}
	g := Group{Loc: loc, Entries: []Entry{
		{ID: "a", Method: MethodCommand, Native: c, Usage: usage(10), Sized: true},
		{ID: "b", Method: MethodCommand, Native: c, Usage: usage(20), Sized: true},
		{ID: "c", Method: MethodInfo, Usage: usage(30)},
		{ID: "d", Method: MethodDelete, Path: "/p/d", Label: "d", Usage: usage(40)},
	}}
	items := Items(g, g.Entries, false)
	if len(items) != 2 || items[0].Estimate != 30 || items[1].Path != "/p/d" || items[1].Expect != nil {
		t.Fatalf("items = %+v", items)
	}
}

func TestChildNativeSubstitution(t *testing.T) {
	m := fsys.NewMem()
	m.AddDir("/Users/me/.rustup/toolchains/stable-aarch64-apple-darwin").AddDir("/Users/me/.rustup/toolchains/1.70-x").
		AddDir("/Users/me/.rustup/toolchains/--help") // never passed to a command
	env := macEnv(m, map[string]bool{"rustup": true}, nil)
	s := NewSweeper(env, Builtin(), 2)
	s.Run(context.Background())
	g := groupsByID(s.Snapshot())["rustup-toolchains"]
	if len(g.Entries) != 2 {
		t.Fatalf("entries = %+v", g.Entries)
	}
	got := g.Entries[1].Native.String()
	if got != "rustup toolchain uninstall stable-aarch64-apple-darwin" {
		t.Errorf("child native = %q", got)
	}
	// The template must not be mutated.
	for _, l := range Builtin() {
		if l.ID == "rustup-toolchains" && l.ChildNative.Args[2] != "{name}" {
			t.Error("template mutated")
		}
	}
}

func TestMarkRemovedAndResize(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/Users/me/Library/Developer/Xcode/DerivedData/A/x", 9000).
		AddFile("/Users/me/Library/Developer/Xcode/DerivedData/B/x", 9000)
	s := NewSweeper(macEnv(m, nil, nil), Builtin(), 2)
	s.Run(context.Background())
	g := groupsByID(s.Snapshot())["xcode-deriveddata"]
	s.MarkRemoved(g.Entries[0].ID)
	if n := len(groupsByID(s.Snapshot())["xcode-deriveddata"].Entries); n != 1 {
		t.Fatalf("after removal %d entries", n)
	}
	m.AddFile("/Users/me/Library/Developer/Xcode/DerivedData/B/y", 100_000)
	before := groupsByID(s.Snapshot())["xcode-deriveddata"].Bytes(false)
	s.Resize(context.Background(), []string{g.Entries[1].ID})
	after := groupsByID(s.Snapshot())["xcode-deriveddata"].Bytes(false)
	if after <= before {
		t.Errorf("resize did not update: %d -> %d", before, after)
	}
}

func TestBuiltinCatalogIsWellFormed(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		ids := map[string]bool{}
		for _, l := range Builtin() {
			if !l.AppliesTo(goos) {
				continue
			}
			if ids[l.ID] {
				t.Errorf("%s: duplicate id %s", goos, l.ID)
			}
			ids[l.ID] = true
			if l.Name == "" || l.Description == "" || l.Category == "" {
				t.Errorf("%s: incomplete metadata", l.ID)
			}
			if l.Risk == safety.Info && l.Hint == "" {
				t.Errorf("%s: info location needs a hint", l.ID)
			}
			if l.NoPath && l.Native == nil {
				t.Errorf("%s: path-less location needs a command", l.ID)
			}
			for _, tpl := range l.Templates(goos) {
				if strings.Contains(tpl, "\\") {
					t.Errorf("%s: templates must use /: %s", l.ID, tpl)
				}
			}
		}
	}
}

func TestExpand(t *testing.T) {
	env := Env{Vars: map[string]string{"home": "/Users/me", "empty": ""}}
	if p, ok := env.Expand("{home}/.npm"); !ok || p != "/Users/me/.npm" {
		t.Errorf("Expand = %q %v", p, ok)
	}
	if _, ok := env.Expand("{empty}/x"); ok {
		t.Error("empty token should fail")
	}
	if _, ok := env.Expand("{nope}/x"); ok {
		t.Error("unknown token should fail")
	}
}

func TestParseDockerSizes(t *testing.T) {
	if got := parseDockerSizes("1.2GB (50%)\n345.6MB (10%)\n0B (0%)\n12kB\n"); got != 1_200_000_000+345_600_000+12_000 {
		t.Errorf("parseDockerSizes = %d", got)
	}
}

func usage(n int64) scan.Usage { return scan.Usage{Disk: n} }

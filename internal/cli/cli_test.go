package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/app"
	"github.com/owenqwenstarsky/storeman/internal/catalog"
	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/config"
	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/hunt"
	"github.com/owenqwenstarsky/storeman/internal/safety"
	"github.com/owenqwenstarsky/storeman/internal/scan"
	"github.com/owenqwenstarsky/storeman/internal/trash"
)

type nopHistory struct{}

func (nopHistory) Append(clean.HistoryEntry) error { return nil }

// nopRunner never executes anything: tests must not run real programs.
type nopRunner struct{}

func (nopRunner) LookPath(string) (string, error) { return "", errors.New("not installed") }
func (nopRunner) Run(context.Context, string, []string, time.Duration) (string, error) {
	return "", errors.New("not installed")
}
func (nopRunner) Output(context.Context, string, []string, time.Duration) (string, error) {
	return "", errors.New("not installed")
}

func memApp(m *fsys.Mem) *app.App {
	return &app.App{
		Cfg:     config.Default(),
		FS:      m,
		GOOS:    "linux",
		Home:    "/home/me",
		Guard:   safety.NewGuard("linux", "/home/me", nil),
		Trash:   trash.XDG{FS: m, Home: "/home/me", UID: 1000},
		Runner:  nopRunner{},
		History: nopHistory{},
		Threads: 2,
	}
}

func TestCommandTree(t *testing.T) {
	root := NewRoot()
	want := []string{"hunt", "sweep", "explore", "rules", "catalog", "config", "history", "version"}
	for _, name := range want {
		c, _, err := root.Find([]string{name})
		if err != nil || c.Name() != name {
			t.Errorf("missing command %q", name)
		}
	}
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"version"})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), "storeman dev") {
		t.Fatalf("version: %q %v", out.String(), err)
	}
	for _, flag := range []string{"delete", "trash", "permanent", "yes", "dry-run", "plain", "json"} {
		for _, cmd := range []string{"hunt", "sweep"} {
			c, _, _ := root.Find([]string{cmd})
			if c.Flags().Lookup(flag) == nil {
				t.Errorf("%s is missing --%s", cmd, flag)
			}
		}
	}
}

func TestDeleteFlagsValidate(t *testing.T) {
	cases := []struct {
		f  deleteFlags
		ok bool
	}{
		{deleteFlags{}, true},
		{deleteFlags{delete: true, trash: true}, true},
		{deleteFlags{delete: true, trash: true, permanent: true}, false},
		{deleteFlags{trash: true}, false},
		{deleteFlags{yes: true}, false},
		{deleteFlags{dryRun: true, permanent: true}, true},
	}
	for _, c := range cases {
		if err := c.f.validate(); (err == nil) != c.ok {
			t.Errorf("%+v: err=%v", c.f, err)
		}
	}
}

func TestSweepDeleteRequiresSelect(t *testing.T) {
	root := NewRoot()
	root.SetArgs([]string{"sweep", "--delete", "--trash"})
	root.SetOut(&bytes.Buffer{})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "--select") {
		t.Fatalf("expected --select error, got %v", err)
	}
}

func TestRunDeleteNonInteractive(t *testing.T) {
	m := fsys.NewMem()
	m.AddFile("/home/me/code/a/node_modules/x", 10).AddFile("/home/me/code/b/target/y", 10)
	a := memApp(m)
	items := []clean.Item{{Label: "a", Path: "/home/me/code/a/node_modules"}, {Label: "b", Path: "/home/me/code/b/target"}}
	var out bytes.Buffer

	// No mode and no terminal: must refuse.
	if err := runDelete(context.Background(), &out, a, items, deleteFlags{delete: true}); err == nil {
		t.Fatal("expected refusal without --trash/--permanent")
	}
	// Mode but no --yes and no terminal: must refuse.
	if err := runDelete(context.Background(), &out, a, items, deleteFlags{delete: true, trash: true}); err == nil {
		t.Fatal("expected refusal without --yes")
	}
	// Dry run never deletes.
	out.Reset()
	if err := runDelete(context.Background(), &out, a, items, deleteFlags{dryRun: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Dry run") || !fsys.Exists(m, "/home/me/code/a/node_modules") {
		t.Fatalf("dry run output/state wrong: %s", out.String())
	}
	// Trash with --yes.
	out.Reset()
	if err := runDelete(context.Background(), &out, a, items[:1], deleteFlags{delete: true, trash: true, yes: true}); err != nil {
		t.Fatal(err)
	}
	if !fsys.Exists(m, "/home/me/.local/share/Trash/files/node_modules/x") {
		t.Fatal("not trashed")
	}
	// Permanent with --yes.
	if err := runDelete(context.Background(), &out, a, items[1:], deleteFlags{delete: true, permanent: true, yes: true}); err != nil {
		t.Fatal(err)
	}
	if fsys.Exists(m, "/home/me/code/b/target") {
		t.Fatal("not deleted")
	}
}

func TestSelectGroups(t *testing.T) {
	safe := &catalog.Location{ID: "a", Risk: safety.Safe}
	caution := &catalog.Location{ID: "b", Risk: safety.Caution}
	info := &catalog.Location{ID: "c", Risk: safety.Info}
	groups := []catalog.Group{
		{Loc: safe, Entries: []catalog.Entry{{Method: catalog.MethodDelete}}},
		{Loc: caution, Entries: []catalog.Entry{{Method: catalog.MethodDelete}}},
		{Loc: info, Entries: []catalog.Entry{{Method: catalog.MethodInfo}}},
	}
	got, err := selectGroups(groups, []string{"safe"})
	if err != nil || len(got) != 1 || got[0].Loc.ID != "a" {
		t.Fatalf("safe selection = %v %v", got, err)
	}
	got, _ = selectGroups(groups, []string{"safe,b", "c"})
	if len(got) != 2 {
		t.Fatalf("explicit selection should include caution but never info: %d", len(got))
	}
	if _, err := selectGroups(groups, []string{"nope"}); err == nil {
		t.Fatal("unknown id should error")
	}
}

func TestHuntOutputFormats(t *testing.T) {
	now := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	ps := []hunt.Project{{
		Root:         "/home/me/code/web",
		LastActivity: now.Add(-30 * 24 * time.Hour),
		ActivityDone: true,
		Artifacts: []hunt.Artifact{{
			Path: "/home/me/code/web/node_modules", RuleID: "node_modules", Ecosystem: "node",
			Usage: scan.Usage{Disk: 5 << 20, Files: 10}, Sized: true,
		}},
	}}
	a := memApp(fsys.NewMem())
	var out bytes.Buffer
	printHuntTable(&out, ps, hunt.Filter{}, a, now)
	for _, want := range []string{"~/code/web", "4w", "5.00 MiB", "└ ~/code/web/node_modules", "1 project(s)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("table missing %q:\n%s", want, out.String())
		}
	}
	h := hunt.New(a.FS, hunt.Options{})
	out.Reset()
	if err := writeJSON(&out, huntJSON(ps, hunt.Filter{}, h, now, a)); err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Projects []struct {
			Root      string   `json:"root"`
			IdleDays  *float64 `json:"idle_days"`
			Artifacts []struct {
				Rule  string `json:"rule"`
				Bytes int64  `json:"bytes"`
			} `json:"artifacts"`
		} `json:"projects"`
		TotalBytes int64 `json:"total_bytes"`
	}
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.TotalBytes != 5<<20 || *parsed.Projects[0].IdleDays != 30 || parsed.Projects[0].Artifacts[0].Rule != "node_modules" {
		t.Fatalf("json = %s", out.String())
	}
}

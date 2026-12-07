package app

import (
	"testing"

	"github.com/owenqwenstarsky/storeman/internal/config"
	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/hunt"
	"github.com/owenqwenstarsky/storeman/internal/scan"
)

func testApp(cfg config.Config) *App {
	return &App{Cfg: cfg, FS: fsys.NewMem(), GOOS: "darwin", Home: "/Users/me", Threads: 2}
}

func TestHuntOptionsExcludes(t *testing.T) {
	a := testApp(config.Default())
	opts, err := a.HuntOptions(HuntRequest{Exclude: []string{"~/big"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.Roots) != 1 || opts.Roots[0] != "/Users/me" {
		t.Fatalf("roots = %v", opts.Roots)
	}
	for _, p := range []string{"/Users/me/Library", "/Users/me/.Trash", "/Users/me/big", "/System/Volumes"} {
		if !opts.Exclude.Has(p) {
			t.Errorf("%s should be excluded", p)
		}
	}
	for _, r := range opts.Rules {
		if r.ID == "dist" {
			t.Error("dist rule should be off by default")
		}
	}
}

func TestHuntOptionsExplicitRootNotExcluded(t *testing.T) {
	a := testApp(config.Default())
	opts, _ := a.HuntOptions(HuntRequest{Roots: []string{"~/Library"}})
	if opts.Exclude.Has("/Users/me/Library") {
		t.Fatal("an explicitly requested root must not be excluded")
	}
	if !opts.Exclude.Has("/Users/me/.Trash") {
		t.Fatal("other default excludes must remain")
	}
}

func TestHuntOptionsDefaultExcludesOff(t *testing.T) {
	cfg := config.Default()
	off := false
	cfg.Hunt.DefaultExcludes = &off
	opts, _ := testApp(cfg).HuntOptions(HuntRequest{Only: []string{"rust"}})
	if opts.Exclude.Has("/Users/me/Library") {
		t.Fatal("default excludes should be disabled")
	}
	if !opts.Exclude.Has("/System/Volumes") {
		t.Fatal("system excludes always apply")
	}
	for _, r := range opts.Rules {
		if r.Ecosystem != "rust" {
			t.Errorf("unexpected rule %s with --type rust", r.ID)
		}
	}
}

func TestArtifactItems(t *testing.T) {
	p := hunt.Project{Root: "/p"}
	arts := []hunt.Artifact{
		{Path: "/p/node_modules", Usage: scan.Usage{Disk: 10, Apparent: 7}, Info: fsys.FileInfo{Ino: 5}},
		{Path: "/p/.next", Usage: scan.Usage{Disk: 3}}, // never stat'ed
	}
	items := ArtifactItems(p, arts, true, func(s string) string { return s })
	if len(items) != 2 || items[0].Estimate != 7 || items[0].Expect == nil || items[1].Expect != nil {
		t.Fatalf("items = %+v", items)
	}
}

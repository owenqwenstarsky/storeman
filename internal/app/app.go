// Package app wires configuration and platform services together for the
// CLI and TUI.
package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/owenqwenstarsky/storeman/internal/catalog"
	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/config"
	"github.com/owenqwenstarsky/storeman/internal/disk"
	"github.com/owenqwenstarsky/storeman/internal/format"
	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/hunt"
	"github.com/owenqwenstarsky/storeman/internal/safety"
	"github.com/owenqwenstarsky/storeman/internal/scan"
	"github.com/owenqwenstarsky/storeman/internal/trash"
)

// App holds shared services.
type App struct {
	Cfg         config.Config
	FS          fsys.FS
	GOOS        string
	Home        string
	Guard       *safety.Guard
	Trash       trash.Trasher
	Runner      clean.Runner
	History     clean.History
	HistoryPath string
	Threads     int
	Apparent    bool
}

// New builds an App for the running system.
func New(cfg config.Config) *App {
	home, _ := os.UserHomeDir()
	f := fsys.OS{}
	return &App{
		Cfg:         cfg,
		FS:          f,
		GOOS:        runtime.GOOS,
		Home:        home,
		Guard:       safety.NewGuard(runtime.GOOS, home, os.Getenv),
		Trash:       trash.New(f),
		Runner:      clean.ExecRunner{},
		History:     &clean.FileHistory{Path: config.HistoryPath()},
		HistoryPath: config.HistoryPath(),
		Threads:     scan.Threads(cfg.General.Threads),
		Apparent:    cfg.Apparent(),
	}
}

// Tilde shortens a path for display.
func (a *App) Tilde(p string) string { return format.TildePath(p, a.Home) }

// Expand resolves "~" and makes a path absolute.
func (a *App) Expand(p string) string {
	p = format.ExpandTilde(p, a.Home)
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// Executor returns a configured deletion executor.
func (a *App) Executor(dryRun bool) *clean.Executor {
	return &clean.Executor{
		FS:       a.FS,
		Trash:    a.Trash,
		Guard:    a.Guard,
		Runner:   a.Runner,
		History:  a.History,
		DryRun:   dryRun,
		StatDisk: disk.Stat,
	}
}

// extraDevs returns device ids treated as the same file system as the root;
// on macOS the sealed System volume and the Data volume are firmlinked.
func (a *App) extraDevs() []uint64 {
	if a.GOOS != "darwin" {
		return nil
	}
	var devs []uint64
	for _, p := range []string{"/", a.Home} {
		if fi, err := a.FS.Lstat(p); err == nil && fi.Dev != 0 {
			devs = append(devs, fi.Dev)
		}
	}
	return devs
}

// ScanOptions returns walk options for exploring.
func (a *App) ScanOptions() scan.Options {
	return scan.Options{
		Threads:       a.Threads,
		OneFileSystem: a.Cfg.General.OneFileSystem,
		ExtraDevs:     a.extraDevs(),
		Exclude:       scan.NewExcludes(scan.SystemExcludes(a.GOOS)...),
	}
}

// HuntRequest describes a hunt invocation.
type HuntRequest struct {
	Roots   []string // empty = config roots
	Exclude []string
	Only    []string // rule ids or ecosystems
	Enable  []string
	Disable []string
}

// HuntOptions builds hunter options from config plus the request.
func (a *App) HuntOptions(req HuntRequest) (hunt.Options, error) {
	rules, err := a.Cfg.HuntRules()
	if err != nil {
		return hunt.Options{}, err
	}
	roots := req.Roots
	if len(roots) == 0 {
		roots = a.Cfg.Hunt.Roots
	}
	var absRoots []string
	for _, r := range roots {
		absRoots = append(absRoots, a.Expand(r))
	}
	ex := scan.NewExcludes(scan.SystemExcludes(a.GOOS)...)
	if a.Cfg.UseDefaultExcludes() {
		for _, p := range scan.HomeExcludes(a.GOOS, a.Home) {
			ex.Add(p)
		}
	}
	for _, p := range append(append([]string(nil), a.Cfg.Hunt.Exclude...), req.Exclude...) {
		ex.Add(a.Expand(p))
	}
	// A root that was explicitly requested is never excluded.
	for _, r := range absRoots {
		ex.Remove(r)
	}
	enable := append(append([]string(nil), a.Cfg.Hunt.EnableRules...), req.Enable...)
	disable := append(append([]string(nil), a.Cfg.Hunt.DisableRules...), req.Disable...)
	return hunt.Options{
		Roots:         absRoots,
		Rules:         hunt.Select(rules, enable, disable, req.Only),
		Exclude:       ex,
		Threads:       a.Threads,
		OneFileSystem: a.Cfg.General.OneFileSystem,
		ExtraDevs:     a.extraDevs(),
		Home:          a.Home,
	}, nil
}

// NewSweeper creates a sweeper over the configured catalog.
func (a *App) NewSweeper() *catalog.Sweeper {
	env := catalog.DefaultEnv(a.FS, a.GOOS, a.Runner)
	return catalog.NewSweeper(env, a.Cfg.Locations(), a.Threads)
}

// ArtifactItems converts hunt artifacts into clean items.
func ArtifactItems(p hunt.Project, arts []hunt.Artifact, apparent bool, tilde func(string) string) []clean.Item {
	var out []clean.Item
	for _, a := range arts {
		it := clean.Item{
			ID:       a.Path,
			Label:    tilde(a.Path),
			Path:     a.Path,
			Estimate: a.Usage.Bytes(apparent),
		}
		if a.Info.Ino != 0 || a.Info.Mode != 0 {
			info := a.Info
			it.Expect = &info
		}
		out = append(out, it)
	}
	return out
}

// Reveal opens the OS file manager at path (best effort, non-blocking).
func Reveal(goos, path string) error {
	var c *exec.Cmd
	switch goos {
	case "darwin":
		c = exec.Command("open", "-R", path)
	case "windows":
		c = exec.Command("explorer", "/select,", path)
	default:
		c = exec.Command("xdg-open", filepath.Dir(path))
	}
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

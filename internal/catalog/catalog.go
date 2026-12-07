// Package catalog is Storeman's curated, per-OS list of locations that
// commonly consume a lot of storage, plus the sweeper that resolves and
// measures them.
package catalog

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/safety"
)

// Category groups locations in the UI.
type Category string

// Categories, in display order.
const (
	CatPackages   Category = "Package manager caches"
	CatDevTools   Category = "Developer tools"
	CatXcode      Category = "Xcode & simulators"
	CatToolchains Category = "Toolchains & SDKs"
	CatAI         Category = "AI models"
	CatContainers Category = "Containers & VMs"
	CatAppCaches  Category = "App caches"
	CatBrowsers   Category = "Browsers"
	CatSystem     Category = "System & logs"
	CatDownloads  Category = "Downloads"
	CatTrash      Category = "Trash"
	CatCustom     Category = "Custom"
)

// CategoryOrder is the display order of categories.
var CategoryOrder = []Category{
	CatPackages, CatDevTools, CatXcode, CatToolchains, CatAI, CatContainers,
	CatAppCaches, CatBrowsers, CatSystem, CatDownloads, CatTrash, CatCustom,
}

// Paths maps GOOS (or "*" for all) to path templates. Templates use "/" and
// may contain tokens like {home} and glob metacharacters.
type Paths map[string][]string

// Location is one catalog entry.
type Location struct {
	ID          string
	Name        string
	Description string
	Category    Category
	Paths       Paths
	// Lookup is a command whose first output line is the real path; it is
	// preferred over Paths when the tool is installed (e.g. brew --cache).
	Lookup []string
	// RequireTool hides the location unless this binary is on PATH.
	RequireTool string
	// NoPath creates a single path-less entry (command-only locations).
	NoPath bool
	// Children lists each child of each path as its own entry.
	Children  bool
	ChildGlob []string      // with Children: keep only matching names (case-insensitive)
	MinAge    time.Duration // with Children: keep only children older than this
	// Generic locations drop children that overlap more specific ones.
	Generic bool
	Risk    safety.Risk
	// Native cleans the whole location with the tool's own command.
	Native *clean.Command
	// ChildNative cleans one child; "{name}" is replaced by its name.
	ChildNative *clean.Command
	// NoFallback: when the native tool is missing, show as info instead of
	// deleting files directly.
	NoFallback    bool
	UpTo          bool // the command frees up to the shown size
	PermanentOnly bool
	Admin         bool   // requires elevated rights; shown as info only
	Hint          string // manual instructions for info items
	// Estimate reports reclaimable bytes when sizing paths is not
	// meaningful (e.g. Docker).
	Estimate func(ctx context.Context, env Env) (int64, error)
}

// AppliesTo reports whether the location has paths for goos.
func (l *Location) AppliesTo(goos string) bool {
	_, ok := l.Paths[goos]
	_, all := l.Paths["*"]
	return ok || all
}

// Templates returns the path templates for goos.
func (l *Location) Templates(goos string) []string {
	return append(append([]string(nil), l.Paths["*"]...), l.Paths[goos]...)
}

// Env provides the directories and tool access used to resolve locations.
type Env struct {
	GOOS string
	FS   fsys.FS
	Now  func() time.Time
	Vars map[string]string // token name (without braces) -> value
	// LookPath reports whether a binary is available.
	LookPath func(name string) bool
	// Run executes a lookup command and returns stdout.
	Run func(ctx context.Context, name string, args []string) (string, error)
}

// Expand substitutes tokens in a template. It reports false if any token is
// unknown or empty on this system.
func (e Env) Expand(tpl string) (string, bool) {
	var b strings.Builder
	for {
		i := strings.IndexByte(tpl, '{')
		if i < 0 {
			b.WriteString(tpl)
			break
		}
		j := strings.IndexByte(tpl[i:], '}')
		if j < 0 {
			b.WriteString(tpl)
			break
		}
		name := tpl[i+1 : i+j]
		val := e.Vars[name]
		if val == "" {
			return "", false
		}
		b.WriteString(tpl[:i])
		b.WriteString(filepath.ToSlash(val))
		tpl = tpl[i+j+1:]
	}
	return filepath.Clean(filepath.FromSlash(b.String())), true
}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e Env) has(tool string) bool { return tool != "" && e.LookPath != nil && e.LookPath(tool) }

// DefaultEnv builds an Env for the running system.
func DefaultEnv(f fsys.FS, goos string, runner clean.Runner) Env {
	home, _ := os.UserHomeDir()
	cache, _ := os.UserCacheDir()
	config, _ := os.UserConfigDir()
	xdgCache := os.Getenv("XDG_CACHE_HOME")
	if xdgCache == "" && home != "" {
		xdgCache = filepath.Join(home, ".cache")
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" && home != "" {
		data = filepath.Join(home, ".local", "share")
	}
	hf := os.Getenv("HF_HUB_CACHE")
	if hf == "" {
		if h := os.Getenv("HF_HOME"); h != "" {
			hf = filepath.Join(h, "hub")
		} else if xdgCache != "" {
			hf = filepath.Join(xdgCache, "huggingface", "hub")
		}
	}
	sysDrive := os.Getenv("SystemDrive")
	if sysDrive != "" && !strings.HasSuffix(sysDrive, `\`) {
		sysDrive += `\`
	}
	vars := map[string]string{
		"home":         home,
		"cache":        cache,
		"config":       config,
		"xdgcache":     xdgCache,
		"data":         data,
		"hfhub":        hf,
		"temp":         os.TempDir(),
		"localappdata": os.Getenv("LOCALAPPDATA"),
		"appdata":      os.Getenv("APPDATA"),
		"programdata":  os.Getenv("ProgramData"),
		"systemroot":   os.Getenv("SystemRoot"),
		"systemdrive":  sysDrive,
		"sid":          currentUserSID(),
	}
	return Env{
		GOOS: goos,
		FS:   f,
		Vars: vars,
		LookPath: func(name string) bool {
			_, err := runner.LookPath(name)
			return err == nil
		},
		Run: func(ctx context.Context, name string, args []string) (string, error) {
			return runner.Output(ctx, name, args, 5*time.Second)
		},
	}
}

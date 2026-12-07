// Package config loads Storeman's TOML configuration.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/owenqwenstarsky/storeman/internal/catalog"
	"github.com/owenqwenstarsky/storeman/internal/format"
	"github.com/owenqwenstarsky/storeman/internal/hunt"
	"github.com/owenqwenstarsky/storeman/internal/safety"
)

// Config is the on-disk configuration.
type Config struct {
	General General `toml:"general"`
	Hunt    Hunt    `toml:"hunt"`
	Sweep   Sweep   `toml:"sweep"`
	Explore Explore `toml:"explore"`
}

// General settings.
type General struct {
	Threads       int    `toml:"threads"`
	SizeMode      string `toml:"size_mode"` // "disk" or "apparent"
	OneFileSystem bool   `toml:"one_file_system"`
}

// Hunt settings.
type Hunt struct {
	Roots           []string     `toml:"roots"`
	Exclude         []string     `toml:"exclude"`
	OlderThan       string       `toml:"older_than"`
	MinSize         string       `toml:"min_size"`
	EnableRules     []string     `toml:"enable_rules"`
	DisableRules    []string     `toml:"disable_rules"`
	DefaultExcludes *bool        `toml:"default_excludes"`
	Rules           []CustomRule `toml:"rule"`
}

// CustomRule is a user-defined artifact rule.
type CustomRule struct {
	ID            string   `toml:"id"`
	Ecosystem     string   `toml:"ecosystem"`
	Description   string   `toml:"description"`
	Names         []string `toml:"names"`
	ParentMarkers []string `toml:"parent_markers"`
	InsideMarkers []string `toml:"inside_markers"`
	Risk          string   `toml:"risk"`
}

// Sweep settings.
type Sweep struct {
	Disable   []string         `toml:"disable"`
	Locations []CustomLocation `toml:"location"`
}

// CustomLocation is a user-defined sweep location.
type CustomLocation struct {
	ID          string   `toml:"id"`
	Name        string   `toml:"name"`
	Description string   `toml:"description"`
	Paths       []string `toml:"paths"`
	Children    bool     `toml:"children"`
	ChildGlob   []string `toml:"child_glob"`
	MinAge      string   `toml:"min_age"`
	Risk        string   `toml:"risk"`
}

// Explore settings.
type Explore struct {
	SmallFileThreshold string `toml:"small_file_threshold"`
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		General: General{SizeMode: "disk", OneFileSystem: true},
		Hunt:    Hunt{Roots: []string{"~"}, OlderThan: "14d", MinSize: "1MiB"},
		Explore: Explore{SmallFileThreshold: "1MiB"},
	}
}

// Dir returns the configuration directory: $XDG_CONFIG_HOME/storeman if set,
// otherwise the OS config dir (e.g. ~/Library/Application Support/storeman).
func Dir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "storeman")
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "storeman")
	}
	return ""
}

// Path returns the default config file path.
func Path() string { return filepath.Join(Dir(), "config.toml") }

// StateDir returns where history is kept.
func StateDir() string {
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "storeman")
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "linux", "freebsd", "openbsd", "netbsd":
		return filepath.Join(home, ".local", "state", "storeman")
	case "windows":
		if l := os.Getenv("LOCALAPPDATA"); l != "" {
			return filepath.Join(l, "storeman")
		}
	}
	return Dir()
}

// HistoryPath returns the deletion log path.
func HistoryPath() string { return filepath.Join(StateDir(), "history.jsonl") }

// Load reads path (or the default path when empty). A missing file yields
// defaults; explicit paths must exist.
func Load(path string) (Config, error) {
	cfg := Default()
	explicit := path != ""
	if !explicit {
		path = Path()
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) && !explicit {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	return Parse(b)
}

// Parse decodes TOML over the defaults and validates it.
func Parse(b []byte) (Config, error) {
	cfg := Default()
	md, err := toml.Decode(string(b), &cfg)
	if err != nil {
		return cfg, fmt.Errorf("config: %w", err)
	}
	if undec := md.Undecoded(); len(undec) > 0 {
		return cfg, fmt.Errorf("config: unknown key %q", undec[0].String())
	}
	return cfg, cfg.Validate()
}

// Validate checks values.
func (c Config) Validate() error {
	if c.General.SizeMode != "disk" && c.General.SizeMode != "apparent" {
		return fmt.Errorf("config: general.size_mode must be \"disk\" or \"apparent\"")
	}
	if _, err := format.ParseAge(c.Hunt.OlderThan); err != nil {
		return fmt.Errorf("config: hunt.older_than: %w", err)
	}
	if _, err := format.ParseBytes(c.Hunt.MinSize); err != nil {
		return fmt.Errorf("config: hunt.min_size: %w", err)
	}
	if _, err := format.ParseBytes(c.Explore.SmallFileThreshold); err != nil {
		return fmt.Errorf("config: explore.small_file_threshold: %w", err)
	}
	if _, err := c.HuntRules(); err != nil {
		return err
	}
	if _, err := c.CustomLocations(); err != nil {
		return err
	}
	return nil
}

// OlderThan returns the parsed hunt threshold.
func (c Config) OlderThan() time.Duration {
	d, _ := format.ParseAge(c.Hunt.OlderThan)
	return d
}

// MinSize returns the parsed hunt minimum size.
func (c Config) MinSize() int64 {
	n, _ := format.ParseBytes(c.Hunt.MinSize)
	return n
}

// SmallFileThreshold returns the parsed explore threshold.
func (c Config) SmallFileThreshold() int64 {
	n, _ := format.ParseBytes(c.Explore.SmallFileThreshold)
	return n
}

// Apparent reports whether apparent sizes should be shown.
func (c Config) Apparent() bool { return c.General.SizeMode == "apparent" }

// UseDefaultExcludes reports whether built-in hunt exclusions apply.
func (c Config) UseDefaultExcludes() bool {
	return c.Hunt.DefaultExcludes == nil || *c.Hunt.DefaultExcludes
}

// HuntRules returns built-in plus custom rules (custom rules override
// built-ins with the same id).
func (c Config) HuntRules() ([]hunt.Rule, error) {
	custom := map[string]hunt.Rule{}
	var order []string
	for _, cr := range c.Hunt.Rules {
		risk, err := customRisk(cr.Risk)
		if err != nil {
			return nil, fmt.Errorf("config: hunt rule %q: %w", cr.ID, err)
		}
		if risk == safety.Info {
			return nil, fmt.Errorf("config: hunt rule %q: risk must be safe or caution", cr.ID)
		}
		eco := cr.Ecosystem
		if eco == "" {
			eco = "custom"
		}
		r := hunt.Rule{ID: cr.ID, Ecosystem: eco, Description: cr.Description, Names: cr.Names,
			ParentMarkers: cr.ParentMarkers, InsideMarkers: cr.InsideMarkers, Risk: risk}
		if err := r.Validate(); err != nil {
			return nil, fmt.Errorf("config: %w", err)
		}
		if _, dup := custom[r.ID]; !dup {
			order = append(order, r.ID)
		}
		custom[r.ID] = r
	}
	var out []hunt.Rule
	for _, r := range hunt.DefaultRules() {
		if cr, ok := custom[r.ID]; ok {
			out = append(out, cr)
			delete(custom, r.ID)
			continue
		}
		out = append(out, r)
	}
	for _, id := range order {
		if r, ok := custom[id]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// customRisk parses a user-configured risk. Unlike built-ins, custom
// entries default to caution: Storeman cannot know they regenerate.
func customRisk(s string) (safety.Risk, error) {
	if strings.TrimSpace(s) == "" {
		return safety.Caution, nil
	}
	return safety.ParseRisk(s)
}

// CustomLocations converts user locations into catalog entries that apply
// to every OS.
func (c Config) CustomLocations() ([]catalog.Location, error) {
	var out []catalog.Location
	for _, cl := range c.Sweep.Locations {
		if cl.ID == "" || cl.Name == "" || len(cl.Paths) == 0 {
			return nil, fmt.Errorf("config: sweep location needs id, name and paths")
		}
		risk, err := customRisk(cl.Risk)
		if err != nil {
			return nil, fmt.Errorf("config: sweep location %q: %w", cl.ID, err)
		}
		var minAge time.Duration
		if cl.MinAge != "" {
			if minAge, err = format.ParseAge(cl.MinAge); err != nil {
				return nil, fmt.Errorf("config: sweep location %q: %w", cl.ID, err)
			}
		}
		paths := make([]string, len(cl.Paths))
		for i, p := range cl.Paths {
			paths[i] = filepath.ToSlash(expandUserTilde(p))
		}
		desc := cl.Description
		if desc == "" {
			desc = "Custom location from your config."
		}
		hint := ""
		if risk == safety.Info {
			hint = "Informational only (configured as risk = \"info\")."
		}
		out = append(out, catalog.Location{
			ID: cl.ID, Name: cl.Name, Description: desc, Category: catalog.CatCustom,
			Paths: catalog.Paths{"*": paths}, Children: cl.Children, ChildGlob: cl.ChildGlob,
			MinAge: minAge, Risk: risk, Hint: hint,
		})
	}
	return out, nil
}

// Locations returns the built-in catalog minus disabled ids, plus custom
// locations.
func (c Config) Locations() []catalog.Location {
	disabled := map[string]bool{}
	for _, id := range c.Sweep.Disable {
		disabled[id] = true
	}
	var out []catalog.Location
	for _, l := range catalog.Builtin() {
		if !disabled[l.ID] {
			out = append(out, l)
		}
	}
	custom, _ := c.CustomLocations()
	return append(out, custom...)
}

func expandUserTilde(p string) string {
	if p == "~" || len(p) > 1 && p[0] == '~' && (p[1] == '/' || p[1] == '\\') {
		return "{home}" + p[1:]
	}
	return p
}

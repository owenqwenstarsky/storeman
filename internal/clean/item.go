// Package clean executes deletions: moving to trash, permanent removal, and
// running tools' own cleanup commands.
package clean

import (
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// Mode is how path items are removed.
type Mode int

const (
	// ModeTrash moves items to the OS trash.
	ModeTrash Mode = iota
	// ModePermanent deletes items irreversibly.
	ModePermanent
)

func (m Mode) String() string {
	if m == ModePermanent {
		return "permanent"
	}
	return "trash"
}

// Command is an external cleanup command, run without a shell.
type Command struct {
	Name string
	Args []string
	// Check is an optional precondition command (e.g. "docker info"); if it
	// fails, CheckHint explains what to do.
	Check     []string
	CheckHint string
	Timeout   time.Duration
}

// String renders the command for display.
func (c Command) String() string {
	parts := []string{quoteArg(c.Name)}
	for _, a := range c.Args {
		parts = append(parts, quoteArg(a))
	}
	return strings.Join(parts, " ")
}

func quoteArg(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\"'$&|;<>()*?") {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	return s
}

// Item is one thing to clean: either a path or a native command.
type Item struct {
	ID    string
	Label string
	Path  string
	// Expect is the identity captured at scan time, re-verified before
	// deleting so a swapped-in symlink or directory is never removed.
	Expect *fsys.FileInfo
	// Native, when set, runs instead of deleting Path.
	Native *Command
	// Estimate is the expected bytes freed (display only).
	Estimate int64
	// PermanentOnly forces permanent deletion (e.g. emptying the Trash).
	PermanentOnly bool
}

// IsNative reports whether the item runs a command.
func (it Item) IsNative() bool { return it.Native != nil }

// Dedupe drops path items nested inside another selected path item, keeping
// the ancestor, and removes exact duplicates. Native items are kept as-is
// (duplicates by command string removed).
func Dedupe(items []Item) []Item {
	var paths []Item
	var out []Item
	seenCmd := map[string]bool{}
	for _, it := range items {
		if it.IsNative() {
			k := it.Native.String()
			if !seenCmd[k] {
				seenCmd[k] = true
				out = append(out, it)
			}
			continue
		}
		paths = append(paths, it)
	}
	sort.SliceStable(paths, func(i, j int) bool { return len(paths[i].Path) < len(paths[j].Path) })
	var kept []Item
	for _, it := range paths {
		p := filepath.Clean(it.Path)
		nested := false
		for _, k := range kept {
			kp := filepath.Clean(k.Path)
			if p == kp || strings.HasPrefix(p, kp+string(filepath.Separator)) {
				nested = true
				break
			}
		}
		if !nested {
			kept = append(kept, it)
		}
	}
	return append(kept, out...)
}

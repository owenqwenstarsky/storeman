package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/owenqwenstarsky/storeman/internal/app"
	"github.com/owenqwenstarsky/storeman/internal/catalog"
	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/format"
	"github.com/owenqwenstarsky/storeman/internal/safety"
	"github.com/owenqwenstarsky/storeman/internal/tui"
)

type sweepFlags struct {
	plain  bool
	json   bool
	sel    []string
	expand bool
	del    deleteFlags
}

func newSweepCmd(g *globalFlags) *cobra.Command {
	f := &sweepFlags{}
	cmd := &cobra.Command{
		Use:   "sweep",
		Short: "Check known storage hogs (caches, Xcode, Docker, Trash, ...)",
		Long: `Sweep checks a curated list of places on this OS that commonly use a lot of
space: package manager caches, Xcode and simulators, toolchains, AI models,
Docker, app and browser caches, logs, old installers and the Trash.

Where a tool has its own cleanup command (brew cleanup, docker system prune,
npm cache clean, ...) Storeman runs it instead of deleting files.

Examples:
  storeman sweep                                  interactive
  storeman sweep --plain
  storeman sweep --select safe --dry-run
  storeman sweep --select npm-cache,xcode-deriveddata --delete --trash -y`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := f.del.validate(); err != nil {
				return err
			}
			if f.del.wanted() && len(f.sel) == 0 {
				return fmt.Errorf("--delete needs --select (\"safe\" or location ids from 'storeman catalog')")
			}
			a, err := g.app()
			if err != nil {
				return err
			}
			if !f.plain && !f.json && !f.del.wanted() && interactive() {
				return tui.Run(a, tui.Start{Screen: "sweep"})
			}
			return runSweepPlain(cmd, a, f)
		},
	}
	addOutputFlags(cmd, &f.plain, &f.json)
	cmd.Flags().StringSliceVar(&f.sel, "select", nil, `locations to act on: "safe" (all safe items) and/or catalog ids`)
	cmd.Flags().BoolVar(&f.expand, "expand", false, "list every entry of multi-entry locations")
	addDeleteFlags(cmd, &f.del)
	return cmd
}

func runSweepPlain(cmd *cobra.Command, a *app.App, f *sweepFlags) error {
	ctx, cancel := signalContext()
	defer cancel()
	sw := a.NewSweeper()
	progressLine(func() string {
		return fmt.Sprintf("sweeping… %s measured", format.Bytes(sw.Progress.Bytes.Load()))
	}, func() { sw.Run(ctx) })
	if ctx.Err() != nil {
		return ctx.Err()
	}
	groups := sw.Snapshot()
	out := cmd.OutOrStdout()

	selected, err := selectGroups(groups, f.sel)
	if err != nil {
		return err
	}
	shown := groups
	if len(f.sel) > 0 {
		shown = selected
	}
	if f.json {
		if err := writeJSON(out, sweepJSON(shown, a)); err != nil {
			return err
		}
	} else if !f.del.wanted() || f.plain {
		printSweepTable(out, shown, a, f.expand)
	}
	if !f.del.wanted() {
		return nil
	}
	var items []clean.Item
	for _, g := range selected {
		items = append(items, catalog.Items(g, g.Entries, a.Apparent)...)
	}
	w := out
	if f.json {
		w = cmd.ErrOrStderr()
	}
	return runDelete(ctx, w, a, items, f.del)
}

// selectGroups resolves --select values. "safe" picks every Safe,
// cleanable group; ids pick specific groups (any risk). Info-only groups
// are never selected.
func selectGroups(groups []catalog.Group, sel []string) ([]catalog.Group, error) {
	if len(sel) == 0 {
		return nil, nil
	}
	want := map[string]bool{}
	safe := false
	for _, s := range sel {
		for _, p := range strings.Split(s, ",") {
			p = strings.TrimSpace(p)
			if p == "safe" {
				safe = true
			} else if p != "" {
				want[p] = true
			}
		}
	}
	known := map[string]bool{}
	for _, l := range catalog.Builtin() {
		known[l.ID] = true
	}
	for _, g := range groups {
		known[g.Loc.ID] = true
	}
	for id := range want {
		if !known[id] {
			return nil, fmt.Errorf("unknown location id %q (see 'storeman catalog')", id)
		}
	}
	var out []catalog.Group
	for _, g := range groups {
		if g.Method() == catalog.MethodInfo {
			continue
		}
		if want[g.Loc.ID] || (safe && g.Loc.Risk == safety.Safe) {
			out = append(out, g)
		}
	}
	return out, nil
}

func printSweepTable(w io.Writer, groups []catalog.Group, a *app.App, expand bool) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	var cat catalog.Category
	var total int64
	for _, g := range groups {
		if g.Loc.Category != cat {
			cat = g.Loc.Category
			fmt.Fprintf(tw, "\n%s\t\t\t\t\n", strings.ToUpper(string(cat)))
		}
		size := format.Bytes(g.Bytes(a.Apparent))
		if g.Loc.UpTo {
			size = "≤" + size
		}
		method := g.Method().String()
		if g.Method() != catalog.MethodInfo {
			total += g.Bytes(a.Apparent)
		}
		name := g.Loc.Name
		if len(g.Entries) > 1 {
			name += fmt.Sprintf(" (%d)", len(g.Entries))
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n", size, g.Loc.Risk, method, g.Loc.ID, name)
		if g.Method() == catalog.MethodInfo && g.Loc.Hint != "" {
			fmt.Fprintf(tw, "  \t\t\t\t  manual: %s\n", g.Loc.Hint)
		}
		if expand && len(g.Entries) > 1 {
			for _, e := range g.Entries {
				fmt.Fprintf(tw, "  %s\t\t\t\t  └ %s\n", format.Bytes(e.Bytes(a.Apparent)), a.Tilde(e.Path))
			}
		}
	}
	tw.Flush()
	fmt.Fprintf(w, "\n%d location(s), %s cleanable\n", len(groups), format.Bytes(total))
}

type sweepEntryJSON struct {
	Path  string `json:"path,omitempty"`
	Label string `json:"label"`
	Bytes int64  `json:"bytes"`
	Note  string `json:"note,omitempty"`
}

type sweepGroupJSON struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Category    string           `json:"category"`
	Risk        string           `json:"risk"`
	Method      string           `json:"method"`
	Command     string           `json:"command,omitempty"`
	Hint        string           `json:"hint,omitempty"`
	UpTo        bool             `json:"up_to,omitempty"`
	Description string           `json:"description"`
	Bytes       int64            `json:"bytes"`
	Entries     []sweepEntryJSON `json:"entries"`
}

func sweepJSON(groups []catalog.Group, a *app.App) any {
	out := struct {
		Locations []sweepGroupJSON `json:"locations"`
		SizeMode  string           `json:"size_mode"`
	}{Locations: []sweepGroupJSON{}, SizeMode: a.Cfg.General.SizeMode}
	for _, g := range groups {
		gj := sweepGroupJSON{
			ID: g.Loc.ID, Name: g.Loc.Name, Category: string(g.Loc.Category), Risk: g.Loc.Risk.String(),
			Method: g.Method().String(), UpTo: g.Loc.UpTo, Description: g.Loc.Description, Bytes: g.Bytes(a.Apparent),
		}
		if g.Method() == catalog.MethodInfo {
			gj.Hint = g.Loc.Hint
		}
		if e := g.Entries[0]; e.Native != nil {
			gj.Command = e.Native.String()
		}
		for _, e := range g.Entries {
			gj.Entries = append(gj.Entries, sweepEntryJSON{Path: e.Path, Label: e.Label, Bytes: e.Bytes(a.Apparent), Note: e.Note})
		}
		out.Locations = append(out.Locations, gj)
	}
	return out
}

package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/owenqwenstarsky/storeman/internal/app"
	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/format"
	"github.com/owenqwenstarsky/storeman/internal/hunt"
	"github.com/owenqwenstarsky/storeman/internal/tui"
)

type huntFlags struct {
	olderThan string
	minSize   string
	types     []string
	enable    []string
	exclude   []string
	sortBy    string
	plain     bool
	json      bool
	del       deleteFlags
}

func newHuntCmd(g *globalFlags) *cobra.Command {
	f := &huntFlags{}
	cmd := &cobra.Command{
		Use:   "hunt [roots...]",
		Short: "Find build artifacts (node_modules, target, .venv, ...) in idle projects",
		Long: `Hunt walks your project folders looking for regenerable artifacts such as
node_modules, Rust/Maven target, Gradle build, Python virtualenvs and caches,
Pods, .next and many more. Results are grouped by project, with the time
since you last touched the project's own files.

Examples:
  storeman hunt                         interactive, using config roots (default ~)
  storeman hunt ~/code --older-than 30d
  storeman hunt --type node,rust --plain
  storeman hunt --older-than 14d --delete --trash --yes`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := f.del.validate(); err != nil {
				return err
			}
			a, err := g.app()
			if err != nil {
				return err
			}
			req := app.HuntRequest{Roots: args, Exclude: f.exclude, Only: f.types, Enable: f.enable}
			var olderThan *time.Duration
			if cmd.Flags().Changed("older-than") {
				d, err := format.ParseAge(f.olderThan)
				if err != nil {
					return err
				}
				olderThan = &d
			}
			var minSize *int64
			if cmd.Flags().Changed("min-size") {
				n, err := format.ParseBytes(f.minSize)
				if err != nil {
					return err
				}
				minSize = &n
			}
			if !f.plain && !f.json && !f.del.wanted() && interactive() {
				return tui.Run(a, tui.Start{Screen: "hunt", Hunt: req, OlderThan: olderThan, MinSize: minSize})
			}
			return runHuntPlain(cmd, a, req, f, olderThan, minSize)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&f.olderThan, "older-than", "", "only projects idle at least this long, e.g. 14d, 2w, 3mo, 0 = any (default from config: 14d)")
	fl.StringVar(&f.minSize, "min-size", "", "hide projects whose artifacts total less than this (default from config: 1MiB)")
	fl.StringSliceVarP(&f.types, "type", "t", nil, "only these rule ids or ecosystems (e.g. node,rust,python)")
	fl.StringSliceVar(&f.enable, "enable", nil, "enable rules that are off by default (e.g. dist)")
	fl.StringSliceVar(&f.exclude, "exclude", nil, "additional paths to skip")
	fl.StringVar(&f.sortBy, "sort", "size", "sort by size, age or path")
	addOutputFlags(cmd, &f.plain, &f.json)
	addDeleteFlags(cmd, &f.del)
	return cmd
}

func addOutputFlags(cmd *cobra.Command, plain, json *bool) {
	cmd.Flags().BoolVar(plain, "plain", false, "print a table instead of opening the interactive view")
	cmd.Flags().BoolVar(json, "json", false, "print JSON")
}

func addDeleteFlags(cmd *cobra.Command, d *deleteFlags) {
	cmd.Flags().BoolVar(&d.delete, "delete", false, "delete everything listed (asks trash vs permanent)")
	cmd.Flags().BoolVar(&d.trash, "trash", false, "with --delete: move to the Trash / Recycle Bin")
	cmd.Flags().BoolVar(&d.permanent, "permanent", false, "with --delete: delete permanently")
	cmd.Flags().BoolVarP(&d.yes, "yes", "y", false, "with --delete: don't ask for confirmation")
	cmd.Flags().BoolVar(&d.dryRun, "dry-run", false, "show what would be deleted without deleting")
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

func runHuntPlain(cmd *cobra.Command, a *app.App, req app.HuntRequest, f *huntFlags, olderThan *time.Duration, minSize *int64) error {
	opts, err := a.HuntOptions(req)
	if err != nil {
		return err
	}
	filter := hunt.Filter{OlderThan: a.Cfg.OlderThan(), MinSize: a.Cfg.MinSize(), Apparent: a.Apparent}
	if olderThan != nil {
		filter.OlderThan = *olderThan
	}
	if minSize != nil {
		filter.MinSize = *minSize
	}
	switch f.sortBy {
	case "size":
		filter.Sort = hunt.SortSize
	case "age":
		filter.Sort = hunt.SortAge
	case "path":
		filter.Sort = hunt.SortPath
	default:
		return fmt.Errorf("--sort must be size, age or path")
	}

	ctx, cancel := signalContext()
	defer cancel()
	h := hunt.New(a.FS, opts)
	progressLine(func() string {
		return fmt.Sprintf("hunting… %d dirs, %d projects, %s", h.Progress.Dirs.Load(), len(h.Snapshot()), format.Bytes(h.Progress.Bytes.Load()))
	}, func() { h.Run(ctx) })
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now := time.Now()
	out := cmd.OutOrStdout()
	snap := h.Snapshot()
	projects := filter.Apply(snap, now)
	if f.del.wanted() && filter.OlderThan > 0 {
		// Unattended deletion only touches projects whose idle time is
		// fully known.
		filter.Strict = true
		strict := filter.Apply(snap, now)
		if n := len(projects) - len(strict); n > 0 {
			fmt.Fprintf(cmd.ErrOrStderr(), "Skipping %d project(s) whose last activity could not be fully determined; review them with `storeman hunt` instead.\n", n)
		}
		projects = strict
	}

	if f.json {
		if err := writeJSON(out, huntJSON(projects, filter, h, now, a)); err != nil {
			return err
		}
	} else if !f.del.wanted() || f.plain {
		printHuntTable(out, projects, filter, a, now)
		if n := h.Progress.Errors.Load(); n > 0 {
			fmt.Fprintf(cmd.ErrOrStderr(), "%d path(s) could not be read (permissions). On macOS, granting your terminal Full Disk Access helps.\n", n)
		}
	}
	if !f.del.wanted() {
		return nil
	}
	var items []clean.Item
	for _, p := range projects {
		items = append(items, app.ArtifactItems(p, p.Artifacts, a.Apparent, a.Tilde)...)
	}
	w := out
	if f.json {
		w = cmd.ErrOrStderr()
	}
	return runDelete(ctx, w, a, items, f.del)
}

func printHuntTable(w interface{ Write([]byte) (int, error) }, ps []hunt.Project, f hunt.Filter, a *app.App, now time.Time) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "SIZE\tIDLE\t TYPE\t PATH\t")
	var total int64
	for _, p := range ps {
		total += p.Bytes(f.Apparent)
		idle := "?"
		if !p.LastActivity.IsZero() {
			idle = format.Age(now.Sub(p.LastActivity))
		}
		fmt.Fprintf(tw, "%s\t%s\t %s\t %s\t\n", format.Bytes(p.Bytes(f.Apparent)), idle, strings.Join(p.Ecosystems(), ","), a.Tilde(p.Root))
		for _, art := range p.Artifacts {
			fmt.Fprintf(tw, "%s\t\t \t   └ %s\t\n", format.Bytes(art.Usage.Bytes(f.Apparent)), a.Tilde(art.Path))
		}
	}
	tw.Flush()
	fmt.Fprintf(w, "\n%d project(s), %s total\n", len(ps), format.Bytes(total))
}

type huntArtifactJSON struct {
	Path        string `json:"path"`
	Rule        string `json:"rule"`
	Ecosystem   string `json:"ecosystem"`
	Risk        string `json:"risk"`
	Bytes       int64  `json:"bytes"`
	SharedBytes int64  `json:"shared_bytes"`
	Files       int64  `json:"files"`
}

type huntProjectJSON struct {
	Root           string             `json:"root"`
	Bytes          int64              `json:"bytes"`
	LastActivity   *time.Time         `json:"last_activity"`
	IdleDays       *float64           `json:"idle_days"`
	ActivityApprox bool               `json:"activity_approximate"`
	Ecosystems     []string           `json:"ecosystems"`
	Artifacts      []huntArtifactJSON `json:"artifacts"`
}

func huntJSON(ps []hunt.Project, f hunt.Filter, h *hunt.Hunter, now time.Time, a *app.App) any {
	out := struct {
		Projects   []huntProjectJSON `json:"projects"`
		TotalBytes int64             `json:"total_bytes"`
		SizeMode   string            `json:"size_mode"`
		Errors     int64             `json:"unreadable_paths"`
		ElapsedMS  int64             `json:"elapsed_ms"`
	}{Projects: []huntProjectJSON{}, SizeMode: a.Cfg.General.SizeMode, Errors: h.Progress.Errors.Load(), ElapsedMS: h.Elapsed().Milliseconds()}
	for _, p := range ps {
		pj := huntProjectJSON{Root: p.Root, Bytes: p.Bytes(f.Apparent), Ecosystems: p.Ecosystems(), ActivityApprox: p.ActivityApprox}
		if !p.LastActivity.IsZero() {
			t := p.LastActivity
			days := now.Sub(t).Hours() / 24
			pj.LastActivity, pj.IdleDays = &t, &days
		}
		for _, art := range p.Artifacts {
			pj.Artifacts = append(pj.Artifacts, huntArtifactJSON{
				Path: art.Path, Rule: art.RuleID, Ecosystem: art.Ecosystem, Risk: art.Risk.String(),
				Bytes: art.Usage.Bytes(f.Apparent), SharedBytes: art.Usage.Shared, Files: art.Usage.Files,
			})
		}
		out.TotalBytes += pj.Bytes
		out.Projects = append(out.Projects, pj)
	}
	return out
}

package cli

import (
	"fmt"
	"path/filepath"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/owenqwenstarsky/storeman/internal/format"
	"github.com/owenqwenstarsky/storeman/internal/scan"
	"github.com/owenqwenstarsky/storeman/internal/tui"
)

func newExploreCmd(g *globalFlags) *cobra.Command {
	var plain, asJSON bool
	var top int
	cmd := &cobra.Command{
		Use:   "explore [path]",
		Short: "Browse a folder tree by size (default: your home folder)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			path := a.Home
			if len(args) == 1 {
				path = a.Expand(args[0])
			}
			if !plain && !asJSON && interactive() {
				return tui.Run(a, tui.Start{Screen: "explore", Path: path})
			}
			ctx, cancel := signalContext()
			defer cancel()
			tree := scan.NewTree(path, a.Cfg.SmallFileThreshold())
			progressLine(func() string {
				return fmt.Sprintf("scanning… %d files, %s", tree.Progress.Files.Load(), format.Bytes(tree.Progress.Bytes.Load()))
			}, func() { tree.Scan(ctx, a.FS, a.ScanOptions()) })
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := tree.Root.Err(); err != nil {
				return err
			}
			children := tree.Root.SortedChildren(a.Apparent)
			if top > 0 && len(children) > top {
				children = children[:top]
			}
			out := cmd.OutOrStdout()
			if asJSON {
				type child struct {
					Path  string `json:"path"`
					Dir   bool   `json:"dir"`
					Bytes int64  `json:"bytes"`
					Files int64  `json:"files"`
				}
				res := struct {
					Path     string  `json:"path"`
					Bytes    int64   `json:"bytes"`
					Files    int64   `json:"files"`
					Children []child `json:"children"`
					Errors   int64   `json:"unreadable_paths"`
				}{Path: path, Bytes: tree.Root.Bytes(a.Apparent), Files: tree.Root.FileCount(), Children: []child{}, Errors: tree.Progress.Errors.Load()}
				for _, c := range children {
					res.Children = append(res.Children, child{Path: c.Path(), Dir: c.IsDir, Bytes: c.Bytes(a.Apparent), Files: c.FileCount()})
				}
				return writeJSON(out, res)
			}
			total := tree.Root.Bytes(a.Apparent)
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', tabwriter.AlignRight)
			for _, c := range children {
				pct := 0.0
				if total > 0 {
					pct = float64(c.Bytes(a.Apparent)) / float64(total) * 100
				}
				name := c.Name
				if c.IsDir {
					name += string(filepath.Separator)
				}
				fmt.Fprintf(tw, "%s\t%.1f%%\t %s\t\n", format.Bytes(c.Bytes(a.Apparent)), pct, name)
			}
			tw.Flush()
			fmt.Fprintf(out, "\n%s  %s total, %d files (%s)\n", a.Tilde(path), format.Bytes(total), tree.Root.FileCount(), tree.Elapsed().Round(1e8))
			return nil
		},
	}
	addOutputFlags(cmd, &plain, &asJSON)
	cmd.Flags().IntVar(&top, "top", 25, "with --plain/--json: number of entries to show (0 = all)")
	return cmd
}

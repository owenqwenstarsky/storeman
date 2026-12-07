package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/owenqwenstarsky/storeman/internal/catalog"
	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/config"
	"github.com/owenqwenstarsky/storeman/internal/format"
	"github.com/owenqwenstarsky/storeman/internal/hunt"
)

func newRulesCmd(g *globalFlags) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "rules",
		Short: "List the artifact rules used by hunt",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			rules, err := a.Cfg.HuntRules()
			if err != nil {
				return err
			}
			active := map[string]bool{}
			for _, r := range hunt.Select(rules, a.Cfg.Hunt.EnableRules, a.Cfg.Hunt.DisableRules, nil) {
				active[r.ID] = true
			}
			out := cmd.OutOrStdout()
			if asJSON {
				type rj struct {
					ID            string   `json:"id"`
					Ecosystem     string   `json:"ecosystem"`
					Names         []string `json:"names,omitempty"`
					ParentMarkers []string `json:"parent_markers,omitempty"`
					InsideMarkers []string `json:"inside_markers,omitempty"`
					Risk          string   `json:"risk"`
					Enabled       bool     `json:"enabled"`
					Description   string   `json:"description"`
				}
				var list []rj
				for _, r := range rules {
					list = append(list, rj{r.ID, r.Ecosystem, r.Names, r.ParentMarkers, r.InsideMarkers, r.Risk.String(), active[r.ID], r.Description})
				}
				return writeJSON(out, list)
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tECOSYSTEM\tRISK\tON\tMATCHES")
			for _, r := range rules {
				on := "yes"
				if !active[r.ID] {
					on = "no"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.ID, r.Ecosystem, r.Risk, on, describeRule(r.Names, r.ParentMarkers, r.InsideMarkers))
			}
			return tw.Flush()
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func describeRule(names, parent, inside []string) string {
	var s string
	if len(names) > 0 {
		s = strings.Join(names, " ")
	} else {
		s = "any folder"
	}
	if len(inside) > 0 {
		s += " containing " + strings.Join(inside, "|")
	}
	if len(parent) > 0 {
		s += " next to " + strings.Join(parent, "|")
	}
	return s
}

func newCatalogCmd(g *globalFlags) *cobra.Command {
	var asJSON, allOS bool
	cmd := &cobra.Command{
		Use:   "catalog",
		Short: "List the known storage locations sweep checks on this OS",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := g.app()
			if err != nil {
				return err
			}
			var locs []catalog.Location
			for _, l := range a.Cfg.Locations() {
				if allOS || l.AppliesTo(runtime.GOOS) {
					locs = append(locs, l)
				}
			}
			out := cmd.OutOrStdout()
			if asJSON {
				type lj struct {
					ID          string              `json:"id"`
					Name        string              `json:"name"`
					Category    string              `json:"category"`
					Risk        string              `json:"risk"`
					Command     string              `json:"command,omitempty"`
					Hint        string              `json:"hint,omitempty"`
					Paths       map[string][]string `json:"paths"`
					Description string              `json:"description"`
				}
				var list []lj
				for _, l := range locs {
					c := ""
					if l.Native != nil {
						c = l.Native.String()
					} else if l.ChildNative != nil {
						c = l.ChildNative.String()
					}
					list = append(list, lj{l.ID, l.Name, string(l.Category), l.Risk.String(), c, l.Hint, l.Paths, l.Description})
				}
				return writeJSON(out, list)
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tRISK\tCLEANUP\tNAME")
			for _, l := range locs {
				how := "delete"
				switch {
				case l.Admin || l.Hint != "" && l.Native == nil:
					how = "manual"
				case l.Native != nil:
					how = commandName(l.Native)
				case l.ChildNative != nil:
					how = commandName(l.ChildNative)
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", l.ID, l.Risk, how, l.Name)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON (includes path templates)")
	cmd.Flags().BoolVar(&allOS, "all-os", false, "include locations for other operating systems")
	return cmd
}

func commandName(c *clean.Command) string {
	s := c.Name
	for _, a := range c.Args {
		if strings.HasPrefix(a, "-") || strings.Contains(a, "{") {
			break
		}
		s += " " + a
		if len(s) > 24 {
			break
		}
	}
	return s
}

func newConfigCmd(g *globalFlags) *cobra.Command {
	cmd := &cobra.Command{Use: "config", Short: "Manage the configuration file"}
	var force bool
	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Write a commented default config file",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := g.configPath
			if path == "" {
				path = config.Path()
			}
			if _, err := os.Stat(path); err == nil && !force {
				return fmt.Errorf("%s already exists (use --force to overwrite)", path)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(config.Template), 0o644); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Wrote", path)
			return nil
		},
	}
	initCmd.Flags().BoolVar(&force, "force", false, "overwrite an existing file")
	cmd.AddCommand(initCmd,
		&cobra.Command{
			Use:   "path",
			Short: "Print the config file path",
			Args:  cobra.NoArgs,
			Run: func(cmd *cobra.Command, _ []string) {
				p := g.configPath
				if p == "" {
					p = config.Path()
				}
				fmt.Fprintln(cmd.OutOrStdout(), p)
			},
		},
		&cobra.Command{
			Use:   "show",
			Short: "Print the config file (or the defaults if none exists)",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				p := g.configPath
				if p == "" {
					p = config.Path()
				}
				b, err := os.ReadFile(p)
				if errors.Is(err, fs.ErrNotExist) {
					fmt.Fprintf(cmd.OutOrStdout(), "# %s does not exist; showing defaults\n%s", p, config.Template)
					return nil
				}
				if err != nil {
					return err
				}
				_, err = cmd.OutOrStdout().Write(b)
				return err
			},
		},
	)
	return cmd
}

func newHistoryCmd() *cobra.Command {
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "history",
		Short: "Show what Storeman has cleaned",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			entries, err := clean.ReadHistory(config.HistoryPath(), limit)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				if entries == nil {
					entries = []clean.HistoryEntry{}
				}
				return writeJSON(out, entries)
			}
			if len(entries) == 0 {
				fmt.Fprintln(out, "No history yet.")
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "TIME\tMETHOD\tSIZE\tWHAT\tRESULT")
			for _, e := range entries {
				what := e.Path
				if e.Command != "" {
					what = e.Command
				}
				res := "ok"
				if e.Error != "" {
					res = "error: " + e.Error
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.Time.Local().Format("2006-01-02 15:04"), e.Method, format.Bytes(e.Bytes), what, res)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 50, "number of entries (0 = all)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

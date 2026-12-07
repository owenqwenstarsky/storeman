// Package cli defines Storeman's command-line interface.
package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/owenqwenstarsky/storeman/internal/app"
	"github.com/owenqwenstarsky/storeman/internal/config"
	"github.com/owenqwenstarsky/storeman/internal/tui"
)

// Version is set at build time with -ldflags "-X .../cli.Version=v1.2.3".
var Version = "dev"

type globalFlags struct {
	configPath string
	threads    int
	apparent   bool
}

// NewRoot builds the root command.
func NewRoot() *cobra.Command {
	g := &globalFlags{}
	root := &cobra.Command{
		Use:   "storeman",
		Short: "Find and reclaim disk space",
		Long: `Storeman finds what is using your disk and helps you clean it up.

  storeman            open the interactive home screen
  storeman hunt       find build folders (node_modules, target, .venv, ...) in idle projects
  storeman sweep      check known storage hogs (caches, Xcode, Docker, Trash, ...)
  storeman explore    browse a folder tree by size

Every listing command opens an interactive view in a terminal. Add --plain
or --json (or pipe the output) for scriptable output.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !interactive() {
				return cmd.Help()
			}
			a, err := g.app()
			if err != nil {
				return err
			}
			return tui.Run(a, tui.Start{Screen: "home"})
		},
	}
	root.PersistentFlags().StringVar(&g.configPath, "config", "", "config file (default "+config.Path()+")")
	root.PersistentFlags().IntVar(&g.threads, "threads", 0, "scanner threads (0 = auto)")
	root.PersistentFlags().BoolVar(&g.apparent, "apparent", false, "show apparent file sizes instead of disk usage")

	root.AddCommand(
		newHuntCmd(g),
		newSweepCmd(g),
		newExploreCmd(g),
		newRulesCmd(g),
		newCatalogCmd(g),
		newConfigCmd(g),
		newHistoryCmd(),
		&cobra.Command{
			Use:   "version",
			Short: "Print the version",
			Args:  cobra.NoArgs,
			Run:   func(cmd *cobra.Command, _ []string) { fmt.Fprintln(cmd.OutOrStdout(), "storeman", Version) },
		},
	)
	return root
}

func (g *globalFlags) app() (*app.App, error) {
	cfg, err := config.Load(g.configPath)
	if err != nil {
		return nil, err
	}
	if g.threads > 0 {
		cfg.General.Threads = g.threads
	}
	if g.apparent {
		cfg.General.SizeMode = "apparent"
	}
	return app.New(cfg), nil
}

// Execute runs the CLI.
func Execute() int {
	if err := NewRoot().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "storeman:", err)
		return 1
	}
	return 0
}

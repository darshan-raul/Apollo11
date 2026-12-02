package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/darshan-raul/Apollo11/cli/internal/config"
	"github.com/darshan-raul/Apollo11/cli/internal/runner"
)

// Populated at build time via -ldflags when desired.
var (
	Version = "0.1.0-dev"
	Commit  = "local"
)

type appContext struct {
	repoFlag string
	dryRun   bool
	verbose  bool
}

func (a *appContext) runner() *runner.Runner {
	return runner.New(a.dryRun, a.verbose)
}

func (a *appContext) statePath() string {
	p, err := config.StateFilePath()
	if err != nil {
		return ""
	}
	return p
}

func (a *appContext) loadState() config.State {
	sp := a.statePath()
	if sp == "" {
		return config.State{}
	}
	st, err := config.Load(sp)
	if err != nil {
		return config.State{}
	}
	return st
}

func (a *appContext) saveState(mut func(*config.State)) {
	if a.dryRun {
		return
	}
	sp := a.statePath()
	if sp == "" {
		return
	}
	st, _ := config.Load(sp)
	mut(&st)
	_ = config.Save(sp, st)
}

func (a *appContext) resolveRepo() (string, error) {
	cwd, _ := os.Getwd()
	repoPath, ok := config.ResolveRepo(a.repoFlag, cwd, a.statePath())
	if !ok {
		return "", fmt.Errorf(
			"Apollo11 repository not found (checked %q). Run `apollo init` to clone it or pass `--repo <path>`",
			repoPath,
		)
	}
	return repoPath, nil
}

func newRootCmd() *cobra.Command {
	app := &appContext{}

	root := &cobra.Command{
		Use:   "apollo",
		Short: "Glass-box lab companion CLI for the Apollo 11 Kubernetes course",
		Long: "apollo orchestrates host readiness checks, repository sync, kind cluster lifecycle,\n" +
			"and clean stage switching across Apollo 11 — echoing every underlying command so\n" +
			"you always see the exact kind, kubectl, helm, and bash invocations.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	pf := root.PersistentFlags()
	pf.StringVar(&app.repoFlag, "repo", "", "Path to Apollo11 repository checkout (auto-detected if omitted)")
	pf.BoolVar(&app.dryRun, "dry-run", false, "Print exact commands that would run without mutating anything")
	pf.BoolVarP(&app.verbose, "verbose", "v", false, "Show extended diagnostic details")

	root.AddCommand(
		newVersionCmd(),
		newDoctorCmd(app),
		newInitCmd(app),
		newClusterCmd(app),
		newStageCmd(app),
		newStatusCmd(app),
	)

	return root
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print apollo CLI version information",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("apollo %s (%s)\n", Version, Commit)
		},
	}
}

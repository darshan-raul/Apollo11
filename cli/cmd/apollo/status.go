package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darshan-raul/Apollo11/cli/internal/cluster"
	"github.com/darshan-raul/Apollo11/cli/internal/config"
	"github.com/darshan-raul/Apollo11/cli/internal/ui"
)

func newStatusCmd(app *appContext) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Summarize workspace repo, kind cluster health, and active Apollo stage",
		Run: func(cmd *cobra.Command, args []string) {
			ui.Header(os.Stdout, "Apollo 11 Lab Status")

			cwd, _ := os.Getwd()
			repoPath, repoOK := config.ResolveRepo(app.repoFlag, cwd, app.statePath())
			if repoOK {
				ui.OK(os.Stdout, "Repository", repoPath)
			} else {
				ui.Warn(os.Stdout, "Repository", fmt.Sprintf("not initialized (%s)", repoPath), "Run `apollo init`")
			}

			st := app.loadState()
			if st.ActiveStage != "" {
				ui.OK(os.Stdout, "Active stage", st.ActiveStage)
			} else {
				ui.Warn(os.Stdout, "Active stage", "none recorded", "Run `apollo stage up stage1`")
			}

			cs := cluster.Inspect(cmd.Context())
			if cs.Exists {
				ui.OK(os.Stdout, "Kind cluster", fmt.Sprintf("%s (%s · %s)", cluster.ClusterName, cs.Profile, cluster.KubeContext))
				if strings.TrimSpace(cs.NodesRaw) != "" {
					fmt.Fprintf(os.Stdout, "\n%s\n", cs.NodesRaw)
				}
			} else {
				ui.Warn(os.Stdout, "Kind cluster", "stopped", "Run `apollo cluster up`")
			}
		},
	}
}

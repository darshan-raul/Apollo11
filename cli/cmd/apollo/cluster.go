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

func newClusterCmd(app *appContext) *cobra.Command {
	clusterCmd := &cobra.Command{
		Use:   "cluster",
		Short: "Create, inspect, or delete the local Apollo 11 kind cluster",
	}

	var single bool
	upCmd := &cobra.Command{
		Use:   "up",
		Short: "Create the apollo11 kind cluster using stages/ignition/kind-config*.yaml",
		RunE: func(cmd *cobra.Command, args []string) error {
			repoDir, err := app.resolveRepo()
			if err != nil {
				return err
			}

			r := app.runner()
			profile := "multi-node"
			if single {
				profile = "single-node"
			}

			ui.Header(os.Stdout, fmt.Sprintf("Kind Cluster Setup (%s)", profile))
			created, err := cluster.Up(cmd.Context(), r, repoDir, single)
			if err != nil {
				return err
			}

			app.saveState(func(st *config.State) {
				st.RepoPath = repoDir
				st.ClusterProfile = profile
				if st.ActiveStage == "" {
					st.ActiveStage = "ignition"
				}
			})

			if !created && !app.dryRun {
				ui.OK(os.Stdout, "Cluster already up", cluster.KubeContext)
				return nil
			}
			ui.OK(os.Stdout, "Cluster ready", cluster.KubeContext)
			return nil
		},
	}
	upCmd.Flags().BoolVar(&single, "single", false, "Use stages/ignition/kind-config-single.yaml (low-RAM mode)")

	downCmd := &cobra.Command{
		Use:   "down",
		Short: "Delete the local apollo11 kind cluster",
		RunE: func(cmd *cobra.Command, args []string) error {
			ui.Header(os.Stdout, "Deleting Kind Cluster")
			if err := cluster.Down(cmd.Context(), app.runner()); err != nil {
				return err
			}
			app.saveState(func(st *config.State) {
				st.ClusterProfile = ""
				if st.ActiveStage != "eks" && st.ActiveStage != "launchpad" {
					st.ActiveStage = ""
				}
			})
			ui.OK(os.Stdout, "Cluster deleted", cluster.ClusterName)
			return nil
		},
	}

	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Show kind cluster status and Kubernetes nodes",
		Run: func(cmd *cobra.Command, args []string) {
			ui.Header(os.Stdout, "Kind Cluster Status")
			st := cluster.Inspect(cmd.Context())
			if !st.Exists {
				ui.Warn(os.Stdout, cluster.ClusterName, "not running", "Run `apollo cluster up` to create it")
				return
			}
			ui.OK(os.Stdout, cluster.ClusterName, fmt.Sprintf("running (%s · context %s)", st.Profile, cluster.KubeContext))
			if strings.TrimSpace(st.NodesRaw) != "" {
				fmt.Fprintf(os.Stdout, "\n%s\n", st.NodesRaw)
			}
		},
	}

	clusterCmd.AddCommand(upCmd, downCmd, statusCmd)
	return clusterCmd
}

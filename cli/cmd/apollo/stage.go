package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darshan-raul/Apollo11/cli/internal/cluster"
	"github.com/darshan-raul/Apollo11/cli/internal/config"
	"github.com/darshan-raul/Apollo11/cli/internal/stage"
	"github.com/darshan-raul/Apollo11/cli/internal/ui"
)

func newStageCmd(app *appContext) *cobra.Command {
	stageCmd := &cobra.Command{
		Use:   "stage",
		Short: "List, deploy, switch, verify, lab-test, or tear down course stages",
	}

	stageCmd.AddCommand(
		newStageListCmd(app),
		newStageUpCmd(app),
		newStageSwitchCmd(app),
		newStageVerifyCmd(app),
		newStageLabCmd(app),
		newStageDownCmd(app),
	)

	return stageCmd
}

func newStageListCmd(app *appContext) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all Apollo 11 stages and discovered scripts/labs",
		RunE: func(cmd *cobra.Command, args []string) error {
			repoDir, err := app.resolveRepo()
			if err != nil {
				return err
			}
			st := app.loadState()
			defs := stage.Discover(repoDir)

			ui.Header(os.Stdout, "Apollo 11 Curriculum Stages")
			rows := make([][]string, 0, len(defs))
			for _, d := range defs {
				marker := " "
				if st.ActiveStage == d.ID {
					marker = "▶"
				}
				var caps []string
				if d.ApplyScript != "" {
					caps = append(caps, "apply")
				}
				if d.BuildScript != "" {
					caps = append(caps, "build")
				}
				if d.VerifyScript != "" {
					caps = append(caps, "verify")
				}
				if d.VerifyTLSScript != "" {
					caps = append(caps, "tls")
				}
				if len(d.Labs) > 0 {
					caps = append(caps, fmt.Sprintf("%d labs", len(d.Labs)))
				}
				status := "planned"
				if len(caps) > 0 {
					status = strings.Join(caps, ", ")
				} else if d.DirPresent {
					status = "docs / manifests"
				}
				rows = append(rows, []string{
					marker + " " + d.ID,
					d.Name,
					d.Description,
					status,
				})
			}

			ui.PrintTable(os.Stdout, []string{"Stage", "Title", "Topic", "Scripts"}, rows)
			return nil
		},
	}
}

func bringUpStage(ctx context.Context, app *appContext, repoDir string, target stage.Definition, skipBuild, single bool) error {
	r := app.runner()

	if target.ID != "launchpad" && target.ID != "eks" {
		if _, err := cluster.Up(ctx, r, repoDir, single); err != nil {
			return fmt.Errorf("ensure kind cluster: %w", err)
		}
	}

	if target.ID == "ignition" {
		if target.VerifyScript != "" {
			if err := r.RunScript(ctx, repoDir, target.VerifyScript); err != nil {
				return err
			}
		}
		app.saveState(func(st *config.State) {
			st.RepoPath = repoDir
			st.ActiveStage = target.ID
		})
		return nil
	}

	if !target.DirPresent || target.ApplyScript == "" {
		return fmt.Errorf("stage %q does not yet have an automated apply script in stages/%s/scripts/", target.ID, target.ID)
	}

	if !skipBuild && target.BuildScript != "" {
		if err := r.RunScript(ctx, repoDir, target.BuildScript); err != nil {
			return fmt.Errorf("build-images failed: %w", err)
		}
	}

	if err := r.RunScript(ctx, repoDir, target.ApplyScript); err != nil {
		return fmt.Errorf("apply failed: %w", err)
	}

	app.saveState(func(st *config.State) {
		st.RepoPath = repoDir
		st.ActiveStage = target.ID
	})
	return nil
}

func newStageUpCmd(app *appContext) *cobra.Command {
	var skipBuild bool
	var single bool

	cmd := &cobra.Command{
		Use:   "up <stage>",
		Short: "Build images (if present) and apply a stage",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repoDir, err := app.resolveRepo()
			if err != nil {
				return err
			}
			target, err := stage.Find(repoDir, args[0])
			if err != nil {
				return err
			}

			ui.Header(os.Stdout, fmt.Sprintf("Deploying %s (%s)", target.Name, target.ID))
			if err := bringUpStage(cmd.Context(), app, repoDir, target, skipBuild, single); err != nil {
				return err
			}
			ui.OK(os.Stdout, target.ID+" applied", "Run `apollo stage verify "+target.ID+"` to validate")
			return nil
		},
	}

	cmd.Flags().BoolVar(&skipBuild, "skip-build", false, "Skip build-images.sh step")
	cmd.Flags().BoolVar(&single, "single", false, "Use single-node kind config if creating the cluster")
	return cmd
}

func newStageSwitchCmd(app *appContext) *cobra.Command {
	var skipBuild bool
	var single bool

	cmd := &cobra.Command{
		Use:   "switch <stage>",
		Short: "Cleanly tear down the currently active stage and deploy the target stage",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repoDir, err := app.resolveRepo()
			if err != nil {
				return err
			}
			target, err := stage.Find(repoDir, args[0])
			if err != nil {
				return err
			}

			st := app.loadState()
			r := app.runner()
			ui.Header(os.Stdout, fmt.Sprintf("Switching to %s (%s)", target.Name, target.ID))

			if st.ActiveStage != "" && st.ActiveStage != target.ID {
				if prev, pErr := stage.Find(repoDir, st.ActiveStage); pErr == nil && prev.TeardownScript != "" {
					ui.Subtext(os.Stdout, fmt.Sprintf("Cleaning up active stage %s first...", prev.ID))
					if err := r.RunScript(cmd.Context(), repoDir, prev.TeardownScript); err != nil {
						return fmt.Errorf("teardown %s failed: %w", prev.ID, err)
					}
				}
			} else if st.ActiveStage == "" {
				ui.Subtext(os.Stdout, "No active stage recorded in ~/.apollo11/state.json; proceeding directly to apply.")
			}

			if err := bringUpStage(cmd.Context(), app, repoDir, target, skipBuild, single); err != nil {
				return err
			}
			ui.OK(os.Stdout, "Switched to "+target.ID, "Run `apollo stage verify "+target.ID+"`")
			return nil
		},
	}

	cmd.Flags().BoolVar(&skipBuild, "skip-build", false, "Skip build-images.sh step")
	cmd.Flags().BoolVar(&single, "single", false, "Use single-node kind config if creating the cluster")
	return cmd
}

func newStageVerifyCmd(app *appContext) *cobra.Command {
	var includeTLS bool

	cmd := &cobra.Command{
		Use:   "verify <stage>",
		Short: "Run stage acceptance verification script(s)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repoDir, err := app.resolveRepo()
			if err != nil {
				return err
			}
			target, err := stage.Find(repoDir, args[0])
			if err != nil {
				return err
			}
			if target.VerifyScript == "" {
				return fmt.Errorf("no verify.sh found for %s", target.ID)
			}

			r := app.runner()
			ui.Header(os.Stdout, fmt.Sprintf("Verifying %s (%s)", target.Name, target.ID))
			if err := r.RunScript(cmd.Context(), repoDir, target.VerifyScript); err != nil {
				return err
			}

			if target.VerifyTLSScript != "" && (includeTLS || app.verbose) {
				if err := r.RunScript(cmd.Context(), repoDir, target.VerifyTLSScript); err != nil {
					return err
				}
			}
			ui.OK(os.Stdout, target.ID+" verified", "")
			return nil
		},
	}

	cmd.Flags().BoolVar(&includeTLS, "tls", false, "Also run verify-tls.sh when present")
	return cmd
}

func newStageLabCmd(app *appContext) *cobra.Command {
	return &cobra.Command{
		Use:   "lab <stage> [lab-name]",
		Short: "List or execute interactive stage lab scripts (fault-drill, slo-lab, scaling-lab, etc.)",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			repoDir, err := app.resolveRepo()
			if err != nil {
				return err
			}
			target, err := stage.Find(repoDir, args[0])
			if err != nil {
				return err
			}
			names := target.SortedLabNames()
			if len(args) == 1 {
				ui.Header(os.Stdout, fmt.Sprintf("Available Labs in %s", target.ID))
				if len(names) == 0 {
					ui.Warn(os.Stdout, target.ID, "no standalone lab scripts found", "")
					return nil
				}
				for _, n := range names {
					ui.OK(os.Stdout, n, target.Labs[n])
				}
				return nil
			}

			labName := strings.TrimSuffix(args[1], ".sh")
			scriptRel, ok := target.Labs[labName]
			if !ok {
				return fmt.Errorf("unknown lab %q for %s (available: %s)", labName, target.ID, strings.Join(names, ", "))
			}
			ui.Header(os.Stdout, fmt.Sprintf("Running %s lab: %s", target.ID, labName))
			return app.runner().RunScript(cmd.Context(), repoDir, scriptRel)
		},
	}
}

func newStageDownCmd(app *appContext) *cobra.Command {
	return &cobra.Command{
		Use:   "down <stage>",
		Short: "Run a stage's teardown script cleanly",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repoDir, err := app.resolveRepo()
			if err != nil {
				return err
			}
			target, err := stage.Find(repoDir, args[0])
			if err != nil {
				return err
			}
			if target.TeardownScript == "" {
				return fmt.Errorf("no teardown script found for %s", target.ID)
			}

			ui.Header(os.Stdout, fmt.Sprintf("Tearing down %s", target.ID))
			if err := app.runner().RunScript(cmd.Context(), repoDir, target.TeardownScript); err != nil {
				return err
			}
			app.saveState(func(st *config.State) {
				if st.ActiveStage == target.ID {
					st.ActiveStage = ""
				}
			})
			ui.OK(os.Stdout, target.ID+" removed", "")
			return nil
		},
	}
}

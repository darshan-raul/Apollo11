package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/darshan-raul/Apollo11/cli/internal/config"
	"github.com/darshan-raul/Apollo11/cli/internal/ui"
)

func newInitCmd(app *appContext) *cobra.Command {
	var (
		dir     string
		gitURL  string
		pull    bool
		runPrep bool
	)

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Clone or bind the Apollo11 repository and save local lab workspace state",
		RunE: func(cmd *cobra.Command, args []string) error {
			target := dir
			if target == "" && app.repoFlag != "" {
				target = app.repoFlag
			}
			if target == "" {
				cwd, _ := os.Getwd()
				if found := config.FindRepoFromCwd(cwd); found != "" {
					target = found
				} else {
					def, err := config.DefaultRepoDir()
					if err != nil {
						return err
					}
					target = def
				}
			}

			absTarget, err := filepath.Abs(target)
			if err != nil {
				return err
			}

			r := app.runner()
			ui.Header(os.Stdout, "Initializing Apollo 11 Workspace")

			if config.IsApolloRepo(absTarget) {
				ui.OK(os.Stdout, "Repository found", absTarget)
				if pull {
					if err := r.Run(cmd.Context(), absTarget, "git", "pull", "--ff-only"); err != nil {
						return fmt.Errorf("git pull failed: %w", err)
					}
				}
			} else {
				if !app.dryRun {
					if err := os.MkdirAll(filepath.Dir(absTarget), 0o755); err != nil {
						return err
					}
				}
				if err := r.Run(cmd.Context(), "", "git", "clone", gitURL, absTarget); err != nil {
					return fmt.Errorf("git clone failed: %w", err)
				}
			}

			if runPrep {
				if err := r.RunScript(cmd.Context(), absTarget, "prep.sh"); err != nil {
					return fmt.Errorf("prep.sh failed: %w", err)
				}
			}

			app.saveState(func(st *config.State) {
				st.RepoPath = absTarget
			})

			ui.OK(os.Stdout, "Workspace linked", absTarget)
			ui.Subtext(os.Stdout, "Next: run `apollo doctor` then `apollo cluster up`")
			return nil
		},
	}

	cmd.Flags().StringVar(&dir, "dir", "", "Target directory for Apollo11 checkout (default: cwd if inside repo, else ~/.apollo11/Apollo11)")
	cmd.Flags().StringVar(&gitURL, "url", config.DefaultGitURL, "Git repository URL to clone")
	cmd.Flags().BoolVar(&pull, "pull", false, "Run `git pull --ff-only` if repo already exists")
	cmd.Flags().BoolVar(&runPrep, "prep", false, "Also run `./prep.sh` to install toolchain binaries via mise")

	return cmd
}

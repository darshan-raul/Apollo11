package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/darshan-raul/Apollo11/cli/internal/doctor"
	"github.com/darshan-raul/Apollo11/cli/internal/ui"
)

func newDoctorCmd(app *appContext) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Verify Docker, CLI tools, host ports, and /etc/hosts readiness",
		RunE: func(cmd *cobra.Command, args []string) error {
			ui.Header(os.Stdout, "Apollo 11 Host Readiness")
			results, ok := doctor.RunAll(cmd.Context())

			lastCat := ""
			for _, res := range results {
				if res.Category != lastCat {
					fmt.Fprintf(os.Stdout, "\n%s\n", ui.Badge(res.Category))
					lastCat = res.Category
				}
				switch res.Status {
				case doctor.StatusOK:
					ui.OK(os.Stdout, res.Name, res.Detail)
				case doctor.StatusWarn:
					ui.Warn(os.Stdout, res.Name, res.Detail, res.FixHint)
				case doctor.StatusFail:
					ui.Fail(os.Stdout, res.Name, res.Detail, res.FixHint)
				}
			}

			fmt.Println()
			if !ok {
				return fmt.Errorf("one or more required checks failed — resolve the ✗ items above and re-run `apollo doctor`")
			}
			ui.OK(os.Stdout, "Environment ready", "Run `apollo init` and `apollo cluster up` to launch Ignition")
			return nil
		},
	}
}

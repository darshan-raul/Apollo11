package runner

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Runner executes shell scripts and CLI commands transparently.
// Every command is echoed ("-> ...") before running or skipped cleanly in DryRun mode.
type Runner struct {
	DryRun  bool
	Verbose bool
	Out     io.Writer
	Err     io.Writer
}

// New returns a Runner wired to os.Stdout and os.Stderr.
func New(dryRun, verbose bool) *Runner {
	return &Runner{
		DryRun:  dryRun,
		Verbose: verbose,
		Out:     os.Stdout,
		Err:     os.Stderr,
	}
}

func (r *Runner) out() io.Writer {
	if r.Out != nil {
		return r.Out
	}
	return os.Stdout
}

func (r *Runner) errOut() io.Writer {
	if r.Err != nil {
		return r.Err
	}
	return os.Stderr
}

// FormatCommand produces a readable single-line representation of cmd + args.
func FormatCommand(dir, name string, args ...string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, name)
	for _, a := range args {
		if strings.ContainsAny(a, " \t\n\"'") {
			parts = append(parts, fmt.Sprintf("%q", a))
		} else {
			parts = append(parts, a)
		}
	}
	cmdStr := strings.Join(parts, " ")
	if dir != "" {
		return fmt.Sprintf("[%s] %s", dir, cmdStr)
	}
	return cmdStr
}

// Run echoes the command and executes it synchronously unless DryRun is true.
func (r *Runner) Run(ctx context.Context, dir, name string, args ...string) error {
	prefix := "→"
	if r.DryRun {
		prefix = "→ [dry-run]"
	}
	fmt.Fprintf(r.out(), "%s %s\n", prefix, FormatCommand(dir, name, args...))
	if r.DryRun {
		return nil
	}

	cmd := exec.CommandContext(ctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = r.out()
	cmd.Stderr = r.errOut()
	return cmd.Run()
}

// RunScript echoes and executes a bash script relative to repoDir.
func (r *Runner) RunScript(ctx context.Context, repoDir, relScriptPath string, args ...string) error {
	scriptAbs := filepath.Join(repoDir, relScriptPath)
	allArgs := append([]string{relScriptPath}, args...)
	if !r.DryRun {
		if _, err := os.Stat(scriptAbs); err != nil {
			return fmt.Errorf("script not found: %s (%w)", scriptAbs, err)
		}
	}
	return r.Run(ctx, repoDir, "bash", allArgs...)
}

// Capture runs a quiet helper probe without echoing and returns trimmed stdout.
func Capture(ctx context.Context, dir, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			return "", err
		}
		return "", fmt.Errorf("%w: %s", err, msg)
	}
	return strings.TrimSpace(out.String()), nil
}

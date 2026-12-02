package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDryRunEchoesWithoutExecuting(t *testing.T) {
	var out, errBuf bytes.Buffer
	r := &Runner{
		DryRun: true,
		Out:    &out,
		Err:    &errBuf,
	}

	// Use a command that would fail if actually executed
	err := r.Run(context.Background(), "/tmp/repo", "false", "--never-runs", "with spaces")
	if err != nil {
		t.Fatalf("dry-run should never fail: %v", err)
	}

	printed := out.String()
	if !strings.Contains(printed, "[dry-run]") || !strings.Contains(printed, "[/tmp/repo] false --never-runs \"with spaces\"") {
		t.Fatalf("unexpected dry-run output: %q", printed)
	}
}

func TestRunScriptExecutesAndStreams(t *testing.T) {
	tmp := t.TempDir()
	scriptPath := filepath.Join(tmp, "stages", "stage1", "scripts", "verify.sh")
	if err := os.MkdirAll(filepath.Dir(scriptPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scriptPath, []byte("#!/usr/bin/env bash\necho hello-apollo\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	r := &Runner{DryRun: false, Out: &out, Err: &errBuf}
	if err := r.RunScript(context.Background(), tmp, "stages/stage1/scripts/verify.sh"); err != nil {
		t.Fatalf("RunScript failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "bash stages/stage1/scripts/verify.sh") || !strings.Contains(got, "hello-apollo") {
		t.Fatalf("unexpected script output: %q", got)
	}
}

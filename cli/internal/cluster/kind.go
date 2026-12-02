package cluster

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/darshan-raul/Apollo11/cli/internal/runner"
)

const (
	ClusterName      = "apollo11"
	KubeContext      = "kind-apollo11"
	ArtifactsHostDir = "/tmp/apollo11-artifacts"
)

// ClusterStatus summarizes the local kind cluster and its Kubernetes nodes.
type ClusterStatus struct {
	Exists   bool
	Profile  string
	NodesRaw string
}

// ConfigRelativePath returns the relative kind config file inside Apollo11.
func ConfigRelativePath(single bool) string {
	if single {
		return filepath.Join("stages", "ignition", "kind-config-single.yaml")
	}
	return filepath.Join("stages", "ignition", "kind-config.yaml")
}

// Exists checks if the apollo11 kind cluster currently exists.
func Exists(ctx context.Context) (bool, error) {
	out, err := runner.Capture(ctx, "", "kind", "get", "clusters")
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == ClusterName {
			return true, nil
		}
	}
	return false, nil
}

// Up creates the kind apollo11 cluster if not already running.
func Up(ctx context.Context, r *runner.Runner, repoDir string, single bool) (created bool, err error) {
	if !r.DryRun {
		exists, checkErr := Exists(ctx)
		if checkErr == nil && exists {
			return false, nil
		}
		if mkErr := os.MkdirAll(ArtifactsHostDir, 0o755); mkErr != nil {
			return false, fmt.Errorf("create %s: %w", ArtifactsHostDir, mkErr)
		}
	}

	cfgRel := ConfigRelativePath(single)
	cfgAbs := filepath.Join(repoDir, cfgRel)
	if !r.DryRun {
		if _, statErr := os.Stat(cfgAbs); statErr != nil {
			return false, fmt.Errorf("kind config not found: %s (%w)", cfgAbs, statErr)
		}
	}

	if err := r.Run(ctx, repoDir, "kind", "create", "cluster", "--config", cfgRel); err != nil {
		return false, err
	}
	return true, nil
}

// Down deletes the apollo11 kind cluster.
func Down(ctx context.Context, r *runner.Runner) error {
	return r.Run(ctx, "", "kind", "delete", "cluster", "--name", ClusterName)
}

// Inspect gathers live cluster existence and `kubectl get nodes` output.
func Inspect(ctx context.Context) ClusterStatus {
	exists, err := Exists(ctx)
	if err != nil || !exists {
		return ClusterStatus{Exists: false}
	}

	nodesOut, err := runner.Capture(
		ctx,
		"",
		"kubectl",
		"--context",
		KubeContext,
		"get",
		"nodes",
		"--no-headers",
	)
	profile := "multi-node"
	if err == nil {
		lines := 0
		for _, l := range strings.Split(strings.TrimSpace(nodesOut), "\n") {
			if strings.TrimSpace(l) != "" {
				lines++
			}
		}
		if lines == 1 {
			profile = "single-node"
		}
	}

	return ClusterStatus{
		Exists:   true,
		Profile:  profile,
		NodesRaw: nodesOut,
	}
}

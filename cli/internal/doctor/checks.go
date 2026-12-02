package doctor

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/darshan-raul/Apollo11/cli/internal/runner"
)

// Status represents the severity of a doctor check.
type Status string

const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
)

// CheckResult holds the structured output of one host/environment check.
type CheckResult struct {
	Category string
	Name     string
	Required bool
	Status   Status
	Detail   string
	FixHint  string
}

var (
	coreTools = []struct {
		name string
		hint string
	}{
		{"git", "Install Git (apt/dnf install git or xcode-select --install)"},
		{"docker", "Install Docker Engine (Linux) or Docker Desktop (macOS/WSL2)"},
		{"kind", "Run ./prep.sh inside the Apollo11 repo or install kind via mise/brew"},
		{"kubectl", "Run ./prep.sh inside the Apollo11 repo or install kubectl"},
		{"helm", "Run ./prep.sh inside the Apollo11 repo or install helm"},
		{"jq", "Run ./prep.sh inside the Apollo11 repo or install jq"},
		{"curl", "Install curl using your OS package manager"},
	}

	optionalTools = []struct {
		name string
		hint string
	}{
		{"k6", "Needed for Stage 7 scaling/load labs (./prep.sh installs via mise)"},
		{"argocd", "Optional for Stage 5+ GitOps workflows"},
		{"trivy", "Needed for Stage 8 vulnerability scanning"},
		{"k9s", "Optional terminal UI for cluster inspection"},
		{"kustomize", "Optional for Stage 5 Kustomize overlay comparison"},
	}

	apolloPorts = []int{6443, 30080, 30081, 30082, 30083, 30084, 30443}
)

// RunAll executes all host readiness checks and returns structured results plus
// whether any required check failed.
func RunAll(ctx context.Context) ([]CheckResult, bool) {
	var results []CheckResult
	hasFailure := false

	// 1. Core tools
	for _, t := range coreTools {
		res := checkBinary(ctx, "Tools", t.name, true, t.hint)
		if res.Status == StatusFail {
			hasFailure = true
		}
		results = append(results, res)
	}

	// 2. Docker daemon, compose v2, memory
	dockerDaemon := checkDockerDaemon(ctx)
	if dockerDaemon.Status == StatusFail {
		hasFailure = true
	}
	results = append(results, dockerDaemon)
	results = append(results, checkDockerCompose(ctx))
	results = append(results, checkDockerMemory(ctx))

	// 3. Optional stage tools
	for _, t := range optionalTools {
		results = append(results, checkBinary(ctx, "Optional Tools", t.name, false, t.hint))
	}

	// 4. Kind ports (skip noisy warning if apollo11 kind cluster is currently running)
	kindRunning := isApolloKindRunning(ctx)
	results = append(results, checkPorts(kindRunning))

	// 5. /etc/hosts apollo.local check
	results = append(results, checkHostsFile("/etc/hosts"))

	return results, !hasFailure
}

func checkBinary(ctx context.Context, category, name string, required bool, hint string) CheckResult {
	path, err := exec.LookPath(name)
	if err != nil {
		st := StatusWarn
		if required {
			st = StatusFail
		}
		return CheckResult{
			Category: category,
			Name:     name,
			Required: required,
			Status:   st,
			Detail:   "not found on PATH",
			FixHint:  hint,
		}
	}

	ver := probeVersion(ctx, name)
	detail := path
	if ver != "" {
		detail = fmt.Sprintf("%s (%s)", ver, path)
	}
	return CheckResult{
		Category: category,
		Name:     name,
		Required: required,
		Status:   StatusOK,
		Detail:   detail,
	}
}

func probeVersion(ctx context.Context, name string) string {
	var args []string
	switch name {
	case "kubectl":
		args = []string{"version", "--client"}
	case "helm":
		args = []string{"version", "--short"}
	case "kind", "k6", "argocd", "trivy", "kustomize":
		args = []string{"version"}
	case "docker", "git", "jq", "curl":
		args = []string{"--version"}
	case "k9s":
		args = []string{"version", "-s"}
	default:
		return ""
	}

	pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := runner.Capture(pCtx, "", name, args...)
	if err != nil {
		return ""
	}
	firstLine := strings.SplitN(out, "\n", 2)[0]
	return strings.Join(strings.Fields(firstLine), " ")
}

func checkDockerDaemon(ctx context.Context) CheckResult {
	dCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	_, err := runner.Capture(dCtx, "", "docker", "info", "--format", "{{.ServerVersion}}")
	if err != nil {
		return CheckResult{
			Category: "Docker",
			Name:     "docker daemon",
			Required: true,
			Status:   StatusFail,
			Detail:   "daemon unreachable",
			FixHint:  "Start Docker Desktop / systemctl start docker and verify `docker ps` works without sudo",
		}
	}
	return CheckResult{
		Category: "Docker",
		Name:     "docker daemon",
		Required: true,
		Status:   StatusOK,
		Detail:   "running",
	}
}

func checkDockerCompose(ctx context.Context) CheckResult {
	cCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := runner.Capture(cCtx, "", "docker", "compose", "version", "--short")
	if err != nil {
		return CheckResult{
			Category: "Docker",
			Name:     "docker compose v2",
			Required: false,
			Status:   StatusWarn,
			Detail:   "not available",
			FixHint:  "Install docker-compose-plugin (needed for Stage 0 compose labs)",
		}
	}
	return CheckResult{
		Category: "Docker",
		Name:     "docker compose v2",
		Required: false,
		Status:   StatusOK,
		Detail:   "v" + strings.TrimPrefix(out, "v"),
	}
}

func checkDockerMemory(ctx context.Context) CheckResult {
	mCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := runner.Capture(mCtx, "", "docker", "info", "--format", "{{.MemTotal}}")
	if err != nil {
		return CheckResult{
			Category: "Docker",
			Name:     "docker memory",
			Required: false,
			Status:   StatusWarn,
			Detail:   "unable to read Docker MemTotal",
		}
	}
	bytesVal, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil || bytesVal <= 0 {
		return CheckResult{
			Category: "Docker",
			Name:     "docker memory",
			Required: false,
			Status:   StatusWarn,
			Detail:   "unknown memory capacity",
		}
	}
	gib := float64(bytesVal) / (1024 * 1024 * 1024)
	if gib < 5.8 {
		return CheckResult{
			Category: "Docker",
			Name:     "docker memory",
			Required: false,
			Status:   StatusWarn,
			Detail:   fmt.Sprintf("%.1f GiB detected (6+ GiB recommended for Stage 6/7 observability)", gib),
			FixHint:  "Increase Docker Desktop memory limit to >= 6 GiB or use `apollo cluster up --single`",
		}
	}
	return CheckResult{
		Category: "Docker",
		Name:     "docker memory",
		Required: false,
		Status:   StatusOK,
		Detail:   fmt.Sprintf("%.1f GiB available", gib),
	}
}

func isApolloKindRunning(ctx context.Context) bool {
	kCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := runner.Capture(kCtx, "", "kind", "get", "clusters")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "apollo11" {
			return true
		}
	}
	return false
}

func checkPorts(apolloClusterActive bool) CheckResult {
	if apolloClusterActive {
		return CheckResult{
			Category: "Host",
			Name:     "kind ports",
			Required: false,
			Status:   StatusOK,
			Detail:   "in use by active apollo11 kind cluster (6443, 30080-30084, 30443)",
		}
	}

	var busy []string
	for _, p := range apolloPorts {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			busy = append(busy, strconv.Itoa(p))
			continue
		}
		_ = ln.Close()
	}

	if len(busy) > 0 {
		return CheckResult{
			Category: "Host",
			Name:     "kind ports",
			Required: false,
			Status:   StatusWarn,
			Detail:   fmt.Sprintf("ports busy on 127.0.0.1: %s", strings.Join(busy, ", ")),
			FixHint:  "Stop conflicting local services or delete other kind clusters before `apollo cluster up`",
		}
	}

	return CheckResult{
		Category: "Host",
		Name:     "kind ports",
		Required: false,
		Status:   StatusOK,
		Detail:   "6443, 30080-30084, 30443 free",
	}
}

func checkHostsFile(path string) CheckResult {
	data, err := os.ReadFile(path)
	if err != nil {
		return CheckResult{
			Category: "Host",
			Name:     "/etc/hosts",
			Required: false,
			Status:   StatusWarn,
			Detail:   "could not read /etc/hosts",
			FixHint:  "For Stage 2+ local TLS, map app.apollo.local and api hosts to 127.0.0.1",
		}
	}
	content := string(data)
	if strings.Contains(content, "apollo.local") {
		return CheckResult{
			Category: "Host",
			Name:     "/etc/hosts",
			Required: false,
			Status:   StatusOK,
			Detail:   "apollo.local entries present",
		}
	}
	return CheckResult{
		Category: "Host",
		Name:     "/etc/hosts",
		Required: false,
		Status:   StatusWarn,
		Detail:   "no *.apollo.local entries detected yet",
		FixHint:  "When starting Stage 2+, follow stage TLS instructions or run `curl --resolve app.apollo.local:30443:127.0.0.1 ...`",
	}
}

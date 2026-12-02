package stage

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Meta describes a course stage in learning order.
type Meta struct {
	ID          string
	Name        string
	Description string
}

// Definition pairs ordered stage metadata with scripts discovered under stages/<id>/scripts/.
type Definition struct {
	Meta
	DirPresent      bool
	ApplyScript     string
	BuildScript     string
	VerifyScript    string
	VerifyTLSScript string
	TeardownScript  string
	Labs            map[string]string // lab name (without .sh) -> relative path
}

// Catalog defines Apollo 11's canonical ordered curriculum progression.
var Catalog = []Meta{
	{ID: "ignition", Name: "Ignition", Description: "Multi-node kind cluster topology & kubeconfig"},
	{ID: "launchpad", Name: "Launchpad", Description: "Single-node Docker Compose app + databases baseline"},
	{ID: "stage1", Name: "Stage 1", Description: "Raw Pods & Deployment baseline (NodePort)"},
	{ID: "stage2", Name: "Stage 2", Description: "Traefik Ingress + local TLS certificates"},
	{ID: "stage3", Name: "Stage 3", Description: "StatefulSets, PersistentVolumes & init ordering"},
	{ID: "stage4", Name: "Stage 4", Description: "Health probes, HPA, PDB, priority & requests"},
	{ID: "stage5", Name: "Stage 5", Description: "Helm charts, Kustomize comparison, MetalLB & Envoy Gateway"},
	{ID: "stage6", Name: "Stage 6", Description: "Prometheus, Loki, Tempo, OTel Collector & Grafana"},
	{ID: "stage7", Name: "Stage 7", Description: "k6 load baselines, HPA/VPA tuning & SLO gates"},
	{ID: "stage8", Name: "Stage 8", Description: "RBAC, Pod Security Admission, Kyverno, ESO & Trivy"},
	{ID: "stage9", Name: "Stage 9", Description: "Backups, restore drills & off-cluster recovery"},
	{ID: "stage10", Name: "Stage 10", Description: "Cloud & AWS EKS prototype transition"},
	{ID: "stage11", Name: "Stage 11", Description: "Final production game-day & capstone"},
	{ID: "eks", Name: "AWS EKS", Description: "Terraform + AWS Load Balancer Controller & EBS CSI track"},
}

var excludedLabScripts = map[string]bool{
	"apply.sh":          true,
	"apply-workloads.sh": true,
	"build-images.sh":   true,
	"verify.sh":         true,
	"verify-tls.sh":     true,
	"teardown.sh":       true,
	"up.sh":             true,
	"down.sh":           true,
	"context.sh":        true,
	"generate-certs.sh": true,
}

// NormalizeID maps friendly user inputs ("1", "s2", "stage-3") to canonical stage IDs ("stage1", etc.).
func NormalizeID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "stage-")
	if s == "" {
		return ""
	}
	// Accept bare numbers like "1".."11"
	isDigits := true
	for _, r := range s {
		if r < '0' || r > '9' {
			isDigits = false
			break
		}
	}
	if isDigits {
		return "stage" + s
	}
	if strings.HasPrefix(s, "s") && len(s) >= 2 && s[1] >= '0' && s[1] <= '9' {
		return "stage" + s[1:]
	}
	return s
}

// Discover inspects <repoDir>/stages and populates every stage definition.
func Discover(repoDir string) []Definition {
	defs := make([]Definition, 0, len(Catalog))
	for _, meta := range Catalog {
		d := Definition{
			Meta: meta,
			Labs: make(map[string]string),
		}

		stageDir := filepath.Join(repoDir, "stages", meta.ID)
		if info, err := os.Stat(stageDir); err == nil && info.IsDir() {
			d.DirPresent = true
		}

		scriptsDir := filepath.Join(stageDir, "scripts")
		entries, err := os.ReadDir(scriptsDir)
		if err != nil {
			defs = append(defs, d)
			continue
		}

		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sh") {
				continue
			}
			rel := filepath.ToSlash(filepath.Join("stages", meta.ID, "scripts", entry.Name()))
			switch entry.Name() {
			case "apply.sh", "up.sh":
				// Prefer apply.sh if both exist
				if d.ApplyScript == "" || entry.Name() == "apply.sh" {
					d.ApplyScript = rel
				}
			case "build-images.sh":
				d.BuildScript = rel
			case "verify.sh":
				d.VerifyScript = rel
			case "verify-tls.sh":
				d.VerifyTLSScript = rel
			case "teardown.sh", "down.sh":
				if d.TeardownScript == "" || entry.Name() == "teardown.sh" {
					d.TeardownScript = rel
				}
			default:
				if !excludedLabScripts[entry.Name()] {
					labName := strings.TrimSuffix(entry.Name(), ".sh")
					d.Labs[labName] = rel
				}
			}
		}

		defs = append(defs, d)
	}
	return defs
}

// Find looks up a stage by raw ID (supporting "1", "stage1", "eks", etc.).
func Find(repoDir, rawID string) (Definition, error) {
	id := NormalizeID(rawID)
	for _, d := range Discover(repoDir) {
		if d.ID == id {
			return d, nil
		}
	}
	return Definition{}, fmt.Errorf("unknown stage %q (run `apollo stage list` to see available stages)", rawID)
}

// SortedLabNames returns sorted lab script keys for deterministic CLI output.
func (d Definition) SortedLabNames() []string {
	names := make([]string, 0, len(d.Labs))
	for k := range d.Labs {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

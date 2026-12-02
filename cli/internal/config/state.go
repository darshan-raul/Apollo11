package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const (
	DefaultGitURL    = "https://github.com/darshan-raul/Apollo11.git"
	stateDirName     = ".apollo11"
	stateFileName    = "state.json"
	repoMarkerSubdir = "stages/ignition/kind-config.yaml"
)

// State tracks persisted local lab metadata under ~/.apollo11/state.json.
type State struct {
	RepoPath       string    `json:"repo_path"`
	ActiveStage    string    `json:"active_stage,omitempty"`
	ClusterProfile string    `json:"cluster_profile,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// StateFilePath returns the default ~/.apollo11/state.json path.
func StateFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, stateDirName, stateFileName), nil
}

// DefaultRepoDir returns ~/.apollo11/Apollo11.
func DefaultRepoDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, stateDirName, "Apollo11"), nil
}

// Load reads state from path. If the file does not exist, a zero State is returned.
func Load(path string) (State, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return State{}, err
	}
	return s, nil
}

// Save writes state atomically to path with 0755 directory permissions.
func Save(path string, s State) error {
	s.UpdatedAt = time.Now().UTC()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

// IsApolloRepo reports whether dir looks like an Apollo11 checkout.
func IsApolloRepo(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, repoMarkerSubdir))
	return err == nil && !info.IsDir()
}

// FindRepoFromCwd walks up from startDir looking for stages/ignition/kind-config.yaml.
func FindRepoFromCwd(startDir string) string {
	dir := filepath.Clean(startDir)
	for {
		if IsApolloRepo(dir) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// ResolveRepo determines the repository path from flag -> cwd walk -> saved state -> default dir,
// returning the candidate path and whether it exists as a valid Apollo11 checkout.
func ResolveRepo(flagRepo, cwd, statePath string) (string, bool) {
	if flagRepo != "" {
		abs, err := filepath.Abs(flagRepo)
		if err == nil {
			return abs, IsApolloRepo(abs)
		}
		return flagRepo, IsApolloRepo(flagRepo)
	}

	if cwd != "" {
		if found := FindRepoFromCwd(cwd); found != "" {
			return found, true
		}
	}

	if statePath != "" {
		if st, err := Load(statePath); err == nil && st.RepoPath != "" {
			return st.RepoPath, IsApolloRepo(st.RepoPath)
		}
	}

	def, err := DefaultRepoDir()
	if err != nil {
		return "", false
	}
	return def, IsApolloRepo(def)
}

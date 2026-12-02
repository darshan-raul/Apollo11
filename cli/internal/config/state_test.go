package config

import (
	"os"
	"path/filepath"
	"testing"
)

func makeFakeRepo(t *testing.T, dir string) {
	t.Helper()
	cfgPath := filepath.Join(dir, "stages", "ignition", "kind-config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("kind: Cluster\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	stateFile := filepath.Join(tmp, ".apollo11", "state.json")

	want := State{
		RepoPath:       "/tmp/Apollo11",
		ActiveStage:    "stage3",
		ClusterProfile: "multi-node",
	}
	if err := Save(stateFile, want); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	got, err := Load(stateFile)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got.RepoPath != want.RepoPath || got.ActiveStage != want.ActiveStage || got.ClusterProfile != want.ClusterProfile {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got.UpdatedAt.IsZero() {
		t.Fatalf("expected UpdatedAt to be set")
	}
}

func TestResolveRepoPrecedence(t *testing.T) {
	tmp := t.TempDir()
	flagRepo := filepath.Join(tmp, "flag-repo")
	cwdRepo := filepath.Join(tmp, "cwd-repo")
	nestedCwd := filepath.Join(cwdRepo, "stages", "stage2")
	stateRepo := filepath.Join(tmp, "state-repo")

	makeFakeRepo(t, flagRepo)
	makeFakeRepo(t, cwdRepo)
	makeFakeRepo(t, stateRepo)
	if err := os.MkdirAll(nestedCwd, 0o755); err != nil {
		t.Fatal(err)
	}

	stateFile := filepath.Join(tmp, "state.json")
	if err := Save(stateFile, State{RepoPath: stateRepo}); err != nil {
		t.Fatal(err)
	}

	// 1. --repo flag wins over cwd & state
	got, ok := ResolveRepo(flagRepo, nestedCwd, stateFile)
	if !ok || got != flagRepo {
		t.Fatalf("flag precedence failed: got (%q, %v), want (%q, true)", got, ok, flagRepo)
	}

	// 2. nested cwd walk wins over saved state
	got, ok = ResolveRepo("", nestedCwd, stateFile)
	if !ok || got != cwdRepo {
		t.Fatalf("cwd walk failed: got (%q, %v), want (%q, true)", got, ok, cwdRepo)
	}

	// 3. saved state wins when outside repo
	got, ok = ResolveRepo("", tmp, stateFile)
	if !ok || got != stateRepo {
		t.Fatalf("state fallback failed: got (%q, %v), want (%q, true)", got, ok, stateRepo)
	}
}

package stage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeID(t *testing.T) {
	cases := map[string]string{
		"1":       "stage1",
		"stage-3": "stage3",
		"s5":      "stage5",
		"stage10": "stage10",
		"EKS":     "eks",
	}
	for in, want := range cases {
		if got := NormalizeID(in); got != want {
			t.Errorf("NormalizeID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDiscoverSyntheticStages(t *testing.T) {
	tmp := t.TempDir()
	mustWrite := func(rel string) {
		t.Helper()
		full := filepath.Join(tmp, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("#!/usr/bin/env bash\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("stages/stage4/scripts/apply.sh")
	mustWrite("stages/stage4/scripts/build-images.sh")
	mustWrite("stages/stage4/scripts/verify.sh")
	mustWrite("stages/stage4/scripts/verify-tls.sh")
	mustWrite("stages/stage4/scripts/teardown.sh")
	mustWrite("stages/stage4/scripts/fault-drill.sh")
	mustWrite("stages/eks/scripts/up.sh")
	mustWrite("stages/eks/scripts/down.sh")

	s4, err := Find(tmp, "4")
	if err != nil {
		t.Fatalf("Find(4) failed: %v", err)
	}
	if s4.ApplyScript != "stages/stage4/scripts/apply.sh" {
		t.Errorf("unexpected ApplyScript: %s", s4.ApplyScript)
	}
	if s4.BuildScript != "stages/stage4/scripts/build-images.sh" {
		t.Errorf("unexpected BuildScript: %s", s4.BuildScript)
	}
	if s4.Labs["fault-drill"] != "stages/stage4/scripts/fault-drill.sh" {
		t.Errorf("expected fault-drill lab, got %+v", s4.Labs)
	}

	eks, err := Find(tmp, "eks")
	if err != nil {
		t.Fatalf("Find(eks) failed: %v", err)
	}
	if eks.ApplyScript != "stages/eks/scripts/up.sh" || eks.TeardownScript != "stages/eks/scripts/down.sh" {
		t.Errorf("unexpected eks scripts: apply=%s teardown=%s", eks.ApplyScript, eks.TeardownScript)
	}
}

func TestDiscoverAgainstRealRepoIfPresent(t *testing.T) {
	realRepo, err := filepath.Abs("../../..")
	if err != nil {
		t.Skip(err)
	}
	if _, statErr := os.Stat(filepath.Join(realRepo, "stages", "stage1")); statErr != nil {
		t.Skip("real Apollo11 repo not adjacent")
	}

	s6, err := Find(realRepo, "stage6")
	if err != nil {
		t.Fatalf("Find(stage6) failed: %v", err)
	}
	if s6.ApplyScript == "" || len(s6.Labs) == 0 {
		t.Fatalf("expected stage6 scripts & labs in real repo, got %+v", s6)
	}
}

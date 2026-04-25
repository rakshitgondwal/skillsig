package verify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscover_PrefersAdjacentBundle(t *testing.T) {
	root := t.TempDir()
	skill := filepath.Join(root, "myskill")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	adj := skill + ".sigstore.json"
	inside := filepath.Join(skill, "skillsig.sigstore.json")
	for _, p := range []string{adj, inside} {
		if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Discover(skill)
	if err != nil {
		t.Fatal(err)
	}
	if got != adj {
		t.Fatalf("Discover preferred %s, want %s", got, adj)
	}
}

func TestDiscover_FallsBackToInsideBundle(t *testing.T) {
	root := t.TempDir()
	skill := filepath.Join(root, "myskill")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(skill, "skillsig.sigstore.json")
	if err := os.WriteFile(inside, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Discover(skill)
	if err != nil {
		t.Fatal(err)
	}
	if got != inside {
		t.Fatalf("Discover returned %s, want %s", got, inside)
	}
}

func TestDiscover_ErrorWhenNoBundle(t *testing.T) {
	root := t.TempDir()
	skill := filepath.Join(root, "myskill")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Discover(skill)
	if err == nil {
		t.Fatal("expected error when no bundle present")
	}
	if !strings.Contains(err.Error(), "no sigstore bundle") {
		t.Fatalf("unexpected error: %v", err)
	}
}

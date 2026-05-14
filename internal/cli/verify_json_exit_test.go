package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestVerify_JSONMode_ReturnsErrorOnUntrusted locks in the contract
// that --json verification still exits non-zero when the skill is not
// trusted. The bug it guards against: an earlier version of the
// command short-circuited on the JSON path and returned nil, so a
// CI gate using the process exit code (the conventional Unix way)
// would silently allow an untrusted artifact, while the body still
// said `"trusted": false`.
//
// We trigger a failure at the cheapest step — bundle discovery —
// so the test doesn't need a real signed bundle on disk.
func TestVerify_JSONMode_ReturnsErrorOnUntrusted(t *testing.T) {
	root := t.TempDir()

	// Minimal valid skill directory: just a SKILL.md so digest succeeds.
	skillDir := filepath.Join(root, "skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Minimal valid policy that would accept any signer if the bundle
	// existed. The bundle won't, so verification fails at the bundle
	// discovery step and never reaches identity matching.
	policyPath := filepath.Join(root, "policy.yaml")
	policyYAML := []byte(`apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: test
spec:
  rules:
    - name: any-github
      identity:
        sanRegex: ".*"
        issuer: "https://token.actions.githubusercontent.com"
`)
	if err := os.WriteFile(policyPath, policyYAML, 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := NewRootCmd()
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SetArgs([]string{"verify", skillDir, "--policy", policyPath, "--json"})

	err := cmd.Execute()

	// The contract: an untrusted result must propagate as an error
	// from cobra, so cmd/skillsig/main.go's `os.Exit(1)` path fires.
	if err == nil {
		t.Fatalf("expected non-nil error from --json verify on a no-bundle skill, got nil; main would exit 0")
	}

	// And stdout must still be valid, parseable JSON with trusted=false.
	// The stderr message can carry the human-readable reason.
	var dto struct {
		Trusted bool `json:"trusted"`
	}
	if jerr := json.Unmarshal(stdout.Bytes(), &dto); jerr != nil {
		t.Fatalf("stdout is not valid JSON: %v\nstdout=%q", jerr, stdout.String())
	}
	if dto.Trusted {
		t.Fatalf(`expected "trusted": false in body, got true; stdout=%q`, stdout.String())
	}
}

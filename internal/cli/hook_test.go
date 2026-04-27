package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// mustHookFragment runs `skillsig hook print` with the given flags and
// returns the parsed JSON. Any failure to run or decode is fatal.
func mustHookFragment(t *testing.T, args ...string) hookFragment {
	t.Helper()
	cmd := newHookPrintCmd()
	cmd.SetArgs(args)
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("hook print failed: %v\noutput: %s", err, buf.String())
	}
	var f hookFragment
	if err := json.Unmarshal(buf.Bytes(), &f); err != nil {
		t.Fatalf("emitted JSON did not decode: %v\noutput: %s", err, buf.String())
	}
	if len(f.Hooks) != 1 {
		t.Fatalf("expected 1 hook entry, got %d", len(f.Hooks))
	}
	return f
}

func TestHookPrint_MatcherIsFilePathToolsRegex(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/etc/policy.yaml")
	want := "Read|Write|Edit|MultiEdit|NotebookEdit"
	if f.Matcher != want {
		t.Fatalf("expected matcher %q, got %q", want, f.Matcher)
	}
}

func TestHookPrint_EmitsHookModeFlag(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/etc/policy.yaml")
	if !strings.Contains(f.Hooks[0].Command, "--hook-mode") {
		t.Fatalf("emitted command does not contain --hook-mode\ncommand: %s", f.Hooks[0].Command)
	}
}

func TestHookPrint_NoShellVariableInCommand(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/etc/policy.yaml")
	// hook-mode reads JSON from stdin (Claude Code pipes it). The
	// emitted shell command must not reference any tool-input env var.
	for _, banned := range []string{"$CLAUDE_TOOL_INPUT_PATH", "$CLAUDE_TOOL_INPUT", "$CLAUDE_TOOL_INPUT_FILE_PATH"} {
		if strings.Contains(f.Hooks[0].Command, banned) {
			t.Fatalf("emitted command references %s; should read from stdin via --hook-mode\ncommand: %s", banned, f.Hooks[0].Command)
		}
	}
}

func TestHookPrint_CleanPathsAreNotQuoted(t *testing.T) {
	f := mustHookFragment(t,
		"--policy", "/etc/skillsig/policy.yaml",
		"--lockfile", "/etc/skillsig/lock.yaml",
		"--skills-root", "/home/dev/.claude/skills/",
	)
	want := "skillsig verify --policy /etc/skillsig/policy.yaml --lockfile /etc/skillsig/lock.yaml --skills-root /home/dev/.claude/skills/ --hook-mode"
	if f.Hooks[0].Command != want {
		t.Fatalf("clean paths should emit unquoted\nwant: %s\ngot:  %s", want, f.Hooks[0].Command)
	}
}

func TestHookPrint_QuotesPolicyPathWithSpace(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/path with space/p.yaml")
	want := "'/path with space/p.yaml'"
	if !strings.Contains(f.Hooks[0].Command, want) {
		t.Fatalf("path with space not single-quoted; want %q\ncommand: %s", want, f.Hooks[0].Command)
	}
}

func TestHookPrint_QuotesPolicyPathWithSemicolon(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/path; rm -rf /tmp/p.yaml")
	want := "'/path; rm -rf /tmp/p.yaml'"
	if !strings.Contains(f.Hooks[0].Command, want) {
		t.Fatalf("path with metacharacter not single-quoted; want %q\ncommand: %s", want, f.Hooks[0].Command)
	}
}

func TestHookPrint_EscapesEmbeddedSingleQuote(t *testing.T) {
	f := mustHookFragment(t, "--policy", "bob's.yaml")
	want := `'bob'\''s.yaml'`
	if !strings.Contains(f.Hooks[0].Command, want) {
		t.Fatalf("embedded single quote not escaped; want %q\ncommand: %s", want, f.Hooks[0].Command)
	}
}

// TestHookPrint_EndToEndAgainstRealStdinProtocol is the integration
// test the previous attempt at this PR was missing. It builds the
// skillsig binary, generates a hook fragment, then actually runs the
// emitted command via /bin/sh -c with a real Claude Code-shape JSON
// event piped in. Asserts the verifier receives the right path and
// the trust decision propagates as the right exit code.
//
// This is the test that catches "the env var I'm reading doesn't
// exist" — a class of bug the previous PR shipped because it tested
// the resolver in isolation but never the whole chain.
func TestHookPrint_EndToEndAgainstRealStdinProtocol(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX sh + go build")
	}

	dir := t.TempDir()
	bin := filepath.Join(dir, "skillsig")

	// Build the skillsig binary into a tempdir.
	build := exec.Command("go", "build", "-o", bin, "../../cmd/skillsig")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		t.Fatalf("go build: %v", err)
	}

	// Set up a skill, a policy, and put the binary on PATH for the
	// shell invocation.
	skillsRoot := filepath.Join(dir, "skills")
	skill := filepath.Join(skillsRoot, "my-skill")
	if err := os.MkdirAll(filepath.Join(skill, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("# x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(skill, "scripts", "install.sh")
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(policyPath, []byte(`apiVersion: skillsig.dev/v1alpha1
kind: Policy
spec:
  rules:
    - name: only-anthropics
      identity:
        sanRegex: "https://github\\.com/anthropics/.*"
        issuer: "https://token.actions.githubusercontent.com"
`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Generate the hook fragment with the per-test paths. Pass an
	// empty --lockfile so the emitted command doesn't reference a
	// nonexistent skillsig.lock and fail at lockfile-load before we
	// reach the trust verdict.
	f := mustHookFragment(t,
		"--policy", policyPath,
		"--lockfile", "",
		"--skills-root", skillsRoot,
	)
	shellCmd := f.Hooks[0].Command

	tests := []struct {
		name         string
		event        string
		expectedExit int
		stderrSubstr string
	}{
		{
			// Read against a file inside a skill — verifier runs and
			// fails (no signed bundle), exit code 2 = block.
			name:         "read-skill-file-blocks",
			event:        fmt.Sprintf(`{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":%q}}`, target),
			expectedExit: 2,
			stderrSubstr: "no sigstore bundle found",
		},
		{
			// Read against a file outside skills root — silent allow.
			name:         "read-outside-root-allows",
			event:        fmt.Sprintf(`{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":%q}}`, filepath.Join(dir, "elsewhere.txt")),
			expectedExit: 0,
		},
		{
			// Bash tool has no file_path — silent allow regardless of
			// what the command does.
			name:         "bash-allows",
			event:        `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"npm test"}}`,
			expectedExit: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := exec.Command("/bin/sh", "-c", shellCmd)
			c.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
			c.Stdin = strings.NewReader(tc.event)
			var stderr bytes.Buffer
			c.Stderr = &stderr
			err := c.Run()

			gotExit := 0
			if exitErr, ok := err.(*exec.ExitError); ok {
				gotExit = exitErr.ExitCode()
			} else if err != nil {
				t.Fatalf("unexpected run error: %v\nstderr: %s", err, stderr.String())
			}
			if gotExit != tc.expectedExit {
				t.Fatalf("exit code = %d, want %d\nstderr: %s", gotExit, tc.expectedExit, stderr.String())
			}
			if tc.stderrSubstr != "" && !strings.Contains(stderr.String(), tc.stderrSubstr) {
				t.Fatalf("stderr does not contain %q\nstderr: %s", tc.stderrSubstr, stderr.String())
			}
		})
	}
}

// TestHookPrint_FailClosedOnConfigErrors covers the fail-open scenarios
// flagged in PR #95 review: when --hook-mode is wired up with a
// broken --policy or --lockfile path, hook-mode must fail CLOSED
// (exit 2 = block) for in-scope skill operations, and must lazy-load
// (so out-of-scope tool calls aren't disturbed by the broken paths).
//
// Returning through cobra's normal error path would exit 1 — and per
// https://code.claude.com/docs/en/hooks, "Claude Code treats exit code
// 1 as a non-blocking error and proceeds with the action." Exit 1 in
// hook context = silent fail-open. The previous version of this PR
// had three such paths (policy load, lockfile load, verify pipeline);
// every one now exits 2 explicitly.
func TestHookPrint_FailClosedOnConfigErrors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX sh + go build")
	}

	dir := t.TempDir()
	bin := filepath.Join(dir, "skillsig")
	build := exec.Command("go", "build", "-o", bin, "../../cmd/skillsig")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		t.Fatalf("go build: %v", err)
	}

	skillsRoot := filepath.Join(dir, "skills")
	skill := filepath.Join(skillsRoot, "my-skill")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("# x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(skill, "scripts", "install.sh")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsidePath := filepath.Join(dir, "elsewhere.txt")

	type scenario struct {
		name         string
		hookArgs     []string // additional args to skillsig hook print beyond --skills-root
		event        string
		expectedExit int
		stderrSubstr string
	}

	missingPolicy := filepath.Join(dir, "does-not-exist-policy.yaml")
	missingLockfile := filepath.Join(dir, "does-not-exist-lock.yaml")
	validPolicy := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(validPolicy, []byte(`apiVersion: skillsig.dev/v1alpha1
kind: Policy
spec:
  rules:
    - name: r
      identity:
        sanRegex: "https://github\\.com/anthropics/.*"
        issuer: "https://token.actions.githubusercontent.com"
`), 0o644); err != nil {
		t.Fatal(err)
	}

	scenarios := []scenario{
		{
			// In-scope skill + missing policy file → block (exit 2).
			// Without the fix this would cobra-error and exit 1 (allow).
			name: "in-scope-broken-policy-blocks",
			hookArgs: []string{
				"--policy", missingPolicy,
				"--lockfile", "",
			},
			event:        fmt.Sprintf(`{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":%q}}`, target),
			expectedExit: 2,
			stderrSubstr: "load policy",
		},
		{
			// In-scope skill + missing lockfile file → block (exit 2).
			// Without the fix this would cobra-error and exit 1.
			name: "in-scope-broken-lockfile-blocks",
			hookArgs: []string{
				"--policy", validPolicy,
				"--lockfile", missingLockfile,
			},
			event:        fmt.Sprintf(`{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":%q}}`, target),
			expectedExit: 2,
			stderrSubstr: "load lockfile",
		},
		{
			// Out-of-scope path + missing policy → silent allow.
			// Lazy loading: policy is never opened because the path
			// doesn't fall under skills-root.
			name: "out-of-scope-broken-policy-allows",
			hookArgs: []string{
				"--policy", missingPolicy,
				"--lockfile", "",
			},
			event:        fmt.Sprintf(`{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":%q}}`, outsidePath),
			expectedExit: 0,
		},
		{
			// Out-of-scope path + missing lockfile → silent allow.
			name: "out-of-scope-broken-lockfile-allows",
			hookArgs: []string{
				"--policy", validPolicy,
				"--lockfile", missingLockfile,
			},
			event:        fmt.Sprintf(`{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":%q}}`, outsidePath),
			expectedExit: 0,
		},
		{
			// Non-path tool (Bash) + missing policy → silent allow.
			// Verifies lazy loading isn't tool-name-dependent.
			name: "bash-broken-policy-allows",
			hookArgs: []string{
				"--policy", missingPolicy,
				"--lockfile", "",
			},
			event:        `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"npm test"}}`,
			expectedExit: 0,
		},
	}

	for _, tc := range scenarios {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"--skills-root", skillsRoot}, tc.hookArgs...)
			f := mustHookFragment(t, args...)
			shellCmd := f.Hooks[0].Command

			c := exec.Command("/bin/sh", "-c", shellCmd)
			c.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
			c.Stdin = strings.NewReader(tc.event)
			var stderr bytes.Buffer
			c.Stderr = &stderr
			err := c.Run()

			gotExit := 0
			if exitErr, ok := err.(*exec.ExitError); ok {
				gotExit = exitErr.ExitCode()
			} else if err != nil {
				t.Fatalf("unexpected run error: %v\nstderr: %s", err, stderr.String())
			}
			if gotExit != tc.expectedExit {
				t.Fatalf("exit code = %d, want %d\nstderr: %s", gotExit, tc.expectedExit, stderr.String())
			}
			if tc.stderrSubstr != "" && !strings.Contains(stderr.String(), tc.stderrSubstr) {
				t.Fatalf("stderr does not contain %q\nstderr: %s", tc.stderrSubstr, stderr.String())
			}
		})
	}
}

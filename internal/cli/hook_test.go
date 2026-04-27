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

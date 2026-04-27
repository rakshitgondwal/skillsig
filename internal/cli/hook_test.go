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

// TestHookPrint_MatcherIsRegexString asserts the emitted matcher is a
// plain regex string, not an object. Claude Code's hook spec keys
// matchers off tool names via a regex; path scoping is delegated to
// `skillsig verify --skills-root` inside the hook command itself.
func TestHookPrint_MatcherIsRegexString(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/etc/policy.yaml")
	if f.Matcher != "Read|Bash|Edit" {
		t.Fatalf("expected matcher to be the regex string \"Read|Bash|Edit\", got %q", f.Matcher)
	}
}

// TestHookPrint_EmitsHookModeFlag asserts the command always ends with
// --hook-mode (the flag that tells verify to read the path from the
// environment instead of expecting a positional argument).
func TestHookPrint_EmitsHookModeFlag(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/etc/policy.yaml")
	if !strings.Contains(f.Hooks[0].Command, "--hook-mode") {
		t.Fatalf("emitted command does not contain --hook-mode\ncommand: %s", f.Hooks[0].Command)
	}
}

// TestHookPrint_NoShellVariableInCommand asserts the emitted command
// does not interpolate $CLAUDE_TOOL_INPUT_PATH through the shell. The
// path comes via env var inside the verify process; no shell
// substitution surface.
func TestHookPrint_NoShellVariableInCommand(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/etc/policy.yaml")
	if strings.Contains(f.Hooks[0].Command, "$CLAUDE_TOOL_INPUT_PATH") {
		t.Fatalf("emitted command interpolates $CLAUDE_TOOL_INPUT_PATH; should read from env via --hook-mode\ncommand: %s", f.Hooks[0].Command)
	}
}

// TestHookPrint_CleanPathsAreNotQuoted asserts that ordinary paths
// (only alphanumerics, /, ., -, _, :, etc.) appear unquoted in the
// emitted command — keeping the typical output readable.
func TestHookPrint_CleanPathsAreNotQuoted(t *testing.T) {
	f := mustHookFragment(t,
		"--policy", "/etc/skillsig/policy.yaml",
		"--lockfile", "/etc/skillsig/lock.yaml",
		"--skills-root", "/home/dev/.claude/skills/",
	)
	want := "skillsig verify --policy /etc/skillsig/policy.yaml --lockfile /etc/skillsig/lock.yaml --skills-root /home/dev/.claude/skills/ --hook-mode"
	if f.Hooks[0].Command != want {
		t.Fatalf("emitted command was not the clean unquoted form\nwant: %s\ngot:  %s", want, f.Hooks[0].Command)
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
	// Standard POSIX-shell escape: close, literal, reopen.
	want := `'bob'\''s.yaml'`
	if !strings.Contains(f.Hooks[0].Command, want) {
		t.Fatalf("embedded single quote not escaped; want %q\ncommand: %s", want, f.Hooks[0].Command)
	}
}

// TestHookPrint_NoShellInjectionFromMaliciousEnv runs the emitted hook
// command via /bin/sh -c with $CLAUDE_TOOL_INPUT_PATH set to an
// attacker-controlled path that, if interpolated through the shell,
// would create a canary file. The new command never references the
// env var inside the shell string, so there is no substitution surface
// for the attack to land on. Verifies the canary is never created.
func TestHookPrint_NoShellInjectionFromMaliciousEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX sh")
	}
	dir := t.TempDir()
	canary := filepath.Join(dir, "PWNED")

	f := mustHookFragment(t, "--policy", "/etc/policy.yaml")
	shellCmd := f.Hooks[0].Command

	maliciousPath := fmt.Sprintf(`/tmp/'; touch %s; #`, canary)
	c := exec.Command("/bin/sh", "-c", shellCmd)
	c.Env = append(os.Environ(), "CLAUDE_TOOL_INPUT_PATH="+maliciousPath)
	_ = c.Run() // exit code irrelevant; only side effects matter

	if _, err := os.Stat(canary); !os.IsNotExist(err) {
		t.Fatalf("shell injection succeeded: canary %s was created", canary)
	}
}

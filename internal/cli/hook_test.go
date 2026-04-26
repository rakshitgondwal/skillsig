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

func TestHookPrint_QuotesPolicyPathWithSpace(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/path with space/p.yaml")
	want := "'/path with space/p.yaml'"
	if !strings.Contains(f.Hooks[0].Command, want) {
		t.Fatalf("command does not contain single-quoted policy path %q\ncommand: %s", want, f.Hooks[0].Command)
	}
}

func TestHookPrint_QuotesPolicyPathWithSemicolon(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/path; rm -rf /tmp/p.yaml")
	want := "'/path; rm -rf /tmp/p.yaml'"
	if !strings.Contains(f.Hooks[0].Command, want) {
		t.Fatalf("command does not contain single-quoted policy path %q\ncommand: %s", want, f.Hooks[0].Command)
	}
}

func TestHookPrint_EscapesEmbeddedSingleQuote(t *testing.T) {
	f := mustHookFragment(t, "--policy", "bob's.yaml")
	// Standard POSIX-shell escape: close, literal, reopen.
	want := `'bob'\''s.yaml'`
	if !strings.Contains(f.Hooks[0].Command, want) {
		t.Fatalf("command does not contain escaped policy path %q\ncommand: %s", want, f.Hooks[0].Command)
	}
}

func TestHookPrint_DoubleQuotesInputPathVariable(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/etc/policy.yaml")
	want := `"$CLAUDE_TOOL_INPUT_PATH"`
	if !strings.Contains(f.Hooks[0].Command, want) {
		t.Fatalf("command does not double-quote $CLAUDE_TOOL_INPUT_PATH\ncommand: %s", f.Hooks[0].Command)
	}
}

func TestHookPrint_HasDoubleDashSeparator(t *testing.T) {
	f := mustHookFragment(t, "--policy", "/etc/policy.yaml")
	// The -- must come immediately before the path variable so cobra
	// stops parsing flags and treats the path as a positional argument.
	want := `-- "$CLAUDE_TOOL_INPUT_PATH"`
	if !strings.Contains(f.Hooks[0].Command, want) {
		t.Fatalf("command does not have -- separator before $CLAUDE_TOOL_INPUT_PATH\ncommand: %s", f.Hooks[0].Command)
	}
}

// TestHookPrint_ShellSafeAgainstInjectionPayload runs the emitted hook
// command via `/bin/sh -c` with an attacker-controlled
// $CLAUDE_TOOL_INPUT_PATH that, if injected, would create a canary
// file. The canary's absence after execution proves the shell did not
// parse out and run the injection.
//
// The skillsig binary itself is unlikely to be on $PATH inside the
// test runner; that's fine. The shell parses tokens before resolving
// commands, so a successful injection would have run `touch <canary>`
// regardless of whether `skillsig` resolves to anything.
func TestHookPrint_ShellSafeAgainstInjectionPayload(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hook command-injection test relies on POSIX sh")
	}
	dir := t.TempDir()
	canary := filepath.Join(dir, "PWNED")

	f := mustHookFragment(t, "--policy", "/etc/policy.yaml")
	shellCmd := f.Hooks[0].Command

	// Classic injection probe. If $CLAUDE_TOOL_INPUT_PATH were spliced
	// into the shell command unquoted, the `;` would terminate the
	// verify call and `touch <canary>` would run.
	maliciousPath := fmt.Sprintf(`/tmp/'; touch %s; #`, canary)
	c := exec.Command("/bin/sh", "-c", shellCmd)
	c.Env = append(os.Environ(), "CLAUDE_TOOL_INPUT_PATH="+maliciousPath)
	_ = c.Run() // exit code irrelevant; we care only about side effects

	if _, err := os.Stat(canary); !os.IsNotExist(err) {
		t.Fatalf("shell injection succeeded: canary file %s was created", canary)
	}
}

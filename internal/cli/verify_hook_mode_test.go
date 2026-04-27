package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// resolveHookSkillDir reads a Claude Code PreToolUse JSON event from
// stdin. These tests construct that event as a string and feed it via
// strings.Reader, mirroring how Claude Code itself pipes JSON to a hook.

const hookEventTemplate = `{
  "session_id": "test-session",
  "transcript_path": "/dev/null",
  "cwd": "/tmp",
  "permission_mode": "default",
  "hook_event_name": "PreToolUse",
  "tool_name": "%s",
  "tool_input": %s
}`

func hookJSON(toolName string, toolInput string) string {
	return fmt.Sprintf(hookEventTemplate, toolName, toolInput)
}

func TestResolveHookSkillDir_NonPathToolAllows(t *testing.T) {
	// Bash tool calls have tool_input.command, not file_path. They
	// should silently allow without verification.
	stdin := strings.NewReader(hookJSON("Bash", `{"command":"npm test"}`))
	dir, ok, err := resolveHookSkillDir(stdin, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("expected no skill resolved for Bash tool; got %s", dir)
	}
}

func TestResolveHookSkillDir_MissingFilePathAllows(t *testing.T) {
	// Read tool with no file_path field — malformed but possible.
	stdin := strings.NewReader(hookJSON("Read", `{}`))
	dir, ok, err := resolveHookSkillDir(stdin, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("expected no skill resolved when file_path is missing; got %s", dir)
	}
}

func TestResolveHookSkillDir_PathOutsideRootAllows(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	stdin := strings.NewReader(hookJSON("Read", fmt.Sprintf(`{"file_path":%q}`, filepath.Join(other, "x.go"))))
	dir, ok, err := resolveHookSkillDir(stdin, root)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("expected no skill resolved when path is outside skills-root; got %s", dir)
	}
}

func TestResolveHookSkillDir_PathInsideRootNoSkillMdAllows(t *testing.T) {
	root := t.TempDir()
	stray := filepath.Join(root, "stray.txt")
	if err := os.WriteFile(stray, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdin := strings.NewReader(hookJSON("Read", fmt.Sprintf(`{"file_path":%q}`, stray)))
	dir, ok, err := resolveHookSkillDir(stdin, root)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("expected no skill resolved when no SKILL.md ancestor; got %s", dir)
	}
}

func TestResolveHookSkillDir_FindsSkillFromFilePath(t *testing.T) {
	root := t.TempDir()
	skill := filepath.Join(root, "my-skill")
	if err := os.MkdirAll(filepath.Join(skill, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("# x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deepFile := filepath.Join(skill, "scripts", "install.sh")
	if err := os.WriteFile(deepFile, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdin := strings.NewReader(hookJSON("Read", fmt.Sprintf(`{"file_path":%q}`, deepFile)))

	dir, ok, err := resolveHookSkillDir(stdin, root)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected skill to be resolved")
	}
	if filepath.Clean(dir) != filepath.Clean(skill) {
		t.Fatalf("expected skill dir %s, got %s", skill, dir)
	}
}

func TestResolveHookSkillDir_NonexistentFile(t *testing.T) {
	// Claude Code is about to Write a new file inside a skill that
	// doesn't exist yet on disk. The walk-up should still find the
	// skill from the path's parent directory.
	root := t.TempDir()
	skill := filepath.Join(root, "my-skill")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("# x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	notYet := filepath.Join(skill, "scripts", "new-file.sh")
	stdin := strings.NewReader(hookJSON("Write", fmt.Sprintf(`{"file_path":%q}`, notYet)))

	dir, ok, err := resolveHookSkillDir(stdin, root)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected skill to be resolved even when the input path doesn't exist yet")
	}
	if filepath.Clean(dir) != filepath.Clean(skill) {
		t.Fatalf("expected skill dir %s, got %s", skill, dir)
	}
}

func TestResolveHookSkillDir_PathEqualToRootAllows(t *testing.T) {
	root := t.TempDir()
	stdin := strings.NewReader(hookJSON("Read", fmt.Sprintf(`{"file_path":%q}`, root)))
	dir, ok, err := resolveHookSkillDir(stdin, root)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("expected no skill resolved when path equals skills-root; got %s", dir)
	}
}

func TestResolveHookSkillDir_MalformedStdinErrors(t *testing.T) {
	// A hook process given garbage stdin (not valid JSON) should fail
	// closed: the caller (verify RunE) propagates the error and the
	// process exits non-zero, which Claude Code treats as a hook
	// failure rather than silently allowing.
	stdin := strings.NewReader("not json at all")
	_, _, err := resolveHookSkillDir(stdin, t.TempDir())
	if err == nil {
		t.Fatal("expected error on malformed stdin; resolver must fail closed")
	}
}

// TestResolveHookSkillDir_AllPathBearingTools asserts that every tool
// in pathBearingTools actually triggers the file_path read. If a tool
// is added there but its tool_input shape is different, this test
// catches the mismatch.
func TestResolveHookSkillDir_AllPathBearingTools(t *testing.T) {
	root := t.TempDir()
	skill := filepath.Join(root, "skill")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("# x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(skill, "x.txt")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	for tool := range pathBearingTools {
		t.Run(tool, func(t *testing.T) {
			stdin := strings.NewReader(hookJSON(tool, fmt.Sprintf(`{"file_path":%q}`, target)))
			dir, ok, err := resolveHookSkillDir(stdin, root)
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				t.Fatalf("tool %q with valid file_path should resolve a skill", tool)
			}
			if filepath.Clean(dir) != filepath.Clean(skill) {
				t.Fatalf("expected skill dir %s, got %s", skill, dir)
			}
		})
	}
}

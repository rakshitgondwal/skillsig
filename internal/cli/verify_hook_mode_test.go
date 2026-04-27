package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// These tests cover resolveHookSkillDir — the function that
// `skillsig verify --hook-mode` uses to translate
// $CLAUDE_TOOL_INPUT_PATH into a skill directory to verify (or to
// silently allow when the call isn't a skill operation).

func TestResolveHookSkillDir_NoEnvVarAllows(t *testing.T) {
	t.Setenv("CLAUDE_TOOL_INPUT_PATH", "")
	dir, ok, err := resolveHookSkillDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("expected no skill resolved when env var is unset; got %s", dir)
	}
}

func TestResolveHookSkillDir_PathOutsideRootAllows(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	t.Setenv("CLAUDE_TOOL_INPUT_PATH", filepath.Join(other, "some-file.go"))
	dir, ok, err := resolveHookSkillDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("expected no skill resolved when path is outside skills-root; got %s", dir)
	}
}

func TestResolveHookSkillDir_PathInsideRootNoSkillMdAllows(t *testing.T) {
	root := t.TempDir()
	stray := filepath.Join(root, "stray-file.txt")
	if err := os.WriteFile(stray, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_TOOL_INPUT_PATH", stray)
	dir, ok, err := resolveHookSkillDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("expected no skill resolved when no SKILL.md in the ancestry; got %s", dir)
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
	t.Setenv("CLAUDE_TOOL_INPUT_PATH", deepFile)

	dir, ok, err := resolveHookSkillDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected skill to be resolved")
	}
	// resolveHookSkillDir normalises both paths via filepath.Clean.
	if filepath.Clean(dir) != filepath.Clean(skill) {
		t.Fatalf("expected skill dir %s, got %s", skill, dir)
	}
}

// TestResolveHookSkillDir_FindsSkillFromDirPath covers the case where
// CLAUDE_TOOL_INPUT_PATH points at a directory inside a skill (rather
// than at a file inside it). The walk-up should still terminate at the
// nearest SKILL.md ancestor.
func TestResolveHookSkillDir_FindsSkillFromDirPath(t *testing.T) {
	root := t.TempDir()
	skill := filepath.Join(root, "my-skill")
	subdir := filepath.Join(skill, "scripts")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("# x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_TOOL_INPUT_PATH", subdir)

	dir, ok, err := resolveHookSkillDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected skill to be resolved when starting from a subdirectory")
	}
	if filepath.Clean(dir) != filepath.Clean(skill) {
		t.Fatalf("expected skill dir %s, got %s", skill, dir)
	}
}

// TestResolveHookSkillDir_NonexistentFile covers the case where Claude
// is about to write a new file that doesn't exist on disk yet. The
// walk-up should still find the skill from the path's parent directory.
func TestResolveHookSkillDir_NonexistentFile(t *testing.T) {
	root := t.TempDir()
	skill := filepath.Join(root, "my-skill")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("# x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// File does not exist; Claude is about to create it.
	notYet := filepath.Join(skill, "scripts", "new-file.sh")
	t.Setenv("CLAUDE_TOOL_INPUT_PATH", notYet)

	dir, ok, err := resolveHookSkillDir(root)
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

// TestResolveHookSkillDir_PathEqualToRootAllows asserts that asking
// Claude to read the skills-root directory itself doesn't trigger
// verification (there's no skill at the root).
func TestResolveHookSkillDir_PathEqualToRootAllows(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_TOOL_INPUT_PATH", root)
	dir, ok, err := resolveHookSkillDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("expected no skill resolved when path equals skills-root; got %s", dir)
	}
}

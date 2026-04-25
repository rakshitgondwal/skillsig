package skill

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestDigestDir_StableAcrossMTime exercises the property that motivates
// the deterministic-tar approach: two skills with byte-identical content
// but different mtimes must produce the same digest. If this ever
// regresses, marketplace mirroring (which rewrites mtimes) breaks every
// signature in the wild.
func TestDigestDir_StableAcrossMTime(t *testing.T) {
	a := writeSkill(t, map[string]string{
		"SKILL.md":          "# x\n",
		"scripts/hello.sh":  "echo hi\n",
		"references/r.txt":  "foo\n",
	})
	b := writeSkill(t, map[string]string{
		"SKILL.md":          "# x\n",
		"scripts/hello.sh":  "echo hi\n",
		"references/r.txt":  "foo\n",
	})

	// Set different mtimes on every file in b.
	long := time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC)
	_ = filepath.Walk(b, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		return os.Chtimes(path, long, long)
	})

	da, err := DigestDir(a)
	if err != nil {
		t.Fatal(err)
	}
	db, err := DigestDir(b)
	if err != nil {
		t.Fatal(err)
	}
	if da != db {
		t.Fatalf("digest changed across mtime: %s vs %s", da, db)
	}
}

// TestDigestDir_ChangesWithContent guards the inverse: changing one byte
// in any file must change the digest. Otherwise the digest is useless
// as a trust pin.
func TestDigestDir_ChangesWithContent(t *testing.T) {
	a := writeSkill(t, map[string]string{
		"SKILL.md":          "# x\n",
		"scripts/hello.sh":  "echo hi\n",
	})
	b := writeSkill(t, map[string]string{
		"SKILL.md":          "# x\n",
		"scripts/hello.sh":  "echo HI\n", // capital H
	})

	da, _ := DigestDir(a)
	db, _ := DigestDir(b)
	if da == db {
		t.Fatalf("digest unchanged after content edit: %s", da)
	}
}

// TestDigestDir_IgnoresHidden ensures editor metadata and VCS state do
// not leak into the trust envelope.
func TestDigestDir_IgnoresHidden(t *testing.T) {
	a := writeSkill(t, map[string]string{
		"SKILL.md":         "# x\n",
		"scripts/hello.sh": "echo hi\n",
	})
	b := writeSkill(t, map[string]string{
		"SKILL.md":             "# x\n",
		"scripts/hello.sh":     "echo hi\n",
		".git/config":          "[core]\n",
		".vscode/settings.json": "{}",
	})

	da, _ := DigestDir(a)
	db, _ := DigestDir(b)
	if da != db {
		t.Fatalf("hidden files leaked into digest: %s vs %s", da, db)
	}
}

// TestDigestDir_IncludesUserExecBit is the one mode bit that survives
// `git clone`, so it must affect the digest. group-x and other-x do not.
func TestDigestDir_IncludesUserExecBit(t *testing.T) {
	a := writeSkill(t, map[string]string{
		"SKILL.md":         "# x\n",
		"scripts/hello.sh": "echo hi\n",
	})
	b := writeSkill(t, map[string]string{
		"SKILL.md":         "# x\n",
		"scripts/hello.sh": "echo hi\n",
	})
	if err := os.Chmod(filepath.Join(b, "scripts", "hello.sh"), 0o755); err != nil {
		t.Fatal(err)
	}

	da, _ := DigestDir(a)
	db, _ := DigestDir(b)
	if da == db {
		t.Fatalf("user-exec bit did not affect digest: %s", da)
	}
}

// TestDigestDir_RejectsMissingSKILL guards against verifying a directory
// that isn't a skill at all.
func TestDigestDir_RejectsMissingSKILL(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DigestDir(dir); err == nil {
		t.Fatal("expected error for directory without SKILL.md")
	}
}

func writeSkill(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

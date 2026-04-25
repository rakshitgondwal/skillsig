package lock

import (
	"path/filepath"
	"testing"

	"github.com/rakshitgondwal/skillsig/internal/skill"
)

func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "skillsig.lock")

	in := &Lockfile{
		APIVersion: APIVersion,
		Kind:       Kind,
	}
	in.Upsert(Entry{Ref: "github.com/b/skill", Version: "v0.2.0", Digest: "sha256:bbb"})
	in.Upsert(Entry{Ref: "github.com/a/skill", Version: "v1.0.0", Digest: "sha256:aaa", BundleDigest: "sha256:abc"})
	if err := in.Save(path); err != nil {
		t.Fatal(err)
	}

	out, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Skills) != 2 {
		t.Fatalf("want 2 entries, got %d", len(out.Skills))
	}
	// Save sorts by ref — the "a" entry must come first.
	if out.Skills[0].Ref != "github.com/a/skill" {
		t.Fatalf("entries not sorted by ref; got %s first", out.Skills[0].Ref)
	}
}

func TestUpsertReplacesExisting(t *testing.T) {
	lf := &Lockfile{APIVersion: APIVersion, Kind: Kind}
	lf.Upsert(Entry{Ref: "x", Digest: skill.Digest("sha256:old")})
	lf.Upsert(Entry{Ref: "x", Digest: skill.Digest("sha256:new")})
	if len(lf.Skills) != 1 {
		t.Fatalf("upsert did not replace; have %d entries", len(lf.Skills))
	}
	if lf.Skills[0].Digest != "sha256:new" {
		t.Fatalf("upsert kept old digest: %s", lf.Skills[0].Digest)
	}
}

func TestLoad_RejectsWrongAPIVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "skillsig.lock")
	if err := writeFile(path, "apiVersion: skillsig.dev/v0\nkind: Lockfile\nskills: []\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected apiVersion mismatch error")
	}
}

func writeFile(path, body string) error {
	return writeBytes(path, []byte(body))
}

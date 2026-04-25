// Package lock reads and writes skillsig.lock — the per-project file that
// pins a set of skill references to specific digests.
//
// Like go.sum, the lockfile's job is supply-chain anchoring: even if a
// signing identity remains valid, the digest must match what was vetted
// at lock time. A signature without a digest pin can be re-issued over
// new bytes; a digest pin without a signature can be re-published by a
// stranger. Skillsig verification requires both.
package lock

import (
	"fmt"
	"io"
	"os"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/rakshitgondwal/skillsig/internal/skill"
)

// FileName is the conventional lockfile name at the root of a Claude Code
// project.
const FileName = "skillsig.lock"

// APIVersion is the canonical schema URL for the lockfile.
const APIVersion = "skillsig.dev/v1alpha1"

// Kind is the canonical YAML kind.
const Kind = "Lockfile"

// Lockfile is the on-disk lockfile schema.
type Lockfile struct {
	APIVersion string  `yaml:"apiVersion"`
	Kind       string  `yaml:"kind"`
	Skills     []Entry `yaml:"skills"`
}

// Entry pins one skill reference at one version to one digest.
type Entry struct {
	// Ref is a skill identifier (e.g. github.com/trailofbits/skills/binja-mcp,
	// or oci://ghcr.io/foo/skill). Skillsig itself does not parse Ref; it
	// is a free-form key that the user uses with `skillsig verify`.
	Ref string `yaml:"ref"`
	// Version is a human-readable version label (e.g. v0.4.1). Skillsig
	// does not enforce semver; it is recorded for human auditing.
	Version string `yaml:"version,omitempty"`
	// Digest is the canonical sha256 digest of the skill directory, in
	// the form sha256:<hex>. See internal/skill.DigestDir.
	Digest skill.Digest `yaml:"digest"`
	// BundleDigest, when set, is the digest of the sigstore bundle file
	// (.sigstore.json) that accompanied this artifact. Pinning the bundle
	// in addition to the skill content forecloses bundle-substitution
	// attacks against verifiers that rely on whichever bundle they happen
	// to find on disk.
	BundleDigest skill.Digest `yaml:"bundleDigest,omitempty"`
}

// Load reads a lockfile from disk.
func Load(path string) (*Lockfile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}

// Parse reads a lockfile from r.
func Parse(r io.Reader) (*Lockfile, error) {
	var lf Lockfile
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	if err := dec.Decode(&lf); err != nil {
		return nil, fmt.Errorf("parse lockfile: %w", err)
	}
	if lf.APIVersion != APIVersion {
		return nil, fmt.Errorf("unsupported apiVersion %q (want %q)", lf.APIVersion, APIVersion)
	}
	if lf.Kind != Kind {
		return nil, fmt.Errorf("unsupported kind %q (want %q)", lf.Kind, Kind)
	}
	return &lf, nil
}

// Save writes the lockfile to disk with deterministic ordering. Entries
// are sorted by Ref so the lockfile produces the same bytes regardless
// of insertion order — a property go.sum has and that makes diffs
// reviewable.
func (lf *Lockfile) Save(path string) error {
	lf.APIVersion = APIVersion
	lf.Kind = Kind
	sort.Slice(lf.Skills, func(i, j int) bool { return lf.Skills[i].Ref < lf.Skills[j].Ref })

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := yaml.NewEncoder(f)
	enc.SetIndent(2)
	if err := enc.Encode(lf); err != nil {
		return err
	}
	return enc.Close()
}

// Find returns the entry for ref, or nil if absent.
func (lf *Lockfile) Find(ref string) *Entry {
	for i := range lf.Skills {
		if lf.Skills[i].Ref == ref {
			return &lf.Skills[i]
		}
	}
	return nil
}

// Upsert inserts or replaces an entry by ref.
func (lf *Lockfile) Upsert(e Entry) {
	for i := range lf.Skills {
		if lf.Skills[i].Ref == e.Ref {
			lf.Skills[i] = e
			return
		}
	}
	lf.Skills = append(lf.Skills, e)
}

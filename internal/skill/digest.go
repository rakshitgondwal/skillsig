// Package skill computes content-addressed digests of Claude Code skill
// directories.
//
// A "skill" is a directory containing SKILL.md plus arbitrary scripts and
// references. To make the directory content-addressable in a way that
// survives marketplace mirroring, we produce a deterministic tar
// representation and SHA-256 it. The tar is intentionally minimal: file
// path, file mode (only the user-execute bit, the rest masked off), and
// content. uid, gid, and mtime are zeroed; ordering is lexicographic.
//
// Two byte-identical skill directories on any filesystem will produce
// the same digest. Two trees that differ only in ownership or timestamp
// will collide on purpose — those bits do not survive `git clone` and
// must not affect trust.
package skill

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SkillFileName is the canonical entry-point file for a Claude Code skill.
const SkillFileName = "SKILL.md"

// Digest is a content hash in the form "sha256:<lowercase-hex>".
type Digest string

// String returns the canonical "sha256:<hex>" form.
func (d Digest) String() string { return string(d) }

// DigestDir computes the canonical sha256 digest of a skill directory.
//
// The directory must contain SKILL.md at its root. Hidden files (those
// whose path component begins with ".") are excluded; they tend to be
// editor metadata or VCS state that doesn't belong in the trust envelope.
func DigestDir(root string) (Digest, error) {
	info, err := os.Stat(root)
	if err != nil {
		return "", fmt.Errorf("stat %s: %w", root, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", root)
	}
	if _, err := os.Stat(filepath.Join(root, SkillFileName)); err != nil {
		return "", fmt.Errorf("missing %s in %s", SkillFileName, root)
	}

	entries, err := collect(root)
	if err != nil {
		return "", err
	}

	h := sha256.New()
	tw := tar.NewWriter(h)
	for _, e := range entries {
		if err := writeEntry(tw, root, e); err != nil {
			return "", err
		}
	}
	if err := tw.Close(); err != nil {
		return "", err
	}
	return Digest("sha256:" + hex.EncodeToString(h.Sum(nil))), nil
}

type entry struct {
	rel  string
	info fs.FileInfo
}

func collect(root string) ([]entry, error) {
	var out []entry
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		// Exclude any path that has a hidden component.
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			if strings.HasPrefix(part, ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		// Skip directories themselves; their contents will be enumerated.
		// The tar therefore only records files, which is sufficient since
		// directory existence is implied by the file paths within them.
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		// Reject symlinks and devices: a skill bundle that depends on
		// out-of-tree paths is not content-addressable.
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed in skill bundle: %s", rel)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("non-regular file not allowed in skill bundle: %s", rel)
		}
		out = append(out, entry{rel: filepath.ToSlash(rel), info: info})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, nil
}

func writeEntry(tw *tar.Writer, root string, e entry) error {
	// Strip every mode bit except user-execute. Group/other perms vary
	// across `umask` settings; only the user-x bit carries trust meaning
	// (a script being executable). See go-containerregistry / ko for the
	// same reasoning.
	mode := int64(0o644)
	if e.info.Mode().Perm()&0o100 != 0 {
		mode = 0o755
	}
	hdr := &tar.Header{
		Name:     e.rel,
		Mode:     mode,
		Size:     e.info.Size(),
		Typeflag: tar.TypeReg,
		Format:   tar.FormatPAX,
		// uid, gid, uname, gname, mtime, atime, ctime all zeroed.
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return fmt.Errorf("tar header %s: %w", e.rel, err)
	}
	f, err := os.Open(filepath.Join(root, filepath.FromSlash(e.rel)))
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(tw, f); err != nil {
		return fmt.Errorf("tar copy %s: %w", e.rel, err)
	}
	return nil
}

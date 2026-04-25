package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/rakshitgondwal/skillsig/internal/lock"
	"github.com/rakshitgondwal/skillsig/internal/skill"
)

func newLockCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "lock",
		Short: "Manage skillsig.lock — the digest pin file",
	}
	cmd.AddCommand(newLockAddCmd(), newLockListCmd())
	return cmd
}

func newLockAddCmd() *cobra.Command {
	var (
		ref       string
		version   string
		bundle    string
		lockPath  string
	)
	cmd := &cobra.Command{
		Use:   "add <skill-dir>",
		Short: "Pin a skill directory's digest into skillsig.lock",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if ref == "" {
				return errors.New("--ref is required")
			}
			d, err := skill.DigestDir(args[0])
			if err != nil {
				return err
			}
			lf, err := loadOrInit(lockPath)
			if err != nil {
				return err
			}
			entry := lock.Entry{Ref: ref, Version: version, Digest: d}
			if bundle != "" {
				bd, err := fileDigest(bundle)
				if err != nil {
					return fmt.Errorf("digest bundle: %w", err)
				}
				entry.BundleDigest = bd
			}
			lf.Upsert(entry)
			if err := lf.Save(lockPath); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "pinned %s -> %s\n", ref, d)
			return nil
		},
	}
	cmd.Flags().StringVar(&ref, "ref", "", "skill reference (e.g. github.com/org/repo/path)")
	cmd.Flags().StringVar(&version, "version", "", "human-readable version label (optional)")
	cmd.Flags().StringVar(&bundle, "bundle", "", "path to sigstore bundle to also pin (optional)")
	cmd.Flags().StringVar(&lockPath, "lockfile", lock.FileName, "path to skillsig.lock")
	return cmd
}

func newLockListCmd() *cobra.Command {
	var lockPath string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List pinned skills",
		RunE: func(cmd *cobra.Command, args []string) error {
			lf, err := lock.Load(lockPath)
			if err != nil {
				return err
			}
			for _, e := range lf.Skills {
				if e.Version != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "%s@%s\t%s\n", e.Ref, e.Version, e.Digest)
				} else {
					fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", e.Ref, e.Digest)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&lockPath, "lockfile", lock.FileName, "path to skillsig.lock")
	return cmd
}

func loadOrInit(path string) (*lock.Lockfile, error) {
	lf, err := lock.Load(path)
	if errors.Is(err, fs.ErrNotExist) || (err != nil && os.IsNotExist(err)) {
		return &lock.Lockfile{APIVersion: lock.APIVersion, Kind: lock.Kind}, nil
	}
	if err != nil {
		// File present but parse failed — caller wants to fix that, not silently start fresh.
		return nil, err
	}
	return lf, nil
}

func fileDigest(path string) (skill.Digest, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return skill.HashFile(abs)
}

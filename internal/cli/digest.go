package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rakshitgondwal/skillsig/internal/skill"
)

func newDigestCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "digest <skill-dir>",
		Short: "Print the canonical sha256 digest of a skill directory",
		Long:  "digest computes the canonical, mirror-stable digest of a skill directory. The digest is what `skillsig lock` records and what `skillsig verify` checks against.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := skill.DigestDir(args[0])
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), d)
			return nil
		},
	}
}

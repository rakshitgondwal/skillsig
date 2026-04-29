package cli

import (
	"github.com/spf13/cobra"
)

// Version is set at build time via -ldflags.
var Version = "dev"

func NewRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "skillsig",
		Short:         "Verification policy for Claude Code skills",
		Long:          "skillsig verifies that a Claude Code skill was signed by an identity you trust and, when configured, that its digest matches your lockfile. It is not a scanner or packager.",
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.CompletionOptions.DisableDefaultCmd = true

	cmd.AddCommand(
		newDigestCmd(),
		newLockCmd(),
		newPolicyCmd(),
		newVerifyCmd(),
		newHookCmd(),
	)

	return cmd
}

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
		Long:          "skillsig verifies that a Claude Code skill was signed by an identity you trust, that its digest matches your lockfile, and that its provenance matches your policy. It is not a packager.",
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	// Suppress cobra's auto-registered `completion` subcommand. We
	// haven't wired up any skillsig-specific completion logic and the
	// extra command clutters the top-level help with framework default
	// noise.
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

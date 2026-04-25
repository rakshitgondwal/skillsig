package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/rakshitgondwal/skillsig/internal/policy"
)

func newPolicyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "policy",
		Short: "Author and validate skillsig policies",
	}
	cmd.AddCommand(newPolicyInitCmd(), newPolicyCheckCmd())
	return cmd
}

func newPolicyInitCmd() *cobra.Command {
	var (
		out   string
		force bool
	)
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write a starter policy file",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !force {
				if _, err := os.Stat(out); err == nil {
					return fmt.Errorf("%s already exists; pass --force to overwrite", out)
				}
			}
			f, err := os.Create(out)
			if err != nil {
				return err
			}
			defer f.Close()
			if _, err := f.WriteString(starterPolicyComment); err != nil {
				return err
			}
			enc := yaml.NewEncoder(f)
			enc.SetIndent(2)
			if err := enc.Encode(policy.Default()); err != nil {
				return err
			}
			if err := enc.Close(); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "wrote %s\n", out)
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "output", "o", "skillsig.policy.yaml", "output path")
	cmd.Flags().BoolVar(&force, "force", false, "overwrite existing file")
	return cmd
}

func newPolicyCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check <policy-file>",
		Short: "Validate a policy file's syntax and rule structure",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := policy.Load(args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "policy %q OK — %d rule(s)\n", p.Metadata.Name, len(p.Spec.Rules))
			for _, r := range p.Spec.Rules {
				fmt.Fprintf(cmd.OutOrStdout(), "  - %s\n", r.Name)
			}
			return nil
		},
	}
	return cmd
}

const starterPolicyComment = `# skillsig.policy.yaml — verification policy for Claude Code skills.
#
# Edit this file to encode the trust assumptions of your project.
# Skillsig does not ship with a default trust root, by design.
#
# A policy is a disjunction of rules: at least one must match.
# A rule is a conjunction of conditions: every set field must hold.
#
# Field semantics mirror cosign's --certificate-identity*/--certificate-oidc-issuer*.
`

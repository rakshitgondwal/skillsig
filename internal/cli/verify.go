package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/rakshitgondwal/skillsig/internal/lock"
	"github.com/rakshitgondwal/skillsig/internal/policy"
	"github.com/rakshitgondwal/skillsig/internal/verify"
)

func newVerifyCmd() *cobra.Command {
	var (
		policyPath  string
		bundlePath  string
		lockPath    string
		ref         string
		trustedRoot string
		skipSig     bool
		jsonOutput  bool
	)
	cmd := &cobra.Command{
		Use:   "verify <skill-dir>",
		Short: "Verify a Claude Code skill against a policy and (optionally) a lockfile",
		Long: `verify checks that a skill directory was signed by an identity allowed by your
policy, and (if a lockfile entry is supplied) that its digest matches the pinned value.

A skill is "trusted" only when ALL of these pass:

  digest        — directory hashes to a sha256 we can recompute
  lockfile      — pinned digest matches (when --lockfile + --ref supplied)
  bundle        — a sigstore bundle exists adjacent to the skill
  signature     — sigstore-go verification succeeds against the trust root
  policy        — at least one policy rule matches the signing identity

Failure prints which step failed and why.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if policyPath == "" {
				return fmt.Errorf("--policy is required")
			}
			pol, err := policy.Load(policyPath)
			if err != nil {
				return err
			}
			req := verify.Request{
				SkillDir:        args[0],
				BundlePath:      bundlePath,
				Policy:          pol,
				Ref:             ref,
				TrustedRootPath: trustedRoot,
				SkipSignature:   skipSig,
			}
			if lockPath != "" {
				lf, err := lock.Load(lockPath)
				if err != nil {
					return fmt.Errorf("load lockfile: %w", err)
				}
				req.Lockfile = lf
			}

			res, err := verify.Verify(context.Background(), req)
			if err != nil {
				return err
			}

			if jsonOutput {
				return renderJSON(cmd.OutOrStdout(), res)
			}
			renderText(cmd.OutOrStdout(), res)
			if !res.Trusted() {
				return fmt.Errorf("skill is not trusted by policy")
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&policyPath, "policy", "p", "", "path to skillsig policy YAML (required)")
	cmd.Flags().StringVar(&bundlePath, "bundle", "", "explicit path to sigstore bundle (otherwise auto-discovered)")
	cmd.Flags().StringVar(&lockPath, "lockfile", "", "path to skillsig.lock (optional)")
	cmd.Flags().StringVar(&ref, "ref", "", "lockfile key for this skill (only consulted with --lockfile)")
	cmd.Flags().StringVar(&trustedRoot, "trusted-root", "", "path to a sigstore trusted_root.json (default: fetch via TUF)")
	cmd.Flags().BoolVar(&skipSig, "skip-signature", false, "DO NOT use for trust decisions; skips crypto verification")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "render result as JSON")
	return cmd
}

func renderText(w io.Writer, r *verify.Result) {
	for _, s := range r.Steps {
		mark := "✓"
		if !s.OK {
			mark = "✗"
		}
		if s.Detail != "" {
			fmt.Fprintf(w, "  %s %-12s %s\n", mark, s.Name, s.Detail)
		} else {
			fmt.Fprintf(w, "  %s %-12s\n", mark, s.Name)
		}
	}
	for _, warn := range r.Warnings {
		fmt.Fprintf(w, "  ⚠ warning      %s\n", warn)
	}
	if r.Trusted() {
		fmt.Fprintf(w, "\nTRUSTED — matched policy rule %q\n", r.MatchedRule)
		return
	}
	fmt.Fprintf(w, "\nNOT TRUSTED\n")
	if len(r.PolicyResults) > 0 {
		fmt.Fprintf(w, "policy rejection reasons:\n")
		for _, mr := range r.PolicyResults {
			for _, reason := range mr.Reasons {
				fmt.Fprintf(w, "  - rule %q: %s\n", mr.Rule, reason)
			}
		}
	}
}

type verifyDTO struct {
	Trusted       bool                 `json:"trusted"`
	MatchedRule   string               `json:"matchedRule,omitempty"`
	Digest        string               `json:"digest,omitempty"`
	BundleDigest  string               `json:"bundleDigest,omitempty"`
	Subject       policy.Subject       `json:"subject"`
	Steps         []verify.Step        `json:"steps"`
	PolicyResults []policy.MatchResult `json:"policyResults,omitempty"`
	Warnings      []string             `json:"warnings,omitempty"`
}

func renderJSON(w io.Writer, r *verify.Result) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(verifyDTO{
		Trusted:       r.Trusted(),
		MatchedRule:   r.MatchedRule,
		Digest:        string(r.Digest),
		BundleDigest:  string(r.BundleDigest),
		Subject:       r.Subject,
		Steps:         r.Steps,
		PolicyResults: r.PolicyResults,
		Warnings:      r.Warnings,
	})
}

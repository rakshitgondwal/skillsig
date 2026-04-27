package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rakshitgondwal/skillsig/internal/lock"
	"github.com/rakshitgondwal/skillsig/internal/policy"
	"github.com/rakshitgondwal/skillsig/internal/verify"
)

// hookEnvVar is the environment variable Claude Code sets to the path
// it is about to read or execute. The hook reads it via --hook-mode
// instead of receiving it through the shell command line, which removes
// the shell-injection surface entirely (#6).
const hookEnvVar = "CLAUDE_TOOL_INPUT_PATH"

// defaultSkillsRoot is the conventional location skill directories
// live on a personal Claude Code install.
const defaultSkillsRoot = "~/.claude/skills/"

func newVerifyCmd() *cobra.Command {
	var (
		policyPath  string
		bundlePath  string
		lockPath    string
		ref         string
		trustedRoot string
		skipSig     bool
		jsonOutput  bool
		hookMode    bool
		skillsRoot  string
	)
	cmd := &cobra.Command{
		Use:   "verify [skill-dir]",
		Short: "Verify a Claude Code skill against a policy and (optionally) a lockfile",
		Long: `verify checks that a skill directory was signed by an identity allowed by your
policy, and (if a lockfile entry is supplied) that its digest matches the pinned value.

A skill is "trusted" only when ALL of these pass:

  digest        — directory hashes to a sha256 we can recompute
  lockfile      — pinned digest matches (when --lockfile + --ref supplied)
  bundle        — a sigstore bundle exists adjacent to the skill
  signature     — sigstore-go verification succeeds against the trust root
  policy        — at least one policy rule matches the signing identity

Failure prints which step failed and why.

In --hook-mode, the skill directory is resolved from $CLAUDE_TOOL_INPUT_PATH
instead of from a positional argument. The path is scoped against
--skills-root; tool calls outside that prefix are silently allowed (exit 0)
without verification. Tool calls inside it walk up to find SKILL.md and
verify that directory.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if hookMode {
				if len(args) > 0 {
					return fmt.Errorf("--hook-mode does not accept a positional skill argument; the skill is resolved from $%s", hookEnvVar)
				}
				return nil
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if policyPath == "" {
				return fmt.Errorf("--policy is required")
			}
			pol, err := policy.Load(policyPath)
			if err != nil {
				return err
			}

			var skillDir string
			if hookMode {
				if skillsRoot == "" {
					skillsRoot = defaultSkillsRoot
				}
				d, ok, err := resolveHookSkillDir(skillsRoot)
				if err != nil {
					return err
				}
				if !ok {
					// Not a skill operation. Silent allow — exit 0 so
					// Claude Code proceeds with the original tool call.
					return nil
				}
				skillDir = d
			} else {
				skillDir = args[0]
			}

			req := verify.Request{
				SkillDir:        skillDir,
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

			if hookMode {
				// Quiet success in hook mode so the operator's logs stay
				// readable. On failure, render to stderr so Claude Code
				// captures the reason in its hook log.
				if !res.Trusted() {
					renderText(cmd.ErrOrStderr(), res)
					return fmt.Errorf("skill at %s is not trusted by policy", skillDir)
				}
				return nil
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
	cmd.Flags().BoolVar(&hookMode, "hook-mode", false, "resolve the skill from $"+hookEnvVar+"; suitable for Claude Code PreToolUse hooks")
	cmd.Flags().StringVar(&skillsRoot, "skills-root", "", "directory under which to gate verification when --hook-mode is set (default "+defaultSkillsRoot+")")
	return cmd
}

// resolveHookSkillDir reads CLAUDE_TOOL_INPUT_PATH from the environment,
// scopes it against skillsRoot, and walks up the directory tree to find
// the nearest ancestor containing SKILL.md.
//
// Returns:
//   - (dir, true, nil)  — a skill was found at dir; verification should proceed.
//   - ("", false, nil)  — the operation is not a skill operation
//     (env var unset, path outside skills-root, no SKILL.md ancestor).
//     The hook should silently allow.
//   - ("", false, err) — a real error (filesystem permission, etc).
func resolveHookSkillDir(skillsRoot string) (string, bool, error) {
	inputPath := os.Getenv(hookEnvVar)
	if inputPath == "" {
		return "", false, nil
	}

	absRoot, err := absExpand(skillsRoot)
	if err != nil {
		return "", false, fmt.Errorf("--skills-root: %w", err)
	}
	absInput, err := filepath.Abs(inputPath)
	if err != nil {
		return "", false, fmt.Errorf("$%s: %w", hookEnvVar, err)
	}

	if !isUnder(absInput, absRoot) {
		return "", false, nil
	}

	// Start the walk at absInput if it's a directory or doesn't exist
	// yet (Claude Code may be about to write a new file). Otherwise,
	// start at its parent.
	cur := absInput
	info, err := os.Stat(cur)
	switch {
	case err == nil && !info.IsDir():
		cur = filepath.Dir(cur)
	case err != nil && errors.Is(err, fs.ErrNotExist):
		cur = filepath.Dir(cur)
	case err != nil:
		return "", false, fmt.Errorf("stat %s: %w", cur, err)
	}

	cleanRoot := filepath.Clean(absRoot)
	for i := 0; i < 64; i++ {
		if filepath.Clean(cur) == cleanRoot {
			// Reached the skills-root container without finding a
			// SKILL.md — not a skill operation.
			return "", false, nil
		}
		if _, err := os.Stat(filepath.Join(cur, "SKILL.md")); err == nil {
			return cur, true, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			// Hit filesystem root.
			return "", false, nil
		}
		cur = parent
	}
	return "", false, fmt.Errorf("walked too deep looking for SKILL.md under %s", absRoot)
}

// absExpand returns the absolute, ~-expanded form of p.
func absExpand(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("home dir: %w", err)
		}
		if p == "~" {
			p = home
		} else {
			p = filepath.Join(home, p[2:])
		}
	}
	return filepath.Abs(p)
}

// isUnder reports whether path is inside parent (or equal to it).
// Both arguments must be absolute.
func isUnder(path, parent string) bool {
	pathClean := filepath.Clean(path)
	parentClean := filepath.Clean(parent)
	if pathClean == parentClean {
		return true
	}
	rel, err := filepath.Rel(parentClean, pathClean)
	if err != nil {
		return false
	}
	return rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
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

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

// defaultSkillsRoot is the conventional location skill directories
// live on a personal Claude Code install.
const defaultSkillsRoot = "~/.claude/skills/"

// blockExitCode is the exit code Claude Code interprets as "deny this
// tool call" for a PreToolUse hook. See
// https://code.claude.com/docs/en/hooks.
const blockExitCode = 2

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

Failure prints which step failed and why.

In --hook-mode, the skill directory is resolved from a Claude Code
PreToolUse JSON event read from stdin: the file path is taken from
tool_input.file_path (file-path-bearing tools only), scope-checked
against --skills-root, and walked up to find SKILL.md. Tool calls
outside the skills root or against tools without a file path
silently allow (exit 0). A trust failure exits with code 2, which
Claude Code interprets as "block the tool call".`,
		Args: func(cmd *cobra.Command, args []string) error {
			if hookMode {
				if len(args) > 0 {
					return fmt.Errorf("--hook-mode does not accept a positional skill argument; the skill is resolved from stdin JSON")
				}
				return nil
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if hookMode {
				return runHookMode(cmd, hookModeOpts{
					policyPath:  policyPath,
					bundlePath:  bundlePath,
					lockPath:    lockPath,
					ref:         ref,
					trustedRoot: trustedRoot,
					skipSig:     skipSig,
					skillsRoot:  skillsRoot,
				})
			}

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
				if err := renderJSON(cmd.OutOrStdout(), res); err != nil {
					return err
				}
			} else {
				renderText(cmd.OutOrStdout(), res)
			}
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
	cmd.Flags().BoolVar(&hookMode, "hook-mode", false, "consume Claude Code PreToolUse JSON on stdin; suitable for hooks")
	cmd.Flags().StringVar(&skillsRoot, "skills-root", "", "directory under which to gate verification when --hook-mode is set (default "+defaultSkillsRoot+")")
	return cmd
}

// hookModeOpts bundles the verify flags relevant to hook-mode so the
// dispatcher can call runHookMode without a long parameter list.
type hookModeOpts struct {
	policyPath  string
	bundlePath  string
	lockPath    string
	ref         string
	trustedRoot string
	skipSig     bool
	skillsRoot  string
}

// runHookMode is the verify entry point used when --hook-mode is set.
//
// Order matters: scope resolution runs FIRST, before any
// policy/lockfile loading. That is deliberate — Claude Code treats
// exit code 1 as non-blocking and proceeds with the tool call (per
// https://code.claude.com/docs/en/hooks), so a fail-open path here
// would silently weaken the gate to a no-op for in-scope skill
// operations. The contract:
//
//   - Out-of-scope tool calls → silent allow (exit 0). Reached without
//     touching the policy or lockfile, so a broken --policy or
//     --lockfile path doesn't leak hook errors onto unrelated tool
//     calls.
//   - In-scope skill identified → from this point every failure path
//     is fail-closed via os.Exit(blockExitCode). We never return
//     through cobra's normal error path, because that exits 1 and
//     the tool would proceed unverified.
func runHookMode(cmd *cobra.Command, o hookModeOpts) error {
	if o.skillsRoot == "" {
		o.skillsRoot = defaultSkillsRoot
	}

	skillDir, inScope, err := resolveHookSkillDir(cmd.InOrStdin(), o.skillsRoot)
	if err != nil {
		// Malformed stdin: cannot determine whether the call is
		// in-scope, so fail closed.
		fmt.Fprintf(cmd.ErrOrStderr(), "skillsig: %v\n", err)
		os.Exit(blockExitCode)
	}
	if !inScope {
		return nil
	}

	if o.policyPath == "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "skillsig: --policy is required to verify skill at %s\n", skillDir)
		os.Exit(blockExitCode)
	}
	pol, err := policy.Load(o.policyPath)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "skillsig: load policy: %v\n", err)
		os.Exit(blockExitCode)
	}

	req := verify.Request{
		SkillDir:        skillDir,
		BundlePath:      o.bundlePath,
		Policy:          pol,
		Ref:             o.ref,
		TrustedRootPath: o.trustedRoot,
		SkipSignature:   o.skipSig,
	}
	if o.lockPath != "" {
		lf, err := lock.Load(o.lockPath)
		if err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "skillsig: load lockfile: %v\n", err)
			os.Exit(blockExitCode)
		}
		req.Lockfile = lf
	}

	res, err := verify.Verify(context.Background(), req)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "skillsig: verify: %v\n", err)
		os.Exit(blockExitCode)
	}
	if !res.Trusted() {
		renderText(cmd.ErrOrStderr(), res)
		fmt.Fprintf(cmd.ErrOrStderr(), "skill at %s is not trusted by policy\n", skillDir)
		os.Exit(blockExitCode)
	}
	return nil
}

// hookEvent is the subset of Claude Code's PreToolUse JSON we care
// about. The full schema includes session_id, transcript_path, cwd,
// permission_mode, and hook_event_name; we ignore those because they
// don't affect the verification decision.
//
// Schema reference: https://code.claude.com/docs/en/hooks
type hookEvent struct {
	ToolName  string         `json:"tool_name"`
	ToolInput map[string]any `json:"tool_input"`
}

// pathBearingTools are the Claude Code tools whose tool_input contains
// a file_path. For other tools (Bash, Grep, Glob, WebFetch, WebSearch,
// Task, etc.), there is no single path skillsig can verify against, so
// the hook silently allows those tool calls. This is a documented
// coverage gap.
var pathBearingTools = map[string]bool{
	"Read":         true,
	"Write":        true,
	"Edit":         true,
	"MultiEdit":    true,
	"NotebookEdit": true,
}

// resolveHookSkillDir reads a Claude Code PreToolUse JSON event from
// stdin, extracts tool_input.file_path, scope-checks against
// skillsRoot, and walks up the directory tree to find the nearest
// ancestor containing SKILL.md.
//
// Returns:
//   - (dir, true, nil)  — a skill was found at dir; verification should proceed.
//   - ("", false, nil)  — the operation is not a skill operation (tool
//     has no file_path, path outside skills-root, or no SKILL.md
//     ancestor). The hook should silently allow.
//   - ("", false, err) — a real error (malformed stdin, filesystem error).
func resolveHookSkillDir(stdin io.Reader, skillsRoot string) (string, bool, error) {
	var ev hookEvent
	if err := json.NewDecoder(stdin).Decode(&ev); err != nil {
		return "", false, fmt.Errorf("decode hook stdin: %w", err)
	}
	if !pathBearingTools[ev.ToolName] {
		return "", false, nil
	}
	fp, _ := ev.ToolInput["file_path"].(string)
	if fp == "" {
		return "", false, nil
	}

	absRoot, err := absExpand(skillsRoot)
	if err != nil {
		return "", false, fmt.Errorf("--skills-root: %w", err)
	}
	absInput, err := filepath.Abs(fp)
	if err != nil {
		return "", false, fmt.Errorf("tool_input.file_path: %w", err)
	}

	if !isUnder(absInput, absRoot) {
		return "", false, nil
	}

	// Walk up from absInput. If it's a regular file or doesn't exist
	// yet (Claude Code may be about to create it), start at its parent.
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
	for {
		if filepath.Clean(cur) == cleanRoot {
			return "", false, nil
		}
		if _, err := os.Stat(filepath.Join(cur, "SKILL.md")); err == nil {
			return cur, true, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false, nil
		}
		cur = parent
	}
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

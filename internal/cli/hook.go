package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/spf13/cobra"
)

func newHookCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hook",
		Short: "Emit Claude Code hook configuration that gates skill installs on skillsig verification",
	}
	cmd.AddCommand(newHookPrintCmd())
	return cmd
}

func newHookPrintCmd() *cobra.Command {
	var (
		policyPath string
		lockPath   string
		skillsRoot string
	)
	cmd := &cobra.Command{
		Use:   "print",
		Short: "Print a Claude Code PreToolUse hook fragment to stdout",
		Long: `print emits a JSON fragment suitable for ~/.claude/settings.json hooks.

The fragment installs a PreToolUse hook that runs ` + "`skillsig verify --hook-mode`" + ` on every Read / Bash / Edit tool call. The verify command reads ` + "`$" + hookEnvVar + "`" + ` from the hook process's environment (set by Claude Code), checks whether the path is under --skills-root, walks up to find SKILL.md, and verifies that directory.

Tool calls outside the skills root are silently allowed; tool calls inside it are gated on a passing verify. The hook command never interpolates the tool-input path through the shell, so there is no shell-injection surface for malicious skill directory names.

Append the printed object to your settings.json under "hooks.PreToolUse".`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if policyPath == "" {
				return fmt.Errorf("--policy is required")
			}
			parts := []string{
				"skillsig", "verify",
				"--policy", shellQuoteIfNeeded(policyPath),
			}
			if lockPath != "" {
				parts = append(parts, "--lockfile", shellQuoteIfNeeded(lockPath))
			}
			if skillsRoot != "" {
				parts = append(parts, "--skills-root", shellQuoteIfNeeded(skillsRoot))
			}
			parts = append(parts, "--hook-mode")

			fragment := hookFragment{
				Matcher: "Read|Bash|Edit",
				Hooks: []hookEntry{
					{
						Type:    "command",
						Command: strings.Join(parts, " "),
					},
				},
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(fragment)
		},
	}
	cmd.Flags().StringVarP(&policyPath, "policy", "p", "skillsig.policy.yaml", "path to skillsig policy")
	cmd.Flags().StringVar(&lockPath, "lockfile", "skillsig.lock", "path to skillsig.lock")
	cmd.Flags().StringVar(&skillsRoot, "skills-root", defaultSkillsRoot, "directory under which to gate tool calls (passed to skillsig verify --skills-root)")
	return cmd
}

// hookFragment is one entry under settings.json's hooks.PreToolUse array.
// Claude Code's matcher is a regex string applied to the tool name; path
// scoping happens inside the hook command itself (skillsig verify
// --hook-mode handles it via --skills-root).
type hookFragment struct {
	Matcher string      `json:"matcher"`
	Hooks   []hookEntry `json:"hooks"`
}

type hookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

// shellQuoteIfNeeded returns s unchanged when it contains only characters
// the shell will pass through literally as-is, and single-quotes it
// otherwise. The common case (a path like /etc/skillsig/policy.yaml) is
// returned unchanged so the emitted hook command stays readable.
//
// Single-quoting handles spaces, semicolons, pipes, redirects, glob
// characters, dollar signs, and everything else POSIX-shell-special.
// Embedded single quotes are escaped with the standard '\'' pattern
// (close-quote, escaped-quote, reopen-quote).
func shellQuoteIfNeeded(s string) string {
	if isShellSafe(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// isShellSafe reports whether s consists only of characters a POSIX
// shell will treat as literal text without quoting. Conservative: any
// character outside the safe set forces quoting.
func isShellSafe(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r):
			continue
		case r == '/' || r == '.' || r == '-' || r == '_' || r == ':' || r == '@' || r == '+' || r == '=' || r == ',':
			continue
		default:
			return false
		}
	}
	return true
}

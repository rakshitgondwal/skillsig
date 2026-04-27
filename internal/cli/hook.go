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

The fragment installs a PreToolUse hook that runs ` + "`skillsig verify --hook-mode`" + `. Claude Code feeds the hook a PreToolUse JSON event on stdin; verify reads ` + "`tool_input.file_path`" + ` from it (for Read/Write/Edit/MultiEdit/NotebookEdit calls), checks whether the path is under --skills-root, walks up to find SKILL.md, and verifies that directory.

Tool calls outside the skills root or against tools without a file_path (Bash, Grep, Glob, WebFetch, etc.) are silently allowed; tool calls inside it are gated on a passing verify. Verification failure exits with code 2, which Claude Code interprets as "block the tool call".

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
				Matcher: "Read|Write|Edit|MultiEdit|NotebookEdit",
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

// hookFragment is one entry under settings.json's hooks.PreToolUse.
// Claude Code's matcher is a regex / pipe-separated list of tool names
// per https://code.claude.com/docs/en/hooks. Path scoping happens
// inside the hook command itself (skillsig verify --skills-root).
type hookFragment struct {
	Matcher string      `json:"matcher"`
	Hooks   []hookEntry `json:"hooks"`
}

type hookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

// shellQuoteIfNeeded returns s unchanged if it contains only characters
// the shell takes literally; otherwise it single-quotes s, escaping
// any embedded single quote with the standard '\'' POSIX pattern. The
// emitted hook command stays readable for the typical case (paths like
// /etc/skillsig/policy.yaml) but stays correct for paths with spaces
// or shell metacharacters.
func shellQuoteIfNeeded(s string) string {
	if isShellSafe(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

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

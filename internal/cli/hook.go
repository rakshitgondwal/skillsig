package cli

import (
	"encoding/json"
	"fmt"
	"strings"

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

The fragment installs a PreToolUse hook that runs 'skillsig verify' against
any path under your skills directory before Claude is allowed to read or
execute it. The hook exits non-zero on verification failure, which Claude
Code interprets as a tool-call denial.

Append the printed object to your settings.json under "hooks.PreToolUse".`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if policyPath == "" {
				return fmt.Errorf("--policy is required")
			}
			// Operator-supplied paths are single-quoted so embedded
			// metacharacters (spaces, ;, |, &, $, backtick) are taken as
			// literal bytes by the shell. The `--` separator stops cobra
			// from interpreting a tool-input path that happens to start
			// with `-` as a flag. The variable expansion is double-quoted
			// so the shell preserves whitespace and metacharacters when
			// expanding $CLAUDE_TOOL_INPUT_PATH at hook-fire time.
			parts := []string{"skillsig", "verify", "--policy", shellQuote(policyPath)}
			if lockPath != "" {
				parts = append(parts, "--lockfile", shellQuote(lockPath))
			}
			parts = append(parts, "--", `"$CLAUDE_TOOL_INPUT_PATH"`)

			fragment := hookFragment{
				Matcher: matcher{ToolName: "Read|Bash|Edit", PathStartsWith: skillsRoot},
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
	cmd.Flags().StringVar(&skillsRoot, "skills-root", "~/.claude/skills/", "directory under which to gate tool calls")
	return cmd
}

type hookFragment struct {
	Matcher matcher     `json:"matcher"`
	Hooks   []hookEntry `json:"hooks"`
}

type matcher struct {
	ToolName       string `json:"toolName,omitempty"`
	PathStartsWith string `json:"pathStartsWith,omitempty"`
}

type hookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

// shellQuote returns s wrapped in POSIX-shell single quotes. Inside
// single quotes the shell takes every character literally, except for
// another single quote which closes the quoted string. We handle that
// case with the standard close-quote / escaped-quote / reopen-quote
// pattern: '\''.
//
// Example: bob's policy.yaml -> 'bob'\''s policy.yaml'
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

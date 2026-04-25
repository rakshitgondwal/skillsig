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
			cmdline := []string{"skillsig", "verify", "--policy", policyPath}
			if lockPath != "" {
				cmdline = append(cmdline, "--lockfile", lockPath)
			}
			cmdline = append(cmdline, "$CLAUDE_TOOL_INPUT_PATH")

			fragment := hookFragment{
				Matcher: matcher{ToolName: "Read|Bash|Edit", PathStartsWith: skillsRoot},
				Hooks: []hookEntry{
					{
						Type:    "command",
						Command: strings.Join(cmdline, " "),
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

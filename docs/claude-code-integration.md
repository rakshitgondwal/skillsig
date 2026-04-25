# Claude Code integration

skillsig is a CLI. To make it block-by-default for skill installs, you
wire it into Claude Code's hook system. This file explains how.

## What hooks are (briefly)

Claude Code's hooks let you run an external command in response to
agent-loop events. The relevant event for skill verification is
`PreToolUse` — Claude is about to invoke a tool, and you have a
chance to inspect or refuse the call.

The command runs synchronously. Exit 0 means "allow the tool call as
intended." Exit non-zero (or, in newer Claude Code releases, a
structured JSON decision payload) means "deny." Claude tells the user
the call was blocked and continues the session.

If you've never wired up a hook before, the official Claude Code docs
on hooks are the canonical reference — this file assumes you've at
least skimmed them.

## The simplest possible integration

Generate the hook fragment:

```sh
skillsig hook print \
  --policy ~/.claude/skillsig.policy.yaml \
  --lockfile ~/.claude/skillsig.lock \
  --skills-root ~/.claude/skills/
```

It prints:

```jsonc
{
  "matcher": {
    "toolName": "Read|Bash|Edit",
    "pathStartsWith": "~/.claude/skills/"
  },
  "hooks": [
    {
      "type": "command",
      "command": "skillsig verify --policy ~/.claude/skillsig.policy.yaml --lockfile ~/.claude/skillsig.lock $CLAUDE_TOOL_INPUT_PATH"
    }
  ]
}
```

Append that object to your `~/.claude/settings.json`'s
`hooks.PreToolUse` array. Done.

## What the matcher means

```jsonc
"matcher": {
  "toolName": "Read|Bash|Edit",
  "pathStartsWith": "~/.claude/skills/"
}
```

The hook only runs when:

1. The tool being called is one of `Read`, `Bash`, or `Edit`. Those are
   the three Claude Code tools that touch on-disk content. Other tools
   (`WebFetch`, `Task`, etc.) cannot read skill bytes, so verifying
   them would just slow Claude down for no security gain.
2. The tool's input path starts with the skills root. Tool calls into
   `/tmp/foo`, `~/projects/...`, etc. don't run the hook. Only paths
   under `~/.claude/skills/` do.

This is deliberately conservative: a missed match is a failure to
gate, but the alternative — running `skillsig verify` on every Read
tool call ever, including reading user code — would be both slow and
incorrect (skillsig only knows how to verify skill directories).

## What gets verified

The skill that contains `$CLAUDE_TOOL_INPUT_PATH`. That's the
directory at or above the input path that contains a `SKILL.md` file.

skillsig's `verify <skill-dir>` expects the skill dir, not an
arbitrary path inside one. If a future Claude Code release passes a
file path rather than a directory, the hook will need to walk up to
find the skill root. Today the assumption is that hook input paths
are skill-directory-shaped.

## Performance

Each hook invocation does:

1. Walk + tar the skill directory (fast; tens of microseconds for a
   typical skill).
2. Open + parse `skillsig.lock`, `skillsig.policy.yaml` (fast).
3. Open + parse the bundle (fast).
4. **Fetch the sigstore TUF root** (slow — network round-trip,
   typically 100-500ms).
5. Verify the signature, check Rekor inclusion proof (fast once the
   trust root is in hand).

The TUF fetch is the expensive part. For interactive use it's
tolerable; for high-frequency hooks (e.g. running on every Read tool
call across a 30-skill setup), it'll be the bottleneck.

Mitigations, in order:

- **Cache the trusted root locally.** sigstore-go supports this; the
  current skillsig binary doesn't surface the cache path. Patch
  welcome — this is a high-leverage two-line change.
- **Pass `--trusted-root path/to/cached/trusted_root.json`.** If you
  download a vetted root once and keep it on disk, the network call is
  skipped entirely. This is the recommended pattern for org rollouts.
- **Long-running daemon mode.** A future `skillsig daemon` could
  amortize the trust-root fetch across requests via a Unix socket.
  Not implemented today.

In the worst case, the bottleneck for hook latency is the
network. In the typical case (cached or `--trusted-root`-pointed),
verification is sub-50ms.

## Failure mode

When `skillsig verify` exits non-zero, Claude Code interprets that as
"deny this tool call." The user sees a message that the tool call was
blocked. Claude does not get to retry the same tool call.

In current Claude Code behavior, the user sees a generic "blocked by
hook" message. Skillsig's stderr output (which contains the failed
step name and reason) goes to a log Claude Code shows on demand — not
to the user inline.

A planned upgrade is to switch the hook to return a structured JSON
decision payload (`{"decision": "deny", "reason": "..."}`) so Claude
can quote the rejection reason directly in its response to the user.
That's [tracked as a roadmap item](./README.md#whats-missing); it's a
small change to `internal/cli/hook.go` plus rendering in
`internal/cli/verify.go`.

## Patterns

### Allow-with-prompt

If you don't want fail-closed but do want the user to be informed, use
a `Permissions` decision instead of denying:

```jsonc
"hooks": [
  {
    "type": "command",
    "command": "skillsig verify --policy ... --lockfile ... $CLAUDE_TOOL_INPUT_PATH || (echo 'WARNING: skill not verified by skillsig' >&2; exit 0)"
  }
]
```

This is **not recommended** for production. It defeats the purpose of
the hook — Claude proceeds to load the skill anyway. Use it only
during initial rollout when you're still building out lockfile
coverage.

### Per-skill exemption

Some skills are trusted-by-construction (your own dev-time skills you
haven't bothered to sign). Add a path-prefix exemption to the matcher:

```jsonc
"matcher": {
  "toolName": "Read|Bash|Edit",
  "pathStartsWith": "~/.claude/skills/",
  "pathDoesNotStartWith": "~/.claude/skills/_unsigned/"
}
```

Park your unsigned skills under `_unsigned/`; they bypass the gate.
This is the same pattern as `.gitignore`-shaped opt-out — easy to
understand, hard to abuse if you've named the bypass directory
deliberately.

### Multiple policies for different skill sets

If different skill sources should have different identity allowlists
(e.g. internal skills should not need a public-Rekor entry), wire two
hooks with different matchers:

```jsonc
"hooks": {
  "PreToolUse": [
    {
      "matcher": { "pathStartsWith": "~/.claude/skills/external/" },
      "hooks": [{ "type": "command", "command": "skillsig verify --policy external.yaml ..." }]
    },
    {
      "matcher": { "pathStartsWith": "~/.claude/skills/internal/" },
      "hooks": [{ "type": "command", "command": "skillsig verify --policy internal.yaml --trusted-root /etc/internal-root.json ..." }]
    }
  ]
}
```

Claude Code matches in array order; the first match wins.

## Operational concerns

- **The `skillsig` binary itself must be trusted.** The hook runs
  whichever binary is on `$PATH`. If an attacker can replace it, the
  whole gate is bypassed. Distribute it via your org's signed binary
  channel (homebrew tap, MDM-pushed package, internal apt repo).
- **`skillsig.lock` and `skillsig.policy.yaml` must be trusted.**
  Same story. They're plain YAML files; if an attacker can edit them,
  they can add their own signing identity to the allowlist. Pin them
  in version control and treat changes as security-review events.
- **The trust root must be trusted.** Either trust the sigstore public
  TUF root (the default, and the same trust assumption every cosign
  user makes), or distribute a known-good `trusted_root.json` along
  with your managed settings.

These are not skillsig-specific properties; they're load-bearing for
any signature-verification system. skillsig adds them to the things
your config-management story needs to cover, alongside everything else
that already needs that story.

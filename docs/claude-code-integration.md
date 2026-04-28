# Claude Code integration

skillsig is a CLI. To make it gate skill loads automatically inside
Claude Code, you wire it into the `PreToolUse` hook system. This file
explains how.

## What hooks are (briefly)

Claude Code's hooks let you run an external command in response to
agent-loop events. The relevant event for skill verification is
`PreToolUse` — Claude is about to invoke a tool, and you have a chance
to inspect or refuse the call.

The hook command runs synchronously. Claude Code pipes the PreToolUse
event to it as JSON on stdin. The hook decides via exit code:

- **Exit 0** — Claude Code proceeds with the tool call.
- **Exit 2** — Claude Code blocks the tool call. stderr is fed back to
  Claude as the rejection reason.
- **Exit 1 (or any other non-zero)** — *non-blocking error*. Claude Code
  shows the stderr as a hook-error notice but proceeds with the tool
  call anyway. **Important: exit 1 is NOT a block.** Hooks that mean to
  enforce a policy must exit 2. See
  [https://code.claude.com/docs/en/hooks](https://code.claude.com/docs/en/hooks).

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
  "matcher": "Read|Write|Edit|MultiEdit|NotebookEdit",
  "hooks": [
    {
      "type": "command",
      "command": "skillsig verify --policy ~/.claude/skillsig.policy.yaml --lockfile ~/.claude/skillsig.lock --skills-root ~/.claude/skills/ --hook-mode"
    }
  ]
}
```

Append that object to your `~/.claude/settings.json`'s
`hooks.PreToolUse` array. Done.

## What the matcher means

```jsonc
"matcher": "Read|Write|Edit|MultiEdit|NotebookEdit"
```

Claude Code's `matcher` is a regex / pipe-separated list applied to
the `tool_name`. The hook only fires when the tool being called
matches one of the listed names. Those five tools are the only
file-path-bearing tools — they all carry a `tool_input.file_path`
field that names the file Claude is about to touch.

Tools that are *not* in the matcher (`Bash`, `Grep`, `Glob`,
`WebFetch`, `WebSearch`, `Task`, MCP tools, etc.) don't fire the hook
at all. They have no single path to verify against — `Bash` carries a
shell command, `Grep` carries a regex pattern, and so on. **This is a
documented coverage gap**: a skill could in principle ship a script
that gets executed via the agent's `Bash` tool without the hook
firing on the script's path. The mitigation is that the script *file*
typically gets read first (via `Read` or `Edit`), which does fire the
hook. If the threat model includes a Bash invocation that bypasses
that path, you need a different defence layer — not skillsig.

## What gets verified

The skill that contains the file Claude is about to touch.

When the hook fires, Claude Code pipes a JSON event to the hook
process on stdin:

```json
{
  "session_id": "abc123",
  "transcript_path": "/home/user/.claude/projects/.../transcript.jsonl",
  "cwd": "/home/user/my-project",
  "permission_mode": "default",
  "hook_event_name": "PreToolUse",
  "tool_name": "Read",
  "tool_input": {
    "file_path": "/home/user/.claude/skills/my-skill/scripts/install.sh"
  }
}
```

`skillsig verify --hook-mode` parses that JSON, reads
`tool_input.file_path`, and:

1. **Scope check.** If the path is not under `--skills-root`, exit 0
   silently. Not a skill operation; let Claude proceed without doing
   any policy/lockfile work.
2. **Walk up.** Starting from the file's directory, walk parent
   directories until one contains `SKILL.md`. That's the skill root.
   If no `SKILL.md` is found before reaching the skills-root container,
   exit 0 silently. Not a skill operation either.
3. **Verify the skill.** Run the standard verification pipeline against
   the skill root — digest, lockfile, bundle, signature, subject,
   policy. On success, exit 0. On any failure, exit 2 (block).

## Performance

Each hook invocation runs:

1. JSON decode of the stdin event (microseconds).
2. Scope check against `--skills-root` (microseconds).
3. **Lazy short-circuit**: if the path is outside the skills root or
   the tool isn't path-bearing, return immediately. No policy file is
   opened, no lockfile is read.
4. For in-scope skills only: walk up to find `SKILL.md`, then run the
   verification pipeline.

The expensive work is the verification pipeline itself — sigstore-go
fetches the public TUF trust root on first call (~100-500 ms over the
network). Mitigations:

- **Cache the trusted root locally.** Pass `--trusted-root path/to/cached/trusted_root.json` to bypass the network on each call. Recommended for org rollouts.
- **The lazy short-circuit limits exposure.** Only file-path-bearing tool calls *inside* the skills root pay the verification cost. Reads of project files, Bash invocations, and everything else exit in microseconds.

## Failure mode

When verification fails, `skillsig verify --hook-mode` writes the
failure detail (the same per-step checklist non-hook mode prints) to
stderr and exits 2. Claude Code shows the user the tool call was
blocked and surfaces the stderr as the rejection reason.

Errors that exit 2 (block):

- Verification verdict is `NOT TRUSTED`.
- The policy file fails to load (missing, malformed, wrong apiVersion).
- The lockfile fails to load.
- The verify pipeline returns a hard error (e.g., a symlink in the
  skill directory that the digest function refuses).
- The stdin JSON is malformed (can't determine whether the call is
  in-scope, so block).

Errors that exit 0 (silent allow) — only when not yet committed to a
skill operation:

- The path isn't under `--skills-root`.
- The tool isn't a file-path-bearing tool.
- No `SKILL.md` ancestor exists between the path and the skills root.

The split is deliberate: a broken `--policy` or `--lockfile` doesn't
spam hook errors on every unrelated tool call, but it *also* doesn't
let an in-scope skill operation slip through unverified.

## Patterns

### Per-skill exemption

Some skills are trusted-by-construction (your own dev-time skills you
haven't bothered to sign). Claude Code's `matcher` doesn't have a
path-prefix exclusion field, but you can put exempt skills under a
separate directory and use a *different* skills-root for the gated
ones:

```
~/.claude/skills/           ← gated by the hook
~/.claude/skills_unsigned/  ← never gated
```

Generate the hook with `--skills-root ~/.claude/skills/`. Anything
under `skills_unsigned/` falls outside the hook's `--skills-root`
prefix, so the scope check returns "not in scope" → silent allow.
Park your unsigned skills under `skills_unsigned/`; they bypass the
gate. This is the same pattern as `.gitignore`-shaped opt-out — easy
to understand, hard to abuse if you've named the bypass directory
deliberately.

### Multiple policies for different skill sets

If different skill sources should have different identity allowlists
(internal skills vs. external vendors, for example), keep them under
separate skills roots and emit a hook fragment for each:

```jsonc
"hooks": {
  "PreToolUse": [
    {
      "matcher": "Read|Write|Edit|MultiEdit|NotebookEdit",
      "hooks": [{
        "type": "command",
        "command": "skillsig verify --policy ~/.claude/external.policy.yaml --skills-root ~/.claude/skills/external/ --hook-mode"
      }]
    },
    {
      "matcher": "Read|Write|Edit|MultiEdit|NotebookEdit",
      "hooks": [{
        "type": "command",
        "command": "skillsig verify --policy ~/.claude/internal.policy.yaml --skills-root ~/.claude/skills/internal/ --hook-mode --trusted-root /etc/internal-root.json"
      }]
    }
  ]
}
```

Both hooks fire on every Read/Write/Edit/MultiEdit/NotebookEdit, but
each one short-circuits unless the file path falls under its own
`--skills-root`. So a tool call against
`~/.claude/skills/external/foo/SKILL.md` only triggers real
verification by the first hook; the second exits 0 immediately.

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
  with your managed settings via `--trusted-root`.

These are not skillsig-specific properties; they're load-bearing for
any signature-verification system. skillsig adds them to the things
your config-management story needs to cover, alongside everything else
that already needs that story.

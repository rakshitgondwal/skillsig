# Guide 5: Wire skillsig into Claude Code

**Time:** ~5 minutes.
**What you'll do:** generate a Claude Code PreToolUse hook fragment with
`skillsig hook print`, install it in `~/.claude/settings.json`, and confirm
it gates skill loads through skillsig.

By the end you'll have automatic verification every time Claude Code is
about to load a skill — no manual step required.

## What you need

- `skillsig` installed
- A Claude Code installation
- A policy file (`my-policy.yaml` from guide 2 works) and ideally a
  lockfile (`skillsig.lock` from guide 1)

## Step 1 — see what `skillsig hook print` produces

```sh
$ skillsig hook print \
    --policy /etc/skillsig/policy.yaml \
    --lockfile /etc/skillsig/lock.yaml \
    --skills-root /home/dev/.claude/skills/
{
  "matcher": {
    "toolName": "Read|Bash|Edit",
    "pathStartsWith": "/home/dev/.claude/skills/"
  },
  "hooks": [
    {
      "type": "command",
      "command": "skillsig verify --policy /etc/skillsig/policy.yaml --lockfile /etc/skillsig/lock.yaml $CLAUDE_TOOL_INPUT_PATH"
    }
  ]
}
```

What this fragment says, in plain terms:

- **`matcher.toolName`** — the hook only runs for `Read`, `Bash`, and `Edit`
  tool calls. Those are the three Claude Code tools that touch on-disk
  content. `WebFetch`, `Task`, etc. don't trigger the hook because they
  can't load a skill anyway.
- **`matcher.pathStartsWith`** — the hook only runs when the tool's input
  path starts with the skills root. Tool calls into `/tmp/foo` or
  `~/projects/...` don't run skillsig at all.
- **`hooks[0].command`** — the actual command that runs when both matchers
  fit. It calls `skillsig verify` against the path Claude Code is about to
  read or execute.

If `skillsig verify` exits 0, Claude Code allows the tool call. If it exits
non-zero, the call is denied and Claude tells the user.

## Step 2 — pick paths that match your setup

The default `--skills-root ~/.claude/skills/` is correct for most personal
installs. The default `--policy skillsig.policy.yaml` and `--lockfile
skillsig.lock` resolve relative to whatever directory Claude Code happens
to be running in, which is rarely what you want.

For a personal setup, point at absolute paths in your home directory:

```sh
$ skillsig hook print \
    --policy "$HOME/.claude/skillsig.policy.yaml" \
    --lockfile "$HOME/.claude/skillsig.lock" \
    --skills-root "$HOME/.claude/skills/"
```

For an org rollout pushed via managed settings, use system paths under
`/etc/`:

```sh
$ skillsig hook print \
    --policy /etc/skillsig/policy.yaml \
    --lockfile /etc/skillsig/lock.yaml \
    --skills-root /home/dev/.claude/skills/
```

## Step 3 — install the fragment in your settings

Open `~/.claude/settings.json` (create it if it doesn't exist). The file is
a JSON object that already has top-level keys like `theme`, `model`, and so
on. Find or add a `hooks` key, and inside it find or add a `PreToolUse`
array. Append the fragment from step 2:

```jsonc
{
  // ... whatever else is already in your settings.json ...
  "hooks": {
    "PreToolUse": [
      {
        "matcher": {
          "toolName": "Read|Bash|Edit",
          "pathStartsWith": "/home/dev/.claude/skills/"
        },
        "hooks": [
          {
            "type": "command",
            "command": "skillsig verify --policy /home/dev/.claude/skillsig.policy.yaml --lockfile /home/dev/.claude/skillsig.lock $CLAUDE_TOOL_INPUT_PATH"
          }
        ]
      }
    ]
  }
}
```

Save the file. The next Claude Code session picks up the new hook.

## Step 4 — install the policy and lockfile at the paths you referenced

The hook command names absolute paths to `skillsig.policy.yaml` and
`skillsig.lock`. Those files have to actually exist at those paths. Copy
yours over:

```sh
$ cp my-policy.yaml ~/.claude/skillsig.policy.yaml
$ cp skillsig.lock ~/.claude/skillsig.lock
```

(If you only have a policy and not a lockfile yet, drop the `--lockfile`
flag from the hook command.)

## Step 5 — test the gate

Verify the wiring works on the command line first, before relying on
Claude Code:

```sh
$ skillsig verify ~/.claude/skills/some-skill \
    --policy ~/.claude/skillsig.policy.yaml \
    --lockfile ~/.claude/skillsig.lock
```

If this prints `TRUSTED — matched policy rule "..."`, the hook will allow
the skill. If it prints `NOT TRUSTED`, the hook will block the skill, and
the failure reasons in the output are exactly what Claude Code's hook log
will record.

To see the gate fire from Claude Code's side, ask Claude to read or use a
skill:

> "Use the example skill at ~/.claude/skills/some-skill"

Claude attempts a `Read` or `Bash` tool call against a path under the
skills root, the hook fires, skillsig verifies, and Claude proceeds (if
trusted) or refuses (if not).

## Step 6 — generate the fragment with no lockfile

If you don't use a lockfile (e.g. your policy doesn't set
`requireLockfile: true`), pass an empty `--lockfile`:

```sh
$ skillsig hook print --policy /etc/skillsig/policy.yaml --lockfile "" --skills-root /home/dev/.claude/skills/
{
  "matcher": {
    "toolName": "Read|Bash|Edit",
    "pathStartsWith": "/home/dev/.claude/skills/"
  },
  "hooks": [
    {
      "type": "command",
      "command": "skillsig verify --policy /etc/skillsig/policy.yaml $CLAUDE_TOOL_INPUT_PATH"
    }
  ]
}
```

The lockfile flag is dropped from the emitted command. Useful for OSS
projects with a long tail of community skills where lockfile management
isn't worth the friction.

## Operational notes

- **The `skillsig` binary itself must be trusted.** The hook runs whichever
  binary is on `$PATH`. Distribute it via your org's signed channel
  (homebrew tap, MDM-pushed package, internal apt repo) — same story as
  any other security-critical CLI.
- **Policy and lockfile changes are security review events.** Treat them
  like RBAC config: PR with explicit approval, audit log, no silent edits.
- **Hook latency.** The TUF trust-root fetch is the slow part of every
  verification (~100-500ms over the network). For high-frequency hooks,
  cache the trusted root locally and pass `--trusted-root /path/to/cached.json`
  to bypass the network on each call. See
  [`docs/claude-code-integration.md`](../claude-code-integration.md) for the
  full latency story.
- **Failure UX today.** If skillsig refuses a skill, Claude Code shows a
  generic "blocked by hook" message; skillsig's stderr (with the failed
  step name and reason) is in Claude Code's hook log, not inline in the
  conversation.

## What you've learned

- `skillsig hook print` emits a ready-to-paste JSON fragment for Claude
  Code's `~/.claude/settings.json`.
- The fragment scopes the hook tightly: only Read/Bash/Edit, only paths
  under the skills root.
- Once installed, every skill load runs through `skillsig verify`
  automatically — no manual step.
- The policy and lockfile must exist at the paths the hook command names.
- The `skillsig` binary, the policy file, and the lockfile collectively
  define trust; any one of them being writable by an attacker bypasses
  the gate.

## Cleanup

To remove the gate:

```sh
$ $EDITOR ~/.claude/settings.json    # delete the hooks.PreToolUse entry
```

To switch to a different policy without changing the hook:

```sh
$ cp new-policy.yaml ~/.claude/skillsig.policy.yaml
```

The next Claude Code session picks up the new policy.

## What's next

- See [`docs/claude-code-integration.md`](../claude-code-integration.md) for
  advanced hook patterns: per-path policy routing, allow-with-prompt, exemption
  directories, trust-root caching.
- See [`docs/workflows.md`](../workflows.md) Persona C for org-wide
  rollout: managed settings, lockfile governance, allowlist updates.
- Run `skillsig hook print --help` for the full flag set.

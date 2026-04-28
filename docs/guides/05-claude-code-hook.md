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
  "matcher": "Read|Write|Edit|MultiEdit|NotebookEdit",
  "hooks": [
    {
      "type": "command",
      "command": "skillsig verify --policy /etc/skillsig/policy.yaml --lockfile /etc/skillsig/lock.yaml --skills-root /home/dev/.claude/skills/ --hook-mode"
    }
  ]
}
```

What this fragment says, in plain terms:

- **`matcher`** is a regex / pipe-separated list of tool names. The
  hook only runs when Claude is about to call one of those tools —
  the file-path-bearing tools (`Read`, `Write`, `Edit`, `MultiEdit`,
  `NotebookEdit`). Other tools (`Bash`, `Grep`, `WebFetch`, etc.)
  don't fire the hook.
- **`hooks[0].command`** is the actual command that runs. It calls
  `skillsig verify --hook-mode`. Claude Code pipes the PreToolUse
  event JSON to that command on stdin; skillsig parses it, scope-
  checks the file path against `--skills-root`, walks up to find
  `SKILL.md`, and verifies that directory.

If verification succeeds, skillsig exits 0 and Claude Code allows
the tool call. If verification fails, skillsig exits 2 and Claude
Code denies the call.

## Step 2 — pick paths that match your setup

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
        "matcher": "Read|Write|Edit|MultiEdit|NotebookEdit",
        "hooks": [
          {
            "type": "command",
            "command": "skillsig verify --policy /home/dev/.claude/skillsig.policy.yaml --lockfile /home/dev/.claude/skillsig.lock --skills-root /home/dev/.claude/skills/ --hook-mode"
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
`skillsig.lock`. Those files have to actually exist at those paths.
Copy yours over:

```sh
$ cp my-policy.yaml ~/.claude/skillsig.policy.yaml
$ cp skillsig.lock ~/.claude/skillsig.lock
```

If you only have a policy and not a lockfile yet, drop the `--lockfile`
flag from the hook command (or pass `--lockfile ""` when generating).

## Step 5 — test the gate

Verify the wiring works on the command line first, before relying on
Claude Code. The easiest way is to feed a simulated PreToolUse event
through `skillsig verify --hook-mode` and observe the exit code:

```sh
$ echo '{
  "hook_event_name": "PreToolUse",
  "tool_name": "Read",
  "tool_input": { "file_path": "'"$HOME"'/.claude/skills/some-skill/SKILL.md" }
}' | skillsig verify \
    --policy ~/.claude/skillsig.policy.yaml \
    --lockfile ~/.claude/skillsig.lock \
    --skills-root ~/.claude/skills/ \
    --hook-mode
$ echo $?
```

- Exit 0 = the skill is trusted (or the path is out of scope).
- Exit 2 = blocked. stderr contains the rejection reason.

To see the gate fire from Claude Code's side, ask Claude to read or use a
skill:

> "Use the example skill at ~/.claude/skills/some-skill"

Claude attempts a `Read`/`Write`/`Edit` tool call against a path under
the skills root, the hook fires, skillsig verifies, and Claude proceeds
(if trusted) or refuses (if not).

## Step 6 — generate the fragment with no lockfile

If you don't use a lockfile (e.g. your policy doesn't set
`requireLockfile: true`), pass an empty `--lockfile`:

```sh
$ skillsig hook print --policy /etc/skillsig/policy.yaml --lockfile "" --skills-root /home/dev/.claude/skills/
{
  "matcher": "Read|Write|Edit|MultiEdit|NotebookEdit",
  "hooks": [
    {
      "type": "command",
      "command": "skillsig verify --policy /etc/skillsig/policy.yaml --skills-root /home/dev/.claude/skills/ --hook-mode"
    }
  ]
}
```

The lockfile flag is dropped from the emitted command. Useful for OSS
projects with a long tail of community skills where lockfile management
isn't worth the friction.

## Operational notes

- **Exit codes matter.** Claude Code only treats exit code 2 as
  "block this tool call." Any other non-zero exit (including 1) is a
  *non-blocking* error: Claude Code shows the stderr as a hook error
  but proceeds with the tool call anyway. `skillsig verify --hook-mode`
  uses exit 2 explicitly for any in-scope verification failure
  (verdict, broken policy, broken lockfile, malformed stdin).

- **Lazy loading.** The hook only opens your policy/lockfile when a
  tool call is in scope (matching tool name AND under `--skills-root`).
  Reads of project files, Bash invocations, etc. exit in microseconds
  without touching either file. So a broken `--policy` path won't spam
  hook errors on every unrelated tool call.

- **Coverage gap: `Bash`, `Grep`, `WebFetch`, etc.** These tools don't
  carry a single file path, so the hook doesn't fire on them.
  Mitigation: scripts inside a skill are typically `Read` (or `Edit`)
  before being executed via Bash — that fires the hook. If your threat
  model includes a Bash invocation that bypasses any prior file read,
  you need a different defence layer.

- **The `skillsig` binary itself must be trusted.** The hook runs
  whichever binary is on `$PATH`. Distribute it via your org's signed
  channel — same story as any other security-critical CLI.

- **Policy and lockfile changes are security review events.** Treat
  them like RBAC config: PR with explicit approval, audit log, no
  silent edits.

- **Hook latency.** The TUF trust-root fetch is the slow part of every
  verification (~100-500 ms over the network). For high-frequency
  hooks, cache the trusted root locally and pass
  `--trusted-root /path/to/cached.json` to bypass the network on each
  call. See [`docs/claude-code-integration.md`](../claude-code-integration.md)
  for the full latency story.

## What you've learned

- `skillsig hook print` emits a ready-to-paste JSON fragment for Claude
  Code's `~/.claude/settings.json`.
- The fragment matcher is a regex string against the tool name; only
  the file-path-bearing tools (`Read`/`Write`/`Edit`/`MultiEdit`/`NotebookEdit`) fire it.
- The hook command runs `skillsig verify --hook-mode`. Claude Code
  pipes the PreToolUse event JSON to it on stdin; skillsig reads
  `tool_input.file_path`, scope-checks against `--skills-root`, walks
  up to find `SKILL.md`, and verifies.
- Exit 2 blocks the tool call; exit 0 allows it. Exit 1 is a
  non-blocking error, so the hook never relies on it.
- Once installed, every file-path tool call into the skills root runs
  through `skillsig verify` automatically — no manual step.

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
  advanced hook patterns: per-skill exemption directories, multi-policy routing,
  trust-root caching, and the documented Bash/Grep coverage gap.
- See [`docs/workflows.md`](../workflows.md) Persona C for org-wide
  rollout: managed settings, lockfile governance, allowlist updates.
- Run `skillsig hook print --help` and `skillsig verify --help` for the
  full flag set.

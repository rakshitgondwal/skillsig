# Guide 5: Wire skillsig into Claude Code

**Time:** ~5 minutes.
**What you'll do:** generate a Claude Code PreToolUse hook fragment with
`skillsig hook print`, exercise it against the sandbox skill from guide 4,
then optionally install it in `~/.claude/settings.json`.

By the end the gate will be running automatically every time Claude
Code reaches for a skill file under your configured skills root.

## What you need

- `skillsig` installed
- The signed sandbox skill from guide 4 (`/tmp/skillsig-guides/`)
  containing `my-skill/`, `my-skill.sigstore.json`, `my-policy.yaml`,
  and `skillsig.lock`. The hook is exercised against this real,
  TRUSTED skill so you can tell pass from "silently out of scope".
- A Claude Code installation (only needed for step 4).

If you skipped guide 4, complete it first — the hook can't verify a
skill that hasn't been signed yet.

## Step 1 — see what `skillsig hook print` produces

```sh
$ cd /tmp/skillsig-guides
$ skillsig hook print \
    --policy /tmp/skillsig-guides/my-policy.yaml \
    --lockfile /tmp/skillsig-guides/skillsig.lock \
    --skills-root /tmp/skillsig-guides/
{
  "matcher": "Read|Write|Edit|MultiEdit|NotebookEdit",
  "hooks": [
    {
      "type": "command",
      "command": "skillsig verify --policy /tmp/skillsig-guides/my-policy.yaml --lockfile /tmp/skillsig-guides/skillsig.lock --skills-root /tmp/skillsig-guides/ --hook-mode"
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
  event JSON to that command on stdin; skillsig parses it,
  scope-checks the file path against `--skills-root`, walks up to
  find `SKILL.md`, and verifies that directory.

If verification succeeds, skillsig exits 0 and Claude Code allows
the tool call. If verification fails, skillsig exits 2 and Claude
Code denies the call.

## Step 2 — exercise the hook command directly

Before pasting anything into your real settings, drive the same
command on the CLI with a fabricated PreToolUse event. This is the
only way to be sure the gate behaves the way you expect — Claude
Code's own UI will show "hook blocked the call" or "hook allowed",
but won't tell you *which step* in the verifier it tripped on.

**Trusted path — should exit 0:**

```sh
$ echo '{
  "hook_event_name": "PreToolUse",
  "tool_name": "Read",
  "tool_input": { "file_path": "/tmp/skillsig-guides/my-skill/SKILL.md" }
}' | skillsig verify \
    --policy /tmp/skillsig-guides/my-policy.yaml \
    --lockfile /tmp/skillsig-guides/skillsig.lock \
    --skills-root /tmp/skillsig-guides/ \
    --hook-mode
$ echo $?
0
```

**Wrong-policy path — should exit 2 and print the rejection on
stderr.** Reuse the `bad-policy.yaml` from guide 2, or write a
deliberately wrong policy:

```sh
$ cat > /tmp/skillsig-guides/wrong-policy.yaml <<'EOF'
apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: deny
spec:
  rules:
    - name: someone-else
      identity:
        san: "https://github.com/not-you"
        issuer: "https://token.actions.githubusercontent.com"
EOF

$ echo '{
  "hook_event_name": "PreToolUse",
  "tool_name": "Read",
  "tool_input": { "file_path": "/tmp/skillsig-guides/my-skill/SKILL.md" }
}' | skillsig verify \
    --policy /tmp/skillsig-guides/wrong-policy.yaml \
    --skills-root /tmp/skillsig-guides/ \
    --hook-mode
$ echo $?
2
```

**Out-of-scope path — should exit 0 (silent allow).** A `Read` of a
file outside `--skills-root` doesn't run the verifier at all:

```sh
$ echo '{
  "hook_event_name": "PreToolUse",
  "tool_name": "Read",
  "tool_input": { "file_path": "/etc/hosts" }
}' | skillsig verify \
    --policy /tmp/skillsig-guides/my-policy.yaml \
    --skills-root /tmp/skillsig-guides/ \
    --hook-mode
$ echo $?
0
```

That third case is the one to watch out for: an exit 0 *can* mean
"trusted" or *can* mean "out of scope". The first case above
disambiguates by using a path that's actually under
`--skills-root` and resolves to a real `SKILL.md`.

## Step 3 — install the fragment in your settings (optional, sandbox-scoped)

If you want to see the gate fire from inside Claude Code without
disturbing your existing skills, install the fragment with the
**sandbox paths** above. The matcher will only fire when Claude
operates on files under `/tmp/skillsig-guides/`, so your real
`~/.claude/skills/` directory is untouched.

Open `~/.claude/settings.json` (create it if it doesn't exist).
Find or add a `hooks` key, and inside it find or add a
`PreToolUse` array. Append the fragment from step 1:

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
            "command": "skillsig verify --policy /tmp/skillsig-guides/my-policy.yaml --lockfile /tmp/skillsig-guides/skillsig.lock --skills-root /tmp/skillsig-guides/ --hook-mode"
          }
        ]
      }
    ]
  }
}
```

Save the file. The next Claude Code session picks up the new hook.

## Step 4 — see the gate fire from Claude Code

Start a fresh Claude Code session and ask it to read the sandbox
skill:

> "Read /tmp/skillsig-guides/my-skill/SKILL.md"

Claude attempts a `Read` call against a path under
`/tmp/skillsig-guides/`, the matcher fires, skillsig verifies, and
the read proceeds.

Now point it at a path that's signed by a different (rejected)
identity. Swap the policy in your settings to
`/tmp/skillsig-guides/wrong-policy.yaml` (the file you wrote in
step 2), restart Claude Code, and ask it to read the same file.
The hook returns exit 2, Claude Code surfaces "hook blocked tool
call", and the read does not happen.

## Step 5 — generate the fragment with no lockfile

If you don't use a lockfile, pass an empty `--lockfile`:

```sh
$ skillsig hook print \
    --policy /tmp/skillsig-guides/my-policy.yaml \
    --lockfile "" \
    --skills-root /tmp/skillsig-guides/
{
  "matcher": "Read|Write|Edit|MultiEdit|NotebookEdit",
  "hooks": [
    {
      "type": "command",
      "command": "skillsig verify --policy /tmp/skillsig-guides/my-policy.yaml --skills-root /tmp/skillsig-guides/ --hook-mode"
    }
  ]
}
```

The lockfile flag is dropped from the emitted command. Useful for
projects with a long tail of community skills where lockfile
management isn't worth the friction.

## Graduating to production

Eventually you'll want the hook gating your real
`~/.claude/skills/` directory, not the sandbox. **Before you do
that, audit what's already in there:**

```sh
$ ls ~/.claude/skills/
```

Every skill in that directory needs to either:

- have a sigstore bundle adjacent to (or inside) it, signed by an
  identity your policy accepts, **or**
- be moved out of the skills root, **or**
- live behind a more permissive policy (a separate hook entry with
  its own `--skills-root` and policy).

If you flip the hook to `--skills-root ~/.claude/skills/` while
unsigned skills are still in there, every Read/Write/Edit against
those skills will be blocked with exit 2.

Once you've handled the existing skills, regenerate the fragment
with the production paths:

```sh
$ skillsig hook print \
    --policy ~/.claude/skillsig.policy.yaml \
    --lockfile ~/.claude/skillsig.lock \
    --skills-root ~/.claude/skills/
```

Replace the sandbox-scoped fragment in `~/.claude/settings.json`
with this one, and copy your real policy and lockfile to the
referenced paths.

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
  without touching either file. So a broken `--policy` path won't
  spam hook errors on every unrelated tool call.

- **Coverage gap: `Bash`, `Grep`, `WebFetch`, etc.** These tools
  don't carry a single file path, so the hook doesn't fire on them.
  Mitigation: scripts inside a skill are typically `Read` (or `Edit`)
  before being executed via Bash — that fires the hook. If your
  threat model includes a Bash invocation that bypasses any prior
  file read, you need a different defence layer.

- **The `skillsig` binary itself must be trusted.** The hook runs
  whichever binary is on `$PATH`. Distribute it via your org's
  signed channel — same story as any other security-critical CLI.

- **Policy and lockfile changes are security review events.** Treat
  them like RBAC config: PR with explicit approval, audit log, no
  silent edits.

- **Hook latency.** The TUF trust-root fetch is the slow part of
  every verification (~100-500 ms over the network). For
  high-frequency hooks, cache the trusted root locally and pass
  `--trusted-root /path/to/cached.json` to bypass the network on
  each call. See
  [`docs/claude-code-integration.md`](../claude-code-integration.md)
  for the full latency story.

## What you've learned

- `skillsig hook print` emits a ready-to-paste JSON fragment for
  Claude Code's `~/.claude/settings.json`.
- The fragment matcher is a regex string against the tool name;
  only the file-path-bearing tools
  (`Read`/`Write`/`Edit`/`MultiEdit`/`NotebookEdit`) fire it.
- The hook command runs `skillsig verify --hook-mode`. Claude Code
  pipes the PreToolUse event JSON to it on stdin; skillsig reads
  `tool_input.file_path`, scope-checks against `--skills-root`,
  walks up to find `SKILL.md`, and verifies.
- Exit 2 blocks the tool call; exit 0 allows it (either because
  the skill verified, or because the path is out of scope).
  Exit 1 is a non-blocking error, so the hook never relies on it.

## Cleanup

```sh
$ rm -rf /tmp/skillsig-guides
$ $EDITOR ~/.claude/settings.json    # remove the hooks.PreToolUse entry
```

## What's next

- See [`docs/claude-code-integration.md`](../claude-code-integration.md)
  for advanced hook patterns: per-skill exemption directories,
  multi-policy routing, trust-root caching, and the documented
  Bash/Grep coverage gap.
- See [`docs/workflows.md`](../workflows.md) Persona C for org-wide
  rollout: managed settings, lockfile governance, allowlist updates.
- Run `skillsig hook print --help` and `skillsig verify --help`
  for the full flag set.

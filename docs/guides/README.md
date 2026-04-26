# Guides

Hands-on, copy-pasteable walk-throughs. Each guide is short and self-contained;
you can run it in a sandbox directory in 2-5 minutes and see real output.

If the docs at the top level of `docs/` answer *what is skillsig* and *why
does it work this way*, the guides answer *how do I actually do this thing*.

## Recommended reading order

| # | Guide | Time | What you'll do |
|---|-------|------|----------------|
| 1 | [Quick start: digest a skill, pin it, detect drift](./01-quickstart-digest.md) | 3 min | Compute a skill's fingerprint, write a lockfile, watch what happens when content changes |
| 2 | [Author and validate a policy](./02-author-policy.md) | 4 min | Create a policy, edit it, validate the syntax, see what malformed policies look like |
| 3 | [Run the verify pipeline (failure modes)](./03-verify-pipeline.md) | 4 min | Trigger each step of `skillsig verify` and see what the failure output looks like |
| 4 | [End-to-end with cosign: sign and verify a skill](./04-end-to-end-cosign.md) | 10 min | Produce a real sigstore bundle, run full verification, see a TRUSTED result |
| 5 | [Wire skillsig into Claude Code](./05-claude-code-hook.md) | 5 min | Generate a PreToolUse hook fragment, install it in `~/.claude/settings.json`, watch it gate a skill load |

## Common prerequisites

- **skillsig installed** — `go install github.com/rakshitgondwal/skillsig/cmd/skillsig@latest`. Confirm with `skillsig --version`.
- **A scratch directory** — most guides assume you `cd` into a fresh empty directory. Don't pollute repositories you actually care about.
- **For guide 4 only**: [cosign](https://docs.sigstore.dev/cosign/installation/) installed, plus a GitHub or Google account for keyless OIDC login.
- **For guide 5 only**: a Claude Code installation (any recent version).

If a guide assumes additional context, it's listed at the top of that guide.

## How the examples are structured

Each guide builds and tears down a small sandbox folder. By default the
sandbox lives at `/tmp/skillsig-guides`; if you'd rather not put files there,
substitute any path of your choice.

Commands that you should run are shown like this:

```sh
$ skillsig digest my-skill
sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
```

The output is real — it's what skillsig produced when this guide was last
verified end-to-end. Your output should match exactly **if your file contents
are byte-identical to the guide's**. If you typed the example slightly
differently or your editor inserted a trailing newline, your digest will
differ; that's expected and is exactly the property the system depends on.

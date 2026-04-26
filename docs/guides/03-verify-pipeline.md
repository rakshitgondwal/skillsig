# Guide 3: Run the verify pipeline (failure modes)

**Time:** ~4 minutes.
**What you'll do:** run `skillsig verify` against your sandbox skill and
deliberately trigger each failure mode of the verification pipeline. By the
end you'll have seen the system fail closed at every stage and understand
exactly what the output looks like for each kind of problem.

## What you need

- The sandbox + lockfile + policy from guides 1 and 2 (`/tmp/skillsig-guides`
  with `my-skill/`, `skillsig.lock`, `my-policy.yaml`)
- `skillsig` installed

## The verification pipeline, in one picture

`skillsig verify` runs a fixed-order checklist:

```
digest → lockfile → bundle → bundle-parse → signature → subject → policy
```

Each step either passes or fails. The first failure stops the pipeline;
later steps are not even attempted. The CLI prints each step with `✓` or
`✗`, then a summary, then exits 0 (trusted) or non-zero (anything else).

## Step 1 — fail at the bundle step (no signature on disk)

This is where you'll be by default if you ran guides 1 and 2 — you have a
skill, a lockfile, and a policy, but no signature. Verification stops
cleanly:

```sh
$ cd /tmp/skillsig-guides
$ skillsig verify my-skill --policy my-policy.yaml --lockfile skillsig.lock --ref github.com/example/hello-skill
  ✓ digest       sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
  ✓ lockfile     pinned digest matches
  ✗ bundle       no sigstore bundle found near my-skill (looked for my-skill.sigstore.json, my-skill/skillsig.sigstore.json)

NOT TRUSTED
skillsig: skill is not trusted by policy
$ echo $?
1
```

What happened:

- **`digest` ✓** — skillsig walked the folder and computed `sha256:68b9...`.
- **`lockfile` ✓** — that hash matches the entry pinned in `skillsig.lock`. The bytes are the ones you reviewed.
- **`bundle` ✗** — skillsig looked in two well-known locations for a sigstore bundle and found nothing. Pipeline stops.

The output names *exactly which step failed and why*. There's no ambiguity
about whether the skill is trusted — exit code 1 means "no, and here's why."

This is what an operator sees if a publisher releases an unsigned skill.
The fix is on the publisher's side: ship a `.sigstore.json` alongside the
skill (guide 4 walks through producing one).

## Step 2 — fail at the lockfile step (digest mismatch)

Modify a file in the skill and re-run verify:

```sh
$ echo "extra" >> my-skill/SKILL.md
$ skillsig verify my-skill --policy my-policy.yaml --lockfile skillsig.lock --ref github.com/example/hello-skill
  ✓ digest       sha256:66a924a4dc982082e35b4c01b9a493ba13622cdd526f0afa4742cec38d099529
  ✗ lockfile     digest sha256:66a924a4dc982082e35b4c01b9a493ba13622cdd526f0afa4742cec38d099529 != pinned sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3

NOT TRUSTED
skillsig: skill is not trusted by policy
```

The digest is recomputed (its actual value is now the new one), then
compared against the lockfile's pinned value. Mismatch → pipeline stops at
the lockfile step. The bundle step never even runs.

This catches "the bytes have drifted from what was reviewed." Even if the
publisher's signing identity is still valid, if the bytes changed, the
lockfile pin refuses them.

Restore the file before continuing:

```sh
$ head -n 7 my-skill/SKILL.md > /tmp/SKILL.md.tmp
$ mv /tmp/SKILL.md.tmp my-skill/SKILL.md
```

## Step 3 — see what `requireLockfile: true` does

Your policy from guide 2 has `requireLockfile: true`. That means
verification fails closed when the lockfile is missing or the ref isn't
provided:

```sh
$ skillsig verify my-skill --policy my-policy.yaml
  ✓ digest       sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
  ✗ lockfile     policy requires lockfile but none/no ref given

NOT TRUSTED
```

Without `requireLockfile: true`, the same command would skip the lockfile
step and proceed to look for a bundle. With it, an operator who *forgets*
the `--lockfile` flag fails closed instead of silently losing the
bytes-pinning defense. That's the recommended production default for
exactly this reason.

## Step 4 — see what JSON output looks like

Append `--json` to the verify command for machine-readable output suitable
for CI scripts and hooks:

```sh
$ skillsig verify my-skill --policy my-policy.yaml --lockfile skillsig.lock --ref github.com/example/hello-skill --json
{
  "trusted": false,
  "digest": "sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3",
  "subject": {},
  "steps": [
    {
      "name": "digest",
      "ok": true,
      "detail": "sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3"
    },
    ...
  ]
}
```

The JSON shape is a stable contract; CI scripts and hooks can rely on
field names not changing. Use it like:

```sh
skillsig verify ... --json | jq -e '.trusted == true'
```

## Pipeline overview, with all failure points

| Step | What it checks | Most common failure |
|------|----------------|---------------------|
| `digest` | The skill folder hashes to a recomputable sha256 | Symlinks or non-regular files in the skill |
| `lockfile` | The recomputed digest matches the pinned entry | Skill content drifted from what was pinned |
| `bundle` | A sigstore bundle exists adjacent to the skill | Publisher didn't ship a signature |
| `bundle-parse` | The bundle file is valid JSON and a real sigstore bundle | Corrupted or wrong-format file |
| `signature` | The signature verifies against the trust root | Signature forged, or wrong trust root |
| `subject` | A Fulcio leaf cert is embedded in the bundle | Key-based bundle (not yet supported — see issue #81) |
| `policy` | At least one rule matches the signing identity | Signer isn't on your allowlist |

Each step has a single, named failure mode. There's no "trusted with
warnings" state — every step either passed or it didn't.

## What you've learned

- `skillsig verify` runs a fixed-order pipeline; each step is named and
  individually pass/fail.
- The first failure stops the pipeline; later steps are skipped.
- Failure output names the step and explains the reason — readable both by
  operators and by CI parsers.
- `requireLockfile: true` makes verification fail closed when the lockfile
  is absent, not just when it doesn't match.
- `--json` produces a stable machine-readable form for automation.
- The whole pipeline is deterministic: same inputs → same outputs, every time.

## What's next

- **[Guide 4 — End-to-end with cosign](./04-end-to-end-cosign.md)** to fix
  the `bundle` failure: produce a real signed bundle and watch the full
  pipeline succeed.
- See [`docs/pipeline.md`](../pipeline.md) for the file:line implementation
  reference of each step.

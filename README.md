# skillsig — verification policy for Claude Code skills

`skillsig` is a **registry-agnostic verification gate** for Claude Code
skills. It is not a scanner, packager, registry, artifact format, or
transparency log.

It answers, in one CLI call, the three identity-and-integrity questions
an enterprise Claude Code admin can enforce today when a skill lands in
`~/.claude/skills/`:

> 1. Did the human I trust actually publish these bytes?
> 2. Does the signing identity match my allowlist?
> 3. Does the artifact digest match my lockfile when I require one?

If the required checks pass, exit 0. If any required check fails, exit
non-zero with a human-readable explanation of which step failed and why.

SLSA builder/source-repository constraints are planned, but not shipped.
The policy schema has reserved provenance fields, but the verifier does
not extract provenance yet; treat that as roadmap, not enforcement.

That is it. The packaging is your problem. We compose with whatever
packagers the ecosystem converges on.

## Why this exists, briefly

Snyk's *ToxicSkills* analysis: 36.8% of Claude skills surveyed have at
least one security flaw. PromptArmor demonstrated marketplace plugin
hijacking. Cato Networks documented weaponized "MedusaLocker" skills.
Those findings need scanners and runtime controls. skillsig covers a
narrower layer: "did an allowed publisher sign exactly these bytes?"
Today's answer is often "I read the SKILL.md and the GitHub repo looked
active" — a vibe, not a trust decision.

There are now multiple in-progress packagers in this space (Red Hat's
`skillimage`/`skillctl`, OCI-skill specifications, JFrog's proprietary
skill registry). What is missing is a **registry-agnostic verification
policy primitive**: a tool a Claude Code admin or CI gate can point at a
skill and a policy file and get a yes/no, with reasons.

skillsig is that primitive.

For the long-form case — concrete attack mechanics, named CVEs, why
"I cloned it from GitHub" isn't sufficient, and where this matters
most, see [`docs/the-why.md`](./docs/the-why.md).

## What skillsig is

A small Go CLI with five subcommands:

| Command | Purpose |
|---|---|
| `skillsig digest` | Compute the canonical sha256 digest of a skill directory. |
| `skillsig lock` | Manage `skillsig.lock` — pin skills to digests (like `go.sum`). |
| `skillsig policy init / check` | Author and validate a verification policy. |
| `skillsig verify` | The main act: digest + lockfile + bundle + signature + policy. |
| `skillsig hook print` | Emit a Claude Code PreToolUse hook fragment that gates skill installs on `verify`. |

It uses [sigstore-go](https://github.com/sigstore/sigstore-go) for
signature verification — the same library cosign and gh-attestation use.
There is no new trust root, no new transparency log, and no Anthropic
dependency. If you trust public sigstore today, you can trust skillsig
today.

## What skillsig is *not*

- **Not a packager.** skillsig consumes sigstore bundles; producing
  them is the publisher's job, using cosign. There are three
  publishing patterns under discussion (signed release tarball,
  directory snapshot, OCI artifact) — see
  [`docs/publishing.md`](./docs/publishing.md) for the trade-offs.
  Some require `skillsig digest` on the publishing side, others use
  only bare cosign + tar.
- **Not a registry.** We don't host or mirror skills. Bring your own
  source: a local directory, a checked-out GitHub repo, an OCI ref
  (planned).
- **Not a scanner.** Snyk Agent Scan and Cisco Skill Scanner answer "is
  this skill malicious?" We answer "did the human you trust actually
  publish these bytes?" Both are necessary; neither subsumes the other.
- **Not a transparency log.** We rely on the public Rekor instance that
  sigstore-go talks to by default. If you need a private log, point
  `--trusted-root` at a [trusted_root.json](https://docs.sigstore.dev/about/security/)
  describing your private Fulcio + Rekor.

## Install

```sh
go install github.com/rakshitgondwal/skillsig/cmd/skillsig@latest
```

## Quick start

### 1. Compute the digest of a skill

```sh
$ skillsig digest ./path/to/my-skill
sha256:a8d23f9e84b21e1b0c9cb6e7d17f4f4a5ec0a7d2f3a6c0e2b8a92ea9d8ebbb01
```

The digest is **mirror-stable**: it depends only on the file paths,
contents, and the user-execute bit. Two byte-identical skill directories
on any filesystem produce the same digest. uid/gid/mtime/group-x/other-x
are intentionally excluded — those bits don't survive `git clone` and
must not affect trust.

### 2. Pin it in a lockfile

```sh
$ skillsig lock add ./path/to/my-skill \
    --ref github.com/anthropics/skills/example \
    --version v1.2.0
pinned github.com/anthropics/skills/example -> sha256:a8d23f9e...
```

`skillsig.lock` is a YAML file you commit. Like `go.sum`, it is the
source of truth that decouples "this signature is valid" from "these
bytes are the ones I reviewed."

### 3. Author a policy

```sh
$ skillsig policy init -o skillsig.policy.yaml
wrote skillsig.policy.yaml
```

Then edit it. The starter accepts any GitHub Actions keyless signing,
which is **deeply inadequate** as a real policy — it is a placeholder.
A realistic policy looks like this:

```yaml
apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: prod
spec:
  requireLockfile: true
  rules:
    - name: anthropic-official
      identity:
        sanRegex: "https://github\\.com/anthropics/skills/\\.github/workflows/.*"
        issuer: "https://token.actions.githubusercontent.com"
    - name: trail-of-bits-skills
      identity:
        sanRegex: "https://github\\.com/trailofbits/[^/]+/\\.github/workflows/release\\.yml@refs/tags/.*"
        issuer: "https://token.actions.githubusercontent.com"
```

Field semantics mirror cosign's `--certificate-identity*` /
`--certificate-oidc-issuer*` flags. Anyone fluent in cosign can read a
skillsig policy at a glance.

### 4. Verify

```sh
$ skillsig verify ./path/to/my-skill \
    --policy skillsig.policy.yaml \
    --lockfile skillsig.lock \
    --ref github.com/anthropics/skills/example
  ✓ digest       sha256:a8d23f9e...
  ✓ lockfile     pinned digest matches
  ✓ bundle       ./path/to/my-skill.sigstore.json
  ✓ bundle-parse
  ✓ signature
  ✓ subject      san=https://github.com/anthropics/skills/.github/workflows/release.yml@refs/tags/v1.2.0 issuer=https://token.actions.githubusercontent.com
  ✓ policy       matched rule anthropic-official

TRUSTED — matched policy rule "anthropic-official"
```

Or, in CI:

```sh
$ set -o pipefail
$ skillsig verify ./skill --policy policy.yaml --json | jq -e '.trusted == true' >/dev/null
```

## Wiring into Claude Code

`skillsig hook print` emits a JSON fragment for `~/.claude/settings.json`
that runs `skillsig verify --hook-mode` as a `PreToolUse` hook.
Claude Code pipes the PreToolUse JSON event to the hook on stdin;
skillsig parses the event, scope-checks the file path against
`--skills-root`, walks up to find `SKILL.md`, and verifies that
directory. Failure exits with code 2, which Claude Code interprets
as "block the tool call".

```sh
$ skillsig hook print --policy ~/.claude/skillsig.policy.yaml \
                       --lockfile ~/.claude/skillsig.lock \
                       --skills-root ~/.claude/skills/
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

The matcher only fires on file-path-bearing tools (`Read`, `Write`,
`Edit`, `MultiEdit`, `NotebookEdit`). Tool calls outside the skills
root, and tools without a file path (`Bash`, `Grep`, `WebFetch`, etc.),
are silently allowed without any verification work.

Drop that under `hooks.PreToolUse` in your settings. The hook blocks
untrusted file-path-bearing tool calls against skills under
`--skills-root`. It is not a sandbox: tools outside the matcher and
tools without a concrete file path remain outside this hook's scope.

## Verification model: the seven-step contract

Verification is a fixed-order pipeline. Each step either passes,
short-circuits to a failure, or is skipped because its input was not
supplied. The pipeline is deliberately small so a reviewer can audit it
on one screen.

```
1. digest        — recompute sha256 of the skill directory tar
2. lockfile      — (if --lockfile + --ref) pinned digest must match
3. bundle        — locate <skill>.sigstore.json or <skill>/skillsig.sigstore.json
4. bundle-parse  — JSON-decode the bundle
5. signature     — sigstore-go verification against the trust root
6. subject       — extract SAN URI + OIDC issuer from leaf cert
7. policy        — at least one rule must match the subject
```

`skillsig verify` exits 0 only if every step passes (or is intentionally
skipped). Anything else is a failure. There are no "warnings ignored,
trust granted" code paths.

Prefer the sibling bundle convention (`<skill>.sigstore.json`) today.
The in-directory fallback is discoverable, but the current digest
envelope still includes regular files in the skill root; embedding
verification metadata inside the signed directory needs a dedicated
bundle-exclusion fix.

## On the three hard questions

These came up while scoping skillsig. The answers shape the surface.

**Q: Are you defining a new artifact format or adopting OCI?**
Neither. skillsig is format-agnostic. It treats a skill as a directory
and verifies a sigstore bundle that signs over the directory's digest.
Whether that directory was distributed as a tarball, a git ref, an OCI
artifact, or anything else is the packager's problem, not skillsig's.
The digest function is mirror-stable so the same bytes verify regardless
of the carrier.

**Q: If Red Hat / agentskills / OCI working groups standardize a skill
package format, do you become obsolete or complementary?**
Complementary. They produce signed artifacts; we verify them. This is
the same shape as cosign vs. an OCI registry: a registry stores blobs,
cosign decides whether to trust them. Whatever standard format wins,
its sigstore bundle plugs straight into `skillsig verify`. The only
work involved would be teaching `Discover` where to find the bundle
inside the standardized layout — a few dozen lines.

**Q: What does verification mean for raw GitHub skills (no signature)?**
Verification fails, loudly, at the `bundle` step. That is the right
answer: an unsigned skill is unverifiable, full stop. Operators who want
to allow raw GitHub skills can do so by *not* running skillsig on those
paths; skillsig does not pretend that "no signature" is a degraded form
of "valid signature."

**Q: Can you avoid requiring everyone to run their own Rekor / private
log?**
Yes. By default, skillsig uses the public sigstore TUF root, which
includes the public Rekor instance. Air-gapped operators pass
`--trusted-root path/to/trusted_root.json` to point at a private trust
root. This matches how cosign and gh-attestation behave; we add no new
trust-root infrastructure of our own.

## Status

Pre-1.0. The CLI surface, lockfile schema, and policy schema are tagged
`apiVersion: skillsig.dev/v1alpha1` and may break before
`skillsig.dev/v1`. SLSA provenance constraints (`builder`,
`sourceRepo`) are accepted by the policy schema but the verifier does
not yet populate provenance; rules that require it will not match
current subjects. See `internal/verify/slsa.go` for the implementation
plan. OCI source resolution (`skillsig verify oci://...`) is on the
roadmap.

## License

Apache-2.0.

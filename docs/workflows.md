# Workflows

Three personas use skillsig differently. This file walks each one
through a complete end-to-end use, showing the exact command sequence.

If you only have one persona in mind, jump to it. Otherwise read in
order — later workflows reference earlier ones.

## Persona A: skill author

You publish a skill on GitHub. You want consumers to be able to
verify, before running it, that the bytes they have were authored by
you and not by a malicious mirror.

**Caveat**: skillsig is the *verification* side. To produce the
signature you use cosign. The two pair the same way `cosign sign-blob
--bundle` and `cosign verify-blob --bundle` pair.

```mermaid
flowchart LR
    A[author commits skill] --> T[tag a release]
    T --> CI[GitHub Actions release workflow]
    CI --> D[skillsig digest -> sha256]
    D --> S[cosign sign-blob --bundle]
    S --> P[publish bundle as release asset]
    P --> Done[end users can now verify]
```

### One-time setup

Add a release workflow to your skill repo:

```yaml
# .github/workflows/release.yml
on:
  push:
    tags: ["v*"]

permissions:
  id-token: write       # for keyless signing
  contents: write       # to attach the bundle to the release

jobs:
  sign-and-release:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: stable }
      - name: install skillsig
        run: go install github.com/rakshitgondwal/skillsig/cmd/skillsig@latest
      - name: install cosign
        uses: sigstore/cosign-installer@v3
      - name: compute digest
        id: digest
        run: echo "value=$(skillsig digest ./skill)" >> "$GITHUB_OUTPUT"
      - name: sign
        run: |
          cosign sign-blob \
            --bundle skill.sigstore.json \
            --yes \
            --new-bundle-format \
            <(echo -n "${{ steps.digest.outputs.value }}")
      - name: attach to release
        run: gh release upload "${GITHUB_REF_NAME}" skill.sigstore.json
        env: { GH_TOKEN: ${{ github.token }} }
```

The bundle is one file. Attach it to the GitHub release. Consumers
download both the skill (as a tag/zip) and the bundle.

### Per-release

Tag and push:

```sh
git tag v1.2.0
git push origin v1.2.0
```

The workflow runs, produces `skill.sigstore.json`, and uploads it. The
sigstore bundle records:

- A short-lived Fulcio cert bound to the workflow's OIDC identity
  (`https://github.com/<you>/<repo>/.github/workflows/release.yml@refs/tags/v1.2.0`)
- The signature over the digest
- A Rekor inclusion proof
- Signed cert timestamps

Anyone in the world can now point `skillsig verify` at the published
artifact + bundle and get a deterministic answer.

## Persona B: skill consumer (individual developer)

You want to install a skill from a publisher. You want skillsig to
stop you if the bytes don't match what the publisher signed.

```mermaid
flowchart LR
    F[clone or download skill] --> Pol[author skillsig.policy.yaml]
    Pol --> Lock[skillsig lock add]
    Lock --> Verify[skillsig verify]
    Verify -->|trusted| Use[install + use the skill]
    Verify -->|not trusted| Stop[stop, investigate]
```

### One-time setup

Install skillsig:

```sh
go install github.com/rakshitgondwal/skillsig/cmd/skillsig@latest
```

Author a project policy. The starter policy from `skillsig policy
init` is permissive — replace it with the identities you actually
trust:

```sh
skillsig policy init -o skillsig.policy.yaml
$EDITOR skillsig.policy.yaml
```

A realistic personal policy:

```yaml
apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: my-personal-allowlist
spec:
  requireLockfile: true
  rules:
    - name: anthropic-official
      identity:
        sanRegex: "https://github\\.com/anthropics/skills/\\.github/workflows/.*"
        issuer: "https://token.actions.githubusercontent.com"
    - name: my-employer
      identity:
        sanRegex: "https://github\\.com/myco/skills/\\.github/workflows/.*"
        issuer: "https://token.actions.githubusercontent.com"
```

### Per-skill install

```sh
# 1. Get the skill + the bundle.
git clone https://github.com/anthropics/skills/example
curl -L -o example.sigstore.json \
  https://github.com/anthropics/skills/releases/download/v1.2.0/skill.sigstore.json

# 2. Pin the digest.
skillsig lock add ./example \
  --ref github.com/anthropics/skills/example \
  --version v1.2.0 \
  --bundle example.sigstore.json

# 3. Verify.
skillsig verify ./example \
  --policy skillsig.policy.yaml \
  --lockfile skillsig.lock \
  --ref github.com/anthropics/skills/example \
  --bundle example.sigstore.json
```

Output:

```
  ✓ digest       sha256:...
  ✓ lockfile     pinned digest matches
  ✓ bundle       example.sigstore.json
  ✓ bundle-parse
  ✓ signature
  ✓ subject      san=https://github.com/anthropics/skills/... issuer=https://token.actions.githubusercontent.com
  ✓ policy       matched rule anthropic-official

TRUSTED — matched policy rule "anthropic-official"
```

If trusted, copy the directory into `~/.claude/skills/`.

### Wire the hook (optional but recommended)

Generate the hook fragment:

```sh
skillsig hook print \
  --policy ~/skillsig.policy.yaml \
  --lockfile ~/skillsig.lock \
  --skills-root ~/.claude/skills/
```

Append the resulting JSON object to `~/.claude/settings.json` under
`hooks.PreToolUse`. From now on, every skill load goes through
verification automatically. See
[`claude-code-integration.md`](./claude-code-integration.md) for
deep-dive details.

## Persona C: organization admin

You manage Claude Code rollout for a team or company. You want every
developer's machine to enforce the same skill allowlist, with no
opportunity for individuals to opt out.

```mermaid
flowchart TD
    A[admin authors org policy] --> R[commit to internal repo]
    R --> Mgmt[Claude Code managed-settings push]
    Mgmt --> Dev1[dev 1]
    Mgmt --> Dev2[dev 2]
    Mgmt --> DevN[dev N]

    Dev1 --> H1[PreToolUse hook runs skillsig verify]
    Dev2 --> H2[PreToolUse hook runs skillsig verify]
    DevN --> HN[PreToolUse hook runs skillsig verify]

    H1 -->|trusted| Use1[skill loads]
    H2 -->|trusted| Use2[skill loads]
    HN -->|trusted| UseN[skill loads]

    H1 -.not trusted.-> Block1[blocked]
    H2 -.not trusted.-> Block2[blocked]
    HN -.not trusted.-> BlockN[blocked]
```

### Author the org policy

Live in version control. Treat changes as PRs reviewed by security:

```yaml
# org-policy.yaml — committed to internal repo
apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: acme-prod
spec:
  requireLockfile: true
  rules:
    # In-house skill team
    - name: acme-skills
      identity:
        sanRegex: "https://github\\.com/acme/skills/\\.github/workflows/release\\.yml@refs/tags/.*"
        issuer: "https://token.actions.githubusercontent.com"
    # External vendors after security review
    - name: anthropic-official
      identity:
        sanRegex: "https://github\\.com/anthropics/skills/\\.github/workflows/.*"
        issuer: "https://token.actions.githubusercontent.com"
```

### Author the org lockfile

Pin every approved skill at every approved version. Re-pinning a new
version is a security review event.

```yaml
# org-lockfile.yaml — committed alongside the policy
apiVersion: skillsig.dev/v1alpha1
kind: Lockfile
skills:
  - ref: github.com/acme/skills/build-helper
    version: v3.2.1
    digest: sha256:...
    bundleDigest: sha256:...
  - ref: github.com/anthropics/skills/code-review
    version: v1.0.5
    digest: sha256:...
```

### Distribute via Claude Code managed settings

`org-policy.yaml` and `org-lockfile.yaml` need to land at predictable
paths on every developer's machine. The standard Claude Code managed-
settings mechanism is the right channel; the file paths are arbitrary
as long as the hook command in your settings.json points at them.

Add this to the managed `settings.json`:

```jsonc
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": {
          "toolName": "Read|Bash|Edit",
          "pathStartsWith": "~/.claude/skills/"
        },
        "hooks": [{
          "type": "command",
          "command": "skillsig verify --policy /etc/acme/skillsig/policy.yaml --lockfile /etc/acme/skillsig/lock.yaml $CLAUDE_TOOL_INPUT_PATH"
        }]
      }
    ]
  }
}
```

Distribute `skillsig` itself via your org's package manager (homebrew
tap, internal apt repo, MDM-pushed binary). Verifying that *skillsig
itself* hasn't been tampered with is the same problem as verifying any
other binary you ship internally — out of scope here.

### Updating the allowlist

When a new skill or version is approved:

1. Pin it: `skillsig lock add /path/to/reviewed/skill --ref ... --version ...`
2. Commit the lockfile change with the security review attached.
3. Push managed settings.

Developers' next Claude Code session picks up the updated lockfile.
Old skill versions stop verifying because their digest is no longer
pinned (assuming `requireLockfile: true`).

### Auditing what's installed

This isn't a skillsig feature today, but the data is sitting right
there on each machine. A small script that walks every developer's
`~/.claude/skills/`, runs `skillsig digest` on each, and reports back
to a central inventory closes the loop. PRs welcome.

## Common variations

### Public open-source skills (no lockfile)

For an OSS project where the user installs many skills, requiring a
lockfile entry per skill is a workflow tax. Drop `requireLockfile:
true` from the policy and rely on signature verification alone. You
lose the bytes-pinning property — if the publisher's signing identity
is later compromised, you have no second-factor defense — but you keep
the velocity.

### Air-gapped / private trust root

If you operate your own Fulcio + Rekor for compliance reasons, point
`--trusted-root path/to/trusted_root.json` at your private trust
root. Bake the path into the hook command. Everything else works
identically.

### Multi-environment policies

Layer policies by passing `--policy` to one of multiple files
depending on environment. There's no built-in policy composition; the
intended pattern is to author the merged policy once and version it.
A future `skillsig policy compose` command could automate this — see
the roadmap in the project README.

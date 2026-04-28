# Publishing skills for skillsig verification

This file is for **skill authors**: people who write a skill and want
consumers to be able to verify it with skillsig. It explains the three
publishing patterns, which one to use, and what each costs.

If you only consume skills (you don't ship them yourself), you can
skip this file. The verification workflows are in
[`workflows.md`](./workflows.md) and the guides under `guides/`.

## The fundamental constraint

cosign signs **files** (single byte streams). Claude Code skills are
**directories** (a `SKILL.md` plus optional scripts and references).
Something has to bridge that gap. *Where* you put the bridge
determines the publishing pattern.

The three places to put it produce three tiers, in order of how
publisher-friendly they are:

| Tier | Signed artifact | Publisher tooling | Distribution |
|---|---|---|---|
| **1. Release asset** | A tarball of the skill | bare cosign | GitHub Release + bundle file |
| **2. Directory snapshot** | The canonical digest of the directory | `skillsig digest` + cosign | Git repo + adjacent bundle file |
| **3. OCI artifact** | An OCI artifact in a registry | oras + cosign | OCI registry |

Tier 1 is the recommended default for new projects. Tier 2 is the
compatibility path for skills that already ship via `git clone`.
Tier 3 is for enterprises that already run an OCI registry.

## Tier 1 — Signed release asset (recommended)

Publish a tarball of your skill as a GitHub Release asset. Sign the
tarball with bare cosign. Ship the tarball plus its sigstore bundle
as the two release artifacts.

**Publisher flow:**

```sh
# Tar the skill deterministically.
tar -czf my-skill-v0.1.0.tgz my-skill/

# Sign the tarball. Bare cosign — no skillsig on this side.
cosign sign-blob \
  --bundle my-skill-v0.1.0.sigstore.json \
  --new-bundle-format \
  --yes \
  my-skill-v0.1.0.tgz

# Attach both to the GitHub release.
gh release upload v0.1.0 my-skill-v0.1.0.tgz my-skill-v0.1.0.sigstore.json
```

**Consumer flow** (ergonomics here will improve when `skillsig install`
ships — see [issue #99](https://github.com/rakshitgondwal/skillsig/issues/99)):

```sh
# Download both artifacts.
gh release download v0.1.0 -R me/my-skill -p 'my-skill-v0.1.0.tgz'
gh release download v0.1.0 -R me/my-skill -p 'my-skill-v0.1.0.sigstore.json'

# Verify the tarball.
cosign verify-blob \
  --bundle my-skill-v0.1.0.sigstore.json \
  --new-bundle-format \
  --certificate-identity-regexp 'https://github\.com/me/.*' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' \
  my-skill-v0.1.0.tgz

# Once verified, unpack into the skills directory.
tar -xzf my-skill-v0.1.0.tgz -C ~/.claude/skills/
```

**Why this is the default:**

- The publisher needs cosign and tar. Both are stock tools.
- No skillsig dependency on the publishing side.
- The signed thing is a single, self-contained byte stream — exactly
  what cosign is built for. No canonicalization spec to get right.
- Distribution is plain: a GitHub Release with two assets. Works
  with the GitHub UI, gh CLI, browser download, and any
  scripted CI flow.

**Why we can't make this the *only* tier today:**

- Existing Claude Code marketplaces and most community skills ship as
  bare git repos: `git clone` a directory, copy it into
  `~/.claude/skills/`, done. There is no tarball and no release. Tier 2
  exists to verify those skills without forcing every publisher to
  change their distribution.
- The consumer ergonomics for fetching tarball + bundle are uglier
  than `git clone`. A future `skillsig install` command will hide the
  download / verify / extract dance behind one invocation; today it's
  a multi-step shell recipe.

## Tier 2 — Directory snapshot (compatibility)

Sign the canonical digest of the skill *directory*, ship the bundle
alongside the directory in the same git repo. This is what
[`guides/04-end-to-end-cosign.md`](./guides/04-end-to-end-cosign.md)
walks through.

**Publisher flow:**

```sh
# Compute the canonical digest of the directory.
DIGEST=$(skillsig digest ./my-skill)

# Sign that digest.
cosign sign-blob \
  --bundle my-skill.sigstore.json \
  --new-bundle-format \
  --yes \
  <(printf "%s" "$DIGEST")

# Ship the bundle in the same repo as the skill.
git add my-skill/ my-skill.sigstore.json
git commit -m "Release v0.1.0"
git tag v0.1.0 && git push --tags
```

**Consumer flow:** the standard verify pipeline against the cloned
directory, with the bundle adjacent (`my-skill.sigstore.json` next to
`my-skill/`). See [`guides/04-end-to-end-cosign.md`](./guides/04-end-to-end-cosign.md).

**The honest cost:**

The publisher needs `skillsig digest`. The directory's *bytes* are
not signed; what's signed is a value derived from those bytes via
skillsig's canonical-tar algorithm. A publisher who doesn't have
skillsig (or hasn't reimplemented the same algorithm) cannot produce
a signature that skillsig will accept.

This is a real coupling — see the corresponding entry in
[`design-decisions.md`](./design-decisions.md) for why we shipped it
this way and how we plan to evolve out of it. For new projects, prefer
Tier 1.

**When to use Tier 2 anyway:**

- Your skill is already distributed via a git repo and you can't
  practically switch to release-asset tarballs (e.g., a marketplace
  expects a bare directory layout).
- You want consumers to be able to `git clone` and verify against the
  on-disk directory directly, without an extract step.
- You're matching an existing publisher who already ships this way.

## Tier 3 — OCI artifact (advanced)

Pack the skill as an OCI artifact and push it to a registry. Sign
with cosign. The signed thing is the OCI digest.

**Publisher flow** (sketched; tooling here is an active area):

```sh
# Pack the skill as an OCI artifact (ORAS).
oras push ghcr.io/me/skills/my-skill:v0.1.0 \
  --artifact-type application/vnd.skillsig.skill.v1+json \
  my-skill/

# Sign the artifact in the registry.
cosign sign ghcr.io/me/skills/my-skill:v0.1.0
```

**When to use Tier 3:**

- You already operate an OCI registry (Harbor, GitHub Container
  Registry, Artifactory) and want to distribute skills the same way
  you distribute container images.
- You need the OCI ecosystem's features: pull-through caching,
  retention policies, access controls, audit logs.
- You're shipping skills to many environments and want a uniform
  distribution surface.

**When *not* to use Tier 3:**

- Most personal-use cases. The publisher has to learn ORAS, registry
  authentication, media types, and OCI artifact references just to
  publish a 4 KB markdown file with one shell script. The cost is
  enormous; the benefit is mostly unused.
- Where the existing community ecosystem (GitHub repos, marketplaces)
  is already serving distribution well.

## Recommendation matrix

| Situation | Use |
|---|---|
| New skill, personal or small-team | **Tier 1** |
| New skill, enterprise with existing OCI registry | **Tier 3** |
| Existing skill distributed via git-clone or marketplace | **Tier 2** |
| You don't know yet | **Tier 1** |

## Future direction: `skillsig publish`

The Tier 1 publisher recipe above is "five lines of shell that everyone
copy-pastes." A `skillsig publish` command is on the roadmap to wrap it:

```sh
skillsig publish ./my-skill --repo github.com/me/my-skill --version v0.1.0
```

Behind that, the same five steps run: tar deterministically, cosign
sign-blob, upload tarball + bundle to the named GitHub release.
Tracked in [issue #99](https://github.com/rakshitgondwal/skillsig/issues/99).

The intent is for new publishers to never touch the underlying
machinery, while consumers continue to use `skillsig verify` /
`skillsig install` (planned) on the published artifacts.

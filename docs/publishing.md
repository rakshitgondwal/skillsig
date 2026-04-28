# Publishing skills for skillsig verification

This file is for **skill authors**: people who write a skill and want
consumers to be able to verify it with skillsig. If you only consume
skills, see [`workflows.md`](./workflows.md) and the guides under
`guides/`.

## The fundamental constraint

cosign signs **files** (single byte streams). Claude Code skills are
**directories**. Something has to bridge that gap. *Where* you put the
bridge produces three publishing patterns:

| Pattern | Signed artifact | Publisher tooling | Distribution |
|---|---|---|---|
| **Signed release asset** *(recommended)* | A tarball of the skill | `tar` + `cosign` | GitHub Release: tarball + bundle |
| **Directory snapshot** | The canonical digest of the directory | `tar` + `cosign` + `skillsig digest` | Git repo: directory + adjacent bundle |
| **OCI artifact** *(advanced)* | An OCI artifact in a registry | `oras` + `cosign` | OCI registry |

The release-asset pattern is the default. The directory-snapshot
pattern is the compatibility path for skills that already ship via
`git clone`. The OCI pattern is for environments that already run an
OCI registry.

## Signed release asset (recommended)

The signed thing is a tarball of the skill. The publisher signs it
with bare cosign. The consumer verifies it against a skillsig policy,
then pins the tarball's digest in the lockfile.

### Publisher

```sh
# 1. Tar the skill.
tar -czf my-skill-v0.1.0.tgz my-skill/

# 2. Sign the tarball.
cosign sign-blob \
  --bundle my-skill-v0.1.0.sigstore.json \
  --new-bundle-format \
  --yes \
  my-skill-v0.1.0.tgz

# 3. Upload both as Release assets.
gh release upload v0.1.0 my-skill-v0.1.0.tgz my-skill-v0.1.0.sigstore.json
```

No `skillsig digest` step. cosign signs the file's bytes; the bundle
attests `sha256(tarball)`.

### Consumer

The intended consumer surface is `skillsig verify-blob` — a parallel
to `skillsig verify` that treats the file's sha256 as the artifact
digest, runs it through the same policy / lockfile / signature
pipeline, and prints the same checklist output.

`skillsig verify-blob` is **not yet implemented** — it is tracked in
[issue #103](https://github.com/rakshitgondwal/skillsig/issues/103).
Until it ships, consumers can either:

- use the directory-snapshot pattern below (the only currently
  end-to-end skillsig path), or
- bridge through `cosign verify-blob` for the signature step and
  `skillsig lock add <file>` for the digest pin (after [#103][i103]
  lands, this collapses into one `skillsig verify-blob` invocation).

[i103]: https://github.com/rakshitgondwal/skillsig/issues/103

## Directory snapshot (compatibility)

Use this when the skill is already distributed as a directory in a git
repo (a marketplace expecting `git clone`, an existing community skill,
etc.). The bundle ships next to the directory.

The cost is real: the publisher must run `skillsig digest` to produce
the value cosign signs, so this pattern couples the publishing side to
skillsig. New projects should prefer the release-asset pattern.

[`guides/04-end-to-end-cosign.md`](./guides/04-end-to-end-cosign.md)
walks through the full flow.

## OCI artifact (advanced)

Pack the skill as an OCI artifact and push it to a registry; sign with
cosign. Use this only when you already operate an OCI registry and
want skills distributed through the same infrastructure as container
images. For most cases, the release-asset pattern wins on simplicity.

```sh
oras push ghcr.io/me/skills/my-skill:v0.1.0 \
  --artifact-type application/vnd.skillsig.skill.v1+json \
  my-skill/
cosign sign ghcr.io/me/skills/my-skill:v0.1.0
```

OCI source resolution in `skillsig verify` is on the roadmap.

# Lockfile reference

`skillsig.lock` pins skill references to digests. It is the bytes-side
of skillsig's two-pin trust model (the policy is the identity-side).

This is the complete schema reference for `apiVersion:
skillsig.dev/v1alpha1`. The implementation lives in
`internal/lock/lock.go`.

## Top-level structure

```yaml
apiVersion: skillsig.dev/v1alpha1   # required, exact match
kind: Lockfile                       # required, exact match
skills:                              # may be empty
  - <entry>
  - <entry>
```

## Entries

```yaml
skills:
  - ref: <string>                    # required, the lookup key
    version: <string>                # optional, human-readable
    digest: sha256:<hex>             # required, of the skill directory
    bundleDigest: sha256:<hex>       # optional, of the .sigstore.json file
```

### `ref`

The lookup key for the entry. skillsig does not parse it — it is
free-form. A typical convention is the module path of the source repo
plus the skill subdirectory:

```
github.com/anthropics/skills/code-review
github.com/myco/internal-skills/build-helper
oci://ghcr.io/myco/skills/build-helper
```

Within a single lockfile, ref values must be unique. `Lockfile.Upsert`
is what `skillsig lock add` uses; it replaces an existing entry with
the same ref.

### `version`

Optional, human-readable. Records what version label corresponds to
the pinned digest. skillsig does not parse it; semver, calver, git
SHAs, "latest-reviewed" — all valid. The field exists so that
re-pinning to a new version is documented in the diff:

```diff
- ref: github.com/anthropics/skills/code-review
- version: v1.0.4
- digest: sha256:abc...
+ ref: github.com/anthropics/skills/code-review
+ version: v1.0.5
+ digest: sha256:def...
```

### `digest`

Required. The canonical sha256 digest of the skill directory, in the
form `sha256:<64-hex-chars>`. Computed by `skillsig digest` (or
`skill.DigestDir` directly).

This is the **content-pin**. During verification, the directory is
re-hashed and compared against this value. A mismatch fails the
pipeline at the `lockfile` step.

### `bundleDigest`

Optional. The sha256 digest of the sigstore bundle file
(`.sigstore.json`).

Most lockfiles will not set this. The signature inside the bundle is
already cryptographically verified, so a different bundle that
verifies for the same identity is not really an attack — unless your
threat model includes "an attacker can substitute a different but
still-valid bundle on disk before my verifier runs."

If that *is* your threat model, set `bundleDigest`. The verify step
`bundle-pin` will then fail if the on-disk bundle differs from the
pinned digest.

## File-level invariants

`Lockfile.Save` enforces:

- `apiVersion` and `kind` are set to the canonical values.
- Entries are sorted alphabetically by `ref`. This is a `go.sum`-style
  property: same set of entries -> same byte-identical YAML, so diffs
  read as actual changes rather than as "Claude reordered things again".

`Lockfile.Load` enforces:

- `apiVersion == "skillsig.dev/v1alpha1"` — wrong version is rejected.
- `kind == "Lockfile"` — wrong kind is rejected.

The lockfile schema is forward-incompatible. A `v1beta1` reader will
need to refuse `v1alpha1` and vice versa. This is to enable schema
evolution without ambiguity; see `design-decisions.md#versioning`.

## CLI

| Command | Behavior |
|---------|----------|
| `skillsig lock add <skill-dir> --ref X [--version Y] [--bundle file] [--lockfile path]` | Compute digest, upsert by ref, save |
| `skillsig lock list [--lockfile path]` | Print `<ref>@<version>\t<digest>` per entry |

`lock add` creates the lockfile if it doesn't exist. It refuses to
overwrite a malformed existing lockfile — the assumption is you'd
rather see the error and inspect the file than have skillsig clobber
your config.

There is no `lock remove` today. To remove an entry, edit the file by
hand. A future PR could add it; the schema makes it trivial.

## Examples

### Single-skill lockfile

```yaml
apiVersion: skillsig.dev/v1alpha1
kind: Lockfile
skills:
  - ref: github.com/anthropics/skills/code-review
    version: v1.0.5
    digest: sha256:54f56b927744ac42d1a3a174b30aca1e151044948695d3208e41f16732c5f570
```

### Multi-skill lockfile with bundle pinning

```yaml
apiVersion: skillsig.dev/v1alpha1
kind: Lockfile
skills:
  - ref: github.com/anthropics/skills/code-review
    version: v1.0.5
    digest: sha256:54f56b...
    bundleDigest: sha256:b1d3a8...
  - ref: github.com/anthropics/skills/test-runner
    version: v0.3.1
    digest: sha256:a8d23f...
    bundleDigest: sha256:c4e7f9...
  - ref: github.com/myco/internal-skills/build-helper
    version: v3.2.1
    digest: sha256:d2e518...
```

Note the alphabetical ordering — `Lockfile.Save` emits this regardless
of the order entries were added. Diffs against this file are minimal
and reviewable.

## Where to put it

For a single user: `~/.config/skillsig/skillsig.lock` is a reasonable
default; reference it explicitly via `--lockfile`.

For an org: commit it to the same repo as your `skillsig.policy.yaml`
and your managed Claude Code settings. Treat lockfile changes as
security-review events. Pin a new version of a skill = security
re-review = PR-with-approval.

For an open-source project that ships skills: include `skillsig.lock`
in the project root alongside your `go.sum` / `package-lock.json`.
Contributors who want to verify skills used by your CI re-use the
same pin file you use yourself.

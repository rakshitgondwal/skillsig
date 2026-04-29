# The verification pipeline

Everything skillsig does, it does in service of one function call:

```go
verify.Verify(ctx, verify.Request{...}) (*verify.Result, error)
```

This file documents that function in detail. The function is in
`internal/verify/verify.go:88`. All step names below match the strings
emitted in the CLI checklist output.

## Pipeline overview

```mermaid
sequenceDiagram
    participant U as user / hook
    participant V as verify.Verify
    participant Sk as skill.DigestDir
    participant Lf as lock.Lockfile
    participant Bd as Discover bundle
    participant Sg as sigstore-go
    participant Po as policy.Match

    U->>V: Request{skill, policy, lockfile?, ref?, trustedRoot?}
    V->>Sk: hash skill directory
    Sk-->>V: sha256 digest
    V->>Lf: pinned digest matches?
    Lf-->>V: ok / mismatch / no entry
    V->>Bd: locate .sigstore.json
    Bd-->>V: bundle path
    V->>Lf: pinned bundle digest matches?
    Lf-->>V: ok / mismatch / no entry
    V->>Sg: parse + verify bundle against trust root
    Sg-->>V: signed-entity verification result
    V->>V: extract SAN + OIDC issuer from cert
    V->>Po: does policy match this subject?
    Po-->>V: matched rule name / no match
    V-->>U: Result{Steps[], Trusted bool, Subject, ...}
```

## Steps in order

The pipeline is fixed-order, fail-fast on most steps. Each step
appears in `Result.Steps` with `Name`, `OK`, and `Detail`. The CLI
renders this as a checklist.

### 1. `digest`

**Code**: `internal/skill/digest.go:DigestDir` (called from
`internal/verify/verify.go:96`).

The skill directory is hashed by producing a deterministic tar
representation and SHA-256ing the bytes. The tar is intentionally
minimal: file path, the user-execute bit only (everything else
masked), and content. uid, gid, mtime, atime, ctime are zeroed.
Hidden files (any path component starting with `.`) are excluded.
Symlinks and non-regular files are rejected.

This makes the digest **mirror-stable**: two byte-identical skill
directories on any filesystem produce the same digest, regardless of
how a marketplace mirrored them.

**Failure mode**: missing `SKILL.md`, symlink found, non-regular file
found. Returns an error that bubbles up before the pipeline starts.

### 2. `lockfile`

**Code**: `internal/verify/verify.go:103-129`.

Runs only when both `--lockfile` and `--ref` are provided. Looks up
the entry by ref:

- Entry exists, digest matches → step passes.
- Entry exists, digest differs → step fails, pipeline stops with
  "digest %s != pinned %s".
- No entry, `policy.Spec.RequireLockfile == true` → fails.
- No entry, `RequireLockfile == false` → marked OK with detail
  "no lockfile entry for X".

If `--lockfile` was not supplied at all, the step is skipped unless
`requireLockfile: true` in policy — in which case it fails with
"policy requires lockfile but none/no ref given".

### 3. `bundle`

**Code**: `internal/verify/verify.go:131-145`,
`internal/verify/verify.go:Discover` at line 215.

Locates the sigstore bundle. If `--bundle` is given, that path is used
verbatim. Otherwise, `Discover` checks two conventions:

1. `<skillDir>.sigstore.json` (sibling to the skill directory) —
   preferred because it leaves the skill's content-hash unchanged.
2. `<skillDir>/skillsig.sigstore.json` (inside the skill directory) —
   intended fallback for marketplaces that only mirror directories.
   Today this convention is discoverable but not yet safe for signed
   directory snapshots, because `DigestDir` still includes that regular
   file in the digest envelope. Prefer the sibling bundle until the
   bundle-exclusion fix lands.

If neither exists, the step fails with the list of paths that were
checked.

### 4. `bundle-pin` (optional)

**Code**: `internal/verify/verify.go:147-160`.

Runs only when both `--lockfile` and `--ref` are provided **and** the
matching lockfile entry has a non-empty `bundleDigest`. Hashes the
bundle file and compares.

This forecloses bundle-substitution attacks against verifiers that
trust whichever bundle they happen to find on disk. Most users won't
pin the bundle digest; the option is there for hardened environments.

### 5. `bundle-parse`

**Code**: `internal/verify/verify.go:162-167`. Backed by
`bundle.LoadJSONFromPath` from sigstore-go.

JSON-decodes the bundle. Failure here means the bundle is malformed —
truncated, wrong schema version, etc. The error from sigstore-go is
surfaced verbatim.

### 6. `signature`

**Code**: `internal/verify/verify.go:verifySignature` at line 230.

The cryptographic verification. Builds a `verify.Verifier` from the
trusted material (TUF-fetched or `--trusted-root`-loaded), then
constructs a `PolicyBuilder` that:

- Asserts the bundle's signed payload digest equals the recomputed
  skill digest from step 1 (`WithArtifactDigest("sha256", digest)`).
- **Does not** match identities here — `WithoutIdentitiesUnsafe()` is
  passed deliberately. Identity matching is delegated to skillsig's
  policy in step 7. See
  [`design-decisions.md#identity-matching`](./design-decisions.md#identity-matching-lives-in-skillsig-not-sigstore-go).

`Verifier.Verify` performs the chain validation, transparency-log
inclusion-proof checking, signed-cert-timestamp checking, and observer
timestamp checks. Failure here means the bundle is cryptographically
invalid or missing a required attestation.

`--skip-signature` short-circuits this step. The result is marked OK
with detail "skipped" and `Result.Warnings` gains an entry. This is
**only** for offline policy authoring; never set it in trust decisions.

### 7. `subject`

**Code**: `internal/verify/verify.go:extractSubject` at line 297.

After the signature is verified, the leaf certificate is the source of
truth for who signed. We extract:

- **SAN** — from `cert.URIs[0]` (the URI Subject Alternative Name).
- **OIDC issuer** — from one of two Fulcio extension OIDs:
  - `1.3.6.1.4.1.57264.1.8` (current, DER-encoded UTF8String)
  - `1.3.6.1.4.1.57264.1.1` (legacy, raw UTF-8)

Both are read; the v2 OID wins if both are present. If neither is
present, `Subject.Issuer` is `""` and any policy rule that constrains
issuer will reject.

### 8. `policy`

**Code**: `internal/policy/policy.go:Match` at line 102.

Iterates the policy's rules in the order they appear. The first rule
that matches every set condition wins; its name is recorded in
`Result.MatchedRule`. If no rule matches, `Match` returns an error
with all per-rule rejection reasons.

A rule matches when:

- `identity.san` is empty OR equals `Subject.SAN`
- `identity.sanRegex` is empty OR (anchored on both ends) matches `Subject.SAN`
- `identity.issuer` / `identity.issuerRegex` (same logic, against `Subject.Issuer`)

The in-memory matcher also carries future builder/sourceRepo checks.
Today the verifier does not extract SLSA provenance, so YAML rules with
`provenance:` constraints can parse but will not match current subjects.

Regexes are auto-anchored — `policy.go:matchString` wraps the user's
regex with `^(?:...)$`. Authors don't need to remember the anchors,
and a non-anchored regex can never accidentally let a substring match.

## What "trusted" means

```go
func (r *Result) Trusted() bool {
    for _, s := range r.Steps {
        if !s.OK { return false }
    }
    return true
}
```

`Result.Trusted()` is true iff **every** step in `Result.Steps` passed.
The CLI exits 0 only when `Trusted()` is true. There is no "trusted
with warnings" state. The `--skip-signature` warning is a warning
specifically because we marked the step OK ourselves, and we lie about
that exactly once, for the offline-policy-authoring use case, with a
loud `Warnings` entry to make the lie discoverable.

## What's *not* in the pipeline (yet)

- **SLSA provenance** — `internal/verify/slsa.go` documents the
  intended additions: detect a DSSE attestation in the bundle, decode
  the in-toto Statement, populate `Subject.Builder` and
  `Subject.SourceRepo`. Today the verifier sets `HasProvenance = false`
  unconditionally, so any policy rule with a `provenance:` block
  rejects. This is intentional — see
  [`design-decisions.md#slsa`](./design-decisions.md#slsa-deferred-not-stubbed).
- **OCI source resolution** — `skillsig verify oci://...` is
  documented in the README as planned. The pipeline operates on a
  local directory; an OCI resolver would pull and materialize the
  artifact, then call `Verify` with the resulting path.
- **GitHub source resolution** — same shape, different transport.
- **Multi-skill batch** — today's `verify` takes one directory. A
  walking variant would map over `~/.claude/skills/*/` and produce a
  per-skill report.

## Tracing a failure

When `skillsig verify` exits non-zero, the failure is the first `Step`
with `OK == false`. Reading the steps top-to-bottom is the same as
reading the pipeline top-to-bottom.

Example output of a typical failure path (no signature on disk):

```
  ✓ digest       sha256:54f56b92...
  ✓ lockfile     pinned digest matches
  ✗ bundle       no sigstore bundle found near examples/skill (looked for examples/skill.sigstore.json, examples/skill/skillsig.sigstore.json)

NOT TRUSTED
```

That output is what you'd send to the publisher: "your release didn't
ship a `.sigstore.json`."

Example output for a policy-mismatched signer:

```
  ✓ digest       sha256:54f56b92...
  ✓ lockfile     pinned digest matches
  ✓ bundle       examples/skill.sigstore.json
  ✓ bundle-parse
  ✓ signature
  ✓ subject      san=https://github.com/random-fork/skills/... issuer=https://token.actions.githubusercontent.com
  ✗ policy       no policy rule matched

NOT TRUSTED
policy rejection reasons:
  - rule "anthropic-official": SAN "..." does not match regex "https://github\.com/anthropics/skills/.*"
  - rule "trail-of-bits-skills": SAN "..." does not match regex "..."
```

That output is what you'd send to the user: "this signer isn't on
your allowlist."

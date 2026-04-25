# Policy reference

A skillsig policy is a YAML file. This is the complete schema
reference for `apiVersion: skillsig.dev/v1alpha1`. The implementation
lives in `internal/policy/policy.go`.

## Top-level structure

```yaml
apiVersion: skillsig.dev/v1alpha1   # required, exact match
kind: Policy                         # required, exact match
metadata:
  name: <string>                     # optional; for human readability
spec:
  requireLockfile: <bool>            # optional; default false
  rules:                             # required; at least one rule
    - <rule>
    - <rule>
```

The parser uses `KnownFields(true)` — typos in field names cause
parse errors, not silent ignorance. That's deliberate: a policy is
security configuration; a misspelled rule should be loud.

## Rules

A rule is a conjunction. Every set field on a rule must hold for the
rule to match. The policy is a disjunction of rules — verification
succeeds if any rule matches.

```yaml
rules:
  - name: <string>                    # required, used in error messages
    identity:                         # required
      san: <literal-string>           # mutually exclusive with sanRegex
      sanRegex: <regex>
      issuer: <literal-string>        # mutually exclusive with issuerRegex
      issuerRegex: <regex>
    provenance:                       # optional
      builder: <literal-string>       # mutually exclusive with builderRegex
      builderRegex: <regex>
      sourceRepo: <literal-string>    # mutually exclusive with sourceRepoRegex
      sourceRepoRegex: <regex>
```

### `name`

A human-readable rule label. Echoed in `Result.MatchedRule` on success
and in policy-rejection diagnostics on failure. Make it specific —
"anthropic-official" is better than "rule1".

### `identity`

Constraints on the Fulcio leaf certificate.

| Field | Maps to | Notes |
|-------|---------|-------|
| `san` | `cert.URIs[0]` (literal equality) | Use for production policies pinning to a specific workflow URI at a specific tag |
| `sanRegex` | `cert.URIs[0]` (regex match) | Auto-anchored on both ends |
| `issuer` | OIDC issuer extension (literal equality) | Use the exact URL — `https://token.actions.githubusercontent.com` |
| `issuerRegex` | OIDC issuer extension (regex match) | Auto-anchored |

Setting both the literal and regex form for the same field is a parse
error. Pick one.

The SAN format depends on what the OIDC issuer mints. For GitHub
Actions, the standard SAN is:

```
https://github.com/<owner>/<repo>/.github/workflows/<workflow>@refs/<ref>
```

For example:

```
https://github.com/anthropics/skills/.github/workflows/release.yml@refs/tags/v1.2.0
```

### `provenance` (planned)

Constraints on a SLSA build-provenance attestation. **Currently
accepted by the schema but not enforced by the verifier** — see
`internal/verify/slsa.go`. Rules with a provenance block will not
match any subject today, because `Subject.HasProvenance` is always
`false`.

When SLSA support lands, the fields will map to:

| Field | Maps to |
|-------|---------|
| `builder` / `builderRegex` | `predicate.builder.id` |
| `sourceRepo` / `sourceRepoRegex` | `predicate.invocation.configSource.uri`, with the protocol prefix stripped |

You may author rules with provenance constraints today; they're a
forward-compatibility no-op. Just be aware they reject 100% of
subjects until SLSA support is implemented.

## `requireLockfile`

When `true`, verification fails closed if no lockfile entry exists for
the skill being verified (or if `--lockfile` / `--ref` are not passed
at all). Default is `false`.

`requireLockfile: true` is the right default for production / org
policies. The signature alone tells you "the publisher signed
something"; the lockfile entry tells you "the publisher signed
specifically these bytes that I reviewed."

## Regex semantics

All `*Regex` fields are anchored: `policy.go:matchString` wraps the
user-provided regex with `^(?:...)$` before matching. You cannot
write a regex that succeeds on a substring — anchored matching is the
only safe default for SAN matching, where a substring like
`https://github.com/anthropics/...` could be embedded inside an
attacker-controlled URL.

The regex syntax is Go's `regexp` package (RE2-flavored). No
backreferences, no lookahead, no PCRE specials. If you need those
you're probably trying to express something the matcher shouldn't
support — talk to a security reviewer.

## Validation rules

`policy.Load` enforces the following at parse time:

- `apiVersion == "skillsig.dev/v1alpha1"` — wrong version is rejected.
- `kind == "Policy"` — wrong kind is rejected.
- `len(spec.rules) >= 1` — empty policy is rejected.
- Every rule has a non-empty `name`.
- No rule sets both literal and regex for the same identity field.

`policy.Match` enforces:

- The configured regexes compile successfully.

Compile failures are runtime errors, not parse-time errors, because
Go's `regexp` package is what does the validation. If you want
bullet-proof validation that catches bad regexes at parse time, run
`skillsig policy check <file>` in CI.

## Examples

### Minimal: any GitHub Actions signing

The starter policy from `skillsig policy init`. **Inadequate as a
production policy** — it accepts any keyless signing from any GitHub
identity.

```yaml
apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: default
spec:
  rules:
    - name: any-github-actions
      identity:
        sanRegex: "https://github\\.com/.*"
        issuer: "https://token.actions.githubusercontent.com"
```

### Production: pinned to a specific publisher's release workflow

```yaml
apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: anthropic-only
spec:
  requireLockfile: true
  rules:
    - name: anthropic-official-release
      identity:
        sanRegex: "https://github\\.com/anthropics/skills/\\.github/workflows/release\\.yml@refs/tags/v[0-9]+\\.[0-9]+\\.[0-9]+"
        issuer: "https://token.actions.githubusercontent.com"
```

The SAN regex requires the workflow file to be `release.yml` and the
ref to be a semver tag. A pre-release ref or a different workflow
file in the same repo will be rejected.

### Multi-publisher allowlist

```yaml
apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: org-allowlist
spec:
  requireLockfile: true
  rules:
    - name: anthropic
      identity:
        sanRegex: "https://github\\.com/anthropics/skills/.*"
        issuer: "https://token.actions.githubusercontent.com"
    - name: trail-of-bits
      identity:
        sanRegex: "https://github\\.com/trailofbits/[^/]+/\\.github/workflows/release\\.yml@refs/tags/.*"
        issuer: "https://token.actions.githubusercontent.com"
    - name: in-house
      identity:
        sanRegex: "https://github\\.com/myco/internal-skills/.*"
        issuer: "https://token.actions.githubusercontent.com"
```

### Email-based identity (uncommon but supported)

For human-issued certs (workstation cosign sign with email OIDC):

```yaml
rules:
  - name: alice-only
    identity:
      san: "alice@example.com"
      issuer: "https://accounts.google.com"
```

The SAN is the OIDC subject claim, not a URI. `cert.URIs[0]` will
still surface email subjects in skillsig as the SAN. (If this becomes
ambiguous in practice, we'll split `Subject.SAN` into typed
sub-fields — until then, treat the SAN as opaque.)

## Mapping to cosign

skillsig policy fields are intentionally close to cosign's
`--certificate-*` flags:

| skillsig field | cosign flag |
|----------------|-------------|
| `identity.san` | `--certificate-identity` |
| `identity.sanRegex` | `--certificate-identity-regexp` |
| `identity.issuer` | `--certificate-oidc-issuer` |
| `identity.issuerRegex` | `--certificate-oidc-issuer-regexp` |

A policy that allows what `cosign verify --certificate-identity X
--certificate-oidc-issuer Y` allows is a one-rule skillsig policy
with `identity.san: X`, `identity.issuer: Y`. If you can't reproduce
your cosign verification with a skillsig policy, file an issue —
that's a bug.

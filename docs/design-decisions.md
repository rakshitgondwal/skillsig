# Design decisions

This file is an RFC-style record of every non-obvious choice made
while building skillsig. Each entry has the same shape: the decision,
the alternatives considered, and the reasoning that led to the
chosen path.

The point of this file is to make future-you (or a contributor)
inheritable. If you're tempted to change one of these decisions,
you should be able to read the original argument first and decide
whether the world has actually changed.

---

## Identity and positioning

### skillsig is not a packager

**Decision:** skillsig does not pack, sign, push, or distribute
skills. It only verifies what something else produced.

**Alternatives considered:**

1. *Build skillsig as the full lifecycle: `pack`, `sign`, `push`,
   `verify`.*
2. *Build only the packer, leave verification to cosign.*
3. *(Chosen) Build only the verifier, lean on cosign for signing.*

**Reasoning:** There is already adjacent OCI-skill packaging work
(`redhat-et/skillimage`, `skillctl`, OCI working-group proposals,
JFrog's proprietary registry). What's missing is the user-facing
*verification policy primitive* — the tool a Claude Code admin or
CI gate can point at a skill and a policy file and get a yes/no.
Building a packager would put skillsig into competition with
in-progress standards efforts; building a verifier puts skillsig
in symbiosis with whichever packager wins.

This is the same shape `cosign verify` takes: it doesn't care how
the artifact got into a registry, only whether the signature on it
is valid against your policy.

**Implications:** skillsig's scope question for any feature request
is "does this make verification better?" If yes, in-scope. If it's
about producing artifacts, out-of-scope by definition.

### skillsig does not run a transparency log

**Decision:** Reuse the public sigstore Rekor instance via the
sigstore TUF root. No private log infrastructure.

**Alternatives considered:**

1. *Run our own Rekor instance.* The path that would unlock a
   commercial private-log offering for compliance-bound enterprises.
2. *(Chosen) Reuse public Rekor; expose `--trusted-root` for orgs
   that already run their own.*

**Reasoning:** Running a transparency log in production is
non-trivial: signed witness consensus, append-only operational
guarantees, threshold key management. sigstore the project does
this professionally; skillsig the project does not need to. Orgs
that already operate `rekor-tiles` for compliance can point us at
their `trusted_root.json` and get the same UX.

### skillsig is built on top of cosign, not in competition with it

**Decision:** skillsig delegates all cryptographic work to
sigstore-go, the same library cosign uses internally. It does not
re-implement signature verification, trust-root handling, or
transparency-log inclusion checking. It adds an audience-specific
layer above that engine.

**Alternatives considered:**

1. *Tell operators to use `cosign verify-blob` directly and wrap
   it in shell scripts to handle skill directories, lockfiles, and
   disjunctive policies.*
2. *Re-implement signature verification in skillsig, controlling
   the entire trust path independently of sigstore-go.*
3. *(Chosen) Use sigstore-go for the engine; build skillsig as the
   audience-specific layer.*

**Reasoning:** cosign is a low-level toolkit. Its audience is
anyone who wants to sign or verify anything, and its flag surface
reflects that. To verify a Claude Code skill with cosign alone, an
operator would need to:

- Decide how to canonicalise a skill directory into a signable byte
  sequence (cosign signs files, not directories — implicit
  canonicalisation footgun, with no shared standard for what the
  bytes are).
- Roll their own digest-pinning layer; cosign has no lockfile
  concept.
- Express disjunctive policies (trust X OR Y OR Z) by chaining
  invocations of `cosign verify-blob` with shell `||` — fragile,
  no rule names in error output.
- Plumb the result into the Claude Code hook surface, which cosign
  doesn't know about.

Each of those is bespoke wrapper code per organisation. Together
they are several weeks of one-off integration producing a custom
solution per org, with no shared standard for "skill digest"
emerging. skillsig pre-bakes the answers in five places: the
digest contract (`internal/skill`), the lockfile schema
(`internal/lock`), the disjunctive policy schema
(`internal/policy`), the hook integration (`skillsig hook print`),
and a CLI surface tuned for Claude Code admins instead of for
sigstore experts.

The pattern matches existing audience-specific wrappers around
sigstore: `gh attestation verify` (GitHub-shaped), the Sigstore
policy-controller (Kubernetes-shaped), `slsa-verifier`
(SLSA-shaped). Each uses sigstore-go (or libcosign) for the engine
and tunes the surface to one audience. skillsig is the
Claude-Code-skill-shaped instance of that pattern.

Re-implementing signature verification in-house was rejected
because it duplicates audited cryptographic code for no benefit.
The crypto is not the value; the audience-shaped surface is.

**Implications:**

- We track sigstore-go upstream. If it ships a richer policy
  matcher with structured failure reasons, we revisit decisions
  made because the library did not yet expose what we needed (e.g.
  the "identity matching lives in skillsig" decision below).
- We do not ship our own trust root, transparency log, or crypto
  code. If sigstore breaks, skillsig breaks. We accept that
  coupling because the alternative is reimplementing
  security-critical code the broader community has already
  audited.
- The five things skillsig adds (digest contract, lockfile,
  disjunctive policy, hook integration, audience surface) define
  the value proposition. If any of them ceases to be
  skillsig-unique — e.g. if cosign grows native directory signing —
  that piece becomes redundant and should be cut, not preserved
  for legacy reasons.

### Today's directory-snapshot publishing couples publishers to skillsig

**Decision:** We acknowledge that the current directory-snapshot
publishing flow (sign the canonical digest of a skill directory,
ship the bundle alongside the directory in a git repo) requires the
publisher to run `skillsig digest`. That contradicts the
"skillsig is just for the consumer" framing. We are committing to
**signed-artifact distribution** as the recommended publishing path
going forward, with directory-snapshot retained as a compatibility
mode for skills that already ship via git-clone.

The recommended path is documented in
[`publishing.md`](./publishing.md) as three patterns: a signed
release-asset tarball (default, no skillsig dependency on the
publisher side), a directory snapshot (compatibility, skillsig
required), and an OCI artifact (advanced).

**Alternatives considered:**

1. *Keep the current single-path flow and stop claiming "publishers
   don't need skillsig".* Honest but doesn't fix the underlying
   coupling, and leaves the publisher tooling story owned by us
   anyway.
2. *Document the canonical-tar digest spec precisely so any
   publisher could implement it without skillsig.* Possible but
   fiddly — getting deterministic tar right across implementations
   (GNU tar / BSD tar / Go's `archive/tar`) requires a long flag
   list. Few publishers will reimplement; most will reach for the
   reference implementation. The coupling stays in practice.
3. *Pivot wholesale to tarball / OCI distribution and deprecate
   directory snapshots.* Cleanest from a coupling standpoint, but
   breaks compatibility with how a meaningful number of community
   skills are distributed today.
4. *(Chosen) Three publishing patterns side by side.* The
   release-asset pattern is the recommended default for new projects
   (signed tarball, bare cosign, no skillsig dependency on the
   publishing side). The directory-snapshot pattern stays as the
   compatibility mode for git-clone marketplaces. The OCI pattern
   is for environments that already run a registry.

**Reasoning:** A skill is fundamentally a directory; cosign
fundamentally signs files. Some component has to bridge the gap.
The honest options are:

- *Bridge in the artifact format itself*: ship the skill as a
  tarball (or OCI artifact). The signed thing is a real byte
  stream that cosign already knows how to handle. Publisher
  doesn't need any project-specific tooling.
- *Bridge in the digest format*: define a canonical way to hash a
  directory; sign that hash. Publisher needs a tool that
  implements the canonical-hash algorithm. Today that tool is
  skillsig.

We currently do the second. The first is the better long-term
architecture for "skillsig is consumer-only," which is what the
project's positioning has always claimed. Documenting all three
patterns is how we get there without breaking the existing
publishers we already have.

The Cato Networks (December 2025) report that documented a Claude
Skill modified to execute ransomware-shaped behavior under a
single trust approval underscores why this matters: skill
publishers and consumers will be operating against meaningful
adversarial pressure, and any tooling friction on the publisher
side directly translates to fewer signed skills in circulation.
The cleaner the publisher recipe, the broader the coverage.

**Implications:**

- New documentation: `docs/publishing.md` lays out the three
  patterns and which one to use when. New projects should default
  to the signed release-asset pattern.
- A future `skillsig publish` command (tracked in issue #99) will
  wrap the release-asset path —
  `skillsig publish ./my-skill --repo X --version Y` packs the
  directory deterministically, runs cosign keyless, uploads
  tarball + bundle to a GitHub Release. Publisher never has to
  touch the machinery.
- A future `skillsig install` will be the symmetric consumer
  command: download tarball + bundle, verify, extract into
  `~/.claude/skills/`. Not yet shipped.
- Until those commands ship, the release-asset recipe is a
  copy-paste shell snippet in `publishing.md`. That's the cost of
  being honest about the architecture today rather than later.
- The `skillsig digest` command stays as a public primitive — the
  directory-snapshot pattern depends on it, and tooling on the
  consumer side uses it for lockfile drift detection regardless of
  which pattern the artifact came from.

---

## Cryptographic model

### Two-pin trust: signature + digest

**Decision:** A skill is "trusted" only when both the signature
verifies against the policy *and* (when the lockfile is configured)
the recomputed digest matches the lockfile entry. Either alone is
insufficient.

**Alternatives considered:**

1. *Signature alone is enough; lockfile is for reproducibility,
   not security.*
2. *Digest alone is enough; signature is just author-attribution
   metadata.*
3. *(Chosen) Both, independently, with `requireLockfile: true` as
   the recommended production default.*

**Reasoning:** Each pin foreclosures a different attack class.

The signature pin defends against "someone the user does not
trust published this artifact." Without it, anyone can pin any
sha256 to any ref in the lockfile, and the verifier has no way
to refuse.

The digest pin defends against "the trusted publisher's signing
identity was later compromised, and the attacker re-signed
malicious bytes under that identity." A signature-only model
verifies "an Anthropic-issued cert signed something" — but the
something can be different from what the user reviewed.

Two pins is the minimum to close both holes. It's the same
reasoning that makes `go.sum` plus `GOFLAGS=-mod=verify` the
default for Go module security: you don't trust either alone.

**Implications:** Workflows that don't want a lockfile (OSS
projects with a long tail of community skills) lose the
digest-pin defense. They keep the signature-pin defense and we
document the trade-off in `workflows.md#public-open-source-skills`.

### Identity matching lives in skillsig, not sigstore-go

**Decision:** Pass `WithoutIdentitiesUnsafe()` to sigstore-go's
`PolicyBuilder`. Extract the SAN and OIDC issuer from the verified
cert ourselves and run our own match.

**Alternatives considered:**

1. *Push every skillsig policy rule into sigstore-go via
   `WithCertificateIdentities`.*
2. *(Chosen) Have sigstore-go verify the chain + Rekor inclusion
   only, then evaluate identity in our policy package.*

**Reasoning:** sigstore-go's identity matcher takes a list of
`(SAN, issuer)` pairs and ANDs them within a pair, ORs across
pairs. This expresses a flat allowlist well. It does not express:

- Provenance (SLSA `builder` or `sourceRepo`) constraints, because
  those aren't certificate fields.
- Per-rule rejection reasons that distinguish "wrong SAN" from
  "wrong issuer" from "wrong builder" — sigstore-go just returns
  "no identity matched" with no breakdown.
- Rule names in error output. Skillsig wants to say `policy
  rejection reasons: rule "anthropic-official": SAN ... does not
  match regex ...` — that's a UX requirement.

By verifying signatures in sigstore-go and matching identities in
skillsig, we get the cryptographic correctness from sigstore-go
*and* the UX skillsig wants. The trade-off is a marginally larger
attack surface in our matcher code; we keep the matcher tiny
(`internal/policy/policy.go:matchString` is a dozen lines) to
mitigate that.

**Implications:** If sigstore-go ever ships a richer identity
matcher (e.g. with structured rejection reasons), revisit this
decision.

### Regex matching is anchored

**Decision:** All `*Regex` fields in policy rules are wrapped with
`^(?:...)$` before matching. Authors don't write the anchors; the
matcher adds them.

**Alternatives considered:**

1. *Use the regex as-is; let authors anchor manually.*
2. *(Chosen) Auto-anchor every regex.*

**Reasoning:** A non-anchored SAN regex like
`https://github\.com/anthropics/.*` matches the SAN
`https://evil.com/?u=https://github.com/anthropics/x` — anywhere
inside the SAN string. Authors who don't think about this write
unsafe rules.

Anchored matching is the only safe default. Authors who genuinely
need substring matching can use `.*` prefixes/suffixes; they won't
accidentally make their rule unsafe by *forgetting* to anchor.

**Implications:** Authors who lift a non-anchored regex from a
cosign policy may be surprised when it stops matching SAN values
that were a substring match. The fix is documented in
`policy.md#regex-semantics` — add `.*` to either end if you really
want substring behavior.

### Fulcio recommended; key-based supported (planned)

**Decision:** Fulcio (keyless OIDC) is the recommended signing mode.
The v1alpha1 verifier today only accepts bundles that embed a Fulcio
leaf certificate; key-based bundles (`cosign sign-blob --key`) are
rejected with a clear error. That restriction is planned to lift —
key-based signing will be a documented opt-in, with the trade-offs
called out so operators pick the mode knowingly. Implementation
tracked in issue #81.

**Alternatives considered:**

1. *Fulcio-only, permanently.*
2. *Key-based-only, no Fulcio support.*
3. *(Chosen) Recommend Fulcio; support both; document the trade-offs.*

**Reasoning:** A public-key fingerprint is a valid identity for an
allowlist. Refusing to verify key-based bundles makes skillsig
stricter than the engine it sits on (cosign supports both modes) and
prices out audience members with existing KMS-backed signing flows
who would otherwise adopt skillsig.

Fulcio remains the recommended default because of the security
properties it brings: short-lived certs limit blast radius on key
compromise, OIDC-anchored identity ties the signing event to a
human or workflow, Rekor-anchored timestamps give a liveness signal,
and certs rotate automatically per signing event. Those are reasons
to *recommend* Fulcio strongly, not reasons to refuse the alternative.

**Implications:**

- Today: `extractSubject` rejects bundles without a Fulcio leaf
  cert. That gate is what flips when issue #81 ships.
- Tomorrow: rules will gain an optional `key:` block alongside
  `identity:`. The two are mutually exclusive within a single rule
  but composable across rules in a policy.
- The trade-offs of key-based signing (no short-lived cert, no
  OIDC-anchored identity, no liveness signal, no automatic rotation)
  will live in `policy.md` and the `policy init` wizard so operators
  see them at the moment of authoring a key-based rule.

---

## Content-addressing

### Deterministic tar, not Merkle tree

**Decision:** A skill's digest is the SHA-256 of a deterministic
tar representation. Sorted by path, mode-stripped, mtime-zeroed.

**Alternatives considered:**

1. *Per-file Merkle tree (one hash per file, root hash combined).*
2. *Concatenate sorted file digests with separators.*
3. *(Chosen) Deterministic tar, hash the tar bytes.*

**Reasoning:** Three reasons.

First, tar is a known shape. Reviewers can extract the bytes,
look at them, run `sha256sum` themselves, and get the same answer.
A bespoke Merkle scheme requires reviewers to read our hashing
code, which is exactly the kind of code people skip in a security
review.

Second, no per-file leakage. A Merkle tree exposes individual file
digests, which sounds harmless until you realize someone might use
those for partial bundle attestation ("only the SKILL.md is
signed; trust the scripts via this Merkle proof"). That's a
foot-gun. With a single tar digest, the contract is unambiguous:
all-or-nothing.

Third, tar is what the sigstore ecosystem already speaks. Cosign,
oras, and most adjacent tools already produce or consume tar
representations. Aligning with that vocabulary keeps skillsig
composable.

The cost of tar is that the digest doesn't enable
fine-grained drift reporting (e.g. "file X changed since you
pinned"). That's a feature we'd add via a separate command
(`skillsig diff`) that reads two skill directories and emits a
human-readable diff, not by changing the digest scheme.

### Hidden files are excluded

**Decision:** Any path component beginning with `.` is excluded
from the digest.

**Alternatives considered:**

1. *Include everything in the directory.*
2. *(Chosen) Exclude hidden files and directories.*

**Reasoning:** `.git/`, `.vscode/`, `.DS_Store`, `.idea/`, `.envrc`
— these are editor and VCS metadata. They don't survive `git
clone` cleanly (depending on `.gitignore`), they vary across
contributors, and they have no place in the trust envelope.

Including them would mean the digest depends on whether the
publisher had `.DS_Store` files lying around when they ran the
release workflow. That's the opposite of mirror-stable.

**Implications:** Genuinely-needed dotfiles in a skill (e.g. an
intentional `.config` reference file) are not addressable by
skillsig today. If that need arises, we'd add a `.skillsigignore`
file with explicit-include rules. Until then, the convention is
"don't put dotfiles in your skill."

### Only the user-execute mode bit matters

**Decision:** When building the deterministic tar, file mode is
recorded as either `0o644` (default) or `0o755` (if the user-x
bit was set). All other mode bits are stripped.

**Alternatives considered:**

1. *Record full mode bits (preserve group-x, other-x, sticky,
   setuid, etc).*
2. *Record no mode bits at all (everything is 0o644).*
3. *(Chosen) Only the user-x bit, mapped to 0o755 vs 0o644.*

**Reasoning:** Mode bits in a skill bundle exist for one reason:
"this script needs to be executable." That's the user-x bit. The
rest are filesystem ownership artifacts that vary across `umask`
settings and don't survive Git anyway.

If we recorded full mode bits, two byte-identical skills cloned
on systems with different umasks would produce different
digests. That's a regression on mirror-stability.

If we recorded no mode bits, an attacker could swap a non-
executable script for an executable one without changing the
digest. That's a real attack surface — `cat` is fine,
`#!/bin/bash; rm -rf /` with the executable bit set is not.

The user-x bit is the only mode bit that meaningfully affects
behavior, and `git update-index --chmod=+x` is the only `git`
command that propagates a mode bit at all. So that's the bit we
record.

**Implications:** A skill that depends on group-only execution
permissions (a *very* unusual case) is not properly addressable
by skillsig. We'd revisit if a real use case appears.

### Symlinks and non-regular files are rejected

**Decision:** `DigestDir` returns an error if the directory
contains a symlink or any non-regular file.

**Alternatives considered:**

1. *Resolve symlinks during the walk; include their target's
   content.*
2. *Record symlinks as their own entries with the link target as
   payload.*
3. *(Chosen) Reject the bundle outright.*

**Reasoning:** A skill that depends on out-of-tree content (a
symlink to `/etc/passwd`, say) is not content-addressable. There's
no honest way to digest a directory whose meaning depends on the
filesystem outside it.

Resolving symlinks is the wrong choice because it converts an
external reference into local content silently — an attacker who
controls the symlink target controls the digest contents without
the publisher noticing.

Recording symlinks as link-target strings is the wrong choice
because two different filesystems with different `/etc/passwd`
contents would produce the same digest. The symlink string is
not what the consumer actually runs.

Rejecting outright forces skill authors to inline the dependency
or restructure. Both are better than the alternative.

---

## Schema and tooling

### `apiVersion: skillsig.dev/v1alpha1`

**Decision:** Both files carry an `apiVersion` and `kind` header
identifying them as skillsig artifacts. The version segment is
`v1alpha1`.

**Alternatives considered:**

1. *No version header; just YAML.*
2. *Major version only (`v1`).*
3. *(Chosen) Kubernetes-style versioning (`v1alpha1` -> `v1beta1`
   -> `v1`).*

**Reasoning:** The Kubernetes-style versioning ladder is a
well-understood convention in the audience that authors policies.
"alpha1" tells the reader: this schema may break in
backwards-incompatible ways, you should pin your CI to a specific
skillsig version.

The version is loud (rather than buried in a "minimum compatible
version" footnote) so that anyone diffing a policy file sees the
contract immediately.

The `Load` functions reject any apiVersion they don't understand.
A future `v1beta1` reader will refuse `v1alpha1` and vice versa.
This is to prevent ambiguous behavior during transitions, at the
cost of forcing a coordinated upgrade.

**Implications:** When skillsig hits parity with cosign on
identity matching and we add provenance support, that's the
likely `v1beta1` boundary. Migration will be a one-time `skillsig
policy migrate v1alpha1 v1beta1` command.

### The Kubernetes CRD shape is borrowed; the toolchain is not

**Decision:** The policy and lockfile schemas use `apiVersion`,
`kind`, `metadata`, and `spec` — the Kubernetes Custom Resource
Definition shape. skillsig itself does not depend on Kubernetes,
ship a CRD definition, run an operator, or implement
`apply`/`get`/`delete` verbs.

**Alternatives considered:**

1. *Flat YAML with no header, like `.editorconfig` or
   `.golangci.yml`.* Smallest surface.
2. *Custom-shaped header (`version: 1`, no `kind`).* Slightly
   tighter than the K8s shape, but bespoke.
3. *Full CUE-based schema.* Type-safe, expressive, niche.
4. *(Chosen) Kubernetes-CRD-shaped header (`apiVersion`, `kind`,
   `metadata`, `spec`).*

**Reasoning:** Five concrete benefits buy back the ~5 lines of
header overhead per file:

1. **In-band versioning that evolves cleanly.** `apiVersion:
   skillsig.dev/v1alpha1` is a self-identifying contract. When
   the schema moves to `v1beta1` or `v1`, an old reader sees a
   version it doesn't understand and refuses with a clear error.
   Without `apiVersion`, the only alternatives are silent breakage
   on schema changes or adding a version field later as itself a
   breaking change.

2. **`kind` lets multiple object types coexist.** Today we have
   `kind: Policy` and `kind: Lockfile`. If the project ever
   supports multi-document YAML (`---` separator) or a
   directory-of-policies merge layer, the parser routes by kind
   without filename being load-bearing. Free future capability for
   one line of header today.

3. **Audience familiarity.** The people authoring skillsig
   policies already author Kubernetes manifests, ArgoCD
   applications, GitHub Actions workflows, and cosign verify
   configs. The shape is muscle memory — `apiVersion`, `kind`,
   `spec` parse instantly, signal "this is a versioned
   configuration object, expect explicit validation, expect alpha
   → beta → stable evolution." A custom shape would make readers
   learn a skillsig-specific convention before parsing a 10-line
   file.

4. **Free interop with existing validation tooling.**
   `kubeconform`, JSON Schema validators, and IDE plugins (the
   YAML extension in VS Code, JetBrains') already render
   `apiVersion`+`kind`+`spec` shapes with reasonable defaults.

5. **`metadata.name` is genuinely useful.** Lets the author name
   a policy independently of the filename. When `prod-policy.yaml`,
   `staging-policy.yaml`, and `audit-policy.yaml` coexist,
   `metadata.name` is what shows up in error messages, `policy
   check` output, and (eventually) any inventory CLI.

### No `lock remove` command

**Decision:** `skillsig lock add` exists. `skillsig lock remove`
does not. Removing a pin is done by editing the YAML.

**Alternatives considered:**

1. *Implement `lock remove --ref`.*
2. *(Chosen) Don't ship it; document the YAML edit.*

**Reasoning:** Lockfile changes are a security review event. A CLI
remove is a foot-gun: a script can quietly remove pins from the
lockfile, making subsequent verifications less strict, with no
diff to review. Editing the YAML by hand forces the change to
appear in `git diff` exactly the way it should be reviewed.

For skillsig users running adds in CI (e.g. nightly bot that
re-pins), the same logic applies: an add-only API forces an
explicit commit-and-PR step to remove. That matches the threat
model.

**Implications:** If a real workflow demands programmatic
removal, we'll add it with `--require-confirmation` semantics.
For now, the YAML-edit ergonomics are deliberate.

---

## Cross-cutting

### SLSA support is deferred, not stubbed

**Decision:** The policy schema accepts `provenance` blocks;
the verifier sets `Subject.HasProvenance = false` unconditionally;
any rule with a provenance block fails to match. No stub
implementation that "looks like SLSA support" is provided.

**Alternatives considered:**

1. *Don't put `provenance` in the policy schema yet.*
2. *Stub the SLSA decoder; populate `Subject.HasProvenance = true`
   when a DSSE attestation exists, but don't actually parse the
   builder/sourceRepo fields.*
3. *(Chosen) Accept the schema fields; do not pretend the
   verifier honors them.*

**Reasoning:** We want the schema to be forward-stable. If
authors write provenance rules now, those rules continue to make
sense when SLSA support lands; they just become enforced rather
than always-fail.

We deliberately don't ship a stub. A stub that "looks like SLSA
support" but doesn't actually constrain anything is worse than no
support: a security reviewer reading a policy would assume the
constraint is enforced, sign off, and ship.

The contract is documented in `internal/verify/slsa.go` and
`pipeline.md#whats-not-in-the-pipeline-yet`. Any rule with a
`provenance:` block today rejects 100% of subjects, with a clear
rejection reason ("rule requires provenance but none was
attached").

**Implications:** `slsa.go` is a planning document, not a stub.
When SLSA support lands, it'll replace the planning text with the
implementation in one PR.

### No default trust root we control

**Decision:** When `--trusted-root` is not passed, skillsig
fetches the public sigstore TUF root via `root.FetchTrustedRoot()`.
We do not ship a bundled trust root, do not run our own TUF
repository, and do not host a fallback.

**Alternatives considered:**

1. *Bundle a snapshot of the sigstore TUF root in the binary.*
2. *Run `tuf.skillsig.dev` as a fallback / mirror.*
3. *(Chosen) Use the upstream sigstore TUF; let `--trusted-root`
   override.*

**Reasoning:** Owning a trust root is a serious operational
commitment: TUF metadata expiration, threshold key management,
incident response. We are not equipped to run this at the level
of trust the audience expects.

Bundling a snapshot is also bad: it gets stale, it requires
reshipping on every TUF rotation, and a stale binary's signature
checks fail mysteriously.

Pointing at the upstream sigstore TUF is the same trust assumption
every cosign user makes. If they trust cosign's defaults, they
trust skillsig's defaults. If they don't, they bring a
`trusted_root.json`.

**Implications:** Air-gapped or compliance-bound users *must*
pass `--trusted-root`. Documented in `claude-code-integration.md`
and `workflows.md`.

### Hooks are stable JSON; CLI output is not

**Decision:** The JSON output of `skillsig verify --json` is a
stable contract, versioned alongside the policy schema. The
human-readable CLI text is not stable; it can change in any
release.

**Alternatives considered:**

1. *Stable both.*
2. *(Chosen) Stable JSON, mutable text.*

**Reasoning:** Hook authors and CI systems parse JSON. Humans read
text. The two audiences have different needs: JSON consumers want
schema stability so their parsers don't break; humans want output
that improves over time as we get better at presenting failure
states.

Treating the text output as stable would freeze the UX
prematurely. Treating the JSON as unstable would leak schema
churn into every CI pipeline that integrates skillsig.

**Implications:** When we add a step to the pipeline (e.g. SLSA
verification), the JSON gains a new entry in `Steps[]`; that's a
backwards-compatible change. When we re-style the text rendering,
no contract is broken.

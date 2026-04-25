# Concepts

This file establishes the vocabulary the rest of the docs assume. If a
term in another file feels imprecise, it should be defined precisely
here.

## What a skill is

A **Claude Code skill** is a directory containing `SKILL.md` plus
arbitrary scripts and references. When a user invokes the skill, Claude
Code reads the markdown, executes whatever the markdown tells it to
execute, and uses the references as context. Skills run with whatever
permissions Claude Code has — filesystem, shell, the user's API keys.

A skill is therefore code, distributed as text, that runs at the
user's privilege level the moment it's loaded.

## The trust gap

Today, the typical skill-install path looks like:

```mermaid
flowchart LR
    A[author commits to GitHub] --> B[user clones to ~/.claude/skills/]
    B --> C[Claude Code reads SKILL.md]
    C --> D[scripts execute on user's machine]
```

There is no point in that flow at which a cryptographic signature is
checked. The user's trust signal is "the GitHub repo looked active." A
malicious skill, a compromised maintainer account, a marketplace mirror
that silently swapped bytes — none of these are detectable from inside
the install loop.

skillsig's job is to add this:

```mermaid
flowchart LR
    A[author commits to GitHub] --> S[author signs bundle with sigstore]
    S --> M[bundle published alongside skill]
    M --> V[user runs skillsig verify]
    V -->|trusted| C[Claude Code reads SKILL.md]
    V -->|not trusted| X[install denied]
    C --> D[scripts execute on user's machine]
```

The verification call is the gate. Everything else in the project is
infrastructure to make that gate trustworthy and easy to wire up.

## Threat model

skillsig defends against:

| Threat | How skillsig addresses it |
|--------|---------------------------|
| Malicious author publishes a skill claiming to be from someone trusted | Signature verifies the publisher's OIDC identity against an allowlist |
| Marketplace silently rewrites bytes during mirroring | Digest is recomputed from the artifact and compared against the lockfile |
| Compromised signing key (re-issued cert under attacker control) | Lockfile pins the digest; a new artifact under the same identity won't match the pin |
| Stale advisory: a skill becomes known-bad after install | Out of scope — see [`skillvex`](https://github.com/rakshitgondwal/skillsig#skillsig-isnt) (idea #2 in the source brief) |
| Malicious skill that *is* signed by a trusted publisher | Out of scope — that's a content-scanning problem (Snyk Agent Scan, Cisco Skill Scanner) |
| Compromised TUF root | Out of scope — sigstore project's job |

skillsig does **not** defend against:

- Anything the publisher's *intended* code does. If a trusted publisher
  signs a malicious skill, skillsig says "trusted" and gets out of the
  way. That's correct behavior — the failure was in the publisher's
  review process, not the verification primitive.
- Side-channel attacks on the user's machine after the skill is running.
  The hook gates the install; once Claude Code is executing scripts,
  skillsig has no role.
- Skill-on-skill prompt injection. Probabilistic detectors (Lasso,
  MELON, Rebuff) and honeytokens (idea #9) are the right shape for
  that.

## Trust roots

Every signature-verification system needs a root of trust. skillsig's
default is the **public sigstore TUF root**, fetched on every run.

```mermaid
flowchart TD
    TUF[(sigstore TUF root<br/>fetched at runtime)]
    TUF --> Fulcio[Fulcio CA<br/>issues short-lived certs]
    TUF --> Rekor[Rekor<br/>transparency log]
    TUF --> CT[CT log keys]

    subgraph "verifying a skill"
        B[bundle.sigstore.json]
        B --> Cert[leaf cert]
        B --> Sig[signature]
        B --> Inclusion[Rekor inclusion proof]
        B --> SCTs[signed cert timestamps]
    end

    Fulcio -.verifies.-> Cert
    Rekor -.verifies.-> Inclusion
    CT -.verifies.-> SCTs
```

For air-gapped or org-private deployments, pass `--trusted-root
trusted_root.json` to point at a bespoke trust root (private Fulcio,
private Rekor, etc). This is how cosign and gh-attestation handle the
same need; skillsig doesn't reinvent that surface.

## The two pin layers

skillsig has **two independent pins**, and verification fails if either
fails:

1. **Signature pin** — "did a publisher I allow sign this?" Verified
   against the policy.
2. **Digest pin** — "are these specifically the bytes I reviewed?"
   Verified against the lockfile.

Either pin alone is incomplete:

- Signature without digest pin: a stolen signing identity can re-sign
  malicious bytes under the same identity. The signature verifies, but
  the bytes weren't the ones the user reviewed.
- Digest without signature: anyone can pin any sha256. The pin tells
  you the bytes haven't drifted, not that they were authentic to begin
  with.

This is a deliberate decision; see
[`design-decisions.md#two-layer-pinning`](./design-decisions.md#two-layer-pinning).

## Glossary

These terms recur. Definitions are scoped to skillsig's usage; consult
the canonical specs for precise treatments.

- **Sigstore** — the umbrella project for free, automated software
  signing. Includes Fulcio, Rekor, and the cosign tool.
- **Fulcio** — a certificate authority that issues short-lived (~10
  min) signing certificates bound to an OIDC identity. The cert lives
  long enough to sign one artifact and expires before it can be reused
  by an attacker.
- **Rekor** — an append-only transparency log that records every
  signing event. The bundle includes an inclusion proof so verifiers can
  confirm the signing was logged publicly.
- **TUF** — The Update Framework. The mechanism by which sigstore
  distributes its current set of trust roots to clients.
- **OIDC issuer** — the URL of the identity provider that asserted the
  signer's identity (e.g. `https://token.actions.githubusercontent.com`
  for GitHub Actions). Embedded as an X.509 extension in the Fulcio cert.
- **SAN** — Subject Alternative Name. The OIDC subject (workflow URI,
  email, or repo URI) that the cert is bound to. The SAN is what
  policies match on.
- **Bundle** — a `.sigstore.json` file that bundles the signature, the
  Fulcio cert chain, the Rekor inclusion proof, and (optionally) the
  signed payload. One file, one verifying call.
- **DSSE** — Dead Simple Signing Envelope. The payload format for
  attestations (as opposed to artifact signatures, which use a simpler
  format). skillsig parses DSSE only to extract SLSA provenance — see
  `pipeline.md#future-slsa`.
- **in-toto Statement** — a JSON document describing what was attested
  about an artifact (the predicate type) and what artifact it applies to
  (the subject). Wrapped in DSSE.
- **SLSA** — Supply-chain Levels for Software Artifacts. A predicate
  type for in-toto Statements that records build provenance: which
  builder produced the artifact, from what source, with what
  parameters.
- **VEX** — Vulnerability Exploitability eXchange. A format for
  publisher statements about whether a CVE actually affects an
  artifact. Out of scope here; see the `skillvex` companion proposal.
- **Subject** (skillsig term) — the runtime view a policy evaluates
  against: SAN, OIDC issuer, optionally builder/sourceRepo from SLSA.
  Defined in `internal/policy/policy.go`.

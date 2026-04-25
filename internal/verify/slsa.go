package verify

// SLSA provenance support is intentionally deferred to a follow-up.
//
// Skillsig's MVP verifies (1) artifact digest, (2) Fulcio cert SAN, and
// (3) OIDC issuer — the three fields that match cosign's defaults. SLSA
// `builder.id` and `configSource.uri` constraints are part of the policy
// schema (see internal/policy/policy.go) so callers can author rules
// against them, but the verifier currently treats `HasProvenance` as
// false and rules that require provenance will not match.
//
// Implementation plan when SLSA support lands:
//
//  1. Detect a DSSE attestation envelope in bundle.Content of media-type
//     application/vnd.dev.sigstore.bundle+json or
//     application/vnd.in-toto+json.
//  2. Decode the in-toto Statement; if predicateType is one of
//     https://slsa.dev/provenance/v0.2 or v1.0, parse the predicate.
//  3. Populate policy.Subject.Builder from `predicate.builder.id` (v1)
//     or `predicate.builder.id` (v0.2 — same key, different shape).
//  4. Populate policy.Subject.SourceRepo from
//     `predicate.invocation.configSource.uri` with the protocol prefix
//     stripped (`git+https://github.com/foo/bar` -> `github.com/foo/bar`).
//  5. Set HasProvenance=true.
//
// We deliberately do not include a stub that decodes-but-does-nothing,
// because that produces silently-passing rules and silently-passing
// rules in trust code are worse than no rules at all.

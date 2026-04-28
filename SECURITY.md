# Security Policy

## Reporting a vulnerability

If you discover a security issue in skillsig, **please report it
privately**. The preferred channel is GitHub Security Advisories:

→ https://github.com/rakshitgondwal/skillsig/security/advisories/new

Use the **Report a vulnerability** button on the repository's
Security tab. That creates a private advisory only visible to the
maintainers.

**Please do not open a public issue for security reports.** Public
issues are indexed instantly; advisories give us a chance to ship a
fix before disclosure.

## Scope

skillsig is a verification primitive, so the highest-severity issues
are the ones that cause `skillsig verify` to return TRUSTED for an
artifact that should not be trusted, or that allow a malicious skill
to bypass the Claude Code `PreToolUse` hook gate. Examples:

- Logic bugs in the policy evaluator that cause unconstrained or
  overly permissive rules to match.
- Bugs in the signature/digest verification path that accept invalid
  signatures or wrong digests.
- Bugs in `--hook-mode` scope resolution that cause an in-scope skill
  operation to fall through with exit 0 (silent allow) when it
  should block.
- Sigstore / cosign integration issues where the trust root is
  bypassed or a forged bundle is accepted.

Issues in upstream dependencies (sigstore-go, etc.) should be
reported to the upstream project. We track CVEs in our dependency
tree via `govulncheck` in CI and will pick up upstream fixes on the
next release.

## Response

You'll get an acknowledgement on the advisory within a few days.
Fix and disclosure timelines depend on severity but won't exceed
90 days from acknowledgement.

## Supported versions

skillsig is pre-1.0. Security fixes go into the latest tagged
release; older releases are not back-patched. Pin to the latest
patch version in your lockfile and bump on each release.

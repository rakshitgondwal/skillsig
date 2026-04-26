# Guide 2: Author and validate a policy

**Time:** ~4 minutes.
**What you'll do:** scaffold a policy file, edit it into a realistic shape, validate the syntax, and watch the validator catch a deliberate mistake.

By the end you'll know how to author the *who is allowed to publish* half of
skillsig's trust contract.

## What you need

- `skillsig` installed
- A scratch directory (the same `/tmp/skillsig-guides` from guide 1 works fine)

## Step 1 — scaffold a starter policy

```sh
$ cd /tmp/skillsig-guides
$ skillsig policy init -o my-policy.yaml
wrote my-policy.yaml
```

Look at what it wrote:

```sh
$ cat my-policy.yaml
# skillsig.policy.yaml — verification policy for Claude Code skills.
#
# Edit this file to encode the trust assumptions of your project.
# Skillsig does not ship with a default trust root, by design.
#
# A policy is a disjunction of rules: at least one must match.
# A rule is a conjunction of conditions: every set field must hold.
#
# Field semantics mirror cosign's --certificate-identity*/--certificate-oidc-issuer*.
apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: default
spec:
  rules:
    - name: any-github-actions
      identity:
        sanRegex: https://github\.com/.*
        issuer: https://token.actions.githubusercontent.com
```

This starter policy is **deliberately wide** — it accepts any keyless signing
from any GitHub identity. That's a placeholder, not a real production
policy. Treat it as scaffolding to edit, not as a defensible default.

## Step 2 — edit it into a realistic policy

A realistic policy pins to specific publishers. Replace the contents of
`my-policy.yaml` with something like:

```yaml
apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: my-allowlist
spec:
  requireLockfile: true
  rules:
    - name: anthropic-official
      identity:
        sanRegex: "https://github\\.com/anthropics/skills/\\.github/workflows/release\\.yml@refs/tags/v[0-9]+\\.[0-9]+\\.[0-9]+"
        issuer: "https://token.actions.githubusercontent.com"

    - name: trail-of-bits
      identity:
        sanRegex: "https://github\\.com/trailofbits/[^/]+/\\.github/workflows/release\\.yml@refs/tags/.*"
        issuer: "https://token.actions.githubusercontent.com"
```

Two changes worth pointing at:

- **`requireLockfile: true`** — this makes verification fail if no lockfile
  entry exists for the skill being verified. It's the recommended production
  default; without it, an operator who forgets `--lockfile` silently loses
  the bytes-pinning defense.
- **The SAN regexes are tight** — they only match the `release.yml` workflow
  on a semver tag, not arbitrary workflow files or branch refs. A malicious
  contributor can't push a fork branch to anthropics/skills and get their
  signature accepted, because the SAN won't match.

The two rules are OR'd: a skill is trusted if it was signed by *either*
anthropics' release workflow OR trail-of-bits' release workflow.

## Step 3 — validate the policy

```sh
$ skillsig policy check my-policy.yaml
policy "my-allowlist" OK — 2 rule(s)
  - anthropic-official
  - trail-of-bits
```

`policy check` parses the YAML, structurally validates every rule (rejects
typos in field names, refuses both literal and regex variants of the same
field, etc.), and prints a quick summary so you can confirm the rules made
it through parsing intact.

Run this in CI. It catches mis-edits before they hit production.

## Step 4 — see what malformed policies look like

Create a policy with a deliberate mistake — setting both `san` and `sanRegex`
on the same identity (which the schema rejects):

```sh
$ cat > bad-policy.yaml <<'EOF'
apiVersion: skillsig.dev/v1alpha1
kind: Policy
spec:
  rules:
    - name: bad-rule
      identity:
        san: literal
        sanRegex: regex
EOF

$ skillsig policy check bad-policy.yaml
skillsig: rule "bad-rule": identity sets both san and sanRegex; pick one
$ echo $?
1
```

The validator names the offending rule and explains exactly what's wrong.
Exit code is non-zero so CI fails the step.

Other failure modes the validator catches:

- Unknown fields (typos like `sanRegexp` → "field sanRegexp not found in type policy.Identity")
- Empty rules array
- Missing `name` on a rule
- Wrong `apiVersion` or `kind`
- Both `issuer` and `issuerRegex` set

## Step 5 — combine with the lockfile from guide 1

If you completed guide 1, you have a lockfile at `skillsig.lock`. The policy
and the lockfile work together: the policy says *who* you trust, the
lockfile says *which exact bytes* you reviewed.

You can verify the policy against your lockfile-pinned skill:

```sh
$ skillsig verify my-skill --policy my-policy.yaml --lockfile skillsig.lock --ref github.com/example/hello-skill
```

This will fail at the `bundle` step (because we haven't signed anything yet),
which is exactly what guide 3 walks through.

## What you've learned

- `skillsig policy init` scaffolds a starter YAML you edit into a real policy.
- The starter is deliberately permissive — never ship it unedited.
- A realistic rule pins to a specific workflow URI on a specific tag pattern.
- `requireLockfile: true` is the right default for production.
- `skillsig policy check` validates structure and naming; run it in CI.
- Multiple rules in one policy are OR'd (any matching signer is acceptable).

## Cleanup

If you're not continuing to guide 3, you can remove the sandbox:

```sh
rm -rf /tmp/skillsig-guides
```

## What's next

- **[Guide 3 — Run the verify pipeline](./03-verify-pipeline.md)** to see
  the policy in action, including what each verification failure looks like.
- **[Guide 4 — End-to-end with cosign](./04-end-to-end-cosign.md)** to ship
  the policy alongside a real signed skill.
- See [`docs/policy.md`](../policy.md) for the complete schema reference.

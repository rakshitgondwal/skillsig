# Guide 4: End-to-end with cosign — sign and verify a skill

**Time:** ~10 minutes.
**What you'll do:** produce a real sigstore bundle for your skill using
cosign, then run `skillsig verify` and watch the full pipeline succeed.

This is the only guide that produces a TRUSTED result, because it's the only
guide that involves actual signing. cosign does the signing; skillsig does
the verification.

> **A note on which publishing pattern this guide uses.** This walkthrough
> demonstrates the **directory-snapshot** pattern (see
> [`docs/publishing.md`](../publishing.md)): the publisher signs the
> canonical digest of the skill *directory* and ships the bundle alongside
> the directory in the same repo. That pattern requires `skillsig digest`
> on the publishing side and exists primarily as a compatibility mode for
> skills already distributed via `git clone`.
>
> For new projects, the recommended pattern is the **signed release
> asset**: tar the skill, sign the tarball with bare cosign, ship the
> tarball plus its bundle as GitHub Release assets. That pattern uses
> only stock tools (cosign + tar) on the publishing side. See
> [`docs/publishing.md`](../publishing.md) for the recipe.
>
> This guide stays on the directory-snapshot pattern because it's the
> most complete demonstration of skillsig's full pipeline against
> on-disk skill bytes. Same trust guarantees on the consumer side
> either way.

## What you need

- `skillsig` installed
- [`cosign`](https://docs.sigstore.dev/cosign/installation/) installed
  (`cosign version` should print something)
- A GitHub or Google account (for keyless OIDC login)
- A web browser (the OIDC flow opens a browser tab once)
- The sandbox skill from guide 1 (`/tmp/skillsig-guides/my-skill/`)

If you skipped guide 1, recreate the sandbox now:

```sh
mkdir -p /tmp/skillsig-guides/my-skill/scripts
cd /tmp/skillsig-guides

cat > my-skill/SKILL.md <<'EOF'
# Hello Skill

A trivial skill that prints a greeting.

## Usage

Run `scripts/hello.sh` to see the greeting.
EOF

cat > my-skill/scripts/hello.sh <<'EOF'
#!/usr/bin/env bash
echo "hello from the skill"
EOF

chmod +x my-skill/scripts/hello.sh
```

## Step 1 — compute the digest you'll be signing

cosign signs blobs (single byte streams), not directories. skillsig's job is
to compute the canonical fingerprint of a directory; cosign's job is to sign
that fingerprint.

```sh
$ cd /tmp/skillsig-guides
$ skillsig digest my-skill
sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
```

This is the value cosign will sign. Save it for the next step:

```sh
$ DIGEST=$(skillsig digest my-skill)
$ echo "$DIGEST"
sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
```

## Step 2 — sign the digest with cosign (keyless)

```sh
$ cosign sign-blob \
    --bundle my-skill.sigstore.json \
    --new-bundle-format \
    --yes \
    <(printf "%s" "$DIGEST")
```

What's happening:

- **`<(printf "%s" "$DIGEST")`** — process substitution that hands cosign a
  file containing the exact digest bytes. cosign signs the *bytes you give
  it*, so we're explicitly handing it the canonical digest string skillsig
  computed.
- **`--bundle my-skill.sigstore.json`** — write the resulting sigstore
  bundle to this file. The bundle contains the signature, the Fulcio leaf
  cert, and the Rekor inclusion proof.
- **`--new-bundle-format`** — use the modern bundle format that
  sigstore-go (and therefore skillsig) expects.
- **`--yes`** — skip the confirmation prompt.

Cosign opens a browser for OIDC login. Pick your provider (GitHub, Google,
Microsoft, etc), authorize, and the browser tab can be closed. cosign
finishes producing the bundle.

You should now see `my-skill.sigstore.json` in your sandbox:

```sh
$ ls -1 my-skill.sigstore.json
my-skill.sigstore.json
$ wc -c my-skill.sigstore.json
3500 my-skill.sigstore.json
```

(The exact size will vary; ~3-5 KB is typical.)

## Step 3 — write a policy that accepts your signing identity

When you signed in step 2, cosign asked Fulcio to issue a certificate bound
to your OIDC subject (an email for Google, a GitHub username URL for
GitHub, etc). Your policy needs a rule that allows that specific identity.

The simplest way to find your identity is to peek at the cert in the bundle
you just produced:

```sh
$ jq -r '.verificationMaterial.x509CertificateChain.certificates[0].rawBytes' my-skill.sigstore.json \
    | base64 -d \
    | openssl x509 -inform DER -text -noout \
    | grep -A1 'Subject Alternative Name'
            X509v3 Subject Alternative Name: critical
                URI:https://github.com/your-handle
```

(For Google, the SAN would be an email like `URI:you@example.com`.)

Now write a policy that pins to that exact identity:

```sh
$ cat > my-policy.yaml <<'EOF'
apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: my-personal-allowlist
spec:
  rules:
    - name: me-via-github
      identity:
        san: "https://github.com/your-handle"
        issuer: "https://token.actions.githubusercontent.com"
EOF
```

**Replace** `your-handle` with the SAN URI you saw above. If you signed in
with Google, the rule looks slightly different:

```yaml
    - name: me-via-google
      identity:
        san: "you@example.com"
        issuer: "https://accounts.google.com"
```

Validate the policy:

```sh
$ skillsig policy check my-policy.yaml
policy "my-personal-allowlist" OK — 1 rule(s)
  - me-via-github
```

## Step 4 — run verify with the bundle

```sh
$ skillsig verify my-skill --policy my-policy.yaml --bundle my-skill.sigstore.json
  ✓ digest       sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
  ✓ bundle       my-skill.sigstore.json
  ✓ bundle-parse
  ✓ signature
  ✓ subject      san=https://github.com/your-handle issuer=https://token.actions.githubusercontent.com
  ✓ policy       matched rule me-via-github

TRUSTED — matched policy rule "me-via-github"
$ echo $?
0
```

That's a real, end-to-end TRUSTED. Each step produced its expected result:

- **`digest`** — the skill hashed to the same fingerprint the publisher signed.
- **`bundle`** — skillsig found the bundle file you passed.
- **`bundle-parse`** — it's valid sigstore-bundle JSON.
- **`signature`** — sigstore-go verified the signature against the public
  TUF trust root (Fulcio cert chain valid, Rekor inclusion proof valid,
  signed cert timestamps valid).
- **`subject`** — the SAN and issuer were extracted from the leaf cert.
- **`policy`** — your `me-via-github` rule matched.

## Step 5 — pin the bundle and the digest in the lockfile

The verification above is the runtime check. To make this reproducible in
CI, also write the lockfile:

```sh
$ skillsig lock add my-skill \
    --ref github.com/me/my-skill \
    --version v0.1.0 \
    --bundle my-skill.sigstore.json
pinned github.com/me/my-skill -> sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
```

Now `skillsig.lock` records both the skill digest *and* the bundle digest.
A CI script can verify by ref:

```sh
$ skillsig verify my-skill \
    --policy my-policy.yaml \
    --lockfile skillsig.lock \
    --ref github.com/me/my-skill \
    --bundle my-skill.sigstore.json
```

Same TRUSTED output, but now drift in either the skill content or the
bundle bytes will be caught at the appropriate pipeline step.

## Step 6 — see verification reject a tampered skill

Modify a file and re-run:

```sh
$ echo "tamper" >> my-skill/scripts/hello.sh
$ skillsig verify my-skill --policy my-policy.yaml --bundle my-skill.sigstore.json
  ✓ digest       sha256:<a-different-hash>
  ✓ bundle       my-skill.sigstore.json
  ✓ bundle-parse
  ✗ signature    signature did not match expected digest

NOT TRUSTED
```

Even though your signing identity hasn't changed and the bundle is the same
file, the *bytes don't hash to what was signed*. Verification fails at the
signature step. This is exactly the property that protects users from
post-publication tampering.

Restore:

```sh
$ head -n 2 my-skill/scripts/hello.sh > /tmp/h.tmp && mv /tmp/h.tmp my-skill/scripts/hello.sh
$ chmod +x my-skill/scripts/hello.sh
```

## Step 7 — see verification reject a different signer

To simulate "the wrong publisher signed this," edit your policy to expect a
different SAN and re-run:

```sh
$ sed -i.bak 's/your-handle/someone-else/' my-policy.yaml
$ skillsig verify my-skill --policy my-policy.yaml --bundle my-skill.sigstore.json
  ✓ digest       ...
  ✓ bundle       ...
  ✓ bundle-parse
  ✓ signature
  ✓ subject      san=https://github.com/your-handle issuer=https://token.actions.githubusercontent.com
  ✗ policy       no policy rule matched

NOT TRUSTED
policy rejection reasons:
  - rule "me-via-github": SAN "https://github.com/your-handle" != required "https://github.com/someone-else"
```

The signature verifies (the bundle is real), the bytes match (no tampering),
but the *signing identity isn't on your allowlist*. Verification fails at
the policy step with a precise reason naming the rule that didn't fit.

Restore the policy:

```sh
$ mv my-policy.yaml.bak my-policy.yaml
```

## Cleanup

```sh
rm -rf /tmp/skillsig-guides
```

## What you've learned

- cosign produces sigstore bundles; skillsig consumes them.
- The signing flow is keyless: cosign uses your OIDC identity to fetch a
  short-lived Fulcio cert, signs the digest skillsig computed, logs the
  event in Rekor, packs all of it into a single bundle file.
- `skillsig verify` checks the full chain end-to-end: digest, signature,
  cert chain, Rekor inclusion, identity policy.
- Tampered content fails at `signature`. Wrong signer fails at `policy`.
  Each failure mode has a precise, actionable explanation.
- Pinning the bundle in the lockfile alongside the skill digest gives you
  defense-in-depth: signature checks identity, lockfile checks bytes.

## What's next

- **[Guide 5 — Wire skillsig into Claude Code](./05-claude-code-hook.md)**
  to make `skillsig verify` run automatically before any skill loads.
- For your real skills, replace ad-hoc local signing with an automated
  release workflow — see [`docs/workflows.md`](../workflows.md) for a
  ready-to-paste GitHub Actions example.

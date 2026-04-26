# Guide 1: Quick start — digest a skill, pin it, detect drift

**Time:** ~3 minutes.
**What you'll do:** create a tiny example skill, compute its fingerprint, write that fingerprint into a lockfile, then change a file and watch the fingerprint change.

By the end you'll understand how the digest + lockfile layer works *without
needing any signing setup*. No cosign, no OIDC, no network.

## What you need

- `skillsig` installed (`go install github.com/rakshitgondwal/skillsig/cmd/skillsig@latest`)
- An empty scratch directory

## Step 1 — set up a sandbox skill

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

You now have a folder with two files: a markdown describing the skill, and an
executable script. This is the smallest thing skillsig considers a "skill" —
any directory containing a `SKILL.md`.

## Step 2 — compute the fingerprint

```sh
$ skillsig digest my-skill
sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
```

That 64-hex-character string is the canonical fingerprint of your skill
folder. It depends only on:

- File paths (sorted alphabetically)
- File contents (byte for byte)
- Whether each file is owner-executable (the only filesystem permission bit
  that affects the fingerprint — see `docs/design-decisions.md`)

It is *not* affected by file mtimes, your shell's umask, your OS, your editor
metadata, or hidden files like `.git/`. This is the "mirror-stable" property:
the same content produces the same fingerprint anywhere.

## Step 3 — pin the fingerprint into a lockfile

```sh
$ skillsig lock add my-skill --ref github.com/example/hello-skill --version v0.1.0
pinned github.com/example/hello-skill -> sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
```

skillsig wrote a `skillsig.lock` file in the current directory. Look at it:

```sh
$ cat skillsig.lock
apiVersion: skillsig.dev/v1alpha1
kind: Lockfile
skills:
  - ref: github.com/example/hello-skill
    version: v0.1.0
    digest: sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
```

That's a versioned, reviewable artifact. You'd commit it to your repo
alongside your code. The next time anyone runs `skillsig verify`, this is the
"expected fingerprint" the system checks against.

You can list everything pinned:

```sh
$ skillsig lock list
github.com/example/hello-skill@v0.1.0	sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
```

## Step 4 — modify a file and watch the digest change

This is the property that makes the lockfile useful. Append a line to one of
the skill's files:

```sh
$ echo "echo modified" >> my-skill/scripts/hello.sh
$ skillsig digest my-skill
sha256:105c2de28565c73892232f69aa1ee7f50d429816730966169a4856603907a0cf
```

Completely different fingerprint. Even though only one line changed, the
sha256 has no resemblance to the original — that's how cryptographic hashes
work. This is the property an attacker can't bypass: any tampering, however
small, produces a fingerprint that won't match the lockfile entry.

## Step 5 — restore and confirm

Undo the change and confirm the original digest comes back:

```sh
$ head -n 2 my-skill/scripts/hello.sh > /tmp/hello.sh.tmp
$ mv /tmp/hello.sh.tmp my-skill/scripts/hello.sh
$ chmod +x my-skill/scripts/hello.sh
$ skillsig digest my-skill
sha256:68b9f10bc7e9b62a2e1093563e16abfda8f524e017af41ef32b07db4247467c3
```

Same fingerprint as before. The fingerprint is purely a function of content;
restore the content, get back the same fingerprint.

## What you've learned

- A skill folder maps to a single fingerprint via `skillsig digest`.
- The fingerprint is mirror-stable: same content anywhere = same fingerprint.
- `skillsig lock add` writes the fingerprint into a YAML lockfile keyed by a
  reference string of your choice.
- The lockfile is plain text, version-control-friendly, and the source of
  truth for "what bytes were vetted."
- Any content change produces a different fingerprint; the lockfile detects
  drift exactly because hashes don't tolerate any change at all.

## Cleanup

```sh
rm -rf /tmp/skillsig-guides
```

## What's next

- **[Guide 2 — Author and validate a policy](./02-author-policy.md)** to
  decide *who is allowed to publish skills* (the other half of the trust
  contract).
- Run `skillsig digest --help`, `skillsig lock --help` for the full flag set.

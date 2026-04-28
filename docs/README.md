# skillsig — design documentation

These docs answer the questions a thoughtful reader will have after
skimming the project README. The README sells the idea; these docs
defend it.

## How to read this

Read in order if you've never used the project. Skip around if you have.

| # | File | Reading time | Answers |
|---|------|--------------|---------|
| 1 | [`the-why.md`](./the-why.md) | 12 min | The long-form case for the project — real-world skill compromises, named CVEs, attack mechanics, where this matters most |
| 2 | [`concepts.md`](./concepts.md) | 8 min | What problem is being solved, what threat model is in scope, what the words mean |
| 3 | [`architecture.md`](./architecture.md) | 6 min | How the codebase is laid out and where each responsibility lives |
| 4 | [`pipeline.md`](./pipeline.md) | 8 min | What `skillsig verify` actually does, step by step |
| 5 | [`workflows.md`](./workflows.md) | 6 min | What the CLI looks like for each persona — author, dev, admin |
| 6 | [`publishing.md`](./publishing.md) | 8 min | Three publishing tiers (signed release asset, directory snapshot, OCI) — which one to use, what each costs |
| 7 | [`policy.md`](./policy.md) | 5 min | Full reference for the policy YAML schema |
| 8 | [`lockfile.md`](./lockfile.md) | 4 min | Full reference for the lockfile YAML schema |
| 9 | [`claude-code-integration.md`](./claude-code-integration.md) | 6 min | How the PreToolUse hook works, what to put in `~/.claude/settings.json` |
| 10 | [`design-decisions.md`](./design-decisions.md) | 15 min | An RFC-style record of every design choice and the reasoning behind it |

If you only have time for one file, read **`design-decisions.md`** —
that's where the project's identity lives. Everything else is
implementation detail downstream of the choices documented there.

## Conventions

- Diagrams use [Mermaid](https://mermaid.js.org/), which GitHub renders
  natively in markdown. No build step.
- Code references use the form `internal/verify/verify.go:42` so you can
  jump straight to the file in your editor.
- "Skill" means a Claude Code skill — a directory containing `SKILL.md`
  plus arbitrary scripts and references.
- "Bundle" always means a sigstore bundle (`.sigstore.json`), never any
  other kind of bundle.
- "Subject" is skillsig's term for the identity-and-provenance facts a
  policy is evaluated against. See `concepts.md` for the full list of
  terms.

## What's missing

- No production-ready signed example skill yet, so the
  end-to-end-with-real-bundle walkthrough in `workflows.md` ends at
  "produce a bundle with cosign" rather than walking through a worked
  example. See [issue tracker / roadmap](#) once it exists.
- SLSA provenance support is documented as a planned feature, not a
  current one. The policy schema accepts the fields; the verifier does
  not yet honor them. See `internal/verify/slsa.go` for the
  implementation plan and `design-decisions.md#slsa` for why it was
  scoped out of v1alpha1.

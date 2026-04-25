# Architecture

skillsig is a small Go module. The whole codebase fits in your head.
This file is a map.

## Module layout

```
skillsig/
├── cmd/
│   └── skillsig/main.go              # 11-line entry point; wires CLI -> os.Exit
├── internal/
│   ├── cli/                          # cobra command definitions; no domain logic
│   │   ├── root.go                   # cmd tree assembly
│   │   ├── digest.go                 # `skillsig digest`
│   │   ├── lock.go                   # `skillsig lock add|list`
│   │   ├── policy.go                 # `skillsig policy init|check`
│   │   ├── verify.go                 # `skillsig verify`
│   │   └── hook.go                   # `skillsig hook print`
│   ├── skill/                        # content-addressing primitives
│   │   ├── digest.go                 # DigestDir — deterministic tar -> sha256
│   │   └── hash.go                   # HashFile, HashBytes — single-blob hashing
│   ├── lock/                         # skillsig.lock read/write
│   │   └── lock.go                   # Lockfile, Entry, Load, Save, Find, Upsert
│   ├── policy/                       # policy schema + matcher
│   │   └── policy.go                 # Policy, Rule, Identity, Subject, Match
│   └── verify/                       # verification pipeline
│       ├── verify.go                 # the 7-step pipeline; sigstore-go integration
│       └── slsa.go                   # SLSA support — currently a planning doc
├── docs/                             # you are here
├── examples/
│   ├── policy.yaml
│   └── skill/                        # tiny fixture skill used by tests + demos
└── .github/workflows/ci.yml          # vet + build + test
```

## Package responsibilities

Each `internal/` package owns exactly one thing and has no inbound
dependencies from outside the module.

| Package | Owns | Imports |
|---------|------|---------|
| `internal/skill` | The canonical digest of a skill directory; single-file hashing | std lib only |
| `internal/lock` | The `skillsig.lock` schema + read/write | `internal/skill` |
| `internal/policy` | The policy schema + the matcher that decides "does this subject satisfy any rule" | std lib only |
| `internal/verify` | The verification pipeline; sigstore-go integration | `internal/{skill,lock,policy}`, `sigstore-go` |
| `internal/cli` | cobra commands; flag parsing; output rendering | every other internal package |
| `cmd/skillsig` | `main()`; wires `cli.NewRootCmd()` to `os.Exit` | `internal/cli` only |

```mermaid
flowchart TD
    main[cmd/skillsig/main.go] --> cli
    cli[internal/cli] --> verify
    cli --> policy
    cli --> lock
    cli --> skill
    verify[internal/verify] --> policy
    verify --> lock
    verify --> skill
    verify --> sg[sigstore-go]
    lock[internal/lock] --> skill
    policy[internal/policy] --> std[stdlib]
    skill[internal/skill] --> std
```

The package graph is a DAG. There are no cycles, no helper-package
back-channels, and no util grab-bag. If `internal/foo` doesn't appear
above, it doesn't exist.

## Trust boundaries

Three places where skillsig accepts input it cannot trust:

```mermaid
flowchart LR
    subgraph "untrusted inputs"
        A[skill directory<br/>filesystem bytes]
        B[bundle.sigstore.json<br/>signing metadata]
        C[trusted_root.json<br/>only when --trusted-root is passed]
    end

    subgraph "trusted inputs"
        D[policy YAML<br/>authored by the user]
        E[skillsig.lock<br/>committed to the repo]
        F[sigstore TUF root<br/>fetched per-run]
    end

    A --> P[verification pipeline]
    B --> P
    C --> P
    D --> P
    E --> P
    F --> P

    P --> R[trusted / not-trusted]
```

Untrusted inputs are validated cryptographically (signature,
inclusion-proof) and structurally (digest mismatch, schema validation)
before they're allowed to influence the result.

Trusted inputs are read-only configuration the user authored or
committed. We do *not* try to harden against an attacker who has write
access to your `skillsig.policy.yaml`; if they do, the game is already
over.

## Dependencies

Direct, in production:

- `github.com/spf13/cobra` — CLI framework. We use a small subset
  (subcommands, persistent flags, RunE).
- `github.com/sigstore/sigstore-go` — bundle parsing + verification +
  trusted-root loading. This is the same library cosign and
  gh-attestation use; we want to behave identically to them whenever
  possible.
- `gopkg.in/yaml.v3` — YAML parsing for policy + lockfile. `yaml.v3`'s
  `KnownFields(true)` mode is how we reject typos in field names.

Direct, in tests only:

- The standard library's `testing` package; no testify, no mockery.

The transitive dependency tree pulled in by sigstore-go is large
(everything from go-openapi to the AWS SDK because sigstore-go supports
KMS-backed signing). We don't use any of it directly. If the binary
size becomes a concern, we'd ask sigstore-go to ship a verify-only
sub-module before vendoring or forking.

## CLI surface

```mermaid
flowchart TD
    root[skillsig]
    root --> digest[digest]
    root --> lock[lock]
    root --> policy[policy]
    root --> verify[verify]
    root --> hook[hook]

    lock --> lockadd[add]
    lock --> locklist[list]

    policy --> polinit[init]
    policy --> polcheck[check]

    hook --> hookprint[print]
```

| Command | Composition |
|---------|-------------|
| `digest <dir>` | `skill.DigestDir` |
| `lock add <dir>` | `skill.DigestDir` -> `lock.Lockfile.Upsert` -> `lock.Lockfile.Save` |
| `lock list` | `lock.Lockfile.Load` -> formatted print |
| `policy init` | `policy.Default` -> YAML encode |
| `policy check <file>` | `policy.Load` -> structural validation |
| `verify <dir>` | the full `verify.Verify` pipeline; see `pipeline.md` |
| `hook print` | template a JSON fragment; no domain logic |

Each command is a thin shell over an internal package. That layout
makes the project trivial to embed in another tool: import
`internal/verify` directly and you've got the whole engine without the
cobra surface.

## Why this structure

- **Single-purpose packages.** Easy to test in isolation; easy to
  reason about which package broke when CI fails.
- **CLI is a thin shell.** A future Claude Code plugin or admission
  controller can re-use the engine without dragging cobra along.
- **No `internal/util`.** That folder is where projects go to die.
  Anything genuinely shared lives in the package that owns the type
  (`skill.HashFile`, not `util.HashFile`).
- **`cmd/skillsig/main.go` is 11 lines.** All it does is call
  `cli.NewRootCmd().Execute()`. That keeps the entry point boring,
  which is exactly what an entry point should be.

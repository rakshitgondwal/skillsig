// Package policy defines the skillsig verification policy: which signing
// identities, OIDC issuers, builders, and source repositories are
// allowed to publish a skill.
//
// Policies are intentionally short and reviewable. The fields mirror
// those of `cosign verify`'s `--certificate-identity*` and
// `--certificate-oidc-issuer*` flags so anyone fluent in cosign can read
// a skillsig policy at a glance.
//
// A policy is satisfied if at least one rule matches. Rules are
// evaluated in order; the first match wins. Reasons for rejection from
// every rule are returned together so the human at the terminal can see
// exactly why no rule fit.
package policy

import (
	"fmt"
	"io"
	"os"
	"regexp"

	"gopkg.in/yaml.v3"
)

// APIVersion is the canonical schema URL for a skillsig policy.
const APIVersion = "skillsig.dev/v1alpha1"

// Kind is the canonical YAML kind.
const Kind = "Policy"

// Policy is the on-disk policy schema.
type Policy struct {
	APIVersion string   `yaml:"apiVersion"`
	Kind       string   `yaml:"kind"`
	Metadata   Metadata `yaml:"metadata,omitempty"`
	Spec       Spec     `yaml:"spec"`
}

type Metadata struct {
	Name string `yaml:"name,omitempty"`
}

type Spec struct {
	// Rules is the disjunction. At least one rule must match for a
	// signature to be accepted.
	Rules []Rule `yaml:"rules"`
	// RequireLockfile, if true, makes verification fail when no
	// lockfile entry exists for the skill being verified.
	RequireLockfile bool `yaml:"requireLockfile,omitempty"`
}

// Rule is a conjunction of conditions on a signing identity, optionally
// constrained by SLSA provenance. Every condition that is set on the
// rule must hold for the rule to match.
type Rule struct {
	Name       string      `yaml:"name"`
	Identity   Identity    `yaml:"identity"`
	Provenance *Provenance `yaml:"provenance,omitempty"`
}

// Identity matches a Fulcio-issued certificate's SAN and OIDC issuer.
//
// Either a literal value or a regex may be used. Regexes are anchored
// with ^ and $; the matcher does that for the user so policies can be
// written without the boilerplate.
type Identity struct {
	// SAN is the URI SAN ($ git push  the OIDC subject) of the signing
	// certificate. Example: "https://github.com/anthropics/skills/.github/workflows/release.yml@refs/tags/v1.2.0".
	SAN string `yaml:"san,omitempty"`
	// SANRegex is a regex matched against the SAN. Mutually exclusive
	// with SAN.
	SANRegex string `yaml:"sanRegex,omitempty"`
	// Issuer is the OIDC issuer URL embedded in the cert.
	// Example: "https://token.actions.githubusercontent.com".
	Issuer string `yaml:"issuer,omitempty"`
	// IssuerRegex is a regex matched against the OIDC issuer. Mutually
	// exclusive with Issuer.
	IssuerRegex string `yaml:"issuerRegex,omitempty"`
}

// Provenance constrains the SLSA build provenance attestation, when
// present. If a rule includes a Provenance block but no provenance
// attestation accompanied the artifact, the rule does not match.
type Provenance struct {
	// Builder is the SLSA `builder.id` URI to require, or its regex
	// equivalent. Example: "https://github.com/actions/runner/.*"
	Builder      string `yaml:"builder,omitempty"`
	BuilderRegex string `yaml:"builderRegex,omitempty"`
	// SourceRepo is the SLSA `invocation.configSource.uri` to require,
	// minus protocol prefix. Example: "github.com/anthropics/skills".
	SourceRepo      string `yaml:"sourceRepo,omitempty"`
	SourceRepoRegex string `yaml:"sourceRepoRegex,omitempty"`
}

// Subject is the runtime view of a signing event presented to a policy.
// Verifiers extract this from a sigstore bundle and pass it to Match.
type Subject struct {
	// SAN is the verified SAN URI of the leaf cert.
	SAN string `json:"san,omitempty"`
	// Issuer is the verified OIDC issuer URL of the leaf cert.
	Issuer string `json:"issuer,omitempty"`
	// Builder is the SLSA builder.id, if a provenance attestation was
	// present. Empty otherwise.
	Builder string `json:"builder,omitempty"`
	// SourceRepo is the SLSA configSource.uri (with the protocol prefix
	// stripped), if a provenance attestation was present.
	SourceRepo string `json:"sourceRepo,omitempty"`
	// HasProvenance is true if a provenance attestation was bundled.
	HasProvenance bool `json:"hasProvenance,omitempty"`
}

// MatchResult records why a single rule did or did not match a subject.
type MatchResult struct {
	Rule    string   `json:"rule"`
	Matched bool     `json:"matched"`
	Reasons []string `json:"reasons,omitempty"`
}

// Match evaluates a subject against the whole policy. It returns the
// first matching rule's name, or an aggregate of every rule's
// rejection reasons if no rule matched.
func (p *Policy) Match(s Subject) (string, []MatchResult, error) {
	if len(p.Spec.Rules) == 0 {
		return "", nil, fmt.Errorf("policy has no rules")
	}
	var results []MatchResult
	for _, r := range p.Spec.Rules {
		mr, err := matchRule(r, s)
		if err != nil {
			return "", nil, err
		}
		results = append(results, mr)
		if mr.Matched {
			return r.Name, results, nil
		}
	}
	return "", results, fmt.Errorf("no policy rule matched")
}

func matchRule(r Rule, s Subject) (MatchResult, error) {
	mr := MatchResult{Rule: r.Name, Matched: true}

	if err := r.Identity.validate(); err != nil {
		return MatchResult{}, fmt.Errorf("rule %q: %w", r.Name, err)
	}

	if ok, reason, err := matchString(r.Identity.SAN, r.Identity.SANRegex, s.SAN, "SAN"); err != nil {
		return MatchResult{}, fmt.Errorf("rule %q SAN: %w", r.Name, err)
	} else if !ok {
		mr.Matched = false
		mr.Reasons = append(mr.Reasons, reason)
	}

	if ok, reason, err := matchString(r.Identity.Issuer, r.Identity.IssuerRegex, s.Issuer, "issuer"); err != nil {
		return MatchResult{}, fmt.Errorf("rule %q issuer: %w", r.Name, err)
	} else if !ok {
		mr.Matched = false
		mr.Reasons = append(mr.Reasons, reason)
	}

	if r.Provenance != nil {
		if !s.HasProvenance {
			mr.Matched = false
			mr.Reasons = append(mr.Reasons, "rule requires provenance but none was attached")
		} else {
			if ok, reason, err := matchString(r.Provenance.Builder, r.Provenance.BuilderRegex, s.Builder, "builder"); err != nil {
				return MatchResult{}, fmt.Errorf("rule %q builder: %w", r.Name, err)
			} else if !ok {
				mr.Matched = false
				mr.Reasons = append(mr.Reasons, reason)
			}
			if ok, reason, err := matchString(r.Provenance.SourceRepo, r.Provenance.SourceRepoRegex, s.SourceRepo, "sourceRepo"); err != nil {
				return MatchResult{}, fmt.Errorf("rule %q sourceRepo: %w", r.Name, err)
			} else if !ok {
				mr.Matched = false
				mr.Reasons = append(mr.Reasons, reason)
			}
		}
	}

	return mr, nil
}

// matchString returns (ok, reason, err). If neither literal nor regex
// is set, the field is unconstrained and matches.
func matchString(literal, regex, actual, field string) (bool, string, error) {
	if literal == "" && regex == "" {
		return true, "", nil
	}
	if literal != "" {
		if literal == actual {
			return true, "", nil
		}
		return false, fmt.Sprintf("%s %q != required %q", field, actual, literal), nil
	}
	re, err := regexp.Compile("^(?:" + regex + ")$")
	if err != nil {
		return false, "", fmt.Errorf("compile %s regex %q: %w", field, regex, err)
	}
	if re.MatchString(actual) {
		return true, "", nil
	}
	return false, fmt.Sprintf("%s %q does not match regex %q", field, actual, regex), nil
}

func (i Identity) validate() error {
	if i.SAN != "" && i.SANRegex != "" {
		return fmt.Errorf("identity sets both san and sanRegex; pick one")
	}
	if i.Issuer != "" && i.IssuerRegex != "" {
		return fmt.Errorf("identity sets both issuer and issuerRegex; pick one")
	}
	if i.SAN == "" && i.SANRegex == "" {
		return fmt.Errorf("identity must constrain SAN: set one of san or sanRegex")
	}
	if i.Issuer == "" && i.IssuerRegex == "" {
		return fmt.Errorf("identity must constrain issuer: set one of issuer or issuerRegex")
	}
	return nil
}

func (p *Provenance) validate() error {
	if p.Builder != "" && p.BuilderRegex != "" {
		return fmt.Errorf("provenance sets both builder and builderRegex; pick one")
	}
	if p.SourceRepo != "" && p.SourceRepoRegex != "" {
		return fmt.Errorf("provenance sets both sourceRepo and sourceRepoRegex; pick one")
	}
	if p.Builder == "" && p.BuilderRegex == "" && p.SourceRepo == "" && p.SourceRepoRegex == "" {
		return fmt.Errorf("provenance block has no constraints; set at least one of builder, builderRegex, sourceRepo, sourceRepoRegex")
	}
	return nil
}

// Load reads a policy from disk.
func Load(path string) (*Policy, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}

// Parse reads a policy from r.
func Parse(r io.Reader) (*Policy, error) {
	var p Policy
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("parse policy: %w", err)
	}
	if p.APIVersion != APIVersion {
		return nil, fmt.Errorf("unsupported policy apiVersion %q (want %q)", p.APIVersion, APIVersion)
	}
	if p.Kind != Kind {
		return nil, fmt.Errorf("unsupported policy kind %q (want %q)", p.Kind, Kind)
	}
	if len(p.Spec.Rules) == 0 {
		return nil, fmt.Errorf("policy has no rules")
	}
	for i, r := range p.Spec.Rules {
		if r.Name == "" {
			return nil, fmt.Errorf("rule #%d has no name", i)
		}
		if err := r.Identity.validate(); err != nil {
			return nil, fmt.Errorf("rule %q: %w", r.Name, err)
		}
		if r.Provenance != nil {
			if err := r.Provenance.validate(); err != nil {
				return nil, fmt.Errorf("rule %q: %w", r.Name, err)
			}
		}
	}
	return &p, nil
}

// Default returns a starter policy users can edit. It accepts any
// keyless GitHub Actions signing — adequate as a placeholder, deeply
// inadequate as a real policy. Users who copy it without editing get
// what they deserve.
func Default() *Policy {
	return &Policy{
		APIVersion: APIVersion,
		Kind:       Kind,
		Metadata:   Metadata{Name: "default"},
		Spec: Spec{
			Rules: []Rule{
				{
					Name: "any-github-actions",
					Identity: Identity{
						SANRegex: "https://github\\.com/.*",
						Issuer:   "https://token.actions.githubusercontent.com",
					},
				},
			},
		},
	}
}

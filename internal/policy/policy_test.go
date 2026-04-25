package policy

import (
	"strings"
	"testing"
)

const validPolicy = `
apiVersion: skillsig.dev/v1alpha1
kind: Policy
metadata:
  name: test
spec:
  rules:
    - name: anthropic
      identity:
        sanRegex: "https://github\\.com/anthropics/skills/.*"
        issuer: "https://token.actions.githubusercontent.com"
    - name: tob-with-prov
      identity:
        san: "https://github.com/trailofbits/skills/.github/workflows/release.yml@refs/tags/v1.0.0"
        issuer: "https://token.actions.githubusercontent.com"
      provenance:
        builder: "https://github.com/actions/runner-x"
        sourceRepo: "github.com/trailofbits/skills"
`

func TestParse_Valid(t *testing.T) {
	p, err := Parse(strings.NewReader(validPolicy))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Spec.Rules) != 2 {
		t.Fatalf("want 2 rules, got %d", len(p.Spec.Rules))
	}
}

func TestParse_RejectsUnknownFields(t *testing.T) {
	in := `
apiVersion: skillsig.dev/v1alpha1
kind: Policy
spec:
  rules:
    - name: r
      bogus: yes
      identity:
        san: x
`
	if _, err := Parse(strings.NewReader(in)); err == nil {
		t.Fatal("expected parse error for unknown field")
	}
}

func TestParse_RejectsBothLiteralAndRegex(t *testing.T) {
	in := `
apiVersion: skillsig.dev/v1alpha1
kind: Policy
spec:
  rules:
    - name: r
      identity:
        san: literal
        sanRegex: "regex"
`
	if _, err := Parse(strings.NewReader(in)); err == nil {
		t.Fatal("expected error when both san and sanRegex are set")
	}
}

func TestMatch_LiteralIdentityWithProvenanceMatches(t *testing.T) {
	p, _ := Parse(strings.NewReader(validPolicy))
	subj := Subject{
		SAN:           "https://github.com/trailofbits/skills/.github/workflows/release.yml@refs/tags/v1.0.0",
		Issuer:        "https://token.actions.githubusercontent.com",
		HasProvenance: true,
		Builder:       "https://github.com/actions/runner-x",
		SourceRepo:    "github.com/trailofbits/skills",
	}
	matched, _, err := p.Match(subj)
	if err != nil {
		t.Fatalf("expected match, got %v", err)
	}
	if matched != "tob-with-prov" {
		t.Fatalf("expected tob-with-prov, got %q", matched)
	}
}

func TestMatch_RegexIdentityMatchesAnthropic(t *testing.T) {
	p, _ := Parse(strings.NewReader(validPolicy))
	subj := Subject{
		SAN:    "https://github.com/anthropics/skills/.github/workflows/release.yml@refs/tags/v9.9.9",
		Issuer: "https://token.actions.githubusercontent.com",
	}
	matched, _, err := p.Match(subj)
	if err != nil {
		t.Fatalf("expected match, got %v", err)
	}
	if matched != "anthropic" {
		t.Fatalf("expected anthropic, got %q", matched)
	}
}

func TestMatch_NoRuleMatchesIssuer(t *testing.T) {
	p, _ := Parse(strings.NewReader(validPolicy))
	subj := Subject{
		SAN:    "https://github.com/anthropics/skills/foo",
		Issuer: "https://example.com/oidc",
	}
	if _, _, err := p.Match(subj); err == nil {
		t.Fatal("expected no match for foreign issuer")
	}
}

func TestMatch_ProvenanceRuleRejectsMissingProvenance(t *testing.T) {
	p, _ := Parse(strings.NewReader(validPolicy))
	// SAN matches the TOB literal rule but no provenance is attached;
	// the anthropic regex rule does not fit a trailofbits SAN. So
	// no rule should match.
	subj := Subject{
		SAN:    "https://github.com/trailofbits/skills/.github/workflows/release.yml@refs/tags/v1.0.0",
		Issuer: "https://token.actions.githubusercontent.com",
	}
	if _, _, err := p.Match(subj); err == nil {
		t.Fatal("expected no rule to match a TOB SAN with no provenance")
	}
}

func TestMatch_RegexIsAnchored(t *testing.T) {
	p, _ := Parse(strings.NewReader(validPolicy))
	// SAN regex is "https://github\\.com/anthropics/skills/.*"
	// — must anchor on both ends. A SAN that is a prefix-substring
	// like "evil.com?u=https://github.com/anthropics/skills/x" must NOT match.
	subj := Subject{
		SAN:    "https://evil.com/?u=https://github.com/anthropics/skills/x",
		Issuer: "https://token.actions.githubusercontent.com",
	}
	if _, _, err := p.Match(subj); err == nil {
		t.Fatal("regex must be anchored; non-anchored match leaked through")
	}
}

// Package verify drives end-to-end skill verification: discover the
// signature bundle, verify it against a sigstore trust root, extract
// the signing subject, and match against a skillsig policy.
//
// This package is intentionally independent of the cobra CLI so callers
// (a Claude Code hook binary, a CI policy gate, an admission controller)
// can embed it directly.
package verify

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	sgverify "github.com/sigstore/sigstore-go/pkg/verify"

	"github.com/rakshitgondwal/skillsig/internal/lock"
	"github.com/rakshitgondwal/skillsig/internal/policy"
	"github.com/rakshitgondwal/skillsig/internal/skill"
)

// Request is the input to a verification call.
type Request struct {
	// SkillDir is a path to a skill directory (containing SKILL.md).
	SkillDir string
	// BundlePath is the sigstore bundle. If empty, Discover finds one.
	BundlePath string
	// Policy is the verification policy. Required.
	Policy *policy.Policy
	// Lockfile, if non-nil, is consulted when Ref is set.
	Lockfile *lock.Lockfile
	// Ref is the lockfile key to look up. Empty means lockfile is not consulted.
	Ref string
	// TrustedRootPath, when set, loads a sigstore trusted_root.json from
	// disk instead of fetching one from the sigstore TUF repository. Use
	// this in air-gapped CI or to pin to a known root for reproducibility.
	TrustedRootPath string
	// SkipSignature, when true, skips the cryptographic signature
	// verification but still parses the bundle to extract identity for
	// policy review. Intended for offline policy authoring, not for
	// trust decisions. Always emits a Warning in the result.
	SkipSignature bool
}

// Result is what the verifier produces. A Result is "trusted" only when
// every Step in it passed.
type Result struct {
	Digest        skill.Digest
	BundleDigest  skill.Digest
	Subject       policy.Subject
	MatchedRule   string
	PolicyResults []policy.MatchResult
	Steps         []Step
	Warnings      []string
}

// Step is a single verification check, named so it can be rendered as a
// checklist in the CLI output. Verifiers stop on the first failed Step.
type Step struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// Trusted returns true iff every step succeeded.
func (r *Result) Trusted() bool {
	for _, s := range r.Steps {
		if !s.OK {
			return false
		}
	}
	return true
}

// Verify runs the full pipeline.
func Verify(ctx context.Context, req Request) (*Result, error) {
	if req.Policy == nil {
		return nil, errors.New("policy is required")
	}
	res := &Result{}

	// Step 1: digest the skill directory.
	d, err := skill.DigestDir(req.SkillDir)
	if err != nil {
		return nil, fmt.Errorf("digest skill: %w", err)
	}
	res.Digest = d
	res.Steps = append(res.Steps, Step{Name: "digest", OK: true, Detail: string(d)})

	// Step 2: lockfile pin (optional).
	if req.Lockfile != nil && req.Ref != "" {
		entry := req.Lockfile.Find(req.Ref)
		if entry == nil {
			res.Steps = append(res.Steps, Step{
				Name: "lockfile", OK: !req.Policy.Spec.RequireLockfile,
				Detail: fmt.Sprintf("no lockfile entry for %q", req.Ref),
			})
			if req.Policy.Spec.RequireLockfile {
				return res, nil
			}
		} else if entry.Digest != d {
			res.Steps = append(res.Steps, Step{
				Name: "lockfile", OK: false,
				Detail: fmt.Sprintf("digest %s != pinned %s", d, entry.Digest),
			})
			return res, nil
		} else {
			res.Steps = append(res.Steps, Step{
				Name: "lockfile", OK: true,
				Detail: "pinned digest matches",
			})
		}
	} else if req.Policy.Spec.RequireLockfile {
		res.Steps = append(res.Steps, Step{
			Name: "lockfile", OK: false,
			Detail: "policy requires lockfile but none/no ref given",
		})
		return res, nil
	}

	// Step 3: discover bundle.
	bundlePath := req.BundlePath
	if bundlePath == "" {
		bundlePath, err = Discover(req.SkillDir)
		if err != nil {
			res.Steps = append(res.Steps, Step{Name: "bundle", OK: false, Detail: err.Error()})
			return res, nil
		}
	}
	bd, err := skill.HashFile(bundlePath)
	if err != nil {
		return nil, fmt.Errorf("hash bundle: %w", err)
	}
	res.BundleDigest = bd
	res.Steps = append(res.Steps, Step{Name: "bundle", OK: true, Detail: bundlePath})

	// Optional: lockfile bundle pin.
	if req.Lockfile != nil && req.Ref != "" {
		if e := req.Lockfile.Find(req.Ref); e != nil && e.BundleDigest != "" {
			if e.BundleDigest != bd {
				res.Steps = append(res.Steps, Step{
					Name: "bundle-pin", OK: false,
					Detail: fmt.Sprintf("bundle digest %s != pinned %s", bd, e.BundleDigest),
				})
				return res, nil
			}
			res.Steps = append(res.Steps, Step{Name: "bundle-pin", OK: true, Detail: "pinned bundle digest matches"})
		}
	}

	// Step 4: parse the bundle.
	b, err := bundle.LoadJSONFromPath(bundlePath)
	if err != nil {
		res.Steps = append(res.Steps, Step{Name: "bundle-parse", OK: false, Detail: err.Error()})
		return res, nil
	}
	res.Steps = append(res.Steps, Step{Name: "bundle-parse", OK: true})

	// Step 5: signature verification (or skip).
	if req.SkipSignature {
		res.Warnings = append(res.Warnings, "signature verification skipped (--skip-signature); not a trust decision")
		res.Steps = append(res.Steps, Step{Name: "signature", OK: true, Detail: "skipped"})
	} else {
		if err := verifySignature(ctx, b, d, req.TrustedRootPath); err != nil {
			res.Steps = append(res.Steps, Step{Name: "signature", OK: false, Detail: err.Error()})
			return res, nil
		}
		res.Steps = append(res.Steps, Step{Name: "signature", OK: true})
	}

	// Step 6: extract subject.
	subj, err := extractSubject(b)
	if err != nil {
		res.Steps = append(res.Steps, Step{Name: "subject", OK: false, Detail: err.Error()})
		return res, nil
	}
	res.Subject = subj
	res.Steps = append(res.Steps, Step{
		Name: "subject", OK: true,
		Detail: fmt.Sprintf("san=%s issuer=%s", subj.SAN, subj.Issuer),
	})

	// Step 7: policy match.
	matched, mrs, err := req.Policy.Match(subj)
	res.PolicyResults = mrs
	if err != nil {
		res.Steps = append(res.Steps, Step{Name: "policy", OK: false, Detail: err.Error()})
		return res, nil
	}
	res.MatchedRule = matched
	res.Steps = append(res.Steps, Step{Name: "policy", OK: true, Detail: "matched rule " + matched})

	return res, nil
}

// Discover finds a sigstore bundle adjacent to skillDir. The conventions,
// in order, are:
//
//  1. <skillDir>.sigstore.json   — bundle next to the skill directory
//  2. <skillDir>/skillsig.sigstore.json — bundle inside the skill
//
// (1) is preferred because it leaves the skill's content-hash unchanged.
// (2) is supported because some marketplaces only mirror directories
// and won't carry adjacent files.
func Discover(skillDir string) (string, error) {
	clean := filepath.Clean(skillDir)
	candidates := []string{
		clean + ".sigstore.json",
		filepath.Join(clean, "skillsig.sigstore.json"),
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("no sigstore bundle found near %s (looked for %s)", skillDir, strings.Join(candidates, ", "))
}

func verifySignature(ctx context.Context, b *bundle.Bundle, d skill.Digest, trustedRootPath string) error {
	_ = ctx
	tm, err := loadTrustedMaterial(trustedRootPath)
	if err != nil {
		return fmt.Errorf("trusted root: %w", err)
	}

	v, err := sgverify.NewVerifier(tm,
		sgverify.WithSignedCertificateTimestamps(1),
		sgverify.WithTransparencyLog(1),
		sgverify.WithObserverTimestamps(1),
	)
	if err != nil {
		return fmt.Errorf("build verifier: %w", err)
	}

	// What cosign actually signed in the Tier-2 (directory snapshot)
	// flow is the *bytes of the digest string* — i.e. the literal
	// "sha256:<hex>" that the publisher fed to `cosign sign-blob`. The
	// bundle therefore stores `messageDigest = sha256("sha256:<hex>")`,
	// not the inner directory hash.
	//
	// sigstore-go's verifier compares the artifact digest we pass against
	// `messageDigest`, so we must hash the digest string the same way the
	// publisher did.
	hashed := sha256.Sum256([]byte(string(d)))

	pol := sgverify.NewPolicy(
		sgverify.WithArtifactDigest("sha256", hashed[:]),
		sgverify.WithoutIdentitiesUnsafe(),
	)
	if _, err := v.Verify(b, pol); err != nil {
		return err
	}
	return nil
}

func loadTrustedMaterial(trustedRootPath string) (root.TrustedMaterial, error) {
	if trustedRootPath != "" {
		return root.NewTrustedRootFromPath(trustedRootPath)
	}
	// Fetch the public sigstore trusted root via TUF.
	return root.FetchTrustedRoot()
}

// extractSubject pulls the SAN and OIDC issuer out of a Fulcio leaf
// certificate. Fulcio encodes the SAN in different fields depending on
// the OIDC identity:
//
//   - Workflow / GitHub Actions identities: URI form
//     (e.g. https://github.com/owner/repo/.github/workflows/release.yml@refs/tags/v0.1.0)
//     → x509 cert.URIs.
//   - Email-based identities (Google, Microsoft personal): email form
//     → x509 cert.EmailAddresses.
//
// We read both and prefer URI when present, falling back to the first
// email. Provenance attestations (SLSA) are not yet consulted by the
// MVP — see internal/verify/slsa.go.
func extractSubject(b *bundle.Bundle) (policy.Subject, error) {
	var s policy.Subject
	cert, err := leafCertificate(b)
	if err != nil {
		return s, err
	}
	switch {
	case len(cert.URIs) > 0:
		s.SAN = cert.URIs[0].String()
	case len(cert.EmailAddresses) > 0:
		s.SAN = cert.EmailAddresses[0]
	}
	s.Issuer = extractOIDCIssuer(cert)
	return s, nil
}

func leafCertificate(b *bundle.Bundle) (*x509.Certificate, error) {
	vc, err := b.VerificationContent()
	if err != nil {
		return nil, fmt.Errorf("bundle verification content: %w", err)
	}
	cert := vc.Certificate()
	if cert == nil {
		return nil, fmt.Errorf("bundle does not embed a Fulcio leaf certificate (key-based signing not supported by skillsig policy)")
	}
	return cert, nil
}

// Fulcio embeds the OIDC issuer URL in a custom X.509 extension.
// Two OIDs were used historically:
//   - 1.3.6.1.4.1.57264.1.1  (legacy: raw UTF-8 string)
//   - 1.3.6.1.4.1.57264.1.8  (current: DER-encoded UTF8String)
//
// We try both. If neither is present we return "" rather than erroring;
// the policy matcher will refuse to match a rule that constrains issuer.
func extractOIDCIssuer(cert *x509.Certificate) string {
	legacyOID := asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 1}
	v2OID := asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 8}
	for _, ext := range cert.Extensions {
		if ext.Id.Equal(v2OID) {
			var s string
			if _, err := asn1.Unmarshal(ext.Value, &s); err == nil {
				return s
			}
			return string(ext.Value)
		}
	}
	for _, ext := range cert.Extensions {
		if ext.Id.Equal(legacyOID) {
			return string(ext.Value)
		}
	}
	return ""
}

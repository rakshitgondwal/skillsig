// skillsig — verification policy for Claude Code skills.
//
// skillsig is not a packager. It is a verification primitive: given a skill
// (a local directory, a GitHub ref, or an OCI artifact), skillsig answers
// the questions an enterprise Claude Code admin actually has —
//
//   - Did the human I trust actually publish these bytes?
//   - Does the signing identity match my allowlist?
//   - Does the artifact digest match my lockfile?
//   - Does the provenance builder match my policy?
//
// It is registry-agnostic and packaging-agnostic by design: skillctl,
// skillimage, and any future OCI-skill packagers are complementary.
package main

import (
	"fmt"
	"os"

	"github.com/rakshitgondwal/skillsig/internal/cli"
)

func main() {
	if err := cli.NewRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "skillsig:", err)
		os.Exit(1)
	}
}

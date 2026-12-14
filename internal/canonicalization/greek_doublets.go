package canonicalization

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

//go:embed greek_doublets.json
var greekDoubletsData []byte

// greekDoubletsArtifactVersion is the reviewed artifact schema the Modern
// Greek profile embeds. A file with any other version is a programming error.
const greekDoubletsArtifactVersion = "greek-doublets/1"

// greekDoubletsVersion is the Greek normalization version that introduced the
// doublet table. An analysis stamped with an earlier version keeps the
// canonical lemma it actually recorded; only a new analysis applies the table
// (ADR 0188 §3, §8).
const greekDoubletsVersion = 13

type greekDoubletsPolicy struct {
	Version  string            `json:"version"`
	Doublets map[string]string `json:"doublets"`
}

var greekDoubletsPolicyData = func() greekDoubletsPolicy {
	var policy greekDoubletsPolicy
	if err := json.Unmarshal(greekDoubletsData, &policy); err != nil {
		panic(fmt.Errorf("canonicalization: load Greek doublet policy: %w", err))
	}
	if policy.Version != greekDoubletsArtifactVersion {
		panic(fmt.Errorf("canonicalization: Greek doublet policy version %q is not %q",
			policy.Version, greekDoubletsArtifactVersion))
	}
	if len(policy.Doublets) == 0 {
		panic("canonicalization: Greek doublet policy has no doublets")
	}
	for variant, main := range policy.Doublets {
		if !isFoldedGreekWord(variant) || !isFoldedGreekWord(main) || variant == main {
			panic(fmt.Errorf("canonicalization: malformed Greek doublet %q -> %q", variant, main))
		}
	}
	return policy
}()

// isFoldedGreekWord reports whether value is one case-folded, NFC-composed
// alphabetic word, the key form the profile consults after its own folding.
// The Python loader applies the same check to the same artifact.
func isFoldedGreekWord(value string) bool {
	if value == "" || unicodeCasefold.String(norm.NFC.String(value)) != value {
		return false
	}
	for _, character := range value {
		if !unicode.IsLetter(character) {
			return false
		}
	}
	return true
}

// modernGreekVersionAtLeast reports whether a numeric Modern Greek profile
// version introduced a table. A version this package cannot parse is treated as
// the active rules, so only the registered historical versions change
// behaviour.
func modernGreekVersionAtLeast(version string, minimum int) bool {
	parsed, err := strconv.Atoi(version)
	if err != nil {
		return true
	}
	return parsed >= minimum
}

package canonicalization

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// The normalization policy is shared with the dictionary index derivation.
// Keep the source next to this package so it can be embedded in the server.
//
//go:embed german_post1996.json
var germanPost1996Data []byte

type germanPost1996Policy struct {
	Equivalences   map[string]string       `json:"equivalences"`
	V6Equivalences map[string]string       `json:"v6_equivalences"`
	EdgeCleanup    germanEdgeCleanupPolicy `json:"edge_cleanup"`
}

type germanEdgeCleanupPolicy struct {
	StripUnicodeCategories []string `json:"strip_unicode_categories"`
	PreserveCharacters     []string `json:"preserve_characters"`
}

var germanPost1996PolicyData = func() germanPost1996Policy {
	var policy germanPost1996Policy
	if err := json.Unmarshal(germanPost1996Data, &policy); err != nil {
		panic(fmt.Errorf("canonicalization: load German post-1996 policy: %w", err))
	}
	return policy
}()

const (
	// GermanProfileName and GermanProfileVersion identify the normalization
	// profile registered for the de language. GermanProfileVersion equals the
	// producer's GERMAN_NORMALIZATION_VERSION, the version stamped on every
	// German analysis, so Lookup by a stamped version always resolves. Every
	// change that raises the producer's German version raises this constant to
	// match and keeps the previous version registered in the default registry
	// (germanHistoricalVersions); TestGermanProfileVersionMatchesProducer
	// fails otherwise.
	//
	// Version 2 lowercases lemmas and applies the equivalence table. Version 3
	// selects the first usable analyzer lemma alternative. Versions 4 and 5
	// strip edge decoration after selection. Version 6 adds the complete
	// pre-1996 mapping table (ADR 0065). Versions 7-17 changed only the
	// producer's analysis, not the canonical-lemma rules, and apply the
	// version 6 rules.
	GermanProfileName    = "german-standard-post-1996"
	GermanProfileVersion = "17"

	// germanLanguage is the base language tag the profile serves.
	germanLanguage = "de"

	// germanPrimaryAnalyzerLemmaVersion, germanEdgeCleanupVersion and
	// germanV6EquivalencesVersion are the German normalization versions that
	// introduced each rule. Later producer versions inherit the closest earlier
	// rule set.
	germanPrimaryAnalyzerLemmaVersion = 3
	germanEdgeCleanupVersion          = 4
	germanV6EquivalencesVersion       = 6
)

// germanHistoricalVersions are the earlier German profile versions that stay
// registered so an analysis stamped with one can still be reproduced. Version 1
// is not registered because the producer introduced the German profile at
// version 2. Versions 7-16 changed only the producer's analysis and normalise
// identically to version 6 in Go; they stay registered so Lookup resolves every
// German version the producer has stamped.
var germanHistoricalVersions = []string{"2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16"}

// GermanPost1996Profile is the conservative German standard-orthography
// profile. Version 6 adds explicit pre-1996 spelling equivalences; older
// versions remain registered for reproducible historical normalization.
type GermanPost1996Profile struct{ version string }

func GermanPost1996() GermanPost1996Profile { return GermanPost1996Profile{} }
func (GermanPost1996Profile) Name() string  { return GermanProfileName }
func (p GermanPost1996Profile) Version() string {
	if p.version == "" {
		return GermanProfileVersion
	}
	return p.version
}
func (GermanPost1996Profile) Language() string { return germanLanguage }
func (p GermanPost1996Profile) Canonical(s string) string {
	version := p.Version()
	if germanVersionAtLeast(version, germanPrimaryAnalyzerLemmaVersion) {
		s = PrimaryAnalyzerLemma(s)
	}
	if germanVersionAtLeast(version, germanEdgeCleanupVersion) {
		s = cleanLemmaEdges(s)
	}
	s = Lemma(s)
	if modern, ok := germanPost1996PolicyData.Equivalences[s]; ok {
		return modern
	}
	if germanVersionAtLeast(version, germanV6EquivalencesVersion) {
		if modern, ok := germanPost1996PolicyData.V6Equivalences[s]; ok {
			return modern
		}
	}
	return s
}

// germanVersionAtLeast reports whether a numeric German profile version
// introduced a rule. A version this package cannot parse is treated as the
// active rules, so only the registered historical versions change behaviour.
func germanVersionAtLeast(version string, minimum int) bool {
	parsed, err := strconv.Atoi(version)
	if err != nil {
		return true
	}
	return parsed >= minimum
}

// PrimaryAnalyzerLemma is the first non-empty alternative of an analyzer lemma
// that lists several, separated by "|".
func PrimaryAnalyzerLemma(value string) string {
	for alternative := range strings.SplitSeq(value, "|") {
		if alternative = strings.TrimSpace(alternative); alternative != "" {
			return alternative
		}
	}
	return ""
}

func cleanLemmaEdges(value string) string {
	runes := []rune(value)
	start, end := 0, len(runes)
	for start < end && isEdgeDecoration(runes[start]) {
		start++
	}
	for end > start && isEdgeDecoration(runes[end-1]) {
		end--
	}
	if start == end {
		return value
	}
	return string(runes[start:end])
}

// isEdgeDecoration reports whether r is decoration stripped from a lemma's
// leading or trailing edge. Preserved characters are never decoration.
func isEdgeDecoration(r rune) bool {
	if slices.Contains(germanPost1996PolicyData.EdgeCleanup.PreserveCharacters, string(r)) {
		return false
	}
	return stripsUnicodeCategory(r)
}

// stripsUnicodeCategory reports whether r belongs to any Unicode category the
// policy strips from lemma edges.
func stripsUnicodeCategory(r rune) bool {
	for _, category := range germanPost1996PolicyData.EdgeCleanup.StripUnicodeCategories {
		if inUnicodeCategory(r, category) {
			return true
		}
	}
	return false
}

// inUnicodeCategory reports whether r belongs to one named category the policy
// supports.
func inUnicodeCategory(r rune, category string) bool {
	switch category {
	case "P":
		return unicode.IsPunct(r)
	case "S":
		return unicode.Is(unicode.S, r)
	}
	return false
}

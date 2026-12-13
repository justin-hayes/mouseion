package canonicalization

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestItalianProfileKeepsAccentsSignificant(t *testing.T) {
	profile := Italian()
	for _, pair := range [][2]string{
		{"là", "la"}, {"lì", "li"}, {"dà", "da"}, {"sé", "se"}, {"né", "ne"}, {"è", "e"}, {"tè", "te"},
	} {
		assert.NotEqual(t, profile.Canonical(pair[0]), profile.Canonical(pair[1]), "%s and %s stay distinct", pair[0], pair[1])
	}
	assert.Equal(t, profile.Canonical("po\u2019"), profile.Canonical("po'"), "both apostrophes share one identity")
	assert.Equal(t, profile.Canonical("po'"), profile.Canonical(profile.Canonical("po'")), "canonical result is idempotent")
}

func TestItalianProfileCleansLemmaEdges(t *testing.T) {
	profile := Italian()
	assert.Equal(t, "s", profile.Canonical("S."), "trailing period is decoration")
	assert.Equal(t, "1", profile.Canonical("1°"), "degree sign is decoration")
	assert.Equal(t, "dott", profile.Canonical("Dott."), "abbreviation period is decoration")
	assert.Equal(t, "poco", profile.Canonical("po'."), "edge cleaning then the apostrophe-apocope table")
	assert.Equal(t, "d'accordo", profile.Canonical("d'accordo"), "internal apostrophe is lexical")
	assert.Equal(t, "...", profile.Canonical("..."), "a standalone punctuation token keeps its identity")
}

func TestItalianProfileIdentity(t *testing.T) {
	profile, err := For("it")
	require.NoError(t, err)
	assert.Equal(t, ItalianProfileName, profile.Name())
	assert.Equal(t, ItalianProfileVersion, profile.Version())
	assert.Equal(t, italianLanguage, profile.Language())

	// An Italian locale resolves to the Italian profile through its base
	// language, and the versioned lookup is addressable for reproducible
	// normalization.
	locale, err := For("it-IT")
	require.NoError(t, err)
	assert.Equal(t, ItalianProfileName, locale.Name())
	versioned, err := Lookup("it", ItalianProfileVersion)
	require.NoError(t, err)
	assert.Equal(t, ItalianProfileName, versioned.Name())

	// Version 1 stays addressable so an earlier analysis can be reproduced.
	historical, err := Lookup("it", "1")
	require.NoError(t, err)
	assert.Equal(t, ItalianProfileName, historical.Name())
	assert.Equal(t, "1", historical.Version())
}

// TestItalianUnparsedVersionUsesTheActiveRules keeps a custom or legacy-shaped
// version registered elsewhere from silently dropping the closed tables.
func TestItalianUnparsedVersionUsesTheActiveRules(t *testing.T) {
	t.Parallel()
	profile := ItalianProfile{version: "custom"}
	assert.Equal(t, ItalianProfileVersion, Italian().Version())
	assert.Equal(t, "poco", profile.Canonical("po'"))
	assert.Equal(t, "perché", profile.Canonical("perchè"))
}

func TestItalianLegacyStampedVersionResolves(t *testing.T) {
	// Italian Books analysed before the dedicated profile carry the shared
	// profile's name and the producer's 1.5.0 stamp; a Lookup by that stamp must
	// resolve to the normalization those analyses actually used.
	legacy, err := Lookup("it", "1.5.0")
	require.NoError(t, err)
	assert.Equal(t, UnicodeCasefoldProfile, legacy.Name())
	assert.Equal(t, "1.5.0", legacy.Version())
	assert.Equal(t, italianLanguage, legacy.Language())
	assert.Equal(t, "s.", legacy.Canonical("S."), "the legacy identity did not clean lemma edges")
	assert.Equal(t, Italian().Canonical("là"), legacy.Canonical("là"), "accents stay significant")
}

func TestItalianProfileCorrectsAccentMisspellings(t *testing.T) {
	t.Parallel()
	profile := Italian()
	for misspelled, corrected := range map[string]string{
		"perchè":   "perché",
		"poichè":   "poiché",
		"finchè":   "finché",
		"affinchè": "affinché",
		"benchè":   "benché",
		"giacchè":  "giacché",
		"dacchè":   "dacché",
		"nonchè":   "nonché",
		"allorchè": "allorché",
		"sicchè":   "sicché",
		"caffé":    "caffè",
		"E'":       "è",
		"e'":       "è",
	} {
		t.Run(misspelled, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, corrected, profile.Canonical(misspelled), "%s is corrected", misspelled)
		})
	}
}

// TestItalianHistoricalVersionsReproduceTheirCanonicalOutput pins the version
// each closed table arrived in: an analysis stamped with an earlier version
// keeps the canonical lemma it actually recorded, so the tables never change
// an old identity before the learner accepts an Analysis update (ADR 0186 §8).
func TestItalianHistoricalVersionsReproduceTheirCanonicalOutput(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		version string
		raw     string
		want    string
	}{
		{"accent table absent before 11", "10", "perchè", "perchè"},
		{"accent table present from 11", "11", "perchè", "perché"},
		{"apocope table absent before 13", "12", "po'", "po'"},
		{"apocope table present from 13", "13", "po'", "poco"},
		{"both tables in the active version", ItalianProfileVersion, "po'", "poco"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			profile, err := Lookup("it", test.version)
			require.NoError(t, err)
			assert.Equal(t, test.want, profile.Canonical(test.raw))
		})
	}
}

func TestItalianProfileAccentCorrectionsAreItalianOnly(t *testing.T) {
	// The accent table is italian's closed list; another language's profile
	// never folds a word onto an Italian entry.
	assert.Equal(t, "perchè", French().Canonical("perchè"))
}

func TestItalianProfileNormalizePreservesRawLemma(t *testing.T) {
	normalized, err := Normalize("it", "S.")
	require.NoError(t, err)
	assert.Equal(t, "s", normalized.CanonicalLemma)
	assert.Equal(t, "S.", normalized.RawLemma, "the raw lemma is untouched")
	assert.Equal(t, ItalianProfileName, normalized.ProfileName)
	assert.Equal(t, ItalianProfileVersion, normalized.ProfileVersion)
}

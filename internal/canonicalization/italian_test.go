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
		assert.Equal(t, corrected, profile.Canonical(misspelled), "%s is corrected", misspelled)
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

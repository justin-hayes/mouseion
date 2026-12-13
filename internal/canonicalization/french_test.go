package canonicalization

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFrenchProfileKeepsAccentsSignificant(t *testing.T) {
	profile := French()
	assert.NotEqual(t, profile.Canonical("où"), profile.Canonical("ou"), "où and ou stay distinct")
	assert.NotEqual(t, profile.Canonical("sûr"), profile.Canonical("sur"), "sûr and sur stay distinct")
	assert.Equal(t, profile.Canonical("aujourd\u2019hui"), profile.Canonical("aujourd'hui"), "both apostrophes share one identity")
	assert.Equal(t, profile.Canonical("où"), profile.Canonical(profile.Canonical("où")), "canonical result is idempotent")
}

func TestFrenchProfileIdentity(t *testing.T) {
	profile, err := For("fr")
	require.NoError(t, err)
	assert.Equal(t, FrenchProfileName, profile.Name())
	assert.Equal(t, FrenchProfileVersion, profile.Version())
	assert.Equal(t, frenchLanguage, profile.Language())

	// A French locale resolves to the French profile through its base language,
	// and the versioned lookup is addressable for reproducible normalization.
	locale, err := For("fr-FR")
	require.NoError(t, err)
	assert.Equal(t, FrenchProfileName, locale.Name())
	versioned, err := Lookup("fr", FrenchProfileVersion)
	require.NoError(t, err)
	assert.Equal(t, FrenchProfileName, versioned.Name())

	// Every earlier version stays addressable so an earlier analysis can be
	// reproduced.
	for _, version := range frenchHistoricalVersions {
		historical, err := Lookup("fr", version)
		require.NoError(t, err)
		assert.Equal(t, FrenchProfileName, historical.Name())
		assert.Equal(t, version, historical.Version())
	}
}

// TestFrenchProfileFoldsTheReviewedSpellingVariants holds the ADR 0187 §5
// closed table: 1990 rectified spellings and œ/oe variants fold to the
// dictionary's main headword in the canonical lemma.
func TestFrenchProfileFoldsTheReviewedSpellingVariants(t *testing.T) {
	profile := French()
	for old, modern := range map[string]string{
		"évènement": "événement",
		"ognon":     "oignon",
		"coeur":     "cœur",
		"nénuphar":  "nénufar",
		"maitre":    "maître",
		"aout":      "août",
		"boite":     "boîte",
		"oeuvre":    "œuvre",
	} {
		assert.Equal(t, modern, profile.Canonical(old), "%s folds to %s", old, modern)
		assert.Equal(t, modern, profile.Canonical(profile.Canonical(old)), "%s stays folded", old)
	}
}

// TestFrenchProfileNeverInventsSpellings holds that the table folds only
// reviewed dictionary variants: there is no generic oe -> œ fold and accents
// stay significant.
func TestFrenchProfileNeverInventsSpellings(t *testing.T) {
	profile := French()
	for _, unchanged := range []string{"coexister", "moelle", "soir", "100", "événement", "oignon", "cœur", "nénufar"} {
		assert.Equal(t, unchanged, profile.Canonical(unchanged), "%s is unchanged", unchanged)
	}
	// Accent-distinct pairs stay distinct; the table must not merge them.
	assert.NotEqual(t, profile.Canonical("où"), profile.Canonical("ou"))
	assert.NotEqual(t, profile.Canonical("sûr"), profile.Canonical("sur"))
}

// TestFrenchProfileSpellingVariantsStartAtVersion11 holds the version gate:
// an analysis stamped with version 10 reproduces the canonical lemma it
// recorded, while version 11 and the active profile apply the table.
func TestFrenchProfileSpellingVariantsStartAtVersion11(t *testing.T) {
	preTable, err := Lookup("fr", "10")
	require.NoError(t, err)
	assert.Equal(t, "évènement", preTable.Canonical("évènement"))
	assert.Equal(t, "coeur", preTable.Canonical("coeur"))

	table, err := Lookup("fr", "11")
	require.NoError(t, err)
	assert.Equal(t, "événement", table.Canonical("évènement"))
	assert.Equal(t, "cœur", table.Canonical("coeur"))
}

func TestFrenchProfileNormalizePreservesRawLemma(t *testing.T) {
	normalized, err := Normalize("fr", "aujourd\u2019hui")
	require.NoError(t, err)
	assert.Equal(t, "aujourd'hui", normalized.CanonicalLemma)
	assert.Equal(t, "aujourd\u2019hui", normalized.RawLemma, "the raw lemma is untouched")
	assert.Equal(t, FrenchProfileName, normalized.ProfileName)
	assert.Equal(t, FrenchProfileVersion, normalized.ProfileVersion)

	// The spelling table changes only the canonical lemma; the raw lemma keeps
	// the spelling the analyzer reported.
	spelling, err := Normalize("fr", "évènement")
	require.NoError(t, err)
	assert.Equal(t, "événement", spelling.CanonicalLemma)
	assert.Equal(t, "évènement", spelling.RawLemma, "the raw lemma keeps the book's spelling")
}

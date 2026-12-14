package canonicalization

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGreekProfileFoldsTheReviewedDoublets holds the ADR 0188 §3 closed table:
// a formal or variant headword folds to the Dictionary's main headword in the
// canonical lemma only.
func TestGreekProfileFoldsTheReviewedDoublets(t *testing.T) {
	profile := ModernGreek()
	for variant, main := range map[string]string{
		"μιλώ":        "μιλάω",
		"ρωτώ":        "ρωτάω",
		"λέγω":        "λέω",
		"χτες":        "χθεσ",
		"φοβούμαι":    "φοβάμαι",
		"λυπούμαι":    "λυπάμαι",
		"γονιός":      "γονέασ",
		"αγαπώ":       "αγαπάω",
		"βοηθώ":       "βοηθάω",
		"χαλώ":        "χαλάω",
		"πάω":         "πηγαίνω",
		"χρησιμοποιώ": "χρησιμοποιώ",
	} {
		assert.Equal(t, main, profile.Canonical(variant), "%s folds to %s", variant, main)
		assert.Equal(t, main, profile.Canonical(profile.Canonical(variant)), "%s stays folded", variant)
	}
}

// TestGreekProfileKeepsDiglossicPairsDistinct holds that a true diglossic pair
// with its own senses never enters the table (*ύδωρ* and *νερό* are two words).
func TestGreekProfileKeepsDiglossicPairsDistinct(t *testing.T) {
	profile := ModernGreek()
	assert.Equal(t, "ύδωρ", profile.Canonical("ύδωρ"))
	assert.Equal(t, "νερό", profile.Canonical("νερό"))
	assert.NotEqual(t, profile.Canonical("ύδωρ"), profile.Canonical("νερό"))
}

// TestGreekProfileDoubletsStartAtVersion13 holds the version gate: an analysis
// stamped with version 12 reproduces the canonical lemma it recorded, while
// version 13 and the active profile apply the table.
func TestGreekProfileDoubletsStartAtVersion13(t *testing.T) {
	preTable, err := Lookup("el", "12")
	require.NoError(t, err)
	assert.Equal(t, "μιλώ", preTable.Canonical("μιλώ"))
	assert.Equal(t, "λέγω", preTable.Canonical("λέγω"))

	table, err := Lookup("el", "13")
	require.NoError(t, err)
	assert.Equal(t, "μιλάω", table.Canonical("μιλώ"))
	assert.Equal(t, "λέω", table.Canonical("λέγω"))
}

// TestGreekDoubletWordsAreFoldedAlphabeticKeys holds the artifact validation
// the embedded policy applies at load, the same check the Python loader runs.
func TestGreekDoubletWordsAreFoldedAlphabeticKeys(t *testing.T) {
	assert.True(t, isFoldedGreekWord("μιλώ"))
	assert.False(t, isFoldedGreekWord(""))
	assert.False(t, isFoldedGreekWord("Μιλώ"), "a table key is case-folded")
	assert.False(t, isFoldedGreekWord("μιλώ."), "a table key is one alphabetic word")
}

// TestGreekProfileIdentityHistory holds that every earlier version stays
// addressable so an analysis stamped with it can be reproduced.
func TestGreekProfileIdentityHistory(t *testing.T) {
	profile, err := For("el")
	require.NoError(t, err)
	assert.Equal(t, ModernGreekProfileName, profile.Name())
	assert.Equal(t, ModernGreekProfileVersion, profile.Version())
	assert.Equal(t, modernGreekLanguage, profile.Language())

	for _, version := range modernGreekHistoricalVersions {
		historical, err := Lookup("el", version)
		require.NoError(t, err)
		assert.Equal(t, ModernGreekProfileName, historical.Name())
		assert.Equal(t, version, historical.Version())
	}
}

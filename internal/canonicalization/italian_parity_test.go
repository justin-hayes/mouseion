package canonicalization

import "testing"

// TestItalianNormalizationMatchesProducerParityFixture pins the Go Italian
// profile to the same committed fixture the Python producer reads, so the two
// canonical-lemma implementations cannot drift.
func TestItalianNormalizationMatchesProducerParityFixture(t *testing.T) {
	assertNormalizationMatchesParityFixture(t, "../../nlp/testdata/italian_normalization_parity.jsonl", Italian())
}

// TestItalianRegisteredVersionsAreContiguous holds that every Italian version
// from 1 through the active profile stays addressable.
func TestItalianRegisteredVersionsAreContiguous(t *testing.T) {
	assertRegisteredVersionsContiguous(t, "it", ItalianProfileName, ItalianProfileVersion)
}

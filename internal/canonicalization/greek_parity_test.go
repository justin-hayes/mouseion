package canonicalization

import "testing"

// TestGreekNormalizationMatchesProducerParityFixture pins the Go Modern Greek
// profile to the same committed fixture the Python producer reads, so the two
// canonical-lemma implementations cannot drift.
func TestGreekNormalizationMatchesProducerParityFixture(t *testing.T) {
	assertNormalizationMatchesParityFixture(t, "../../nlp/testdata/greek_normalization_parity.jsonl", ModernGreek())
}

// TestGreekRegisteredVersionsAreContiguous holds that every Modern Greek
// version from 1 through the active profile stays addressable.
func TestGreekRegisteredVersionsAreContiguous(t *testing.T) {
	assertRegisteredVersionsContiguous(t, "el", ModernGreekProfileName, ModernGreekProfileVersion)
}

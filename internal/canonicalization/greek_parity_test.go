package canonicalization

import "testing"

// TestGreekNormalizationMatchesProducerParityFixture pins the Go Modern Greek
// profile to the same committed fixture the Python producer reads, so the two
// canonical-lemma implementations cannot drift.
func TestGreekNormalizationMatchesProducerParityFixture(t *testing.T) {
	assertNormalizationMatchesParityFixture(t, "../../nlp/testdata/greek_normalization_parity.jsonl", ModernGreek())
}

// TestGreekProfileVersionMatchesProducer fails when Go has not registered the
// profile name and version the producer stamps on Modern Greek analyses.
func TestGreekProfileVersionMatchesProducer(t *testing.T) {
	assertProfileVersionMatchesProducer(t, "el", "GREEK_NORMALIZATION_PROFILE", "GREEK_NORMALIZATION_VERSION", ModernGreekProfileName, ModernGreekProfileVersion)
}

package canonicalization

import "testing"

// TestItalianNormalizationMatchesProducerParityFixture pins the Go Italian
// profile to the same committed fixture the Python producer reads, so the two
// canonical-lemma implementations cannot drift.
func TestItalianNormalizationMatchesProducerParityFixture(t *testing.T) {
	assertNormalizationMatchesParityFixture(t, "../../nlp/testdata/italian_normalization_parity.jsonl", Italian())
}

// TestItalianProfileVersionMatchesProducer fails when Go has not registered the
// profile name and version the producer stamps on Italian analyses.
func TestItalianProfileVersionMatchesProducer(t *testing.T) {
	assertProfileVersionMatchesProducer(t, "it",
		"ITALIAN_NORMALIZATION_PROFILE", "ITALIAN_NORMALIZATION_VERSION",
		ItalianProfileName, ItalianProfileVersion)
}

package canonicalization

import "testing"

// TestItalianNormalizationMatchesProducerParityFixture pins the Go Italian
// profile to the same committed fixture the Python producer reads, so the two
// canonical-lemma implementations cannot drift.
func TestItalianNormalizationMatchesProducerParityFixture(t *testing.T) {
	assertNormalizationMatchesParityFixture(t, "../../nlp/testdata/italian_normalization_parity.jsonl", Italian())
}

// TestItalianProfileVersionMatchesProducer reads the profile name and version
// the producer stamps on Italian analyses and fails when Go has not registered
// them: the active profile must carry the stamped version, and every earlier
// version must stay addressable, so Lookup by any stamped version resolves.
func TestItalianProfileVersionMatchesProducer(t *testing.T) {
	assertProfileVersionMatchesProducer(t, "it",
		"ITALIAN_NORMALIZATION_PROFILE", "ITALIAN_NORMALIZATION_VERSION",
		ItalianProfileName, ItalianProfileVersion)
}

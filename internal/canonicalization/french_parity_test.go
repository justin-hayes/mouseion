package canonicalization

import "testing"

// TestFrenchNormalizationMatchesProducerParityFixture pins the Go French
// profile to the same committed fixture the Python producer reads, so the two
// canonical-lemma implementations cannot drift.
func TestFrenchNormalizationMatchesProducerParityFixture(t *testing.T) {
	assertNormalizationMatchesParityFixture(t, "../../nlp/testdata/french_normalization_parity.jsonl", French())
}

// TestFrenchRegisteredVersionsAreContiguous holds that the registry resolves
// every version number from 1 through the active profile, so a later bump
// cannot leave a gap an older stamped analysis would fall into.
func TestFrenchRegisteredVersionsAreContiguous(t *testing.T) {
	assertRegisteredVersionsContiguous(t, "fr", FrenchProfileName, FrenchProfileVersion)
}

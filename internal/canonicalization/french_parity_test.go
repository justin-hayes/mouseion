package canonicalization

import "testing"

// TestFrenchNormalizationMatchesProducerParityFixture pins the Go French
// profile to the same committed fixture the Python producer reads, so the two
// canonical-lemma implementations cannot drift.
func TestFrenchNormalizationMatchesProducerParityFixture(t *testing.T) {
	assertNormalizationMatchesParityFixture(t, "../../nlp/testdata/french_normalization_parity.jsonl", French())
}

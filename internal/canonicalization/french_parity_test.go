package canonicalization

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFrenchNormalizationMatchesProducerParityFixture pins the Go French
// profile to the same committed fixture the Python producer reads, so the two
// canonical-lemma implementations cannot drift.
func TestFrenchNormalizationMatchesProducerParityFixture(t *testing.T) {
	assertNormalizationMatchesParityFixture(t, "../../nlp/testdata/french_normalization_parity.jsonl", French())
}

// TestFrenchProfileVersionMatchesProducer reads the profile name and version
// the producer stamps on French analyses and fails when Go has not registered
// them: the active profile must carry the stamped version, and every stamped
// earlier version must stay addressable, so Lookup by any stamped version
// resolves. Versions 5 and 6 were never stamped.
func TestFrenchProfileVersionMatchesProducer(t *testing.T) {
	assertProfileVersionMatchesProducer(t, "fr",
		"FRENCH_NORMALIZATION_PROFILE", "FRENCH_NORMALIZATION_VERSION",
		FrenchProfileName, FrenchProfileVersion, "5", "6")
}

// TestFrenchProfileDoesNotRegisterUnstampedVersions holds that the French
// registry stays limited to versions an analysis could actually carry: 5 and 6
// were assigned during development but never stamped anywhere.
func TestFrenchProfileDoesNotRegisterUnstampedVersions(t *testing.T) {
	for _, version := range []string{"5", "6"} {
		_, err := Lookup("fr", version)
		require.Error(t, err, "French version %s was never stamped and must not resolve", version)
	}
}

package canonicalization

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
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
// them: the active profile must carry the stamped version, and every earlier
// version must stay addressable, so Lookup by any stamped version resolves.
func TestFrenchProfileVersionMatchesProducer(t *testing.T) {
	assertProfileVersionMatchesProducer(t, "fr",
		"FRENCH_NORMALIZATION_PROFILE", "FRENCH_NORMALIZATION_VERSION",
		FrenchProfileName, FrenchProfileVersion)
}

// TestFrenchRegisteredVersionsAreContiguous holds that the registry resolves
// every version number from 1 through the active profile, so a later bump
// cannot leave a gap an older stamped analysis would fall into.
func TestFrenchRegisteredVersionsAreContiguous(t *testing.T) {
	latest, err := strconv.Atoi(FrenchProfileVersion)
	require.NoError(t, err)
	for v := 1; v <= latest; v++ {
		version := strconv.Itoa(v)
		profile, err := Lookup("fr", version)
		require.NoError(t, err, "French version %s must be registered", version)
		assert.Equal(t, version, profile.Version())
	}
}

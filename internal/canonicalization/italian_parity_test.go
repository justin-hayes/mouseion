package canonicalization

import (
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
	source, err := os.ReadFile("../../nlp/src/mouseion_nlp/producer.py")
	require.NoError(t, err)
	name := producerConstant(t, source, "ITALIAN_NORMALIZATION_PROFILE")
	version := producerConstant(t, source, "ITALIAN_NORMALIZATION_VERSION")

	assert.Equal(t, ItalianProfileName, name, "Go profile name matches the producer")
	assert.Equal(t, ItalianProfileVersion, version, "raise ItalianProfileVersion with every producer Italian bump")
	active, err := For("it")
	require.NoError(t, err)
	assert.Equal(t, name, active.Name())
	assert.Equal(t, version, active.Version())

	latest, err := strconv.Atoi(version)
	require.NoError(t, err)
	for v := 1; v <= latest; v++ {
		stamped := strconv.Itoa(v)
		profile, err := Lookup("it", stamped)
		require.NoError(t, err, "Italian version %s must stay registered", stamped)
		assert.Equal(t, name, profile.Name())
		assert.Equal(t, stamped, profile.Version())
	}
}

func producerConstant(t *testing.T, source []byte, constant string) string {
	t.Helper()
	match := regexp.MustCompile(`(?m)^` + constant + ` = "([^"]+)"$`).FindSubmatch(source)
	require.NotNil(t, match, "producer.py must declare %s", constant)
	return string(match[1])
}

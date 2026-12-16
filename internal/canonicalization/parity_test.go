package canonicalization

import (
	"bufio"
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// assertNormalizationMatchesParityFixture pins profile to the committed
// fixture the Python producer reads, so the two canonical-lemma
// implementations cannot drift.
func assertNormalizationMatchesParityFixture(t *testing.T, fixturePath string, profile Profile) {
	t.Helper()
	file, err := os.Open(fixturePath) //nolint:gosec // the fixture path is a test constant.
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, file.Close()) })

	scanner := bufio.NewScanner(file)
	rows := 0
	for scanner.Scan() {
		if len(scanner.Bytes()) == 0 {
			continue
		}
		var fixture struct {
			Raw       string `json:"raw"`
			Canonical string `json:"canonical"`
			Version   string `json:"version"`
		}
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &fixture))
		rows++
		t.Run(fixture.Raw, func(t *testing.T) {
			selected := profile
			if fixture.Version != "" {
				versioned, err := Lookup(profile.Language(), fixture.Version)
				require.NoError(t, err, "the fixture's version must stay registered")
				selected = versioned
			}
			require.Equal(t, fixture.Canonical, selected.Canonical(fixture.Raw))
		})
	}
	require.NoError(t, scanner.Err())
	require.NotEmpty(t, rows)
}

// assertProfileVersionMatchesProducer pins the Go profile registered for
// language to the profile name and version the producer stamps on analyses in
// that language: the active profile must carry the stamped version, and every
// earlier integer version must stay addressable, so Lookup by any stamped
// version resolves.
func assertProfileVersionMatchesProducer(t *testing.T, language, nameConstant, versionConstant, goName, goVersion string) {
	t.Helper()
	assertProfileVersionMatchesProducerFrom(t, language, nameConstant, versionConstant, goName, goVersion, 1)
}

// assertProfileVersionMatchesProducerFrom is assertProfileVersionMatchesProducer
// for a language whose producer stamps integer versions starting at firstVersion.
func assertProfileVersionMatchesProducerFrom(t *testing.T, language, nameConstant, versionConstant, goName, goVersion string, firstVersion int) {
	t.Helper()
	source, err := os.ReadFile("../../nlp/src/mouseion_nlp/producer.py")
	require.NoError(t, err)
	name := producerConstant(t, source, nameConstant)
	version := producerConstant(t, source, versionConstant)

	assert.Equal(t, goName, name, "Go profile name matches the producer")
	assert.Equal(t, goVersion, version, "raise the Go profile version with every producer %s bump", language)
	active, err := For(language)
	require.NoError(t, err)
	assert.Equal(t, name, active.Name())
	assert.Equal(t, version, active.Version())
	assertRegisteredVersionsContiguousFrom(t, language, name, version, firstVersion)
}

// assertRegisteredVersionsContiguous holds that the registry resolves every
// integer version from 1 through the active profile, so a later bump cannot
// leave a gap an older stamped analysis would fall into.
func assertRegisteredVersionsContiguous(t *testing.T, language, name, version string) {
	t.Helper()
	assertRegisteredVersionsContiguousFrom(t, language, name, version, 1)
}

// assertRegisteredVersionsContiguousFrom holds that the registry resolves every
// integer version from firstVersion through the active profile, so a later bump
// cannot leave a gap an older stamped analysis would fall into.
func assertRegisteredVersionsContiguousFrom(t *testing.T, language, name, version string, firstVersion int) {
	t.Helper()
	latest, err := strconv.Atoi(version)
	require.NoError(t, err)
	for v := firstVersion; v <= latest; v++ {
		stamped := strconv.Itoa(v)
		profile, err := Lookup(language, stamped)
		require.NoError(t, err, "%s version %s must stay registered", language, stamped)
		assert.Equal(t, name, profile.Name())
		assert.Equal(t, stamped, profile.Version())
	}
}

// producerConstant returns the quoted value of a producer.py assignment.
func producerConstant(t *testing.T, source []byte, constant string) string {
	t.Helper()
	match := regexp.MustCompile(`(?m)^` + constant + ` = "([^"]+)"$`).FindSubmatch(source)
	require.NotNil(t, match, "producer.py must declare %s", constant)
	return string(match[1])
}

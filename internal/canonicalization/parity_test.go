package canonicalization

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"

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

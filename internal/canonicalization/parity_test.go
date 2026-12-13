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
		}
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &fixture))
		rows++
		t.Run(fixture.Raw, func(t *testing.T) {
			require.Equal(t, fixture.Canonical, profile.Canonical(fixture.Raw))
		})
	}
	require.NoError(t, scanner.Err())
	require.NotEmpty(t, rows)
}

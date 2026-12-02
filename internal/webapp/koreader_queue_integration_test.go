//go:build integration

package webapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The plugin's offline queue sends in batches and resends a batch when it never
// saw the answer; every Lookup must still be stored once.
func TestKoreaderQueueResendsStoreEachLookupOnce(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join("..", "..", "koreader", "contract", "lookups_multibatch.json"))
	require.NoError(t, err)
	var fixture lookupContractCase
	require.NoError(t, json.Unmarshal(raw, &fixture))
	require.Greater(t, len(fixture.Setup), 1, "the fixture holds several batches")
	s := newLookupsSetup(t)
	for _, batch := range fixture.Setup {
		status, body := s.postAsAlice(t, string(batch))
		require.Equal(t, 200, status, body)
	}

	// The queue resends the last batch, now with a newer Lookup, and then the
	// whole of it again after a lost answer.
	for range 2 {
		status, body := s.postAsAlice(t, string(fixture.Request))
		require.Equal(t, 200, status, body)
	}

	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM lookups`).Scan(&stored))
	assert.Equal(t, 5, stored)
}

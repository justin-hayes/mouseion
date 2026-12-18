package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/stretchr/testify/require"
)

// An empty corpus writes no sentence batch, so a run whose analysis produced no
// sentences is not an error.
func TestInsertCorpusSentencesWritesNothingForNoSentences(t *testing.T) {
	t.Parallel()
	store := &PostgresStore{}
	require.NoError(t, store.InsertCorpusSentencesTx(context.Background(), nil, CorpusWriteTarget{}, []analyzer.Sentence{}))
}

// A snapshot row that cannot become a SnapshotUnit is reported rather than
// silently truncated or wrapped.
func TestSnapshotUnitFromRowRejectsOutOfRangeValues(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		unitOrder  int64
		start, end int64
		landmarks  []byte
	}{
		{"negative start offset", 0, -1, 1, []byte("[]")},
		{"negative end offset", 0, 0, -1, []byte("[]")},
		{"invalid landmark JSON", 0, 0, 1, []byte("{")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := snapshotUnitFromRow("snapshot", "unit", tc.unitOrder, "manifest", "title", "source", "", "text", tc.start, tc.end, tc.landmarks, false)
			require.Error(t, err)
		})
	}
}

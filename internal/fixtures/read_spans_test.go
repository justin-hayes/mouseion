package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestFixtureRecordReadSpansStoresEachSpanOnceAndRegistersTheDocument(t *testing.T) {
	const digest = "0123456789abcdef0123456789abcdef"
	store := NewStore()
	at := time.Unix(1790000000, 0)
	batch := domain.ReadSpanBatch{
		Documents: []domain.ReadSpanDocument{{Digest: digest, Title: "Faust", Authors: "Goethe"}},
		Spans: []domain.ReadSpan{{
			Digest:        digest,
			StartXPointer: "/body/DocFragment[1]/body/p[1]/text().0",
			EndXPointer:   "/body/DocFragment[1]/body/p[1]/text().120",
			Start:         at,
			Duration:      45,
		}},
	}

	receipt, err := store.RecordReadSpans(t.Context(), OwnerID, "device", batch, at)
	require.NoError(t, err)
	t.Run("accepts the first batch", func(t *testing.T) {
		require.Equal(t, domain.ReadSpanReceipt{Accepted: 1}, receipt)
	})

	again, err := store.RecordReadSpans(t.Context(), OwnerID, "device", batch, at)
	require.NoError(t, err)
	t.Run("counts the same span again as a duplicate", func(t *testing.T) {
		require.Equal(t, domain.ReadSpanReceipt{Duplicates: 1}, again)
	})
	t.Run("stores the span once", func(t *testing.T) {
		require.Len(t, store.readSpans, 1)
	})
	t.Run("registers the document", func(t *testing.T) {
		require.Equal(t, "Faust", store.kosyncProgress[kosyncKey{OwnerID, digest}].metadata.Title)
	})
}

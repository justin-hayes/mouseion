package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFixtureRecordPageVisitsKeepsNoStatisticsDocumentForADismissedDigest(t *testing.T) {
	const digest = "0123456789abcdef0123456789abcdef"
	store := NewStore()
	store.pageVisits = nil
	at := time.Unix(1790000000, 0)
	named := func(title string, page int) domain.PageVisitBatch {
		return domain.PageVisitBatch{
			Documents: []domain.PageVisitDocument{{Digest: digest, Title: title}},
			Visits:    []domain.PageVisit{{Digest: digest, Page: page, TotalPages: 10, Start: at.Add(time.Duration(page) * time.Minute), Duration: 30}},
		}
	}
	_, err := store.RecordPageVisits(t.Context(), OwnerID, "device", named("Faust", 1), at)
	require.NoError(t, err)
	(&contractHarness{store: store}).SeedDismissedDocument(t, OwnerID, digest)

	receipt, err := store.RecordPageVisits(t.Context(), OwnerID, "device", named("Hamlet", 2), at)

	require.NoError(t, err)
	assert.Equal(t, domain.PageVisitReceipt{Accepted: 1}, receipt)
	assert.Equal(t, []string{"Faust"}, store.statisticsTitlesLocked(OwnerID, digest))
	assert.Len(t, store.pageVisits, 1)
}

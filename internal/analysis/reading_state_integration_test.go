//go:build integration

package analysis

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/require"
)

// seedProjectionCurrent records the Device facts the reading state projection
// needs to make bookID its language's Current reading: a Reading Book status and
// a qualifying Reading day. Read next no longer moves the hero.
func seedProjectionCurrent(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, bookID string) {
	t.Helper()
	digest := fmt.Sprintf("%032x", time.Now().UnixNano())
	device, err := store.CreateDevice(ctx, owner, "Fixture Device", fmt.Sprintf("fixture-projection-%s-%d", bookID, time.Now().UnixNano()), "fixture-key-hash")
	require.NoError(t, err)
	observed := time.Now().UTC()
	_, err = store.RecordBookStatuses(ctx, owner, device.ID, domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: digest, Title: "Fixture", Authors: "Fixture"}},
		Statuses: []domain.BookStatusReport{{
			Digest: digest, Status: domain.BookStatusReading, StatusDate: observed.Format(time.DateOnly), ObservedAt: observed,
		}},
	}, observed)
	require.NoError(t, err)
	require.NoError(t, store.LinkUnlinkedDocument(ctx, owner, digest, bookID))
	_, err = store.RecordPageVisits(ctx, owner, device.ID, domain.PageVisitBatch{
		Documents: []domain.PageVisitDocument{{Digest: digest, Title: "Fixture", Authors: "Fixture"}},
		Visits:    []domain.PageVisit{{Digest: digest, Page: 1, TotalPages: 100, Start: observed.Add(time.Hour), Duration: 600}},
	}, observed)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `DELETE FROM reading_position_reports WHERE owner_id=$1 AND book_id=$2 AND source='statistics'`, owner, bookID)
	require.NoError(t, err)
}

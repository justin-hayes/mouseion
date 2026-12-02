//go:build integration

package webapp

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// openWebappIntegrationStore returns a migrated PostgreSQL store with River's
// tables, shared by integration tests that compose the real handler.
func openWebappIntegrationStore(t *testing.T, ctx context.Context) *persistence.PostgresStore {
	t.Helper()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	return store
}

// seedCurrentReadingRole records the retired Current reading role for the Book,
// so the transitions that still act on it have a reading.
func seedCurrentReadingRole(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, language, bookID string) {
	t.Helper()
	_, err := store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,$2,$3) ON CONFLICT (owner_id,language) DO UPDATE SET book_id=EXCLUDED.book_id`, owner, language, bookID)
	require.NoError(t, err)
}

// seedProjectionCurrent records the Device facts the reading state projection
// needs to make bookID its language's Current reading: a Reading Book status and
// a qualifying Reading day. The projection decides the hero.
func seedProjectionCurrent(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, bookID string) {
	t.Helper()
	digest := fmt.Sprintf("%032x", time.Now().UnixNano())
	device, err := store.CreateDevice(ctx, owner, "Fixture Device", fmt.Sprintf("fixture-projection-%s-%d", digest[:12], time.Now().UnixNano()), "fixture-key-hash")
	require.NoError(t, err)
	observed := time.Now().UTC()
	receipt, err := store.RecordBookStatuses(ctx, owner, device.ID, domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: digest, Title: "Fixture", Authors: "Fixture"}},
		Statuses: []domain.BookStatusReport{{
			Digest: digest, Status: domain.BookStatusReading, StatusDate: observed.Format(time.DateOnly), ObservedAt: observed,
		}},
	}, observed)
	require.NoError(t, err)
	require.Equal(t, 1, receipt.Accepted)
	require.NoError(t, store.LinkUnlinkedDocument(ctx, owner, digest, bookID))
	_, err = store.RecordPageVisits(ctx, owner, device.ID, domain.PageVisitBatch{
		Documents: []domain.PageVisitDocument{{Digest: digest, Title: "Fixture", Authors: "Fixture"}},
		Visits:    []domain.PageVisit{{Digest: digest, Page: 1, TotalPages: 100, Start: observed.Add(time.Hour), Duration: 600}},
	}, observed)
	require.NoError(t, err)
	// The fixture needs the Reading day but not a statistics position; delete it
	// so a test that expects no position keeps its state.
	_, err = store.Pool().Exec(ctx, `DELETE FROM reading_position_reports WHERE owner_id=$1 AND book_id=$2 AND source='statistics'`, owner, bookID)
	require.NoError(t, err)
}

//go:build integration

package persistence

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// projectionCurrentBook reads the projection's Current reading in one language.
func projectionCurrentBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, language string) string {
	t.Helper()
	current, err := store.GetCurrentReading(ctx, owner, language)
	require.NoError(t, err)
	return current.BookID
}

// insertLegacyCurrentReadingRole records the retired Current reading role at an
// old schema version, where a historical migration test seeds it.
func insertLegacyCurrentReadingRole(t *testing.T, ctx context.Context, store *PostgresStore, owner, language, bookID string) {
	t.Helper()
	_, err := store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,$2,$3) ON CONFLICT (owner_id,language) DO UPDATE SET book_id=EXCLUDED.book_id`, owner, language, bookID)
	require.NoError(t, err)
}

// seedProjectionCurrent records the Device facts the reading state projection
// needs to make bookID its language's Current reading: a Reading Book status
// and a qualifying Reading day.
func seedProjectionCurrent(t *testing.T, ctx context.Context, store *PostgresStore, owner, bookID string) {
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
	_, err = store.Pool().Exec(ctx, `DELETE FROM reading_position_reports WHERE owner_id=$1 AND book_id=$2 AND source='statistics'`, owner, bookID)
	require.NoError(t, err)
}

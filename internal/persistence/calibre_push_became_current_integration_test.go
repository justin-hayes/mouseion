//go:build integration

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const becameCurrentRevision = "11111111-1111-4111-8111-111111111111"

// currentFileTimes returns the received_at and became_current_at of the Book's
// current Library file; became is nil while the column is NULL.
func (f pushFailureFixture) currentFileTimes(t *testing.T, ctx context.Context, bookID string) (received time.Time, became *time.Time) {
	t.Helper()
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT received_at, became_current_at FROM library_files WHERE owner_id = $1 AND book_id = $2 AND state = 'current'`,
		f.owner, bookID).Scan(&received, &became))
	return received, became
}

func TestPromotingAPendingFileSetsWhenItBecameCurrent(t *testing.T) {
	ctx := t.Context()
	f := newPushFailureFixture(t, ctx)
	_, err := f.store.Pool().Exec(ctx, `ALTER TABLE library_files DROP CONSTRAINT library_files_revision_fkey`)
	require.NoError(t, err)
	pushed, err := f.push(ctx, "Faust", "aa", false)
	require.NoError(t, err)
	pending, err := f.store.GetPendingLibraryFile(ctx, f.owner, pushed.BookID)
	require.NoError(t, err)

	_, err = f.store.CompleteLibraryFile(ctx, f.owner, pushed.BookID, pending, becameCurrentRevision)
	require.NoError(t, err)

	received, became := f.currentFileTimes(t, ctx, pushed.BookID)
	require.NotNil(t, became)
	t.Run("keeps the receipt time of the pending push", func(t *testing.T) {
		require.True(t, received.Equal(pending.ReceivedAt))
	})
	t.Run("became current after it was received", func(t *testing.T) {
		require.True(t, became.After(received))
	})
}

func TestInsertingTheCurrentFileDirectlySetsWhenItBecameCurrentAndKeepsReceipt(t *testing.T) {
	ctx := t.Context()
	f := newPushFailureFixture(t, ctx)
	_, err := f.store.Pool().Exec(ctx, `ALTER TABLE library_files DROP CONSTRAINT library_files_revision_fkey`)
	require.NoError(t, err)
	pushed, err := f.push(ctx, "Faust", "aa", false)
	require.NoError(t, err)
	pending, err := f.store.GetPendingLibraryFile(ctx, f.owner, pushed.BookID)
	require.NoError(t, err)
	pending.ID = "00000000-0000-0000-0000-000000000000" // a newer push replaced the pending row

	_, err = f.store.CompleteLibraryFile(ctx, f.owner, pushed.BookID, pending, becameCurrentRevision)
	require.NoError(t, err)

	received, became := f.currentFileTimes(t, ctx, pushed.BookID)
	require.NotNil(t, became)
	t.Run("keeps the receipt time", func(t *testing.T) {
		require.True(t, received.Equal(pending.ReceivedAt))
	})
	t.Run("became current after it was received", func(t *testing.T) {
		require.True(t, became.After(received))
	})
}

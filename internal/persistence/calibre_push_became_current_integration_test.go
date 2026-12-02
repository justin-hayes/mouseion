//go:build integration

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// createContentRevision records the revision the Book's Library file belongs to,
// so completing the file resolves both the file's and the digest set's foreign
// keys.
func (f pushFailureFixture) createContentRevision(t *testing.T, ctx context.Context) string {
	t.Helper()
	source, err := f.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: f.owner, Language: "de", SourceIdentifier: "became-current-" + f.owner,
		Title: "Faust", MediaType: "application/epub+zip", Content: []byte("Haus."), FullText: "Haus.",
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: domain.EPUBUnitID(0, "became-current"), Order: 0, SpineIndex: 0, ManifestID: "became-current",
		SourceHref: "became-current", ResolvedHref: "became-current", Text: "Haus.",
		EndOffset: 5, MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	return source.ContentRevisionID
}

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
	t.Parallel()
	ctx := t.Context()
	f := newPushFailureFixture(t, ctx)
	revision := f.createContentRevision(t, ctx)
	pushed, err := f.push(ctx, "Faust", "aa", false)
	require.NoError(t, err)
	pending, err := f.store.GetPendingLibraryFile(ctx, f.owner, pushed.BookID)
	require.NoError(t, err)

	_, err = f.store.CompleteLibraryFile(ctx, f.owner, pushed.BookID, pending, revision)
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
	t.Parallel()
	ctx := t.Context()
	f := newPushFailureFixture(t, ctx)
	revision := f.createContentRevision(t, ctx)
	pushed, err := f.push(ctx, "Faust", "aa", false)
	require.NoError(t, err)
	pending, err := f.store.GetPendingLibraryFile(ctx, f.owner, pushed.BookID)
	require.NoError(t, err)
	pending.ID = "00000000-0000-0000-0000-000000000000" // a newer push replaced the pending row

	_, err = f.store.CompleteLibraryFile(ctx, f.owner, pushed.BookID, pending, revision)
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

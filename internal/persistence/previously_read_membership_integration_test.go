//go:build integration

package persistence

import (
	"context"
	"testing"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRestoreReadBookMembership proves the shared restore step the Classical
// Previously read assertion uses: it refuses an unknown Book and the Current
// reading, reports a change when membership or disposition was missing, and
// reports none once the Book is already active and not To Read.
func TestRestoreReadBookMembership(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "restore-read-membership", false)
	require.NoError(t, err)
	newBook := func(title string) string {
		t.Helper()
		book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: title, MetadataProvenance: domain.MetadataProvenanceOperatorRegistration, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
		require.NoError(t, err)
		return book.ID
	}
	restore := func(bookID string) (changed bool, err error) {
		t.Helper()
		tx, err := store.pool.Begin(ctx)
		require.NoError(t, err)
		defer func() { require.NoError(t, tx.Rollback(ctx)) }()
		return restoreReadBookMembershipTx(ctx, sqlcgen.New(tx), owner.ID, bookID)
	}

	t.Run("an unknown Book is not found", func(t *testing.T) {
		_, err := restore("00000000-0000-0000-0000-000000000000")
		require.ErrorIs(t, err, ErrNotFound)
	})
	t.Run("the Current reading is refused", func(t *testing.T) {
		book, source := createReadingFixture(t, ctx, store, owner.ID, "restore-current")
		makeAnalyzedToReadBook(t, ctx, store, book, source)
		_, err := store.StartCurrentReading(ctx, owner.ID, "de", book.ID)
		require.NoError(t, err)
		_, err = restore(book.ID)
		require.ErrorIs(t, err, domain.ErrBookIsCurrentReading)
	})
	t.Run("a Book without membership changes", func(t *testing.T) {
		bookID := newBook("No membership")
		_, err := pool.Exec(ctx, `DELETE FROM book_dispositions WHERE owner_id = $1 AND book_id = $2`, owner.ID, bookID)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `DELETE FROM book_membership WHERE owner_id = $1 AND book_id = $2`, owner.ID, bookID)
		require.NoError(t, err)
		changed, err := restore(bookID)
		require.NoError(t, err)
		assert.True(t, changed)
	})
	t.Run("a Book with membership but no disposition changes", func(t *testing.T) {
		bookID := newBook("Member only")
		_, err := pool.Exec(ctx, `DELETE FROM book_dispositions WHERE owner_id = $1 AND book_id = $2`, owner.ID, bookID)
		require.NoError(t, err)
		changed, err := restore(bookID)
		require.NoError(t, err)
		assert.True(t, changed)
	})
	t.Run("an active not-To-Read Book is unchanged", func(t *testing.T) {
		bookID := newBook("Settled")
		require.NoError(t, upsertBookDisposition(ctx, sqlcgen.New(pool), owner.ID, bookID, domain.BookDispositionInbox))
		changed, err := restore(bookID)
		require.NoError(t, err)
		assert.False(t, changed)
	})
}

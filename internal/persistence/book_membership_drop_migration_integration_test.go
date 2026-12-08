//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBookMembershipDropMigration pins ADR 0167 decision 6: migration 143 drops
// book_membership, its down script rebuilds the table with one active row per
// Book, and the up then runs again.
func TestBookMembershipDropMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationTo(url, 142)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	defaultRetiredBookLanguageState(t, ctx, pool)

	owner, err := store.CreateUser(ctx, "book-membership-drop")
	require.NoError(t, err)
	books := make([]domain.Book, 0, 2)
	for _, title := range []string{"First Book", "Second Book"} {
		book, err := store.CreateBook(ctx, domain.Book{
			OwnerID: owner.ID, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
			LanguageTag: "de",
		})
		require.NoError(t, err)
		books = append(books, book)
	}
	// The pre-143 writers would have filled the table; the new writers do not,
	// so seed the rows the drop must actually remove.
	for _, book := range books {
		insertLegacyActiveMembership(t, ctx, pool, owner.ID, book.ID)
	}
	var seeded int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM book_membership WHERE owner_id = $1`, owner.ID).Scan(&seeded))
	require.Equal(t, len(books), seeded, "the table holds rows before the drop")

	migrateApplicationMigrationsToLatest(t, databaseURL)

	var present bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.book_membership') IS NOT NULL`).Scan(&present))
	require.False(t, present, "book_membership is dropped")

	moveApplicationMigrationsTo(t, databaseURL, 142)

	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.book_membership') IS NOT NULL`).Scan(&present))
	require.True(t, present, "the down script recreates book_membership")

	rows, err := pool.Query(ctx, `
		SELECT b.id::text, b.created_at, m.state, m.activated_at, m.removed_at
		FROM books b
		JOIN book_membership m ON m.owner_id = b.owner_id AND m.book_id = b.id
		WHERE b.owner_id = $1
		ORDER BY b.title, b.id`, owner.ID)
	require.NoError(t, err)
	defer rows.Close()

	restored := 0
	for rows.Next() {
		var (
			bookID      string
			createdAt   time.Time
			state       string
			activatedAt *time.Time
			removedAt   *time.Time
		)
		require.NoError(t, rows.Scan(&bookID, &createdAt, &state, &activatedAt, &removedAt))
		restored++
		assert.Equal(t, "active", state, "%s is active", bookID)
		assert.Nil(t, removedAt, "%s is not removed", bookID)
		require.NotNil(t, activatedAt, "%s has an activation time", bookID)
		assert.True(t, activatedAt.Equal(createdAt), "%s activated when it was created", bookID)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, len(books), restored, "one restored row per Book")

	migrateApplicationMigrationsToLatest(t, databaseURL)

	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.book_membership') IS NOT NULL`).Scan(&present))
	require.False(t, present, "book_membership is dropped again")
}

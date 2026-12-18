//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/require"
)

// TestDropBookLanguageStateMigration pins ADR 0167's retirement of the
// unknown-language state: migration 146 drops books.language_state and its
// checks, makes language_tag required and non-empty, recreates both views that
// read the column without it, and its down script restores the previous shape.
func TestDropBookLanguageStateMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, 146)
	store := openIntegrationStore(t, ctx, databaseURL)
	// The current InsertBook no longer names language_state, so the pre-drop
	// schema needs the old writer's default while this test seeds a Book.
	defaultRetiredBookLanguageState(t, ctx, pool)
	addMatchedConventionSnapshotColumns(t, ctx, pool)

	owner, err := store.CreateUser(ctx, "language-state-drop")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Retained Book", "language-state-drop", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus", 0, 8),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{
		{UnitID: "epub-unit-v1:0:chapter", Ordinal: 0, Text: "Das Haus", Start: 0, End: 8, Tokens: []concordanceToken{
			{Surface: "Das", Lemma: "das", Upos: "DET", Dependency: "det", Head: 1, Start: 0, End: 3},
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "obj", Head: 0, Start: 4, End: 8},
		}},
	})

	evidenceBefore := myBooksEvidenceRowJSON(t, ctx, pool, owner.ID, book.ID, true)
	occurrencesBefore := concordanceOccurrenceRows(t, ctx, pool, owner.ID, book.ID)
	require.NotEmpty(t, evidenceBefore, "the seeded Book is in my_books_evidence")
	require.NotEmpty(t, occurrencesBefore, "the seeded Book has concordance occurrences")
	// Remove the stand-in matched convention columns so migration 167 adds them.
	dropMatchedConventionSnapshotColumns(t, ctx, pool)

	// Give the legacy source rows the references the previous release's
	// backfill would have set before migration 168 requires them.
	moveApplicationMigrationsTo(t, databaseURL, retireSourceContentByteaMigration-1)
	setLegacySourceObjectKeys(t, ctx, pool)
	migrateApplicationMigrationsToLatest(t, databaseURL)

	t.Run("the language_state column is dropped", func(t *testing.T) {
		require.False(t, bookLanguageStateColumn(t, ctx, pool))
	})

	t.Run("the books_check constraint is dropped", func(t *testing.T) {
		require.False(t, constraintExists(t, ctx, pool, "books_check"), "the state-dependent check is gone")
	})

	t.Run("the books_language_state_check constraint is dropped", func(t *testing.T) {
		require.False(t, constraintExists(t, ctx, pool, "books_language_state_check"))
	})

	t.Run("the language tag is not null", func(t *testing.T) {
		require.True(t, languageTagIsNotNull(t, ctx, pool))
	})

	t.Run("the language tag is non-empty", func(t *testing.T) {
		require.True(t, constraintExists(t, ctx, pool, "books_language_tag_check"))
	})

	t.Run("a Book without a language tag is refused", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance) VALUES ($1, 'No tag', 'catalog_sync')`, owner.ID)
		require.Error(t, err)
	})

	t.Run("a Book with an empty language tag is refused", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_tag) VALUES ($1, 'Empty tag', 'catalog_sync', '')`, owner.ID)
		require.Error(t, err)
	})

	t.Run("a Book with a canonical tag is accepted", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_tag) VALUES ($1, 'Tagged Book', 'catalog_sync', 'de')`, owner.ID)
		require.NoError(t, err)
	})

	t.Run("my_books_evidence keeps the same rows", func(t *testing.T) {
		require.Equal(t, evidenceBefore, myBooksEvidenceRowJSON(t, ctx, pool, owner.ID, book.ID, false))
	})

	t.Run("concordance_occurrences keeps the same rows", func(t *testing.T) {
		require.Equal(t, occurrencesBefore, concordanceOccurrenceRows(t, ctx, pool, owner.ID, book.ID))
	})

	down, err := migrations.FS.ReadFile("000146_drop_book_language_state.down.sql")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(down))
	require.NoError(t, err)

	t.Run("the down script restores the language_state column", func(t *testing.T) {
		require.True(t, bookLanguageStateColumn(t, ctx, pool))
	})

	t.Run("the down script makes the language tag nullable again", func(t *testing.T) {
		require.False(t, languageTagIsNotNull(t, ctx, pool), "the tag is nullable again")
	})

	t.Run("the down script restores books_check", func(t *testing.T) {
		require.True(t, constraintExists(t, ctx, pool, "books_check"))
	})

	t.Run("the down script restores books_language_state_check", func(t *testing.T) {
		require.True(t, constraintExists(t, ctx, pool, "books_language_state_check"))
	})

	t.Run("the down script removes books_language_tag_check", func(t *testing.T) {
		require.False(t, constraintExists(t, ctx, pool, "books_language_tag_check"))
	})

	t.Run("every existing Book reads chosen", func(t *testing.T) {
		var chosen int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM books WHERE owner_id=$1 AND language_state <> 'chosen'`, owner.ID).Scan(&chosen))
		require.Zero(t, chosen, "every existing Book reads chosen")
	})

	t.Run("an unknown Book with no tag is permitted again", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_state) VALUES ($1, 'Unknown Book', 'catalog_sync', 'unknown')`, owner.ID)
		require.NoError(t, err)
	})

	t.Run("a chosen Book without a tag is refused", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_state) VALUES ($1, 'Chosen without tag', 'catalog_sync', 'chosen')`, owner.ID)
		require.Error(t, err)
	})

	t.Run("a bogus state is refused by the restored check", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_state, language_tag) VALUES ($1, 'Bogus state', 'catalog_sync', 'bogus', 'de')`, owner.ID)
		require.Error(t, err)
	})

	t.Run("my_books_evidence exposes the state again", func(t *testing.T) {
		var state string
		require.NoError(t, pool.QueryRow(ctx, `SELECT book_language_state FROM my_books_evidence WHERE book_owner_id=$1 AND book_id=$2`, owner.ID, book.ID).Scan(&state))
		require.Equal(t, "chosen", state)
	})

	t.Run("concordance_occurrences keeps the same rows after the down", func(t *testing.T) {
		require.Equal(t, occurrencesBefore, concordanceOccurrenceRows(t, ctx, pool, owner.ID, book.ID))
	})

	// The unknown Book the down assertions created has no tag, which the up
	// refuses by design; remove it so this rehearsal starts from a
	// representable schema.
	_, err = pool.Exec(ctx, `DELETE FROM books WHERE owner_id=$1 AND language_tag IS NULL`, owner.ID)
	require.NoError(t, err)
	up, err := migrations.FS.ReadFile("000146_drop_book_language_state.up.sql")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(up))
	require.NoError(t, err)

	t.Run("the up script runs again after the down", func(t *testing.T) {
		require.False(t, bookLanguageStateColumn(t, ctx, pool))
	})

	t.Run("concordance_occurrences keeps the same rows after the second up", func(t *testing.T) {
		require.Equal(t, occurrencesBefore, concordanceOccurrenceRows(t, ctx, pool, owner.ID, book.ID))
	})
}

// TestDropBookLanguageStateMigrationRefusesABookWithoutLanguage pins the up
// precondition: a Book with no language makes the migration fail before it
// changes anything, rather than being deleted or given a guessed language.
func TestDropBookLanguageStateMigrationRefusesABookWithoutLanguage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, 146)
	store := openIntegrationStore(t, ctx, databaseURL)

	owner, err := store.CreateUser(ctx, "language-state-drop-guard")
	require.NoError(t, err)
	// Raw SQL: the domain no longer creates an unknown-language Book, but the
	// pre-drop schema still holds one.
	_, err = pool.Exec(ctx, `
		INSERT INTO books(owner_id, title, metadata_provenance, language_state, language_tag)
		VALUES ($1, 'No language', 'catalog_sync', 'unknown', NULL)`, owner.ID)
	require.NoError(t, err)

	up, err := migrations.FS.ReadFile("000146_drop_book_language_state.up.sql")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(up))
	require.Error(t, err, "the migration refuses a Book with no language tag")

	t.Run("the failure names the missing language tag", func(t *testing.T) {
		require.Contains(t, err.Error(), "no language tag")
	})

	t.Run("the failed migration changes nothing", func(t *testing.T) {
		require.True(t, bookLanguageStateColumn(t, ctx, pool))
	})
}

// myBooksEvidenceRowJSON reads one my_books_evidence row as JSON. With
// dropState it removes the retired book_language_state key, because before the
// up the column exists and after it does not; comparing those forms checks
// every surviving column.
func myBooksEvidenceRowJSON(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, book string, dropState bool) string {
	t.Helper()
	expression := `to_jsonb(v)::text`
	if dropState {
		expression = `(to_jsonb(v) - 'book_language_state')::text`
	}
	var row string
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT `+expression+`
		FROM my_books_evidence v
		WHERE v.book_owner_id=$1 AND v.book_id=$2`, owner, book).Scan(&row))
	return row
}

// concordanceOccurrenceRows reads every concordance_occurrences row for one
// Book as JSON text, so the whole row shape can be compared before and after.
func concordanceOccurrenceRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, book string) []string {
	t.Helper()
	rows, err := pool.Query(ctx, `
		SELECT row_to_json(o)::text
		FROM concordance_occurrences o
		WHERE o.owner_id=$1 AND o.book_id=$2
		ORDER BY o.sentence_ordinal, o.token_ordinal`, owner, book)
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var row string
		require.NoError(t, rows.Scan(&row))
		out = append(out, row)
	}
	require.NoError(t, rows.Err())
	return out
}

func languageTagIsNotNull(t *testing.T, ctx context.Context, pool *pgxpool.Pool) bool {
	t.Helper()
	var nullable string
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT is_nullable FROM information_schema.columns
		WHERE table_schema='public' AND table_name='books' AND column_name='language_tag'`).Scan(&nullable))
	return nullable == "NO"
}

func constraintExists(t *testing.T, ctx context.Context, pool *pgxpool.Pool, constraint string) bool {
	t.Helper()
	var present bool
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM pg_constraint
			WHERE conrelid = 'public.books'::regclass AND conname = $1
		)`, constraint).Scan(&present))
	return present
}

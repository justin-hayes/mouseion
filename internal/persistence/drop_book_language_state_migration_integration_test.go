//go:build integration

package persistence

import (
	"context"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDropBookLanguageStateMigration pins ADR 0167's retirement of the
// unknown-language state: migration 144 drops books.language_state and its
// checks, makes language_tag required and non-empty, recreates both views that
// read the column without it, and its down script restores the previous shape.
func TestDropBookLanguageStateMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, 144)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	// The current InsertBook no longer names language_state, so the pre-drop
	// schema needs the old writer's default while this test seeds a Book.
	defaultRetiredBookLanguageState(t, ctx, pool)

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

	evidenceBefore := myBooksEvidenceColumns(t, ctx, pool, owner.ID, book.ID)
	occurrencesBefore := concordanceOccurrenceRows(t, ctx, pool, owner.ID, book.ID)
	require.NotEmpty(t, evidenceBefore, "the seeded Book is in my_books_evidence")
	require.NotEmpty(t, occurrencesBefore, "the seeded Book has concordance occurrences")

	migrateApplicationMigrationsToLatest(t, databaseURL)

	t.Run("the column and its checks are dropped", func(t *testing.T) {
		assert.False(t, languageStateColumnExists(t, ctx, pool))
		assert.True(t, languageTagIsNotNull(t, ctx, pool))
		assert.True(t, constraintExists(t, ctx, pool, "books_language_tag_check"))
		assert.False(t, constraintExists(t, ctx, pool, "books_check"), "the state-dependent check is gone")
		assert.False(t, constraintExists(t, ctx, pool, "books_language_state_check"))
	})

	t.Run("a Book needs a non-empty language tag", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance) VALUES ($1, 'No tag', 'catalog_sync')`, owner.ID)
		require.Error(t, err, "a Book without a language tag is refused")
		_, err = pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_tag) VALUES ($1, 'Empty tag', 'catalog_sync', '')`, owner.ID)
		require.Error(t, err, "a Book with an empty language tag is refused")
		_, err = pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_tag) VALUES ($1, 'Tagged Book', 'catalog_sync', 'de')`, owner.ID)
		require.NoError(t, err, "a Book with a canonical tag is accepted")
	})

	t.Run("the recreated views keep the same rows", func(t *testing.T) {
		assert.Equal(t, evidenceBefore, myBooksEvidenceColumns(t, ctx, pool, owner.ID, book.ID))
		assert.Equal(t, occurrencesBefore, concordanceOccurrenceRows(t, ctx, pool, owner.ID, book.ID))
	})

	t.Run("the down script restores the column and the views", func(t *testing.T) {
		down, err := migrations.FS.ReadFile("000144_drop_book_language_state.down.sql")
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(down))
		require.NoError(t, err)

		assert.True(t, languageStateColumnExists(t, ctx, pool))
		assert.False(t, languageTagIsNotNull(t, ctx, pool), "the tag is nullable again")
		assert.True(t, constraintExists(t, ctx, pool, "books_check"))
		assert.True(t, constraintExists(t, ctx, pool, "books_language_state_check"))
		assert.False(t, constraintExists(t, ctx, pool, "books_language_tag_check"))

		var chosen int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM books WHERE owner_id=$1 AND language_state <> 'chosen'`, owner.ID).Scan(&chosen))
		assert.Zero(t, chosen, "every existing Book reads chosen")

		// The restored state allows an unknown Book again, and the original
		// checks still refuse a chosen Book without a tag.
		_, err = pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_state) VALUES ($1, 'Unknown Book', 'catalog_sync', 'unknown')`, owner.ID)
		require.NoError(t, err, "an unknown Book with no tag is permitted again")
		_, err = pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_state) VALUES ($1, 'Chosen without tag', 'catalog_sync', 'chosen')`, owner.ID)
		require.Error(t, err, "a chosen Book without a tag is still refused")
		_, err = pool.Exec(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_state, language_tag) VALUES ($1, 'Bogus state', 'catalog_sync', 'bogus', 'de')`, owner.ID)
		require.Error(t, err, "the state check is restored")

		var state string
		require.NoError(t, pool.QueryRow(ctx, `SELECT book_language_state FROM my_books_evidence WHERE book_owner_id=$1 AND book_id=$2`, owner.ID, book.ID).Scan(&state))
		assert.Equal(t, "chosen", state, "the view exposes the state again")
		assert.Equal(t, occurrencesBefore, concordanceOccurrenceRows(t, ctx, pool, owner.ID, book.ID))
	})

	t.Run("the up script runs again", func(t *testing.T) {
		// The unknown Book the down assertions created has no tag, which the up
		// refuses by design; remove it so this rehearsal starts from a
		// representable schema.
		_, err := pool.Exec(ctx, `DELETE FROM books WHERE owner_id=$1 AND language_tag IS NULL`, owner.ID)
		require.NoError(t, err)
		up, err := migrations.FS.ReadFile("000144_drop_book_language_state.up.sql")
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(up))
		require.NoError(t, err)
		assert.False(t, languageStateColumnExists(t, ctx, pool))
		assert.Equal(t, occurrencesBefore, concordanceOccurrenceRows(t, ctx, pool, owner.ID, book.ID))
	})
}

// TestDropBookLanguageStateMigrationRefusesABookWithoutLanguage pins the up
// precondition: a Book with no language makes the migration fail before it
// changes anything, rather than being deleted or given a guessed language.
func TestDropBookLanguageStateMigrationRefusesABookWithoutLanguage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, 144)
	})
	store := openIntegrationStore(t, ctx, databaseURL)

	owner, err := store.CreateUser(ctx, "language-state-drop-guard")
	require.NoError(t, err)
	// Raw SQL: the domain no longer creates an unknown-language Book, but the
	// pre-drop schema still holds one.
	_, err = pool.Exec(ctx, `
		INSERT INTO books(owner_id, title, metadata_provenance, language_state, language_tag)
		VALUES ($1, 'No language', 'catalog_sync', 'unknown', NULL)`, owner.ID)
	require.NoError(t, err)

	up, err := migrations.FS.ReadFile("000144_drop_book_language_state.up.sql")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(up))
	require.Error(t, err, "the migration refuses a Book with no language tag")
	assert.Contains(t, err.Error(), "no language tag")

	assert.True(t, languageStateColumnExists(t, ctx, pool), "the failed migration changes nothing")
}

// myBooksEvidenceColumns reads the my_books_evidence columns that survive
// migration 144 for one Book, as one comparable slice.
func myBooksEvidenceColumns(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, book string) []string {
	t.Helper()
	var bookID, title, languageTag, author, coverState, analysisStatus string
	var acquired bool
	err := pool.QueryRow(ctx, `
		SELECT book_id, book_title, book_language_tag, book_author, book_cover_state,
		       acquired, analysis_status
		FROM my_books_evidence
		WHERE book_owner_id=$1 AND book_id=$2`, owner, book).
		Scan(&bookID, &title, &languageTag, &author, &coverState, &acquired, &analysisStatus)
	require.NoError(t, err)
	return []string{bookID, title, languageTag, author, coverState, analysisStatus, strconv.FormatBool(acquired)}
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

func languageStateColumnExists(t *testing.T, ctx context.Context, pool *pgxpool.Pool) bool {
	t.Helper()
	var present bool
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM information_schema.columns
			WHERE table_schema='public' AND table_name='books' AND column_name='language_state'
		)`).Scan(&present))
	return present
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

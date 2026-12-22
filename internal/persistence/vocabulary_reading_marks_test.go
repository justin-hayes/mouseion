package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// failingQueryDB returns err from every Query whose SQL contains match.
type failingQueryDB struct {
	sqlcgen.DBTX
	match string
	err   error
}

func (db failingQueryDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.Contains(sql, db.match) {
		return nil, db.err
	}
	return db.DBTX.Query(ctx, sql, args...)
}

// failingQueryRowDB returns err from every QueryRow whose SQL contains match.
type failingQueryRowDB struct {
	sqlcgen.DBTX
	match string
	err   error
}

func (db failingQueryRowDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, db.match) {
		return failingRow{err: db.err}
	}
	return db.DBTX.QueryRow(ctx, sql, args...)
}

type failingRow struct{ err error }

func (r failingRow) Scan(...any) error { return r.err }

// scriptedPiecesDB returns one placed Read-span piece for the pieces read and
// fails the occurrence read.
type scriptedPiecesDB struct{ sqlcgen.DBTX }

func (scriptedPiecesDB) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	if strings.Contains(sql, "ListReadSpanEncounterPiecesForBooks") {
		return &singlePieceRows{}, nil
	}
	return nil, errors.New("occurrences unavailable")
}

// singlePieceRows is one ListReadSpanEncounterPiecesForBooks row.
type singlePieceRows struct {
	pgx.Rows
	read bool
}

func (r *singlePieceRows) Close()     {}
func (r *singlePieceRows) Err() error { return nil }
func (r *singlePieceRows) Next() bool {
	if r.read {
		return false
	}
	r.read = true
	return true
}

func (r *singlePieceRows) Scan(dest ...any) error {
	if len(dest) != 10 {
		return fmt.Errorf("scan %d targets for a Read-span piece", len(dest))
	}
	if err := assignScan(dest[0], "book"); err != nil {
		return err
	}
	if err := assignScan(dest[1], "span"); err != nil {
		return err
	}
	if err := assignScan(dest[2], "digest"); err != nil {
		return err
	}
	if err := assignScan(dest[3], "device"); err != nil {
		return err
	}
	if err := assignScan(dest[4], time.Unix(0, 0).UTC()); err != nil {
		return err
	}
	if err := assignScan(dest[5], int64(30)); err != nil {
		return err
	}
	if err := assignScan(dest[6], true); err != nil {
		return err
	}
	if err := assignScan(dest[7], "unit"); err != nil {
		return err
	}
	if err := assignScan(dest[8], int64(0)); err != nil {
		return err
	}
	return assignScan(dest[9], int64(10))
}

// assignScan writes value through a scan destination pointer.
func assignScan[T any](target any, value T) error {
	pointer, ok := target.(*T)
	if !ok {
		return fmt.Errorf("unexpected scan target %T", target)
	}
	*pointer = value
	return nil
}

// TestVocabularyReadingMarksReportQueryFailures holds that the reading mark
// reads surface the database failure instead of showing absent marks.
func TestVocabularyReadingMarksReportQueryFailures(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	page := func() domain.VocabularyBrowsePage {
		return domain.VocabularyBrowsePage{Rows: []domain.VocabularyBrowseRow{{CanonicalLemma: "haus", UPOS: "NOUN"}}}
	}

	t.Run("the resolved Lookups read fails", func(t *testing.T) {
		t.Parallel()
		db := failingQueryDB{match: "ListResolvedLookupOccurrences", err: errors.New("lookups unavailable")}
		browse := page()
		err := markLookedUpWords(ctx, db, "owner", "de", []string{"book"}, &browse)
		require.ErrorContains(t, err, "read the resolved Lookups by word")
		require.ErrorContains(t, err, "lookups unavailable")
	})

	t.Run("the placed Read spans read fails", func(t *testing.T) {
		t.Parallel()
		db := failingQueryDB{match: "ListReadSpanEncounterPiecesForBooks", err: errors.New("spans unavailable")}
		browse := page()
		err := markEncounteredWords(ctx, db, "owner", "de", []string{"book"}, &browse)
		require.ErrorContains(t, err, "read the placed Read spans of the Books")
		require.ErrorContains(t, err, "spans unavailable")
	})

	t.Run("the occurrences inside Read spans read fails", func(t *testing.T) {
		t.Parallel()
		browse := page()
		err := markEncounteredWords(ctx, scriptedPiecesDB{}, "owner", "de", []string{"book"}, &browse)
		require.ErrorContains(t, err, "read the occurrences inside the Read spans of the Books")
		require.ErrorContains(t, err, "occurrences unavailable")
	})

	t.Run("the Book's current analysis read fails", func(t *testing.T) {
		t.Parallel()
		db := failingQueryRowDB{match: "GetBookCurrentAnalysisForLookups", err: errors.New("analysis unavailable")}
		pieces := []sqlcgen.ListReadSpanEncounterPiecesForBooksRow{{
			BookID: "book", SpanID: "span", StartedAt: time.Unix(0, 0).UTC(), DurationSeconds: 30,
			Placed: true, UnitID: "unit", SpanStart: 0, SpanEnd: 10,
		}}
		rows := []sqlcgen.ListReadSpanEncounterOccurrencesRow{{
			BookID: "book", UnitID: "unit", TokenStart: 0, TokenEnd: 1, Surface: "Haus",
			Language: "de", CanonicalLemma: "haus", Upos: "NOUN",
		}}
		requested := map[domain.LookupIdentity]struct{}{
			{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}: {},
		}
		_, err := markedBookEncounterCounts(ctx, db, "owner", requested, pieces, rows)
		require.ErrorContains(t, err, "read the current analysis")
		require.ErrorContains(t, err, "analysis unavailable")
	})
}

// TestMarkEncounteredWordsSkipsRowsWithoutIdentities checks that a page with
// no effective identity reads nothing and that an empty lemma is skipped.
func TestMarkEncounteredWordsSkipsRowsWithoutIdentities(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	browse := domain.VocabularyBrowsePage{Rows: []domain.VocabularyBrowseRow{{CanonicalLemma: ""}}}
	require.NoError(t, markEncounteredWords(ctx, nil, "owner", "de", []string{"book"}, &browse))
	require.Zero(t, browse.Rows[0].EncounterCount)

	requested, lemmas := pageEncounterIdentities("de", []domain.VocabularyBrowseRow{
		{CanonicalLemma: ""},
		{CanonicalLemma: "haus", UPOS: "NOUN"},
	})
	require.Equal(t, []string{"haus"}, lemmas)
	require.Contains(t, requested, domain.LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"})
}

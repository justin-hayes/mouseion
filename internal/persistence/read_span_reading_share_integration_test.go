//go:build integration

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

// failingUnitsDB passes every query through to the database except the one
// that reads the reading share's units, which fails.
type failingUnitsDB struct{ sqlcgen.DBTX }

func (db failingUnitsDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.Contains(sql, "ListBookReadingShareUnits") {
		return nil, errors.New("units unavailable")
	}
	return db.DBTX.Query(ctx, sql, args...)
}

// TestBookReadingShareMeasuresTheStoredText holds that the reading share reads
// the units' stored text only once a counting piece needs measuring, bridges
// the whitespace between two pages, and reports a failed units read.
func TestBookReadingShareMeasuresTheStoredText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "reading-share-text")
	require.NoError(t, err)

	const (
		unit   = "epub-unit-v1:0:chapter"
		digest = "readingsharetext"
		text   = "Das Haus steht."
	)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Pages", "reading-share-text",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", text, 0, 15)})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: unit, Ordinal: 0, Text: text, Start: 0, End: 15, Tokens: []concordanceToken{
			{Surface: "Das", Lemma: "das", Upos: "DET", Dependency: "det", Head: 1, Start: 0, End: 3},
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "sb", Head: 1, Start: 4, End: 8},
			{Surface: "steht", Lemma: "stehen", Upos: "VERB", Dependency: "root", Head: 1, Start: 9, End: 14},
		},
	}})
	corpusID := corpusIDForSource(t, ctx, store, owner.ID, source.ID)
	var runID string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM corpora WHERE owner_id=$1 AND id=$2`, owner.ID, corpusID).Scan(&runID))
	_, err = store.Pool().Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`, owner.ID, digest, book.ID)
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "reading-share-text-palma", "keyhash")
	require.NoError(t, err)

	failing := failingUnitsDB{DBTX: store.Pool()}
	t.Run("no counting piece reads no units", func(t *testing.T) {
		share, err := bookReadingShare(ctx, failing, owner.ID, book.ID)
		require.NoError(t, err)
		require.Equal(t, domain.BookReadingShare{}, share)
	})

	// Two pages break at the space after "Das"; neither piece holds it.
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	for i, page := range [][2]int64{{0, 3}, {4, 15}} {
		var spanID string
		require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
VALUES ($1, $2, $3, $4, $4, $5, 30)
RETURNING id::text`, owner.ID, digest, device.ID, fmt.Sprintf("/body/DocFragment[2]/body/p[%d]/text().0", i+1), start.Add(time.Duration(i)*time.Minute)).Scan(&spanID))
		_, err := store.Pool().Exec(ctx, `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
VALUES ($1, $2, $3, $4, $5, $6, 'exact', 'exact')`, spanID, runID, corpusID, unit, page[0], page[1])
		require.NoError(t, err)
	}

	t.Run("the space between two read pages counts as read", func(t *testing.T) {
		share, err := store.BookReadingShare(ctx, owner.ID, book.ID)
		require.NoError(t, err)
		require.Len(t, share.Units, 1)
		require.Equal(t, 100, share.Units[0].Share)
		require.Equal(t, 100, share.Total)
	})
	t.Run("a failed units read is reported", func(t *testing.T) {
		_, err := bookReadingShare(ctx, failing, owner.ID, book.ID)
		require.ErrorContains(t, err, "read the units of analysis")
	})
}

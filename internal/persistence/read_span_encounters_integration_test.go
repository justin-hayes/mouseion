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

// TestEncountersCountTheTextAfterAnUnplacedSpanAgain holds the rule the reader
// shares with domain.DeriveEncounters: a counting span with no placed piece is
// still the previous span, so the next span counts the same page's text anew.
// A placed span, then an unplaced one, then the same page again must give two
// Encounters, not one.
func TestEncountersCountTheTextAfterAnUnplacedSpanAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "encounter-unplaced-reset", false)
	require.NoError(t, err)

	const (
		unit   = "epub-unit-v1:0:chapter"
		digest = "unplacedresets"
	)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Re-read", "encounter-unplaced-reset",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15)})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: unit, Ordinal: 0, Text: "Das Haus steht.", Start: 0, End: 15, Tokens: []concordanceToken{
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
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "unplaced-reset-palma", "keyhash")
	require.NoError(t, err)

	start := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	insertSpan := func(at time.Time) string {
		var spanID string
		require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
VALUES ($1, $2, $3, $4, $4, $5, 30)
RETURNING id::text`, owner.ID, digest, device.ID, fmt.Sprintf("/body/DocFragment[2]/body/p[%d]/text().0", at.UnixNano()), at).Scan(&spanID))
		return spanID
	}
	place := func(spanID string) {
		_, err := store.Pool().Exec(ctx, `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
VALUES ($1, $2, $3, $4, 0, 15, 'exact', 'exact')`, spanID, runID, corpusID, unit)
		require.NoError(t, err)
	}

	// The first screen is read, a new screen arrives that no analysis could
	// place, and the learner flips back to the first screen within the window.
	first := insertSpan(start)
	place(first)
	insertSpan(start.Add(time.Minute))
	again := insertSpan(start.Add(2 * time.Minute))
	place(again)

	identity := domain.LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}
	t.Run("one Book counts both screens", func(t *testing.T) {
		counts, err := store.BookEncounters(ctx, owner.ID, "de", book.ID)
		require.NoError(t, err)
		require.Equal(t, int64(2), counts[identity])
	})
	t.Run("the cross-Book reader counts both screens", func(t *testing.T) {
		stats, err := store.IdentityEncounters(ctx, owner.ID, []domain.LookupIdentity{identity})
		require.NoError(t, err)
		require.Equal(t, int64(2), stats[identity].Count)
	})
	t.Run("the form-aware reader keeps the latest time the form was met", func(t *testing.T) {
		forms, err := store.IdentityEncounterForms(ctx, owner.ID, []domain.LookupIdentity{identity})
		require.NoError(t, err)
		require.NotNil(t, forms[identity]["haus"])
		require.True(t, start.Add(2*time.Minute).Equal(forms[identity]["haus"]))
	})
}

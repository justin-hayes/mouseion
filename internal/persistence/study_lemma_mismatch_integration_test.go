//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// TestStudyLemmaMismatchRecordsEachRejectedOccurrenceOnce holds the store's half
// of moving past a lemma mismatch (issue #2723): a rejected occurrence is
// recorded once however often it is recorded, listed oldest first, and not
// carried across an Analysis update.
func TestStudyLemmaMismatchRecordsEachRejectedOccurrenceOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-lemma-mismatch")
	require.NoError(t, err)

	const unit = "epub-unit-v1:0:chapter"
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Der Garten", "lemma-mismatch",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15)})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: unit, Ordinal: 0, Start: 0, End: 15, Text: "Das Haus steht.",
		Tokens: []concordanceToken{{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "sb", Head: 1, Start: 4, End: 8}},
	}})
	var runID, corpusID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT c.analysis_run_id::text, r.corpus_id::text
  FROM book_current_analyses c
  JOIN analysis_runs r ON r.owner_id = c.owner_id AND r.id = c.analysis_run_id
 WHERE c.owner_id=$1 AND c.book_id=$2`, owner.ID, book.ID).Scan(&runID, &corpusID))

	haus := domain.WordItem("de", "haus", "NOUN", "")
	first := domain.StudyOccurrenceRef{BookID: book.ID, AnalysisRunID: runID, CorpusID: corpusID, SentenceOrdinal: 0, TokenOrdinal: 0}
	second := first
	second.SentenceOrdinal = 1

	require.NoError(t, store.RecordStudyLemmaMismatch(ctx, owner.ID, haus, first))
	t.Run("a recorded rejection is listed", func(t *testing.T) {
		rejected, err := store.ListStudyLemmaMismatches(ctx, owner.ID, haus)
		require.NoError(t, err)
		require.Equal(t, []domain.StudyOccurrenceRef{first}, rejected)
	})

	require.NoError(t, store.RecordStudyLemmaMismatch(ctx, owner.ID, haus, first))
	t.Run("recording the same occurrence again changes nothing", func(t *testing.T) {
		rejected, err := store.ListStudyLemmaMismatches(ctx, owner.ID, haus)
		require.NoError(t, err)
		require.Equal(t, []domain.StudyOccurrenceRef{first}, rejected)
	})

	require.NoError(t, store.RecordStudyLemmaMismatch(ctx, owner.ID, haus, second))
	t.Run("each occurrence is its own rejection, oldest first", func(t *testing.T) {
		rejected, err := store.ListStudyLemmaMismatches(ctx, owner.ID, haus)
		require.NoError(t, err)
		require.Equal(t, []domain.StudyOccurrenceRef{first, second}, rejected)
	})

	t.Run("another word's rejections are not listed", func(t *testing.T) {
		rejected, err := store.ListStudyLemmaMismatches(ctx, owner.ID, domain.WordItem("de", "buch", "NOUN", ""))
		require.NoError(t, err)
		require.Empty(t, rejected)
	})

	// An Analysis update publishes a new run: its sentences are new evidence, so
	// the rejection is not carried to it.
	var updatedRun string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO analysis_runs (owner_id, source_material_id, content_revision_id, snapshot_id, analyzer_name, analyzer_version, config_identity, state, completed_at)
SELECT owner_id, source_material_id, content_revision_id, snapshot_id, analyzer_name, analyzer_version, config_identity||'-update', 'completed', now()
  FROM analysis_runs WHERE owner_id=$1 AND id=$2
RETURNING id::text`, owner.ID, runID).Scan(&updatedRun))
	_, err = store.Pool().Exec(ctx, `
UPDATE book_current_analyses SET analysis_run_id=$3 WHERE owner_id=$1 AND book_id=$2`, owner.ID, book.ID, updatedRun)
	require.NoError(t, err)

	t.Run("a rejection in a replaced run is not carried", func(t *testing.T) {
		rejected, err := store.ListStudyLemmaMismatches(ctx, owner.ID, haus)
		require.NoError(t, err)
		require.Empty(t, rejected)
	})

	// A rejection in the new run is listed again.
	current := first
	current.AnalysisRunID = updatedRun
	current.CorpusID = corpusID
	require.NoError(t, store.RecordStudyLemmaMismatch(ctx, owner.ID, haus, current))
	rejected, err := store.ListStudyLemmaMismatches(ctx, owner.ID, haus)
	require.NoError(t, err)
	require.Equal(t, []domain.StudyOccurrenceRef{current}, rejected)
}

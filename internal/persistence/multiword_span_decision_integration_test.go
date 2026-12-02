//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSpanDecisionOnAWordInsideAMultiwordToken reads "dirglielo Haus" with the
// written token dirglielo expanded to dir + glie + lo. The three words share
// its span, so a decision stored for that span applies to the span's first
// word, dir (ADR 0150).
func TestSpanDecisionOnAWordInsideAMultiwordToken(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "multiword-span-decision-owner", false)
	require.NoError(t, err)
	units := []domain.ExtractedUnit{concordanceUnit(0, "multiword-span", "dirglielo Haus", 0, 14)}
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Dirglielo", "multiword-span", false, units)
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: "epub-unit-v1:0:multiword-span", Ordinal: 0, Text: "dirglielo Haus", Start: 0, End: 14,
		Tokens: []concordanceToken{
			{Surface: "dir", Lemma: "dire", Upos: "VERB", Start: 0, End: 9},
			{Surface: "glie", Lemma: "gli", Upos: "PRON", Start: 0, End: 9},
			{Surface: "lo", Lemma: "lo", Upos: "PRON", Start: 0, End: 9},
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Start: 10, End: 14},
		},
	}})
	var runID, corpusID string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text,corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, owner.ID, book.ID).Scan(&runID, &corpusID))
	rebuildCounts := func(t *testing.T) error {
		t.Helper()
		tx, err := store.Pool().Begin(ctx)
		require.NoError(t, err)
		defer func() { require.NoError(t, txcleanup.Rollback(ctx, tx)) }()
		if err := BuildVocabularyBrowseCountsTx(ctx, tx, owner.ID, book.ID, source.ID, runID, corpusID, "de"); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	require.NoError(t, rebuildCounts(t))
	occurrence := func(t *testing.T, surface string) domain.LemmaReviewOccurrence {
		t.Helper()
		occurrences, err := store.ListLemmaReviewOccurrences(ctx, owner.ID, book.ID, surface)
		require.NoError(t, err)
		require.Len(t, occurrences, 1)
		return occurrences[0]
	}
	clearDecisions := func(t *testing.T) {
		t.Helper()
		_, err := store.Pool().Exec(ctx, `DELETE FROM occurrence_lemma_corrections WHERE owner_id=$1`, owner.ID)
		require.NoError(t, err)
		require.NoError(t, rebuildCounts(t))
	}

	t.Run("an exclusion on dir survives a count rebuild", func(t *testing.T) {
		t.Cleanup(func() { clearDecisions(t) })
		require.NoError(t, store.PutLemmaDecisions(ctx, []domain.LemmaReviewDecision{{Occurrence: occurrence(t, "dir"), Excluded: true}}))
		require.NoError(t, rebuildCounts(t))
		assert.True(t, occurrence(t, "dir").Excluded)
	})

	t.Run("a correction on dir saves", func(t *testing.T) {
		t.Cleanup(func() { clearDecisions(t) })
		require.NoError(t, store.PutLemmaDecisions(ctx, []domain.LemmaReviewDecision{{
			Occurrence: occurrence(t, "dir"), CanonicalLemma: "dirsi",
			NormalizationProfile: "german-post-1996", NormalizationVersion: "6",
		}}))
		require.NoError(t, rebuildCounts(t))
		assert.Equal(t, "dirsi", occurrence(t, "dir").CorrectedLemma)
	})
}

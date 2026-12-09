//go:build integration

package persistence

import (
	"context"
	"fmt"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedScaleReviewContexts stores count Review contexts of count distinct
// Mature words on one scale Book's current analysis. Context n sits on
// sentence (n*7 + first) % sentences, on its fifth token, so the contexts
// spread across every unit of the Book.
func seedScaleReviewContexts(t *testing.T, ctx context.Context, store *PostgresStore, owner, book string, count, first int, library scaleLibrary) {
	t.Helper()
	corpus, run := currentSentenceStudyAnalysis(t, ctx, store, owner, book)
	sentences := library.units * library.sentencesPerUnit
	_, err := store.Pool().Exec(ctx, `
WITH words AS (
  SELECT n, 'ctx-' || $2::text || '-' || n AS lemma
    FROM generate_series(0, $3::int - 1) AS n),
m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state)
  SELECT $1, 'de', lemma, 'NOUN', 'pending' FROM words
  RETURNING id, canonical_lemma),
p AS (
  INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning,
    state, due, stability, difficulty, scheduled_days, reps, last_review)
  SELECT $1, 'de', canonical_lemma, 'NOUN', id, now() - interval '60 days', 'a thing',
         'review', now() + interval '30 days', 5, 5, 30, 6, now() - interval '30 days'
    FROM m
  RETURNING id, canonical_lemma)
INSERT INTO study_review_context (owner_id, progress_id, agreement, reason, book_id, analysis_run_id, corpus_id,
  sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, ranking_step)
SELECT $1, p.id, 'agrees', 'same-meaning', $4, $5, $6,
       ((w.n * 7 + $7::int) % $8::int)::bigint, 4, 'Satz', 'Wort', 'a thing', 'A sentence.', 1
  FROM p JOIN words w ON w.lemma = p.canonical_lemma`,
		owner, book, count, book, run, corpus, first, sentences)
	require.NoError(t, err)
}

// TestReviewContextCurrentSentencesFindEachTokenInItsOwnSentence holds that the
// language-wide check finds every context's token in the one sentence of its
// unit that holds it, however many sentences the unit has, and relocates a
// context to the sentence ordinal the token has after reanalysis.
func TestReviewContextCurrentSentencesFindEachTokenInItsOwnSentence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "review-context-current-sentence")
	require.NoError(t, err)
	library := scaleLibrary{books: 1, units: 2, sentencesPerUnit: 230}
	book := seedScaleBook(t, ctx, store, owner.ID, 0, library)
	seedScaleReviewContexts(t, ctx, store, owner.ID, book, 40, 3, library)

	found, err := store.studyReviewContextSentences(ctx, owner.ID, "de", "")
	require.NoError(t, err)
	require.Len(t, found, 40)
	type location struct {
		Sentence, Token, Start, End int64
		Unit, Text                  string
	}
	var want, got []location
	for _, row := range found {
		n := row.source.SentenceOrdinal
		want = append(want, location{
			Sentence: n, Token: 4, Start: (n%230)*60 + 4*6, End: (n%230)*60 + 4*6 + 5,
			Unit: fmt.Sprintf("epub-unit-v1:%d:scale-0-%d", n/230, n/230), Text: fmt.Sprintf("Satz %d", n),
		})
		got = append(got, location{
			Sentence: row.current.SentenceOrdinal, Token: row.current.TokenOrdinal, Start: row.current.StartOffset,
			End: row.current.EndOffset, Unit: row.current.UnitID, Text: row.currentSentence,
		})
	}
	assert.Equal(t, want, got, "every token is found in its own sentence of a unit of many sentences")
}

// TestReviewContextCurrentSentenceFollowsTheTokenToAnotherSentenceOrdinal holds
// that a context stored on an earlier run is relocated to the sentence of the
// Book's current analysis that holds the same token, though that sentence has
// another ordinal there and the unit's other sentences hold other tokens.
func TestReviewContextCurrentSentenceFollowsTheTokenToAnotherSentenceOrdinal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "review-context-relocated")
	require.NoError(t, err)
	unit := domain.EPUBUnitID(0, "chapter")
	token := func(surface string, start, end int64) concordanceToken {
		return concordanceToken{Surface: surface, Lemma: surface, Upos: "NOUN", Start: start, End: end}
	}
	units := func() []domain.ExtractedUnit {
		return []domain.ExtractedUnit{concordanceUnit(0, "chapter", "Das Haus. Der Baum. Der See.", 0, 28)}
	}
	// The earlier analysis, kept here as another Book's: the second sentence is
	// ordinal 1.
	_, earlier := createConcordanceBook(t, ctx, store, owner.ID, "Earlier", "earlier", units())
	insertConcordanceAnalysis(t, ctx, store, earlier, false, []concordanceSentence{
		{UnitID: unit, Ordinal: 0, Start: 0, End: 8, Text: "Das Haus.", Tokens: []concordanceToken{token("Haus", 4, 8)}},
		{UnitID: unit, Ordinal: 1, Start: 10, End: 18, Text: "Der Baum.", Tokens: []concordanceToken{token("Baum", 14, 18)}},
	})
	var oldRun, oldCorpus string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text, id::text FROM corpora WHERE owner_id=$1 AND source_material_id=$2`, owner.ID, earlier.ID).Scan(&oldRun, &oldCorpus))
	// The Book's current analysis: an extra sentence before it, so the same text
	// is ordinal 2.
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Reanalysed", "reanalysed", units())
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{
		{UnitID: unit, Ordinal: 0, Start: 0, End: 8, Text: "Das Haus.", Tokens: []concordanceToken{token("Haus", 4, 8)}},
		{UnitID: unit, Ordinal: 1, Start: 0, End: 9, Text: "Ein Satz.", Tokens: []concordanceToken{token("Satz", 0, 4)}},
		{UnitID: unit, Ordinal: 2, Start: 10, End: 18, Text: "Der Baum.", Tokens: []concordanceToken{token("Baum", 14, 18)}},
	})
	var curRun string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, owner.ID, book.ID).Scan(&curRun))
	require.NotEqual(t, oldRun, curRun)

	_, err = store.Pool().Exec(ctx, `
WITH m AS (INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state) VALUES ($1, 'de', 'baum', 'NOUN', 'pending') RETURNING id),
p AS (INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning,
        state, due, stability, difficulty, scheduled_days, reps, last_review)
      SELECT $1, 'de', 'baum', 'NOUN', id, now() - interval '60 days', 'a tree',
             'review', now() + interval '30 days', 5, 5, 30, 6, now() - interval '30 days' FROM m RETURNING id)
INSERT INTO study_review_context (owner_id, progress_id, agreement, reason, book_id, analysis_run_id, corpus_id,
  sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, ranking_step)
SELECT $1, id, 'agrees', 'same-meaning', $2, $3, $4, 1, 0, 'Der Baum.', 'Baum', 'a tree', 'The tree.', 1 FROM p`,
		owner.ID, book.ID, oldRun, oldCorpus)
	require.NoError(t, err)

	found, err := store.studyReviewContextSentences(ctx, owner.ID, "de", "")
	require.NoError(t, err)
	require.Len(t, found, 1)
	for _, row := range found {
		assert.Equal(t, curRun, row.current.AnalysisRunID)
		assert.Equal(t, int64(2), row.current.SentenceOrdinal, "the token is found at its new sentence ordinal")
		assert.Equal(t, int64(0), row.current.TokenOrdinal)
		assert.Equal(t, int64(14), row.current.StartOffset)
		assert.Equal(t, "Der Baum.", row.currentSentence)
	}
}

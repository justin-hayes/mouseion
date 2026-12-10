//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyCorpusChangedAtAdvancesWhenABookIsCreated holds that the Study
// Corpus change time follows Book creation (ADR 0167): every Book of the
// language is in the Corpus whatever its bucket.
func TestStudyCorpusChangedAtAdvancesWhenABookIsCreated(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-corpus-changed-at")
	require.NoError(t, err)

	before, err := store.StudyCorpusChangedAt(ctx, owner.ID, "de")
	require.NoError(t, err)

	book, err := newTestBook(domain.Book{
		OwnerID:            owner.ID,
		Title:              "German",
		MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageTag:        "de",
	})
	require.NoError(t, err)
	_, err = store.CreateBook(ctx, book)
	require.NoError(t, err)

	after, err := store.StudyCorpusChangedAt(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.True(t, after.After(before), "a created Book advances the Corpus change time")
}

// TestStudyCorpusChangedAtFollowsEachCorpusChange holds that the Corpus change
// time is the newest of an analysis run completing, a confirmed Lemma
// correction or Occurrence exclusion, a word re-introduced after its
// correction, an ended report, and a Book's candidate counts rebuilt (ADR
// 0167, ADR 0157 §9).
func TestStudyCorpusChangedAtFollowsEachCorpusChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-corpus-changed-at-terms")
	require.NoError(t, err)

	unit := domain.EPUBUnitID(0, "chapter")
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "German", "corpus-terms", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{
		{UnitID: unit, Ordinal: 0, Start: 0, End: 15, Text: "Das Haus steht.", Tokens: []concordanceToken{
			{Surface: "Das", Lemma: "das", Upos: "DET", Start: 0, End: 3},
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Start: 4, End: 8},
			{Surface: "steht", Lemma: "stehen", Upos: "VERB", Start: 9, End: 14},
		}},
	})
	var run, corpus string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT analysis_run_id::text, corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`,
		owner.ID, book.ID).Scan(&run, &corpus))
	var material, progress string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state) VALUES ($1, 'de', 'haus', 'NOUN', 'pending') RETURNING id::text`,
		owner.ID).Scan(&material))
	require.NoError(t, store.Pool().QueryRow(ctx,
		`INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, scheduled_days)
		 VALUES ($1, 'de', 'haus', 'NOUN', $2, now(), 'a house', 'review', now(), 30) RETURNING id::text`,
		owner.ID, material).Scan(&progress))

	changedAt := func() time.Time {
		t.Helper()
		changed, err := store.StudyCorpusChangedAt(ctx, owner.ID, "de")
		require.NoError(t, err)
		return changed
	}
	base := time.Now().UTC().Truncate(time.Second)

	// A completed analysis run.
	completed := base.Add(time.Hour)
	_, err = store.Pool().Exec(ctx, `UPDATE analysis_runs SET completed_at=$2 WHERE owner_id=$1 AND id=$3`, owner.ID, completed, run)
	require.NoError(t, err)
	assert.True(t, changedAt().Equal(completed), "a completed analysis run advances the change time")

	// A confirmed Lemma correction.
	corrected := completed.Add(time.Hour)
	_, err = store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections
		(owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset,
		 canonical_lemma, normalization_profile, normalization_version, updated_at)
		VALUES ($1, $2, $3, $4, $5, 4, 8, 'hof', 'de', '1', $6)`,
		owner.ID, book.ID, corpus, run, unit, corrected)
	require.NoError(t, err)
	assert.True(t, changedAt().Equal(corrected), "a Lemma correction advances the change time")

	// A Book's candidate counts rebuilt.
	rebuilt := corrected.Add(time.Hour)
	_, err = store.Pool().Exec(ctx, `INSERT INTO idiom_candidate_count_readiness
		(owner_id, book_id, language, analysis_run_id, corpus_id, builder_version, index_version, ready_at)
		VALUES ($1, $2, 'de', $3, $4, 1, 'x', $5) ON CONFLICT (owner_id, book_id) DO UPDATE SET ready_at=excluded.ready_at`,
		owner.ID, book.ID, run, corpus, rebuilt)
	require.NoError(t, err)
	assert.True(t, changedAt().Equal(rebuilt), "a rebuilt candidate count advances the change time")

	// A word re-introduced after its correction.
	reintroduced := rebuilt.Add(time.Hour)
	_, err = store.Pool().Exec(ctx, `UPDATE study_progress SET corrected_at=$2 WHERE owner_id=$1 AND id=$3`, owner.ID, reintroduced, progress)
	require.NoError(t, err)
	assert.True(t, changedAt().Equal(reintroduced), "a corrected re-introduction advances the change time")

	// A report ended by its undo.
	ended := reintroduced.Add(time.Hour)
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_report
		(owner_id, language, canonical_lemma, upos, progress_id, material_id, kind, book_id, analysis_run_id, corpus_id,
		 sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, created_at, ended_at, end_reason)
		VALUES ($1, 'de', 'haus', 'NOUN', $2, $3, 'wrong_word', $4, $5, $6, 0, 1, 'Das Haus steht.', 'Haus', 'a house', 'A translation.', $7, $7, 'undone')`,
		owner.ID, progress, material, book.ID, run, corpus, ended)
	require.NoError(t, err)
	assert.True(t, changedAt().Equal(ended), "an ended report advances the change time")
}

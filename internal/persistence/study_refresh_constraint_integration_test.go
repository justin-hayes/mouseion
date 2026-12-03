//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyMaterialRefreshShapeIsEnforcedByTheDatabase holds the refresh
// record's shape in the table (ADR 0154, spec #3218): only a refresh may carry
// a source while it is not ready, an in-flight refresh is not the word's current
// material, at most one refresh exists per refreshed material, and a record
// cannot refresh itself.
func TestStudyMaterialRefreshShapeIsEnforcedByTheDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-refresh-constraint", false)
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Refresh", "study-refresh", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{
		{UnitID: "epub-unit-v1:0:chapter", Ordinal: 0, Text: "Das Haus steht.", Start: 0, End: 15, Tokens: []concordanceToken{
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Head: 0, Morphology: map[string]string{}, Start: 4, End: 8},
		}},
	})
	corpus, run := currentSentenceStudyAnalysis(t, ctx, store, owner.ID, book.ID)
	item := domain.StudyItem{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}
	id, _, err := store.ReserveStudyMaterial(ctx, owner.ID, item)
	require.NoError(t, err)
	content := domain.StudyMaterialReadyContent{
		BookID: book.ID, AnalysisRunID: run, CorpusID: corpus,
		Sentence: "Das Haus steht.", TargetWord: "Haus", Gloss: "house", SentenceTranslation: "The house stands.",
	}
	require.NoError(t, store.RecordStudyMaterialReady(ctx, owner.ID, id, content))

	// A pending ordinary record may not carry a source.
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_material(owner_id,item_kind,language,canonical_lemma,upos,lexical_discriminator,state,book_id,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal)
		VALUES ($1,'word','de','haus','NOUN','','pending',$2,$3,$4,0,0)`, owner.ID, book.ID, run, corpus)
	require.Error(t, err, "a source belongs to ready material or a refresh")

	ref := domain.StudyOccurrenceRef{BookID: book.ID, AnalysisRunID: run, CorpusID: corpus, SentenceOrdinal: 0, TokenOrdinal: 0}
	refresh, created, err := store.ReserveStudyRefresh(ctx, owner.ID, item, id, ref)
	require.NoError(t, err)
	require.True(t, created)
	_, created, err = store.ReserveStudyRefresh(ctx, owner.ID, item, id, ref)
	require.NoError(t, err)
	assert.False(t, created, "at most one refresh per refreshed material")

	// A ready refresh and the earlier ready material may name the same evidence
	// while both exist; the refresh is not current until completion.
	require.NoError(t, store.RecordStudyMaterialReady(ctx, owner.ID, refresh, content))
	current, err := store.ListCurrentStudyMaterial(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, current, 1)
	assert.Equal(t, id, current[0].ID, "an in-flight refresh is not current")
	refreshes, err := store.ListStudyRefreshes(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, refreshes, 1)
	assert.Equal(t, domain.StudyMaterialReady, refreshes[0].State)

	_, err = store.Pool().Exec(ctx, `INSERT INTO study_material(owner_id,item_kind,language,canonical_lemma,upos,lexical_discriminator,state,refresh_of_id,book_id,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal)
		VALUES ($1,'word','de','haus','NOUN','','pending',$2,$3,$4,$5,0,0)`, owner.ID, id, book.ID, run, corpus)
	require.Error(t, err, "a second refresh of the same material is refused by the index")

	_, err = store.Pool().Exec(ctx, `UPDATE study_material SET refresh_of_id = id WHERE owner_id=$1 AND id=$2`, owner.ID, refresh)
	require.Error(t, err, "a record cannot refresh itself")
}

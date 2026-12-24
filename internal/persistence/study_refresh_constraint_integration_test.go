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
// TestStudyMaterialCurrentSentencesResolveASharedSpanToItsFirstToken holds the
// locator's first-word rule (ADR 0150): a Multiword token's words share one
// span, so the current occurrence ref the analysis holds is the first of them,
// while the identity facts belong to the material's target word.
func TestStudyMaterialCurrentSentencesResolveASharedSpanToItsFirstToken(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-shared-span")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Shared span", "study-shared-span", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "zum Haus steht.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{
		{UnitID: "epub-unit-v1:0:chapter", Ordinal: 0, Text: "zum Haus steht.", Start: 0, End: 15, Tokens: []concordanceToken{
			{Surface: "zum", Lemma: "zu", Upos: "APPR", Dependency: "case", Head: 0, Morphology: map[string]string{}, Start: 0, End: 3},
			{Surface: "zum", Lemma: "der", Upos: "ART", Dependency: "det", Head: 0, Morphology: map[string]string{}, Start: 0, End: 3},
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Head: 0, Morphology: map[string]string{}, Start: 4, End: 8},
		}},
	})
	corpus, run := currentSentenceStudyAnalysis(t, ctx, store, owner.ID, book.ID)
	item := domain.StudyItem{Language: "de", CanonicalLemma: "der", UPOS: "ART"}
	id, created, err := store.ReserveStudyMaterial(ctx, owner.ID, item)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, store.RecordStudyMaterialReady(ctx, owner.ID, id, domain.StudyMaterialReadyContent{
		BookID: book.ID, AnalysisRunID: run, CorpusID: corpus,
		Sentence: "zum Haus steht.", TargetWord: "zum", Gloss: "the", SentenceTranslation: "to the house stands.",
		SentenceOrdinal: 0, TokenOrdinal: 1,
	}))

	sentences, err := store.ListStudyMaterialSentences(ctx, owner.ID, "de")
	require.NoError(t, err)
	moved, ok := sentences[id]
	require.True(t, ok)
	assert.Equal(t, int64(0), moved.Current.TokenOrdinal, "the shared span resolves its occurrence ref to its first token")
	assert.Equal(t, "der", moved.EffectiveLemma, "the identity facts belong to the material's target token")
	assert.Equal(t, "ART", string(moved.UPOS))
	assert.Equal(t, "det", moved.Dependency)
}

// TestListStudyMaterialSentencesReturnsTheCurrentDependency holds that the
// set-based material read returns the current token's persisted dependency
// from a later analysis run, so planning can judge occurrence eligibility in
// domain (ADR 0180 §§1-2).
func TestListStudyMaterialSentencesReturnsTheCurrentDependency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-material-dependency")
	require.NoError(t, err)
	unit := domain.EPUBUnitID(0, "chapter")
	units := []domain.ExtractedUnit{concordanceUnit(0, "chapter", "Er schleppte den Sack fort.", 0, 27)}
	sentence := concordanceSentence{
		UnitID: unit, Ordinal: 0, Text: "Er schleppte den Sack fort.", Start: 0, End: 27,
		Tokens: []concordanceToken{
			{Surface: "fort", Lemma: "fort", Upos: "ADV", Dependency: "advmod", Head: 0, Morphology: map[string]string{}, Start: 22, End: 26},
		},
	}
	book := newUpcomingBook(t, ctx, store, owner.ID, "materialdependency", "", units, []concordanceSentence{sentence})
	item := domain.StudyItem{Language: "de", CanonicalLemma: "fort", UPOS: "ADV"}
	id, created, err := store.ReserveStudyMaterial(ctx, owner.ID, item)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, store.RecordStudyMaterialReady(ctx, owner.ID, id, domain.StudyMaterialReadyContent{
		BookID: book.book.ID, AnalysisRunID: book.runID, CorpusID: book.corpus,
		Sentence: sentence.Text, TargetWord: "fort", Gloss: "away", SentenceTranslation: "He dragged the sack away.",
		SentenceOrdinal: 0, TokenOrdinal: 0,
	}))

	// The current analysis is a later run with the same locator, sentence,
	// lemma and part of speech, but the token is now a Separable particle.
	sentence.Tokens[0].Dependency = domain.SeparablePrefixDependency
	book.reanalyseAs([]concordanceSentence{sentence})

	sentences, err := store.ListStudyMaterialSentences(ctx, owner.ID, "de")
	require.NoError(t, err)
	found, ok := sentences[id]
	require.True(t, ok)
	assert.Equal(t, domain.SeparablePrefixDependency, found.Dependency)
	assert.Equal(t, book.runID, found.Current.AnalysisRunID, "the dependency comes from the last analysis run")
}

func TestStudyMaterialRefreshShapeIsEnforcedByTheDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-refresh-constraint")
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

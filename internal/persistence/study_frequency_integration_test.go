//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestListStudyFrequencyFormsReadsDistinctEffectiveForms holds the read behind
// the Study frequency floor (ADR 0160): the forms of an identity in the
// eligible Corpus, with a confirmed correction's lemma replacing the stored one
// and an excluded occurrence contributing nothing.
func TestListStudyFrequencyFormsReadsDistinctEffectiveForms(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-frequency-forms")
	require.NoError(t, err)

	const text = "Haus Hauser Gebaude Hausern"
	unitID := "epub-unit-v1:0:chapter"
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Frequency forms", "study-frequency-forms", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", text, 0, uint64(len(text))),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: unitID, Ordinal: 0, Text: text, Start: 0, End: int64(len(text)),
		Tokens: []concordanceToken{
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Start: 0, End: 4},
			{Surface: "Hauser", Lemma: "haus", Upos: "NOUN", Start: 5, End: 11},
			{Surface: "Gebaude", Lemma: "haus", Upos: "NOUN", Start: 12, End: 19},
			{Surface: "Hausern", Lemma: "haus", Upos: "NOUN", Start: 20, End: 28},
		},
	}})
	var runID, corpusID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT r.id::text, r.corpus_id::text FROM analysis_runs r
 WHERE r.owner_id=$1 AND r.source_material_id=$2`, owner.ID, source.ID).Scan(&runID, &corpusID))
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, BuildVocabularyBrowseCountsTx(ctx, tx, owner.ID, book.ID, source.ID, runID, corpusID, "de"))
	require.NoError(t, tx.Commit(ctx))

	// The third token is corrected to a different lemma; the fourth is excluded.
	_, err = store.Pool().Exec(ctx, `
INSERT INTO occurrence_lemma_corrections
  (owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset,
   canonical_lemma, normalization_profile, normalization_version)
VALUES ($1,$2,$3,$4,$5,12,19,'gebaude','test','1')`, owner.ID, book.ID, corpusID, runID, unitID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
INSERT INTO occurrence_lemma_corrections
  (owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset, excluded)
VALUES ($1,$2,$3,$4,$5,20,28,true)`, owner.ID, book.ID, corpusID, runID, unitID)
	require.NoError(t, err)

	forms, err := store.ListStudyFrequencyForms(ctx, owner.ID, "de", []domain.StudyItem{
		domain.WordItem("de", "haus", "NOUN", ""),
		domain.WordItem("de", "gebaude", "NOUN", ""),
		domain.WordItem("de", "katze", "NOUN", ""),
	})
	require.NoError(t, err)

	haus := domain.WordItem("de", "haus", "NOUN", "")
	assert.ElementsMatch(t, []string{"Haus", "Hauser"}, forms[haus],
		"the corrected token reads under its decision's lemma and the excluded one contributes nothing")
	assert.ElementsMatch(t, []string{"Gebaude"}, forms[domain.WordItem("de", "gebaude", "NOUN", "")],
		"a corrected token's form belongs to the corrected identity")
	assert.Empty(t, forms[domain.WordItem("de", "katze", "NOUN", "")], "an identity the Corpus does not hold has no forms")
}

//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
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
		domain.WordItem("de", "haus", "NOUN", ""), // asked for twice, read once
	})
	require.NoError(t, err)

	haus := domain.WordItem("de", "haus", "NOUN", "")
	t.Run("a stored lemma's tokens are its forms", func(t *testing.T) {
		require.ElementsMatch(t, []string{"Haus", "Hauser"}, forms[haus],
			"the corrected token reads under its decision's lemma and the excluded one contributes nothing")
	})
	t.Run("a corrected token's form belongs to the corrected identity", func(t *testing.T) {
		require.ElementsMatch(t, []string{"Gebaude"}, forms[domain.WordItem("de", "gebaude", "NOUN", "")])
	})
	t.Run("an identity the Corpus does not hold has no forms", func(t *testing.T) {
		require.Empty(t, forms[domain.WordItem("de", "katze", "NOUN", "")])
	})
}

// TestListStudyFrequencyFormsCountsOnlyVocabularyEvidence holds the floor's
// inputs to the candidate projection: a person-entity word without a correction
// and a separable verb particle contribute no surface, so their forms cannot
// lift the word over the floor (ADR 0148, ADR 0087).
func TestListStudyFrequencyFormsCountsOnlyVocabularyEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-frequency-evidence")
	require.NoError(t, err)

	const text = "Das ist Zirbelfarnhaus und Zirbelfarnwort."
	unitID := "epub-unit-v1:0:chapter"
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Frequency evidence", "study-frequency-evidence", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", text, 0, uint64(len(text))),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: unitID, Ordinal: 0, Text: text, Start: 0, End: int64(len(text)),
		Tokens: []concordanceToken{
			{Surface: "Das", Lemma: "der", Upos: "DET", Start: 0, End: 3},
			{Surface: "ist", Lemma: "sein", Upos: "AUX", Start: 4, End: 7},
			// Inside a person entity, so not vocabulary evidence (ADR 0148).
			{Surface: "Zirbelfarnhaus", Lemma: "zirbelfarn", Upos: "NOUN", Dependency: "obj", Start: 8, End: 22},
			{Surface: "und", Lemma: "und", Upos: "CCONJ", Start: 23, End: 26},
			// A separable verb particle, so not vocabulary evidence (ADR 0087).
			{Surface: "Zirbelfarnwort", Lemma: "zirbelfarn", Upos: "NOUN", Dependency: "compound:prt", Start: 27, End: 41},
		},
	}})
	var runID, corpusID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT r.id::text, r.corpus_id::text FROM analysis_runs r
 WHERE r.owner_id=$1 AND r.source_material_id=$2`, owner.ID, source.ID).Scan(&runID, &corpusID))
	_, err = store.Pool().Exec(ctx, `
INSERT INTO corpus_named_entities(owner_id, analysis_run_id, corpus_id, sentence_ordinal, first_word_ordinal, last_word_ordinal, type)
VALUES ($1,$2,$3,0,2,2,'person')`, owner.ID, runID, corpusID)
	require.NoError(t, err)
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, BuildVocabularyBrowseCountsTx(ctx, tx, owner.ID, book.ID, source.ID, runID, corpusID, "de"))
	require.NoError(t, tx.Commit(ctx))

	identity := domain.WordItem("de", "zirbelfarn", "NOUN", "")
	forms, err := store.ListStudyFrequencyForms(ctx, owner.ID, "de", []domain.StudyItem{identity})
	require.NoError(t, err)
	require.Empty(t, forms[identity], "an ineligible occurrence contributes no surface")

	// The ineligible surfaces are common in the table, so either one would lift
	// the word over the floor if the read returned it (spec #3375 Testing
	// Decisions: the test states its own numbers).
	table := domain.StudyFrequencyTable{
		"zirbelfarn":     2.7,
		"zirbelfarnhaus": 6.0,
		"zirbelfarnwort": 6.0,
	}
	require.True(t, domain.StudyFrequencyBelowFloor(identity, forms[identity], table),
		"only vocabulary evidence counts, so the ineligible surfaces cannot lift the word")
}

// TestListStudyFrequencyFormsCountsASurfaceOnAnyValidOccurrence holds that the
// read lists a surface when at least one of its occurrences is valid evidence,
// wherever it falls among the surface's other occurrences, and lists none when
// every occurrence is excluded or inside a person entity.
func TestListStudyFrequencyFormsCountsASurfaceOnAnyValidOccurrence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-frequency-any-valid")
	require.NoError(t, err)

	const text = "Haus Haus Hof Hof Hut Hut Hain Hain"
	unitID := "epub-unit-v1:0:chapter"
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Frequency any valid", "study-frequency-any-valid", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", text, 0, uint64(len(text))),
	})
	token := func(surface string, start int64) concordanceToken {
		return concordanceToken{Surface: surface, Lemma: "haus", Upos: "NOUN", Dependency: "obj", Start: start, End: start + int64(len(surface))}
	}
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: unitID, Ordinal: 0, Text: text, Start: 0, End: int64(len(text)),
		Tokens: []concordanceToken{
			token("Haus", 0), token("Haus", 5), // the first is excluded, the second is valid
			token("Hof", 10), token("Hof", 14), // both excluded
			token("Hut", 18), token("Hut", 22), // both inside a person entity
			token("Hain", 26), token("Hain", 31), // the second is in a person entity, the first is valid
		},
	}})
	var runID, corpusID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT r.id::text, r.corpus_id::text FROM analysis_runs r
 WHERE r.owner_id=$1 AND r.source_material_id=$2`, owner.ID, source.ID).Scan(&runID, &corpusID))
	for _, span := range [][2]int64{{0, 4}, {10, 13}, {14, 17}} {
		_, err = store.Pool().Exec(ctx, `
INSERT INTO occurrence_lemma_corrections
  (owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset, excluded)
VALUES ($1,$2,$3,$4,$5,$6,$7,true)`, owner.ID, book.ID, corpusID, runID, unitID, span[0], span[1])
		require.NoError(t, err)
	}
	_, err = store.Pool().Exec(ctx, `
INSERT INTO corpus_named_entities(owner_id, analysis_run_id, corpus_id, sentence_ordinal, first_word_ordinal, last_word_ordinal, type)
VALUES ($1,$2,$3,0,4,5,'person'), ($1,$2,$3,0,7,7,'person')`, owner.ID, runID, corpusID)
	require.NoError(t, err)
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, BuildVocabularyBrowseCountsTx(ctx, tx, owner.ID, book.ID, source.ID, runID, corpusID, "de"))
	require.NoError(t, tx.Commit(ctx))

	identity := domain.WordItem("de", "haus", "NOUN", "")
	forms, err := store.ListStudyFrequencyForms(ctx, owner.ID, "de", []domain.StudyItem{identity})
	require.NoError(t, err)
	require.Equal(t, []string{"Hain", "Haus"}, forms[identity])
}

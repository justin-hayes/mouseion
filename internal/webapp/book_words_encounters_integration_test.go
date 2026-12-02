//go:build integration

package webapp

import (
	"fmt"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// metMark is the row's "met N×" mark, or "" when the row has none.
func metMark(row string) string {
	for _, part := range strings.Split(row, "<small data-met>")[1:] {
		mark, _, _ := strings.Cut(part, "</small>")
		return mark
	}
	return ""
}

// placeEncounterSpan stores a Read span of the digest placed over the unit's
// half-open offsets in the Book's current analysis, and returns its id.
func placeEncounterSpan(t *testing.T, store *persistence.PostgresStore, owner, device, digest, runID, corpusID, unitID string, start, end int64) string {
	t.Helper()
	var id string
	require.NoError(t, store.Pool().QueryRow(t.Context(), `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
VALUES ($1, $2, $3, $4, $4, now(), 30)
RETURNING id::text`, owner, digest, device, fmt.Sprintf("/body/DocFragment[2]/body/p[%d]/text().0", start+1)).Scan(&id))
	_, err := store.Pool().Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
VALUES ($1, $2, $3, $4, $5, $6, 'exact', 'exact')`, id, runID, corpusID, unitID, start, end)
	require.NoError(t, err)
	return id
}

// analysisUnit is the corpus and first unit of the Book's current analysis.
func analysisUnit(t *testing.T, store *persistence.PostgresStore, owner, bookID string) (string, string) {
	t.Helper()
	var corpusID, unitID string
	require.NoError(t, store.Pool().QueryRow(t.Context(), `
SELECT ca.corpus_id::text, u.unit_id
  FROM current_analysis_identity ca
  JOIN source_material_units u ON u.owner_id = ca.owner_id AND u.source_material_id = ca.source_material_id AND u.snapshot_id = ca.snapshot_id
 WHERE ca.owner_id = $1 AND ca.book_id = $2
 ORDER BY u.unit_order
 LIMIT 1`, owner, bookID).Scan(&corpusID, &unitID))
	return corpusID, unitID
}

// buildWordListForRun publishes the word-list counts of the Book's analysis
// run, after leaving the owner with no other analysed Book, as the analysis
// does.
func buildWordListForRun(t *testing.T, store *persistence.PostgresStore, owner, language, bookID, sourceID, runID string) {
	t.Helper()
	_, err := store.Pool().Exec(t.Context(), `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id<>$2`, owner, bookID)
	require.NoError(t, err)
	var corpus string
	require.NoError(t, store.Pool().QueryRow(t.Context(), `SELECT corpus_id::text FROM analysis_runs WHERE owner_id=$1 AND id=$2`, owner, runID).Scan(&corpus))
	tx, err := store.Pool().Begin(t.Context())
	require.NoError(t, err)
	require.NoError(t, persistence.BuildVocabularyBrowseCountsTx(t.Context(), tx, owner, bookID, sourceID, runID, corpus, language))
	require.NoError(t, tx.Commit(t.Context()))
}

// copyAnalysisCorpus copies the old run's sentences and tokens into the new
// run's corpus, so a reanalysis shows the same text under a run of its own.
func copyAnalysisCorpus(t *testing.T, store *persistence.PostgresStore, owner, fromRun, toRun, toCorpus string) {
	t.Helper()
	_, err := store.Pool().Exec(t.Context(), `
INSERT INTO corpus_sentences (owner_id, analysis_run_id, corpus_id, unit_id, sentence_ordinal, sentence_text, start_offset, end_offset)
SELECT owner_id, $3, $4, unit_id, sentence_ordinal, sentence_text, start_offset, end_offset
  FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, owner, fromRun, toRun, toCorpus)
	require.NoError(t, err)
	_, err = store.Pool().Exec(t.Context(), `
INSERT INTO corpus_tokens (owner_id, language, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, surface, raw_lemma, canonical_lemma, upos, morphology, start_offset, end_offset, dependency, head, lexical_discriminator, headword)
SELECT owner_id, language, $3, $4, sentence_ordinal, token_ordinal, surface, raw_lemma, canonical_lemma, upos, morphology, start_offset, end_offset, dependency, head, lexical_discriminator, headword
  FROM corpus_tokens WHERE owner_id=$1 AND analysis_run_id=$2`, owner, fromRun, toRun, toCorpus)
	require.NoError(t, err)
}

// placeWholeUnit stores one Read span over the whole analysed unit.
func placeWholeUnit(t *testing.T, store *persistence.PostgresStore, owner, device, digest, runID, bookID string) string {
	t.Helper()
	corpusID, unitID := analysisUnit(t, store, owner, bookID)
	return placeEncounterSpan(t, store, owner, device, digest, runID, corpusID, unitID, 0, int64(len([]rune(lookupResolutionText))))
}

func TestWordListMarksTheWordsMetInTheBooksReading(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	s.buildWordList(t)

	assert.NotContains(t, s.words(t, ""), "met ", "nothing counts until a Read span is placed")

	// The first two sentences: Haus once, and mir in the last sentence not at all.
	corpusID, unitID := analysisUnit(t, s.store, s.alice.ID, s.book.ID)
	placeEncounterSpan(t, s.store, s.alice.ID, s.aliceDevice, lookupsDigest, s.runID, corpusID, unitID, 0, 66)

	page := s.words(t, "")
	assert.Equal(t, "met 1×", metMark(wordRow(page, "haus")))
	assert.Equal(t, "met 1×", metMark(wordRow(page, "alt")))
	assert.Empty(t, metMark(wordRow(page, "mir")), "a word outside the read text shows nothing")
}

func TestMetCountFollowsLemmaCorrectionsAndOccurrenceExclusions(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	s.buildWordList(t)
	placeWholeUnit(t, s.store, s.alice.ID, s.aliceDevice, lookupsDigest, s.runID, s.book.ID)

	page := s.words(t, "")
	assert.Equal(t, "met 2×", metMark(wordRow(page, "haus")), "Haus is in the text twice")

	// A confirmed correction of one occurrence moves that Encounter to the new identity.
	_, err := s.store.Pool().Exec(t.Context(), `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		SELECT t.owner_id, $2, t.corpus_id, t.analysis_run_id, s.unit_id, t.start_offset, t.end_offset, 'see', 'german', '1', false
		  FROM corpus_tokens t JOIN corpus_sentences s ON s.owner_id=t.owner_id AND s.analysis_run_id=t.analysis_run_id AND s.sentence_ordinal=t.sentence_ordinal
		 WHERE t.owner_id=$1 AND t.analysis_run_id=$3 AND t.surface='Haus' ORDER BY t.start_offset LIMIT 1`, s.alice.ID, s.book.ID, s.runID)
	require.NoError(t, err)
	s.buildWordList(t)
	corrected := s.words(t, "")
	assert.Equal(t, "met 1×", metMark(wordRow(corrected, "haus")))
	assert.Equal(t, "met 3×", metMark(wordRow(corrected, "see")), "the corrected occurrence joins See's own two")

	// An excluded occurrence gives no Encounter.
	_, err = s.store.Pool().Exec(t.Context(), `UPDATE occurrence_lemma_corrections SET canonical_lemma=NULL, normalization_profile=NULL, normalization_version=NULL, excluded=true WHERE owner_id=$1 AND book_id=$2`, s.alice.ID, s.book.ID)
	require.NoError(t, err)
	s.buildWordList(t)
	excluded := s.words(t, "")
	assert.Equal(t, "met 1×", metMark(wordRow(excluded, "haus")))
	assert.Equal(t, "met 2×", metMark(wordRow(excluded, "see")), "only See's own occurrences remain")
}

func TestUnlinkingADocumentRemovesItsMetCountsAndRelinkingRestoresThem(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	require.NoError(t, s.store.SetBookDisposition(t.Context(), s.alice.ID, s.book.ID, domain.BookDispositionToRead))
	s.buildWordList(t)
	s.pushUnlinked(t)
	placeWholeUnit(t, s.store, s.alice.ID, s.aliceDevice, lookupsDigest, s.runID, s.book.ID)
	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.book.ID))

	assert.Equal(t, "met 2×", metMark(wordRow(s.detail(t), "haus")))

	require.NoError(t, s.store.UnlinkDocument(t.Context(), s.alice.ID, s.book.ID, lookupsDigest))
	assert.Empty(t, metMark(wordRow(s.detail(t), "haus")), "the Book no longer reads them")

	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.book.ID))
	assert.Equal(t, "met 2×", metMark(wordRow(s.detail(t), "haus")), "unlinking moved no data")
}

func TestANewAnalysisRunIgnoresEarlierPlacements(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	s.buildWordList(t)
	span := placeWholeUnit(t, s.store, s.alice.ID, s.aliceDevice, lookupsDigest, s.runID, s.book.ID)

	newRun := s.reanalyse(t)
	var newCorpus string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT corpus_id::text FROM analysis_runs WHERE owner_id=$1 AND id=$2`, s.alice.ID, newRun).Scan(&newCorpus))
	copyAnalysisCorpus(t, s.store, s.alice.ID, s.runID, newRun, newCorpus)
	buildWordListForRun(t, s.store, s.alice.ID, "de", s.book.ID, s.source.ID, newRun)

	assert.NotContains(t, s.words(t, ""), "met ", "the earlier run's placements count for nothing")
	counts, err := s.store.BookEncounters(t.Context(), s.alice.ID, "de", s.book.ID)
	require.NoError(t, err)
	assert.Empty(t, counts)

	_, err = s.store.Pool().Exec(t.Context(), `
UPDATE read_span_placements SET analysis_run_id=$3, corpus_id=$4 WHERE read_span_id=$1 AND read_span_id IN (SELECT id FROM read_spans WHERE owner_id=$2)`, span, s.alice.ID, newRun, newCorpus)
	require.NoError(t, err)

	assert.Equal(t, "met 2×", metMark(wordRow(s.words(t, ""), "haus")), "a placement in the current run counts")
}

func TestWordListCountsEachMemberOfAMultiwordToken(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	// "zum" is written as one token but analysed as the two words zu + dem
	// sharing its span, as Stanza reports them. Both are eligible NOUNs here so
	// the test can see each member count; the written form itself is no token.
	const text = "Er geht zum Haus."
	fixture := analyzeBook(t, s, "encounter-multiword", "de", "Multiword", text, func(unitID string, req analyzer.AnalyzeRequest) analyzer.Result {
		at := func(start, end uint64) analyzer.SourceLocation {
			return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
		}
		word := func(surface, lemma, upos, dependency string, start, end uint64) analyzer.Token {
			return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: 1, Location: at(start, end)}
		}
		return analyzer.Result{SchemaVersion: "1.2.0", Language: req.Language, Sentences: []analyzer.Sentence{{
			Text: text, Location: at(0, uint64(len([]rune(text)))),
			Tokens: []analyzer.Token{
				word("Er", "er", "PRON", "nsubj", 0, 2),
				word("geht", "gehen", "VERB", "root", 3, 7),
				word("zu", "zu", "NOUN", "case", 8, 11),
				word("dem", "der", "NOUN", "det", 8, 11),
				word("Haus", "haus", "NOUN", "obl", 12, 16),
			},
			MultiwordTokens: []analyzer.MultiwordToken{{FirstWord: 2, LastWord: 3, WrittenForm: "zum", Location: at(8, 11)}},
		}},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "8"}}
	})
	digest := "encountermultiworddigest"
	_, err := s.store.Pool().Exec(t.Context(), `
INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`, s.alice.ID, digest, fixture.book.ID)
	require.NoError(t, err)
	buildWordListForRun(t, s.store, s.alice.ID, "de", fixture.book.ID, fixture.source.ID, fixture.runID)
	placeEncounterSpan(t, s.store, s.alice.ID, s.aliceDevice, digest, fixture.runID, fixture.corpusID, fixture.unitID, 0, int64(len([]rune(text))))

	page := getAs(t, s.h, bookDetailURL(fixture.book.ID), s.aliceCookies).Body.String()
	assert.Equal(t, "met 1×", metMark(wordRow(page, "zu")))
	assert.Equal(t, "met 1×", metMark(wordRow(page, "der")), "the second member counts too")
	assert.Equal(t, "met 1×", metMark(wordRow(page, "haus")))
}

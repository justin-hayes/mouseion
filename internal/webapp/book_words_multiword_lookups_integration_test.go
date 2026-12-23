//go:build integration

package webapp

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// multiwordLookupSetup analyses "Er geht zum Haus." with zum expanded to the
// two words zu and dem (lemma der) under one Multiword token, as Stanza reports
// them, and resolves the Lookups sent for it. firstUPOS is zu's part of speech:
// an ADP is no word, a NOUN is one (dem is a NOUN too, as in the other
// Multiword fixtures, so its identity can be seen), so the tests can have the first word with
// and without an identity.
func multiwordLookupSetup(t *testing.T, suffix string, firstUPOS domain.UPOS, lookups ...lookupJSON) *resolutionSetup {
	t.Helper()
	const text = "Er geht zum Haus."
	s := newLookupsSetup(t)
	fixture := analyzeBook(t, s, suffix, "de", "Multiword Lookups", text, func(unitID string, req analyzer.AnalyzeRequest) analyzer.Result {
		at := func(start, end uint64) analyzer.SourceLocation {
			return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
		}
		word := func(surface, lemma string, upos domain.UPOS, dependency string, start, end uint64) analyzer.Token {
			return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: 1, Location: at(start, end)}
		}
		return analyzer.Result{
			SchemaVersion: "1.2.0", Language: req.Language, Sentences: []analyzer.Sentence{{
				Text: text, Location: at(0, uint64(len([]rune(text)))),
				Tokens: []analyzer.Token{
					word("Er", "er", "PRON", "nsubj", 0, 2),
					word("geht", "gehen", "VERB", "root", 3, 7),
					word("zu", "zu", firstUPOS, "case", 8, 11),
					word("dem", "der", "NOUN", "det", 8, 11),
					word("Haus", "haus", "NOUN", "obl", 12, 16),
				},
				MultiwordTokens: []analyzer.MultiwordToken{{FirstWord: 2, LastWord: 3, WrittenForm: "zum", Location: at(8, 11)}},
			}},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "8"},
		}
	})
	setup := &resolutionSetup{lookupsSetup: s, book: fixture.book, source: fixture.source, runID: fixture.runID}
	setup.postAndResolve(t, lookups...)
	buildWordListForRun(t, s.store, s.alice.ID, fixture.book.ID, fixture.source.ID, fixture.runID)
	return setup
}

func zumLookup(at int64) lookupJSON {
	return lookupJSON{Digest: lookupsDigest, Word: "zum", Selection: "zum", ContextBefore: "Er geht", ContextAfter: "Haus.", LookedUpAt: at}
}

// TestVocabularyCountsAMultiwordLookupTowardsItsWordWithAnIdentity holds that a
// Lookup of zum, whose first word zu is no word, counts towards dem's identity
// (der) once, though it was looked up twice, and towards nothing for zu.
func TestVocabularyCountsAMultiwordLookupTowardsItsWordWithAnIdentity(t *testing.T) {
	t.Parallel()
	s := multiwordLookupSetup(t, "multiword-lookups-adp", "ADP",
		zumLookup(1790000001), zumLookup(1790000002),
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "Er geht zum", ContextAfter: ".", LookedUpAt: 1790000003})

	page := s.words(t, "")
	t.Run("the article counts once, though zum was looked up twice", func(t *testing.T) {
		require.Contains(t, wordRow(page, "der"), "looked up 1×")
	})
	t.Run("a function word is no row and counts towards nothing", func(t *testing.T) {
		require.Empty(t, wordRow(page, "zu"))
	})
	t.Run("a Lookup outside the token counts as before", func(t *testing.T) {
		require.Contains(t, wordRow(page, "haus"), "looked up 1×")
	})
	t.Run("one mark per looked-up word", func(t *testing.T) {
		require.Equal(t, 2, strings.Count(page, "looked up"))
	})
}

// TestVocabularyCountsAMultiwordLookupTowardsEachWordAndFollowsDecisions holds
// that a Lookup of zum counts once towards each of its two words, and that a
// confirmed Occurrence exclusion on the token's span changes what it counts
// towards, as it does on the Book's Lookups list.
func TestVocabularyCountsAMultiwordLookupTowardsEachWordAndFollowsDecisions(t *testing.T) {
	t.Parallel()
	s := multiwordLookupSetup(t, "multiword-lookups-noun", "NOUN", zumLookup(1790000001))
	before := s.words(t, "")
	t.Run("each word counts once", func(t *testing.T) {
		require.Contains(t, wordRow(before, "zu"), "looked up 1×")
		require.Contains(t, wordRow(before, "der"), "looked up 1×")
	})

	// A decision on the token's span applies to its first word (ADR 0150).
	_, err := s.store.Pool().Exec(t.Context(), `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		SELECT t.owner_id, $2, t.corpus_id, t.analysis_run_id, s.unit_id, t.start_offset, t.end_offset, NULL, NULL, NULL, true
		  FROM corpus_tokens t JOIN corpus_sentences s ON s.owner_id=t.owner_id AND s.analysis_run_id=t.analysis_run_id AND s.sentence_ordinal=t.sentence_ordinal
		 WHERE t.owner_id=$1 AND t.analysis_run_id=$3 AND t.surface='zu'`, s.alice.ID, s.book.ID, s.runID)
	require.NoError(t, err)
	buildWordListForRun(t, s.store, s.alice.ID, s.book.ID, s.source.ID, s.runID)
	excluded := s.words(t, "")
	t.Run("the excluded word counts towards nothing", func(t *testing.T) {
		require.NotContains(t, wordRow(excluded, "zu"), "looked up")
	})
	t.Run("the token's other word still counts", func(t *testing.T) {
		require.Contains(t, wordRow(excluded, "der"), "looked up 1×")
	})
}

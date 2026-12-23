//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wordRow is the HTML of the word list's row for the lemma (a NOUN), or "".
func wordRow(page, lemma string) string {
	for _, row := range strings.Split(page, "<tr ")[1:] {
		row, _, _ = strings.Cut(row, "</tr>")
		if strings.Contains(row, "term="+url.QueryEscape(lemma)+"&amp;upos=NOUN") {
			return row
		}
	}
	return ""
}

// buildWordList publishes the Book's word-list counts, as the analysis does.
func (s *resolutionSetup) buildWordList(t *testing.T) {
	t.Helper()
	// The word list waits for every analysed Book of the language: leave only this one.
	_, err := s.store.Pool().Exec(t.Context(), `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, s.alice.ID, s.aliceBook.ID)
	require.NoError(t, err)
	tx, err := s.store.Pool().Begin(t.Context())
	require.NoError(t, err)
	var corpus string
	require.NoError(t, tx.QueryRow(t.Context(), `SELECT corpus_id::text FROM analysis_runs WHERE id=$1`, s.runID).Scan(&corpus))
	require.NoError(t, persistence.BuildVocabularyBrowseCountsTx(t.Context(), tx, s.alice.ID, s.book.ID, s.source.ID, s.runID, corpus, "de"))
	require.NoError(t, tx.Commit(t.Context()))
}

// vocabularyBookWordsURL is the German Vocabulary list of one Book's words at
// query.
func vocabularyBookWordsURL(bookID string, query url.Values) string {
	values := vocabularyAddressValues(vocabularyAddress{Books: []string{bookID}})
	for key, list := range query {
		for _, value := range list {
			values.Add(key, value)
		}
	}
	return vocabularyURLFromValues("de", values)
}

// words serves the Book's words through Corpus Vocabulary with the Book
// selected, at the query suffix (for example "q=ha" or "").
func (s *resolutionSetup) words(t *testing.T, query string) string {
	t.Helper()
	values, err := url.ParseQuery(query)
	require.NoError(t, err)
	response := getAs(t, s.h, vocabularyBookWordsURL(s.book.ID, values), s.aliceCookies)
	require.Equal(t, http.StatusOK, response.Code)
	return response.Body.String()
}

func TestVocabularyMarksLookedUpWordsByEffectiveIdentity(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	status, body := s.postAsAlice(t, lookupBatchJSON(t,
		// Two Lookups of "Haus", at its two occurrences.
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "ging er nicht darauf ein. Das", ContextAfter: "am See ist alt. Berlin liegt", LookedUpAt: 1790000001},
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "Berlin liegt weit entfernt. Das", ContextAfter: "am See gefällt mir.", LookedUpAt: 1790000002},
		lookupJSON{Digest: lookupsDigest, Word: "Brücke", Selection: "Brücke", ContextBefore: "Über die", ContextAfter: "ging er nicht", LookedUpAt: 1790000003},
		// A proper noun has no word; an unresolvable Lookup counts for nothing.
		lookupJSON{Digest: lookupsDigest, Word: "Berlin", Selection: "Berlin", ContextBefore: "Das Haus am See ist alt.", ContextAfter: "liegt weit entfernt.", LookedUpAt: 1790000004},
		lookupJSON{Digest: lookupsDigest, Word: "Hund", Selection: "Hund", ContextBefore: "Der", ContextAfter: "bellt", LookedUpAt: 1790000005},
	))
	require.Equal(t, http.StatusOK, status, body)
	s.link(t)
	s.buildWordList(t)

	assert.NotContains(t, s.words(t, ""), "looked up", "nothing is tried until the job runs")

	s.resolve(t)
	page := s.words(t, "")
	assert.Contains(t, wordRow(page, "haus"), "looked up 2×")
	assert.Contains(t, wordRow(page, "brücke"), "looked up 1×")
	assert.NotEmpty(t, wordRow(page, "alt"))
	assert.NotContains(t, wordRow(page, "alt"), "looked up", "a word without Lookups shows nothing")
	assert.Equal(t, 2, strings.Count(page, "looked up"), "one mark per looked-up word")

	// The prefix filter keeps the marks of the rows it shows.
	filtered := s.words(t, "q=ha")
	assert.Contains(t, wordRow(filtered, "haus"), "looked up 2×")
	assert.NotContains(t, filtered, "looked up 1×")

	// A confirmed correction of one occurrence moves its Lookup to the new identity.
	_, err := s.store.Pool().Exec(t.Context(), `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		SELECT t.owner_id, $2, t.corpus_id, t.analysis_run_id, s.unit_id, t.start_offset, t.end_offset, 'see', 'german', '1', false
		  FROM corpus_tokens t JOIN corpus_sentences s ON s.owner_id=t.owner_id AND s.analysis_run_id=t.analysis_run_id AND s.sentence_ordinal=t.sentence_ordinal
		 WHERE t.owner_id=$1 AND t.analysis_run_id=$3 AND t.surface='Haus' ORDER BY t.start_offset LIMIT 1`, s.alice.ID, s.book.ID, s.runID)
	require.NoError(t, err)
	s.buildWordList(t)
	corrected := s.words(t, "")
	assert.Contains(t, wordRow(corrected, "haus"), "looked up 1×")
	assert.Contains(t, wordRow(corrected, "see"), "looked up 1×")

	// An excluded occurrence is not counted.
	_, err = s.store.Pool().Exec(t.Context(), `UPDATE occurrence_lemma_corrections SET canonical_lemma=NULL, normalization_profile=NULL, normalization_version=NULL, excluded=true WHERE owner_id=$1 AND book_id=$2`, s.alice.ID, s.book.ID)
	require.NoError(t, err)
	s.buildWordList(t)
	excluded := s.words(t, "")
	assert.Contains(t, wordRow(excluded, "haus"), "looked up 1×")
	assert.NotContains(t, wordRow(excluded, "see"), "looked up")
}

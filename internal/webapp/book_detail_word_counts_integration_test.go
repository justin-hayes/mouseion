//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type occurrenceSpan struct {
	unit       string
	start, end int64
}

// occurrenceSpans lists one Book's analysis tokens for a canonical lemma in
// reading order, each with the unit id its correction addresses.
func occurrenceSpans(t *testing.T, s *studyHarness, bookID, lemma string) []occurrenceSpan {
	t.Helper()
	var runID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`,
		s.owner.ID, bookID).Scan(&runID))
	rows, err := s.store.Pool().Query(s.ctx, `
SELECT cs.unit_id, t.start_offset, t.end_offset
  FROM corpus_tokens t
  JOIN corpus_sentences cs ON cs.owner_id=t.owner_id AND cs.analysis_run_id=t.analysis_run_id
   AND cs.corpus_id=t.corpus_id AND cs.sentence_ordinal=t.sentence_ordinal
 WHERE t.owner_id=$1 AND t.analysis_run_id=$2 AND t.canonical_lemma=$3
 ORDER BY t.sentence_ordinal, t.token_ordinal`, s.owner.ID, runID, lemma)
	require.NoError(t, err)
	defer rows.Close()
	var spans []occurrenceSpan
	for rows.Next() {
		var span occurrenceSpan
		require.NoError(t, rows.Scan(&span.unit, &span.start, &span.end))
		spans = append(spans, span)
	}
	require.NoError(t, rows.Err())
	return spans
}

// TestBookDetailCountsWordsByStudyState checks the Study-state counts shown on
// Book detail over real PostgreSQL: each state's word count, the total, a
// corrected lemma, an excluded occurrence, a word shared with another Book,
// filter independence, and every count link's Vocabulary total.
func TestBookDetailCountsWordsByStudyState(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "lesen", UPOS: "VERB", Occurrences: 3},
		testutil.CorpusWord{Lemma: "gehen", UPOS: "VERB", Occurrences: 3},
		testutil.CorpusWord{Lemma: "schule", UPOS: "NOUN", Occurrences: 4},
		testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "fenster", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "fahren", UPOS: "VERB", Occurrences: 1},
		testutil.CorpusWord{Lemma: "stadt", UPOS: "NOUN", Occurrences: 1},
	)
	// One fenster occurrence is corrected to heim and the fahren occurrence is
	// excluded, before the Book's Browse projection is rebuilt.
	var sourceID, runID, corpusID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT source_material_id::text, analysis_run_id::text, corpus_id::text
  FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, s.owner.ID, book.ID).Scan(&sourceID, &runID, &corpusID))
	fenster := occurrenceSpans(t, s, book.ID, "fenster")
	require.Len(t, fenster, 2)
	fahren := occurrenceSpans(t, s, book.ID, "fahren")
	require.Len(t, fahren, 1)
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
VALUES($1,$2,$3,$4,$5,$6,$7,'heim','de','1',false)`,
		s.owner.ID, book.ID, corpusID, runID, fenster[0].unit, fenster[0].start, fenster[0].end)
	require.NoError(t, err)
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,excluded)
VALUES($1,$2,$3,$4,$5,$6,$7,true)`,
		s.owner.ID, book.ID, corpusID, runID, fahren[0].unit, fahren[0].start, fahren[0].end)
	require.NoError(t, err)
	tx, err := s.store.Pool().Begin(s.ctx)
	require.NoError(t, err)
	// Rolled back when an assertion aborts before the commit; a no-op after it.
	testutil.Cleanup(t, "transaction", func() error { return txcleanup.Rollback(s.ctx, tx) })
	require.NoError(t, persistence.BuildVocabularyBrowseCountsTx(s.ctx, tx, s.owner.ID, book.ID, sourceID, runID, corpusID, "de"))
	require.NoError(t, tx.Commit(s.ctx))
	// Another Book contains the shared word stadt.
	s.seedBook("other", testutil.CorpusWord{Lemma: "stadt", UPOS: "NOUN", Occurrences: 1})

	// Introduce the five frequent words, then put one in each of the other
	// Study states: haus Mature, buch and schule In study, lesen Marked known,
	// gehen Discarded.
	require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", 5, s.clock.Now()))
	s.page()
	s.prepare("de")
	s.clearTodayPlan()
	s.introduceAllGotIt()
	s.makeMatureIn(book.LanguageTag, "haus", domain.MatureDays)
	_, err = s.store.MarkStudyWordsKnown(s.ctx, s.owner.ID, "de", []domain.StudyItem{
		domain.WordItem("de", "lesen", "VERB", ""),
	}, domain.StudyKnownMarkRow, s.clock.Now())
	require.NoError(t, err)
	discarded := s.word("gehen")
	_, err = s.store.DiscardStudyItem(s.ctx, s.owner.ID, domain.StudyDiscardRecord{
		ProgressID: discarded.ID, MaterialID: discarded.MaterialID,
		ExpectedReps: discarded.Memory.Reps, DiscardedAt: s.clock.Now(),
	})
	require.NoError(t, err)

	wantCounts := map[domain.VocabularyStudyState]int64{
		domain.VocabularyStudyNotIntroduced: 4,
		domain.VocabularyStudyInStudy:       2,
		domain.VocabularyStudyMature:        1,
		domain.VocabularyStudyMarkedKnown:   1,
		domain.VocabularyStudyDiscarded:     1,
	}
	page, err := s.store.ListVocabularyBrowsePage(s.ctx, s.owner.ID, "de", domain.VocabularyBrowseQuery{
		CurrentBookID: book.ID, Page: 1,
	})
	require.NoError(t, err)
	require.Equal(t, wantCounts, page.StudyStateCounts)
	assert.Equal(t, int64(9), page.ScopedInventoryTotal)

	detail := getAs(t, s.h, bookDetailURL(book.ID), s.cookies)
	require.Equal(t, http.StatusOK, detail.Code, detail.Body.String())
	body := detail.Body.String()
	assert.Contains(t, body, `<p class="book-words__lede numeric" data-lemma-count>9 lemmas</p>`)

	states := []struct {
		state, label string
		count        int64
	}{
		{"not-introduced", "Not yet introduced", 4},
		{"in-study", "In study", 2},
		{"mature", "Mature", 1},
		{"marked-known", "Marked known", 1},
		{"discarded", "Discarded", 1},
	}
	for _, want := range states {
		t.Run(want.label+" count links to Vocabulary", func(t *testing.T) {
			noun := "words"
			if want.count == 1 {
				noun = "word"
			}
			label := fmt.Sprintf("%s, %d %s", want.label, want.count, noun)
			href := fmt.Sprintf("/de/corpus/vocabulary?book=%s&amp;state=%s", book.ID, want.state)
			require.Contains(t, body, `<a href="`+href+`">`+label+`</a>`)
			list, err := s.store.ListVocabularyBrowsePage(s.ctx, s.owner.ID, "de", domain.VocabularyBrowseQuery{
				BookIDs: []string{book.ID}, StudyState: domain.VocabularyStudyState(want.state), Sort: "occurrences", Page: 1,
			})
			require.NoError(t, err)
			require.Equal(t, want.count, list.Total, "the %s count opens a Vocabulary list of that many words", want.state)
			require.Equal(t, wantCounts, list.StudyStateCounts, "the %s filter leaves the Study-state breakdown unchanged", want.state)
			require.Equal(t, int64(9), list.ScopedInventoryTotal, "the %s filter leaves the scoped total unchanged", want.state)
			linked := getAs(t, s.h, vocabularyURL("de", vocabularyAddress{Books: []string{book.ID}, State: want.state}), s.cookies)
			require.Equal(t, http.StatusOK, linked.Code, want.state)
			require.Equal(t, fmt.Sprintf("%d %s · Page 1 of 1 · %s", want.count, noun, want.label), vocabularyFilterHeadingText(linked.Body.String()))
		})
	}

	t.Run("filters leave the Study-state breakdown and scoped total unchanged", func(t *testing.T) {
		s.markStarted(t, book)
		cases := []struct {
			name      string
			query     domain.VocabularyBrowseQuery
			wantTotal int64
		}{
			{
				name:      "a prefix filter",
				query:     domain.VocabularyBrowseQuery{BookIDs: []string{book.ID}, Prefix: "hau", Sort: "occurrences", Page: 1},
				wantTotal: 1,
			},
			{
				name:      "a part-of-speech filter",
				query:     domain.VocabularyBrowseQuery{BookIDs: []string{book.ID}, UPOS: []string{"NOUN"}, Sort: "occurrences", Page: 1},
				wantTotal: 7,
			},
			{
				name:      "the Coming up filter",
				query:     domain.VocabularyBrowseQuery{CurrentBookID: book.ID, ReadingBookID: book.ID, Upcoming: true, Sort: "occurrences", Page: 1},
				wantTotal: -1,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				filtered, err := s.store.ListVocabularyBrowsePage(s.ctx, s.owner.ID, "de", tc.query)
				require.NoError(t, err)
				if tc.wantTotal >= 0 {
					require.Equal(t, tc.wantTotal, filtered.Total)
				}
				require.Equal(t, wantCounts, filtered.StudyStateCounts)
				require.Equal(t, int64(9), filtered.ScopedInventoryTotal)
			})
		}
	})

	// An old filtered Book word-list address moves to the same Vocabulary list.
	filtered := getAs(t, s.h, bookDetailURL(book.ID)+"?state=mature", s.cookies)
	require.Equal(t, http.StatusSeeOther, filtered.Code, filtered.Body.String())
	location := filtered.Header().Get("Location")
	assert.Equal(t, "/de/corpus/vocabulary?book="+book.ID+"&state=mature", location)
	vocabulary := getAs(t, s.h, location, s.cookies)
	require.Equal(t, http.StatusOK, vocabulary.Code, vocabulary.Body.String())
	assert.Equal(t, "1 word · Page 1 of 1 · Mature", vocabularyFilterHeadingText(vocabulary.Body.String()))
}

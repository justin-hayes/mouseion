//go:build integration

package webapp

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// encounterDevice creates a Device for the learner's seeded Read spans.
func (s *studyHarness) encounterDevice() string {
	s.t.Helper()
	device, err := s.store.CreateDevice(s.ctx, s.owner.ID, "Study encounters", "study-encounters", auth.DeviceKeyHash(auth.DeviceKey("study-encounters")))
	require.NoError(s.t, err)
	return device.ID
}

// placeBookReadSpan links the digest to the Book and stores one placed Read
// span over its whole first analysed unit, started at the given time.
func (s *studyHarness) placeBookReadSpan(device, digest string, book domain.Book, startedAt time.Time) {
	s.t.Helper()
	corpusID, unitID := analysisUnit(s.t, s.store, s.owner.ID, book.ID)
	var runID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, s.owner.ID, book.ID).Scan(&runID))
	var end int64
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT COALESCE(max(end_offset)+1, 1) FROM corpus_sentences
 WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND unit_id=$4`, s.owner.ID, runID, corpusID, unitID).Scan(&end))
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO document_links (owner_id, document_digest, book_id, how)
VALUES ($1, $2, $3, 'confirmed')
ON CONFLICT (owner_id, document_digest) DO UPDATE SET book_id = EXCLUDED.book_id`, s.owner.ID, digest, book.ID)
	require.NoError(s.t, err)
	var spanID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
VALUES ($1, $2, $3, $4, $4, $5, 30)
RETURNING id::text`, s.owner.ID, digest, device, "/body/DocFragment[1]/body/p[1]/text().0", startedAt).Scan(&spanID))
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
VALUES ($1, $2, $3, $4, 0, $5, 'exact', 'exact')`, spanID, runID, corpusID, unitID, end)
	require.NoError(s.t, err)
}

// prepareStudyBooks prepares the seeded Books' words, so the test controls what
// the batch holds.
func (s *studyHarness) prepareStudyBooks() {
	s.t.Helper()
	opened := getAs(s.t, s.h, "/de/study", s.cookies)
	require.Contains(s.t, []int{http.StatusOK, http.StatusSeeOther}, opened.Code)
	s.prepare("de")
	s.clearTodayPlan()
}

// A card shows its met line ("Met N× in your reading · last …") and its forms
// only after Show answer: the question side never hints at either. This is the
// card-content area's one end-to-end path (spec #3620).
func TestStudyCardShowsMetAcrossBooksOnlyAfterTheAnswer(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{
		capabilities: readyGerman(),
		idioms:       germanIdiomAvoidance(t, newFakeIdiomLookup(), false),
		dictionary:   germanFormsIndex(t),
	})
	first := s.seedBook("encounters-one", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	second := s.seedBook("encounters-two", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	s.prepareStudyBooks()
	s.take()
	s.clearBookReadText(t, first)
	s.clearBookReadText(t, second)
	card := s.currentCard()
	require.Equal(t, "haus", card.CanonicalLemma)

	question := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.NotContains(t, question, "data-study-encounters", "the line never hints at the answer")

	unmet := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.NotContains(t, unmet, "data-study-encounters", "a word met 0 times shows nothing")

	device := s.encounterDevice()
	last := s.clock.Now().Add(-2 * time.Hour)
	s.placeBookReadSpan(device, "studyencountersone", first, last.Add(-time.Hour))
	s.placeBookReadSpan(device, "studyencounterstwo", second, last)

	question = getAs(t, s.h, "/de/study", s.cookies).Body.String()
	back := strings.Index(question, `<div class="study-card__back" data-study-answer hidden>`)
	require.GreaterOrEqual(t, back, 0, "the answer side is rendered hidden")
	require.NotContains(t, question[:back], "data-study-encounters", "the question side never shows the met line")
	require.Contains(t, question[back:], "data-study-encounters", "the line is rendered hidden on the question page")
	require.NotContains(t, question[:back], "data-study-forms", "the question side never shows the forms")
	require.Contains(t, question[back:], "data-study-forms", "the forms are rendered hidden on the question page")
	require.Contains(t, question, "Met 5× in your reading · last 2 hours ago")

	answer := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, answer, "data-study-encounters")
	require.Contains(t, answer, "Met 5× in your reading · last 2 hours ago")
	require.Contains(t, answer, `<dd class="study-card__pos">Noun<span aria-hidden="true"> · </span><span class="study-card__forms" data-study-forms lang="de">das Haus, die Häuser</span></dd>`,
		"the answer side carries the dictionary forms the question side did not")
	require.Equal(t, 1, strings.Count(answer, dictionary.AttributionNotice), "the card credits Wiktionary once")

	stats, err := s.store.IdentityEncounters(s.ctx, s.owner.ID, []domain.LookupIdentity{
		{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"},
	})
	require.NoError(t, err)
	stat, ok := stats[domain.LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}]
	require.True(t, ok)
	require.Equal(t, int64(5), stat.Count)
	require.Equal(t, 2, stat.BookCount)
	require.True(t, stat.First.Equal(last.Add(-time.Hour)))
	require.True(t, stat.Last.Equal(last))
	require.Len(t, stat.OccurrenceLast, 5, "each occurrence keeps its own last time")
}

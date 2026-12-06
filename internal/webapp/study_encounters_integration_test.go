//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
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

// prepareStudyBooks waits until the seeded Books' words are prepared, so the
// test controls what the batch holds.
func (s *studyHarness) prepareStudyBooks() {
	s.t.Helper()
	require.Equal(s.t, http.StatusOK, getAs(s.t, s.h, "/de/study", s.cookies).Code)
	require.NoError(s.t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(s.t, "study River client", s.client.Stop)
	testutil.Eventually(s.t, 60*time.Second, "material to settle", func() (bool, string) {
		return s.settled()
	})
}

func TestStudyCardShowsMetAcrossBooksOnlyAfterTheAnswer(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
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
	require.Contains(t, question, "data-study-encounters", "the line is rendered hidden on the question page")
	require.Contains(t, question, "Met 5× in your reading · last 2 hours ago")

	answer := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, answer, "data-study-encounters")
	require.Contains(t, answer, "Met 5× in your reading · last 2 hours ago")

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

func TestIdiomCardNeverShowsTheMetLine(t *testing.T) {
	t.Parallel()
	s, _ := idiomTodayHarness(t)
	s.preparedIdiom()
	s.take()
	card := s.showIdiomCard()
	require.True(t, card.IsIdiom())

	answer := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.NotContains(t, answer, "data-study-encounters")
	require.NotContains(t, answer, "in your reading")
}

func TestSeededEncountersLeaveTheStudyScheduleUnchanged(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	beforeCard, beforeToday := s.currentCard(), s.today()
	require.Equal(t, 2, beforeToday.Remaining)

	var bookID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT id::text FROM books WHERE owner_id=$1 AND title=$2`, s.owner.ID, "Study reading").Scan(&bookID))
	device := s.encounterDevice()
	s.placeBookReadSpan(device, "studyscheduleunchanged", domain.Book{ID: bookID}, s.clock.Now().Add(-time.Hour))
	stats, err := s.store.IdentityEncounters(s.ctx, s.owner.ID, []domain.LookupIdentity{{
		Language: "de", CanonicalLemma: beforeCard.CanonicalLemma, UPOS: beforeCard.UPOS, LexicalDiscriminator: beforeCard.LexicalDiscriminator,
	}})
	require.NoError(t, err)
	require.NotEmpty(t, stats, "the seeded Read span gives Encounters")

	require.Equal(t, beforeCard, s.currentCard(), "the next card is unchanged after seeding Encounters")
	require.Equal(t, beforeToday, s.today(), "the day's reviews are unchanged after seeding Encounters")
}

func TestFluencyCardShowsMetOnlyAfterTheAnswer(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.matureHaus()
	s.openFluency()

	var bookID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT id::text FROM books WHERE owner_id=$1 AND title=$2`, s.owner.ID, "Study reading").Scan(&bookID))
	s.clearBookReadText(t, domain.Book{ID: bookID})
	device := s.encounterDevice()
	s.placeBookReadSpan(device, "studyfluencyencounters", domain.Book{ID: bookID}, s.clock.Now().Add(-time.Hour))

	question := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, question, `<div class="study-card__back" data-study-answer hidden>`, "the answer is rendered with the question")
	require.Contains(t, question, "data-study-encounters", "the line is rendered hidden on the question page")
	require.Contains(t, question, "Met 8× in your reading · last 1 hour ago")

	answer := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, answer, `id="fluency-card-heading"`)
	require.Contains(t, answer, "data-study-encounters")
	require.Contains(t, answer, "Met 8× in your reading · last 1 hour ago")
}

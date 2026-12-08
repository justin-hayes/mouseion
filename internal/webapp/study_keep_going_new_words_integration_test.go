//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// preparedWords seeds count ready German words and waits for their Study
// material, so a test can introduce more words than one batch holds.
func (s *studyHarness) preparedWords(count int) {
	s.t.Helper()
	words := make([]testutil.CorpusWord, 0, count)
	table := make(domain.StudyFrequencyTable, count)
	for i := range count {
		lemma := fmt.Sprintf("wort%02d", i)
		words = append(words, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: count - i})
		table[lemma] = domain.StudyFrequencyFloor + 2
	}
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": table}))
	s.seedBook("reading", words...)
	require.Equal(s.t, http.StatusOK, getAs(s.t, s.h, "/de/study", s.cookies).Code)
	require.NoError(s.t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(s.t, "study River client", s.client.Stop)
	testutil.Eventually(s.t, 60*time.Second, "material to settle", func() (bool, string) {
		return s.counts().Ready == count, "words are still being prepared"
	})
}

// declineNewWordBatch makes Today Done without introducing a word.
func (s *studyHarness) declineNewWordBatch() {
	s.t.Helper()
	s.page() // record the day's first offer
	response := s.post("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	require.Equal(s.t, http.StatusSeeOther, response.Code)
}

// unintroduced is the one word Keep going has introduced but not answered.
func (s *studyHarness) unintroduced() domain.StudyProgress {
	s.t.Helper()
	var found []domain.StudyProgress
	for _, item := range s.progress() {
		if domain.StudyNotYetIntroduced(item) {
			found = append(found, item)
		}
	}
	require.Len(s.t, found, 1)
	return found[0]
}

// keepGoingIntroduceAndGrade takes the new word the Keep going page introduces
// and answers it Got it, so the next pull can introduce another.
func (s *studyHarness) keepGoingIntroduceAndGrade() {
	s.t.Helper()
	page := s.keepGoingPage()
	require.Contains(s.t, page, "New word")
	introduced := s.unintroduced()
	form := s.keepGoingForm(introduced)
	form.Set("grade", "got-it")
	require.Equal(s.t, http.StatusSeeOther, s.post("/study/grades", form).Code)
}

// makeSeededReviewsMature turns seedReviews' words into Mature words, so they
// raise the forecast without becoming Early-review candidates.
func (s *studyHarness) makeSeededReviewsMature() {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET scheduled_days = 30 WHERE owner_id=$1 AND language='de' AND canonical_lemma LIKE 'seed%'`, s.owner.ID)
	require.NoError(s.t, err)
}

func TestStudyKeepGoingIntroducesANewWordOneAtATime(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.declineNewWordBatch()
	require.Empty(t, s.progress(), "declining introduces no word")
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: "2026-11-25", Offered: 1, Declined: 1}, s.ledger())

	page := s.keepGoingPage()
	assert.Contains(t, page, "New word", "a new word uses Today's introduction card")
	assert.Contains(t, page, "Already known", "an introduction offers Already known")
	introduced := s.unintroduced()
	assert.Equal(t, domain.StudyStateNew, introduced.Memory.State)
	assert.True(t, s.clock.Now().Equal(introduced.Memory.Due), "an introduction is due now")
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: "2026-11-25", Offered: 1, Declined: 1}, s.ledger(),
		"a Keep going introduction takes no batch slot")

	// Showing the answer re-reads the page; the introduction stays in Keep going.
	revealed := getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1", s.cookies)
	require.Equal(t, http.StatusOK, revealed.Code)
	assert.Contains(t, revealed.Body.String(), "Already known")
	assert.NotContains(t, revealed.Body.String(), "data-study-answer hidden", "the answer is shown")

	// A reload of the plain address stays in Keep going and does not introduce
	// a second word: the one card is Keep going's until it is answered.
	again := getAs(t, s.h, "/de/study/keep-going", s.cookies)
	require.Equal(t, http.StatusOK, again.Code)
	assert.Contains(t, again.Body.String(), `name="progress" value="`+introduced.ID+`"`)
	assert.Len(t, s.progress(), 1)
}

func TestStudyKeepGoingNewWordGotItIsDueNextStudyDay(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.declineNewWordBatch()
	s.keepGoingPage()
	introduced := s.unintroduced()
	taken := s.clock.Now()

	form := s.keepGoingForm(introduced)
	form.Set("grade", "got-it")
	response := s.post("/study/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "/de/study/keep-going")
	assert.NotContains(t, response.Header().Get("Location"), "batch=done", "Keep going has no batch summary")

	graded := s.progressByID(introduced.ID)
	assert.Equal(t, domain.StudyStateReview, graded.Memory.State)
	assert.True(t, domain.NextStudyDayStart(taken).Equal(graded.Memory.Due), "it is due when the next Study day starts")
}

func TestStudyKeepGoingNewWordAgainRepeatsWithinKeepGoing(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.declineNewWordBatch()
	s.keepGoingPage()
	introduced := s.unintroduced()

	form := s.keepGoingForm(introduced)
	form.Set("grade", "again")
	response := s.post("/study/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "/de/study/keep-going")
	assert.Equal(t, domain.StudyStateLearning, s.progressByID(introduced.ID).Memory.State)

	s.clock.Set(s.clock.Now().Add(2 * time.Minute))
	page := s.keepGoingPage()
	assert.Contains(t, page, `name="progress" value="`+introduced.ID+`"`, "the repeat comes back in Keep going")
	assert.Len(t, s.progress(), 1, "the due repeat is served before another new word")
}

func TestStudyKeepGoingNewWordAlreadyKnownEntersItMature(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.declineNewWordBatch()
	s.keepGoingPage()
	introduced := s.unintroduced()

	response := s.post("/study/already-known", s.keepGoingForm(introduced))
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/keep-going", response.Header().Get("Location"), "Already known stays in Keep going")

	known := s.progressByID(introduced.ID)
	assert.Equal(t, domain.StudyStateReview, known.Memory.State)
	assert.True(t, domain.IsStudyMature(known), "Mature at once")
	assert.Empty(t, s.reviewLog(introduced.ID), "never a grade")
}

func TestStudyKeepGoingAndBatchesShareTheNewWordAllowance(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedWords(30)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.declineNewWordBatch()

	// Keep going takes words one at a time; after eleven, one full batch still
	// fits the thirty-word allowance.
	for range 11 {
		s.keepGoingIntroduceAndGrade()
	}
	now := s.clock.Now()
	assert.Equal(t, 11, domain.StudyNewWordCount(s.progress(), now))
	assert.Contains(t, s.page(), "Learn these words", "a full batch still fits the allowance")

	s.take()
	s.gradeAll()
	assert.Equal(t, 21, domain.StudyNewWordCount(s.progress(), now), "the batch's words count too")
	assert.NotContains(t, s.page(), "Learn these words", "the day's new words are within one batch of the allowance")
}

func TestStudyBatchesCountAgainstKeepGoingNewWords(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedWords(30)
	s.clock.Set(berlinTime(t, 25, 9, 0))

	for range 3 {
		s.take()
		s.gradeAll()
	}
	now := s.clock.Now()
	assert.Equal(t, 30, domain.StudyNewWordCount(s.progress(), now), "three batches fill the allowance")

	page := s.keepGoingPage()
	assert.Contains(t, page, "Nothing worth studying now")
	assert.NotContains(t, page, "New word", "no new word is left under the cap")
	assert.Len(t, s.progress(), 30)
}

func TestStudyKeepGoingNewWordsStopAtTheBacklogBrake(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		reviews int
		words   int
	}{
		{"one batch under the first brake", 100, 10},
		{"none under the no-batch brake", 150, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newStudyHarness(t)
			s.preparedTwelve()
			s.clock.Set(berlinTime(t, 25, 9, 0))
			s.seedReviews(tc.reviews, berlinTime(t, 26, 9, 0))
			s.makeSeededReviewsMature()
			s.declineNewWordBatch()

			for range tc.words {
				s.keepGoingIntroduceAndGrade()
			}
			now := s.clock.Now()
			assert.Equal(t, tc.words, domain.StudyNewWordCount(s.progress(), now))
			page := s.keepGoingPage()
			assert.Contains(t, page, "Nothing worth studying now")
			assert.NotContains(t, page, "New word", "the brake stops new words")
		})
	}
}

func TestStudyKeepGoingMaintainingIntroducesNoNewWord(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.setStatus(domain.StudyStatusMaintaining)

	page := s.keepGoingPage()
	assert.Contains(t, page, "Nothing worth studying now")
	assert.NotContains(t, page, "New word", "Maintaining offers Early reviews only")
	assert.Empty(t, s.progress())
}

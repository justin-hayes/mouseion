//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyTodayOffersNoBatchUnderMaintainingOrPaused(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			s := newStudyHarness(t)
			s.preparedTwelve()
			s.clock.Set(berlinTime(t, 25, 9, 0))
			s.setStatus(status)

			page := s.page()
			assert.Contains(t, page, `id="study-status-line"`)
			assert.Contains(t, page, "This language is "+status.Label())
			assert.Contains(t, page, `<a href="/study">`, "the line links to the overview to change it")
			assert.NotContains(t, page, "Learn these words")
			assert.NotContains(t, page, `id="study-idle"`)
			assert.Zero(t, s.ledger().Offered, "no offer is recorded")
			assert.Contains(t, s.overviewDeRow(), "No new words ("+status.Label()+")")
			assert.NotContains(t, s.overviewDeRow(), "batches left")
		})
	}
}

func TestStudyTakeBatchIsRefusedWithAMessageUnderMaintainingAndPaused(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			s := newStudyHarness(t)
			s.preparedTwelve()
			s.clock.Set(berlinTime(t, 25, 9, 0))
			s.setStatus(status)

			response := s.post("/study/batches/take", url.Values{"language": {"de"}})
			require.Equal(t, http.StatusSeeOther, response.Code)
			location := response.Header().Get("Location")
			assert.Equal(t, "/de/study?take=refused", location)
			assert.Empty(t, s.progress(), "no word is introduced")
			assert.Zero(t, s.ledger().Taken)
			assert.Contains(t, getAs(t, s.h, location, s.cookies).Body.String(), "No batch was taken.")
		})
	}
}

func TestStudyTakeBatchIsRefusedUnderMaintainingOrPaused(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			s := newStudyHarness(t)
			s.matureHaus()
			s.setStatus(status)
			before := s.ledger()

			page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
			assert.Contains(t, page, `id="study-finished"`, "Today finishes after its reviews")
			assert.Contains(t, page, `id="study-status-line"`)
			assert.NotContains(t, page, "study-run-handoff")
			assert.NotContains(t, page, "Learn these words")

			response := s.post("/study/batches/take", url.Values{"language": {"de"}})
			location := response.Header().Get("Location")
			assert.Equal(t, "/de/study?take=refused", location)
			assert.Equal(t, before, s.ledger())
			assert.Contains(t, getAs(t, s.h, location, s.cookies).Body.String(), "No batch was taken.")
		})
	}
}

func TestStudyTakeRefusedMessageShowsWhileAReviewIsDue(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.page()
	s.take()
	s.setStatus(domain.StudyStatusMaintaining)

	page := getAs(t, s.h, "/de/study?take=refused", s.cookies).Body.String()
	assert.Contains(t, page, `id="study-card-heading"`, "a card is due")
	assert.Contains(t, page, "No batch was taken.")
}

func TestStudyABatchTakenBeforeMaintainingStillIntroducesItsWords(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.page()
	s.take()
	s.setStatus(domain.StudyStatusMaintaining)

	assert.Len(t, s.progress(), 10)
	s.gradeAll()
	for _, item := range s.progress() {
		assert.True(t, item.Graded(), "%s is introduced by its first answer", item.CanonicalLemma)
	}
	assert.NotContains(t, s.page(), "Learn these words")
}

func TestStudyWordsCarriedOverWaitUnderMaintainingAndLeadTheBatchOnReturningToAcquiring(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.page()
	s.take()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.setStatus(domain.StudyStatusMaintaining)

	page := s.page()
	assert.NotContains(t, page, "Learn these words")
	assert.Len(t, s.progress(), 10, "nothing more is introduced")
	assert.Contains(t, page, `id="study-status-line"`)
	assert.NotContains(t, page, `id="study-card-heading"`, "the carried-over words wait instead of being shown")

	s.setStatus(domain.StudyStatusAcquiring)
	assert.Contains(t, s.page(), "Learn these words", "the carried-over words lead the next batch")
}

func TestStudySwitchingBackToAcquiringTheSameDayKeepsTheEarlierLedgerAgainstTheCap(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.page()
	s.take()
	s.gradeAll()
	assert.Contains(t, s.overviewDeRow(), "2 batches left")

	s.setStatus(domain.StudyStatusMaintaining)
	assert.Contains(t, s.overviewDeRow(), "No new words (Maintaining)")
	s.setStatus(domain.StudyStatusAcquiring)
	assert.Contains(t, s.overviewDeRow(), "2 batches left", "the taken batch still counts against the cap")
	assert.Contains(t, s.page(), "Learn these words", "Today offers the batches the cap still allows")
	assert.Equal(t, 1, s.ledger().Taken)
}

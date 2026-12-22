package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestStudyForecastCountsReviewsDueOnTheNextStudyDayOrEarlier(t *testing.T) {
	now := berlin(11, 25, 21, 0)
	withdrawn := reviewWord("withdrawn", StudyStateReview, berlin(11, 26, 9, 0), berlin(11, 25, 8, 0))
	withdrawn.Withdrawn = true
	progress := []StudyProgress{
		reviewWord("tomorrow-early", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 8, 0)),
		reviewWord("tomorrow-evening", StudyStateReview, berlin(11, 26, 20, 0), berlin(11, 20, 8, 0)),
		reviewWord("tomorrow-last-minute", StudyStateReview, berlin(11, 27, 4, 59), berlin(11, 20, 8, 0)),
		reviewWord("overdue", StudyStateReview, berlin(11, 23, 8, 0), berlin(11, 20, 8, 0)),
		reviewWord("repeating-tonight", StudyStateLearning, berlin(11, 25, 21, 10), berlin(11, 25, 21, 0)),
		reviewWord("day-after", StudyStateReview, berlin(11, 27, 5, 0), berlin(11, 25, 8, 0)),
		reviewWord("untouched", StudyStateNew, berlin(11, 25, 20, 0), time.Time{}),
		withdrawn,
	}
	assert.Equal(t, 5, StudyForecast(progress, now))
}

func TestStudyForecastUsesTheSameDayBoundaryAsToday(t *testing.T) {
	// 03:00 on 26 November still belongs to the Study day that began on 25 November.
	now := berlin(11, 26, 3, 0)
	progress := []StudyProgress{
		reviewWord("a", StudyStateReview, berlin(11, 26, 4, 0), berlin(11, 20, 8, 0)),
		reviewWord("b", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 20, 8, 0)),
		reviewWord("c", StudyStateReview, berlin(11, 27, 4, 59), berlin(11, 20, 8, 0)),
		reviewWord("d", StudyStateReview, berlin(11, 27, 5, 0), berlin(11, 20, 8, 0)),
	}
	assert.Equal(t, 3, StudyForecast(progress, now), "the next Study day began at 05:00 on 26 November and ends at 05:00 on 27 November")
}

func TestStudyForecastCountsAlreadyKnownFirstReviewAsAnOrdinaryReview(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	next := NextStudyDayStart(now)
	alreadyKnown := reviewWord("already-known", StudyStateReview, next, now)
	alreadyKnown.Memory.ScheduledDays = MatureDays

	assert.Equal(t, 1, StudyForecast([]StudyProgress{alreadyKnown}, now), "an Already-known answer's first review is an ordinary review in the forecast")
}

func TestStudyForecastOmitsARecognitionOnlyHeldWord(t *testing.T) {
	now := berlin(11, 25, 21, 0)
	marked := reviewWord("marked", StudyStateReview, berlin(11, 26, 9, 0), berlin(11, 20, 9, 0))
	marked.Held = true
	marked.RecognitionOnlyHold = true

	assert.Equal(t, 0, StudyForecast([]StudyProgress{marked}, now), "a Marked known word gets no recognition reviews, so it is not forecast")
}

package webapp

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// readingStudyTodayState is which line the Study today panel shows.
type readingStudyTodayState int

const (
	// readingStudyReviewsDue: reviews are due in the next language.
	readingStudyReviewsDue readingStudyTodayState = iota
	// readingStudyNewWords: reviews are done and New-word batches are left.
	readingStudyNewWords
	// readingStudyContinue: reviews are done and the only work is a batch taken
	// earlier and not yet introduced.
	readingStudyContinue
	// readingStudyDone: Acquiring or Maintaining languages exist and none has
	// work left today.
	readingStudyDone
	// readingStudyUnavailable: the due counts could not be read, so what is left
	// cannot be told.
	readingStudyUnavailable
)

// readingStudyTodayView is Reading's Study today panel. Nil on the page means
// the panel is hidden.
type readingStudyTodayView struct {
	State readingStudyTodayState
	// Language and Label name the Study run's next language; empty for the
	// done and unavailable states.
	Language, Label string
	// Count is the reviews due or the New-word batches left.
	Count int
}

// readingStudyToday builds the panel from the shared Study summary. It reads
// the New-word batches left for the next language only. It is a degraded
// capability, never a failure of Reading: any error is logged and the panel is
// hidden.
func (h *Handler) readingStudyToday(r *http.Request, owner string, now time.Time) *readingStudyTodayView {
	if h.services.Store.Study == nil {
		return nil
	}
	plan, err := h.studyRunPlanFor(r, owner, now)
	if err != nil {
		log.Printf("mouseion: read the Study plan for Reading: %v", err)
		return nil
	}
	if !plan.hasActiveLanguage() {
		return nil
	}
	if plan.DueErr != nil {
		log.Printf("mouseion: count study reviews due: %v", plan.DueErr)
		return &readingStudyTodayView{State: readingStudyUnavailable}
	}
	summary, ok, err := plan.nextSummary(func(language string, status domain.StudyStatus) (int, error) {
		return h.studyOverviewBatchesLeft(r, owner, language, status, now)
	})
	if err != nil {
		log.Printf("mouseion: read the New-word batches left for Reading: %v", err)
		return nil
	}
	return readingStudyTodayOf(summary, ok)
}

// readingStudyTodayOf maps the shared summary to the panel's state. No summary
// (ok false) is no work left in any language.
func readingStudyTodayOf(summary studyNextSummary, ok bool) *readingStudyTodayView {
	if !ok {
		return &readingStudyTodayView{State: readingStudyDone}
	}
	view := &readingStudyTodayView{Language: summary.Language, Label: summary.Label}
	switch {
	case summary.Due > 0:
		view.State, view.Count = readingStudyReviewsDue, summary.Due
	case summary.BatchesLeft > 0:
		view.State, view.Count = readingStudyNewWords, summary.BatchesLeft
	default:
		view.State = readingStudyContinue
	}
	return view
}

// hasFigure is whether the panel names a count.
func (v readingStudyTodayView) hasFigure() bool {
	return v.State == readingStudyReviewsDue || v.State == readingStudyNewWords
}

// figure is the count's number.
func (v readingStudyTodayView) figure() string {
	return strconv.Itoa(v.Count)
}

// figureLabel names the count.
func (v readingStudyTodayView) figureLabel() string {
	switch {
	case v.State == readingStudyReviewsDue && v.Count == 1:
		return "review due"
	case v.State == readingStudyReviewsDue:
		return "reviews due"
	case v.Count == 1:
		return "batch left"
	default:
		return "batches left"
	}
}

// status is the panel's one-line status.
func (v readingStudyTodayView) status() string {
	switch v.State {
	case readingStudyReviewsDue:
		return "Reviews are waiting. New words follow once they are done."
	case readingStudyNewWords:
		return "Reviews are done for today. New words are waiting."
	case readingStudyContinue:
		return "Reviews are done for today. A batch of new words is waiting to be finished."
	case readingStudyUnavailable:
		return "Study counts are unavailable right now."
	default:
		return fmt.Sprintf("Nothing is left to study today. The next Study day starts at %d:00.", domain.StudyDayStartHour)
	}
}

// href is where Start studying goes: the next language's Today inside a Study
// run, or the Study overview when the counts are unavailable. The done state
// has no action.
func (v readingStudyTodayView) href() string {
	switch v.State {
	case readingStudyDone:
		return ""
	case readingStudyUnavailable:
		return "/study"
	default:
		return studyRun{On: true}.todayPath(v.Language)
	}
}

// stateName is a stable name for the state, for tests and the page's markup.
func (v readingStudyTodayView) stateName() string {
	switch v.State {
	case readingStudyReviewsDue:
		return "reviews-due"
	case readingStudyNewWords:
		return "new-words"
	case readingStudyContinue:
		return "continue"
	case readingStudyUnavailable:
		return "unavailable"
	default:
		return "done"
	}
}

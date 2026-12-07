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
	if !plan.hasAcquiringOrMaintaining() {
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
	view := readingStudyTodayOf(summary, ok)
	if view.State == readingStudyNewWords {
		// Words taken earlier and not yet introduced are what Today shows first,
		// whatever batches are left, so the panel continues them instead.
		progress, err := h.services.Store.Study.ListStudyProgress(r.Context(), owner, summary.Language)
		if err != nil {
			log.Printf("mouseion: read the Study progress for Reading: %v", err)
			return nil
		}
		if len(domain.StudyUnintroduced(progress, now)) > 0 {
			view.State = readingStudyContinue
		}
	}
	return view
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

// readingStudyTodayText is what the panel says and where it leads, derived in
// one place so the three never disagree about a state.
type readingStudyTodayText struct {
	// Name is a stable name for the state, for the page's markup and tests.
	Name string
	// Status is the one-line status.
	Status string
	// Href is where Start studying goes: the next language's Today inside a
	// Study run, or the Study overview when the counts are unavailable. It is
	// empty when nothing is left, which has no action.
	Href string
}

// text is the panel's name, status line and action for its state.
func (v readingStudyTodayView) text() readingStudyTodayText {
	switch v.State {
	case readingStudyReviewsDue:
		return readingStudyTodayText{"reviews-due", "Reviews are waiting.", studyRun{On: true}.todayPath(v.Language)}
	case readingStudyNewWords:
		return readingStudyTodayText{"new-words", "Reviews are done for today. New words are waiting.", studyRun{On: true}.todayPath(v.Language)}
	case readingStudyContinue:
		return readingStudyTodayText{"continue", "Reviews are done for today. A batch of new words is waiting to be finished.", studyRun{On: true}.todayPath(v.Language)}
	case readingStudyUnavailable:
		return readingStudyTodayText{"unavailable", "Study counts are unavailable right now.", "/study"}
	default:
		return readingStudyTodayText{"done", fmt.Sprintf("Nothing is left to study today. The next Study day starts at %d:00.", domain.StudyDayStartHour), ""}
	}
}

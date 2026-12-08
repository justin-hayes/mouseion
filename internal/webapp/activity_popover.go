package webapp

import (
	"fmt"
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// The Background activity popover (doc/design/redesign/designs/
// ActivityInline.dc.html) opens from the header's pill on wide screens. It
// lists the same Books, states, steps and actions as the Activity page, in
// compact rows.

const (
	// activityPopoverReadyWindow is how long a Book that became ready stays
	// in the popover.
	activityPopoverReadyWindow = 24 * time.Hour
	// activityPopoverReadyLimit caps the ready rows.
	activityPopoverReadyLimit = 3
)

// activityPopoverStepLabels name the three preparation steps as they are
// going on, in the Activity page's order.
var activityPopoverStepLabels = [3]string{"Getting the book file", "Analysing text", "Finishing"}

// activityPopover is what the open popover lists at Now.
type activityPopover struct {
	Now time.Time
	// Preparing are the Books being prepared, as Activity's In progress.
	Preparing []activityBook
	// Attention are the Books that need the learner, as Activity's Needs your
	// attention.
	Attention []activityBook
	// Ready are the Books that became ready in the last 24 hours, newest
	// first, at most three.
	Ready []activityPopoverReady
}

// activityPopoverReady is a Book that became ready to read, and when.
type activityPopoverReady struct {
	Book activityBook
	At   time.Time
}

// Empty reports a popover with no row.
func (p activityPopover) Empty() bool {
	return len(p.Preparing) == 0 && len(p.Attention) == 0 && len(p.Ready) == 0
}

// newActivityPopover slices the Activity page's view: its Needs your
// attention and In progress Books as they are, and the Done Books still in
// Reading that became ready within the last day.
func newActivityPopover(view activityView) activityPopover {
	popover := activityPopover{Now: view.Now, Preparing: view.InProgress, Attention: view.Attention}
	for _, entry := range view.Done {
		if entry.State.Group == domain.BookStateUnavailable {
			// An Unavailable Book never becomes ready to read.
			continue
		}
		if at, ok := activityReadyAt(entry); ok && view.Now.Sub(at) <= activityPopoverReadyWindow {
			popover.Ready = append(popover.Ready, activityPopoverReady{Book: entry, At: at})
		}
	}
	slices.SortStableFunc(popover.Ready, func(a, b activityPopoverReady) int { return b.At.Compare(a.At) })
	popover.Ready = popover.Ready[:min(len(popover.Ready), activityPopoverReadyLimit)]
	return popover
}

// activityReadyAt is when a Book in Reading became ready to read: the end of
// its newest completed preparation job. A device-file generation runs after
// the Book is readable, so it never moves that moment.
func activityReadyAt(entry activityBook) (time.Time, bool) {
	if !entry.InReading() {
		return time.Time{}, false
	}
	for _, job := range entry.Jobs {
		if job.Kind == domain.BookPreparationKindClassicalGeneration {
			continue
		}
		if job.Lifecycle == domain.JobLifecycleCompleted && job.FinishedAt != nil {
			return *job.FinishedAt, true
		}
	}
	return time.Time{}, false
}

// activityPopoverStepLine is a preparing Book's line: "Analysing text · step 2
// of 3", with the step's real percent where the job reports one. A Book that
// has not started says so and has no percent.
func activityPopoverStepLine(entry activityBook) (line string, percent *int) {
	current := activityCurrentStep(entry)
	if current < 0 {
		return "Waiting to start", nil
	}
	return fmt.Sprintf("%s · step %d of %d", activityPopoverStepLabels[current], current+1, len(activityPopoverStepLabels)), activityStepPercent(entry, current)
}

// activityPopoverPercent is a percent as the row shows it.
func activityPopoverPercent(percent int) string { return fmt.Sprintf("%d%%", percent) }

// activityPopoverBarFill is a progress bar's filled width.
func activityPopoverBarFill(percent int) string { return fmt.Sprintf("width:%d%%", percent) }

// activityPopoverCouldNotPrepare reports a state that reads "couldn't be
// prepared": a failure a retry fixes or only a new file does.
func activityPopoverCouldNotPrepare(state domain.BookState) bool {
	if state.Condition == domain.ConditionReanalysisFailed {
		// The Book stays readable; only its update failed.
		return false
	}
	return state.Group == domain.BookStateRetry || state.Group == domain.BookStateDeadEnd
}

// activityPopoverStatePhrase follows the Book's title: "couldn't be
// prepared" for a failure, otherwise the state phrase Activity shows.
func activityPopoverStatePhrase(state domain.BookState) string {
	if activityPopoverCouldNotPrepare(state) {
		return "couldn't be prepared"
	}
	return bookStatePhrase(state.Condition)
}

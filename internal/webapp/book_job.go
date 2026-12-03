package webapp

import (
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// bookJobTakingLongLabel names a running Book job past its kind's stuck
// threshold.
const bookJobTakingLongLabel = "Taking longer than usual"

// Orphaned analysis runs stopped unexpectedly: their River work is gone.
const (
	bookJobOrphanedRunningReason = "The analysis job disappeared partway through."
	bookJobOrphanedQueuedReason  = "The analysis job disappeared before it started."
)

// bookJobStoppedUnexpectedlyLabel names an orphaned analysis run.
const bookJobStoppedUnexpectedlyLabel = "Analysis stopped unexpectedly"

// bookJobMaybeStuckStatus is the needs-action status of a Book job that may be
// stuck at now: an orphaned run, which offers Restart, or a running job past
// its kind's threshold, which offers no action. The label carries no closing
// period; the description is a full sentence.
func bookJobMaybeStuckStatus(job domain.ActiveJob, now time.Time) (label, description string, ok bool) {
	if !job.MaybeStuck(now) {
		return "", "", false
	}
	if job.Orphaned {
		if job.Running() {
			return bookJobStoppedUnexpectedlyLabel, bookJobOrphanedRunningReason, true
		}
		return bookJobStoppedUnexpectedlyLabel, bookJobOrphanedQueuedReason, true
	}
	duration, _ := job.Kind.Duration()
	return bookJobTakingLongLabel, "Usually takes " + duration.Typical + ".", true
}

// bookJobActivityNote says how long the Book's job has been queued or running,
// relative to now, and, once a running job reaches its kind's threshold, that
// it is taking longer than usual and how long it usually takes. The subject
// names the work, such as "Analysis". A job whose start was not read keeps the
// plain state sentence. An orphaned run says it stopped unexpectedly instead.
func bookJobActivityNote(subject string, job domain.ActiveJob, now time.Time) string {
	if job.Orphaned {
		reason := bookJobOrphanedQueuedReason
		if job.Running() {
			reason = bookJobOrphanedRunningReason
		}
		return subject + " stopped unexpectedly. " + reason
	}
	state := "queued"
	if job.Running() {
		state = "running"
	}
	elapsed, known := job.Elapsed(now)
	if !known {
		return subject + " " + state + "."
	}
	note := fmt.Sprintf("%s %s for %s.", subject, state, bookJobElapsedLabel(elapsed))
	if job.TakingLong(now) {
		duration, _ := job.Kind.Duration()
		note += " " + bookJobTakingLongLabel + " · Usually takes " + duration.Typical + "."
	}
	return note
}

// bookJobElapsedLabel is a relative duration in whole minutes: "under a
// minute", "12 min", or "3 h 12 min".
func bookJobElapsedLabel(elapsed time.Duration) string {
	minutes := int(elapsed / time.Minute)
	switch {
	case minutes < 1:
		return "under a minute"
	case minutes < 60:
		return fmt.Sprintf("%d min", minutes)
	case minutes%60 == 0:
		return fmt.Sprintf("%d h", minutes/60)
	default:
		return fmt.Sprintf("%d h %d min", minutes/60, minutes%60)
	}
}

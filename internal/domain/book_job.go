package domain

import "time"

// BookJobKind names the durable work a Book waits on while it is not yet
// readable: its EPUB acquisition, its Classical preparation, or its analysis.
type BookJobKind string

const (
	BookJobNone                 BookJobKind = ""
	BookJobAnalysis             BookJobKind = "analysis"
	BookJobEPUBAcquisition      BookJobKind = "epub-acquisition"
	BookJobClassicalPreparation BookJobKind = "classical-preparation"
)

// BookJobDuration is how long one kind of Book job usually runs, as learner
// copy, and how long it may run before Reading says it is taking longer than
// usual.
type BookJobDuration struct {
	// Typical completes the sentence "Usually takes …".
	Typical string
	// StuckAfter is the running time from which the job is taking longer than
	// usual. Queued time never counts: every Book job queue has one worker, so
	// waiting behind another Book is normal.
	StuckAfter time.Duration
}

// bookJobDurations is the one table of typical durations and stuck
// thresholds. Each value is drawn from the evidence its comment cites; tune it
// here when new evidence arrives.
var bookJobDurations = map[BookJobKind]BookJobDuration{
	// One full analysis of a 293k-token novel took 567 s in local production
	// data, so a Book usually takes about 10 minutes. The River job timeout is
	// 30 minutes; twice the typical duration leaves room for a long Book
	// before the timeout settles it.
	BookJobAnalysis: {Typical: "about 10 minutes", StuckAfter: 20 * time.Minute},
	// An EPUB acquisition took 0.4 s in local production data; the job timeout
	// is 10 minutes. Two minutes is far past any healthy acquisition.
	BookJobEPUBAcquisition: {Typical: "under a minute", StuckAfter: 2 * time.Minute},
	// No Classical preparation history exists yet; the job timeout is 10
	// minutes. A few minutes is the owner's estimate, and five minutes running
	// is past it.
	BookJobClassicalPreparation: {Typical: "a few minutes", StuckAfter: 5 * time.Minute},
}

// Duration reports the kind's typical duration and stuck threshold, or
// ok=false for no job.
func (k BookJobKind) Duration() (BookJobDuration, bool) {
	duration, ok := bookJobDurations[k]
	return duration, ok
}

// ActiveJob is the Book job that is queued or running, with when it entered
// that state. The zero value is no active job.
type ActiveJob struct {
	Kind  BookJobKind
	State JobLifecycleState
	// Since is when the job was queued, or when it started running. It is zero
	// when persistence did not read it.
	Since time.Time
	// Orphaned reports an analysis run that is queued or running while its
	// River work is gone: no River job for the run is in a live state. It can
	// only be restarted.
	Orphaned bool
}

// Active reports a queued or running Book job.
func (j ActiveJob) Active() bool {
	return j.Kind != BookJobNone && j.State.Active()
}

// Running reports a job that has started.
func (j ActiveJob) Running() bool {
	return j.Active() && j.State == JobLifecycleRunning
}

// Elapsed is how long the job has been queued or running at now. It is
// ok=false when the start is unknown; a clock behind Since reports zero.
func (j ActiveJob) Elapsed(now time.Time) (time.Duration, bool) {
	if !j.Active() || j.Since.IsZero() {
		return 0, false
	}
	return max(now.Sub(j.Since), 0), true
}

// TakingLong reports a running job whose running time at now has reached its
// kind's stuck threshold. A queued job never takes long by elapsed time
// alone, and an orphaned run is reported as orphaned instead.
func (j ActiveJob) TakingLong(now time.Time) bool {
	if !j.Running() || j.Orphaned {
		return false
	}
	duration, ok := j.Kind.Duration()
	if !ok {
		return false
	}
	elapsed, known := j.Elapsed(now)
	return known && elapsed >= duration.StuckAfter
}

// MaybeStuck reports an orphaned run or a job taking longer than usual at
// now. Either needs the learner's action, though only an orphaned run offers
// one (Restart).
func (j ActiveJob) MaybeStuck(now time.Time) bool {
	return (j.Active() && j.Orphaned) || j.TakingLong(now)
}

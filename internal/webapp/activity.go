package webapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// activityPath is the Activity page: what Mouseion is doing in the background
// for the learner's Books (doc/design/redesign/designs/Activity.dc.html). It
// replaces /jobs and /jobs/{id}, which redirect here.
const activityPath = "/activity"

// activityDoneParam selects the Done section's window: absent for the last
// seven days, "all" for every finished Book.
const (
	activityDoneParam = "done"
	activityDoneAll   = "all"
)

// activityDoneWindow is how far back the Done section reaches by default.
const activityDoneWindow = 7 * 24 * time.Hour

// activityBook is one Book on the Activity page: its state, when it is still
// in Reading, and its preparation jobs, newest first.
type activityBook struct {
	// Key identifies the Book on the page: its id, or the title of jobs whose
	// Book no longer resolves.
	Key   string
	Title string
	// Book is the Book in Reading; nil for a Book that has left Reading.
	Book  *domain.MyBook
	State domain.BookState
	Jobs  []domain.BookPreparationJob
}

// InReading reports a Book that is still in Reading, so it links to its page.
func (b activityBook) InReading() bool { return b.Book != nil }

// Author is the Book's author, empty when unknown or no longer in Reading.
func (b activityBook) Author() string {
	if b.Book == nil {
		return ""
	}
	return strings.TrimSpace(b.Book.Book.Author)
}

// Language is the Book's language tag, empty when unknown or no longer in
// Reading.
func (b activityBook) Language() string {
	if b.Book == nil {
		return ""
	}
	return strings.TrimSpace(b.Book.Book.LanguageTag)
}

// OriginalTitle is a Classical Book's title in its own language, empty for
// other Books and for a Book no longer in Reading.
func (b activityBook) OriginalTitle() string {
	if b.Book == nil || b.Book.ReadingUnit == nil {
		return ""
	}
	return strings.TrimSpace(b.Book.ReadingUnit.OriginalTitle)
}

// latestActivity is when the Book's newest job last changed: its finish, else
// its creation. A Book with no jobs has none.
func (b activityBook) latestActivity() time.Time {
	var latest time.Time
	for _, job := range b.Jobs {
		at := job.CreatedAt
		if job.FinishedAt != nil {
			at = *job.FinishedAt
		}
		if at.After(latest) {
			latest = at
		}
	}
	return latest
}

// activityView is the Activity page at Now: the Books that need the learner,
// the Books being prepared, and the Books whose preparation finished.
type activityView struct {
	Now        time.Time
	Attention  []activityBook
	InProgress []activityBook
	Done       []activityBook
	// DoneAll shows every finished Book instead of the last seven days.
	DoneAll bool
	// DoneHidden counts the finished Books older than the window.
	DoneHidden int
	// Ready are the languages the NLP service reports ready for dependency
	// parsing, so a failed analysis in one of them offers Retry.
	Ready domain.ReadyLanguages
	// CatalogCode is the Classical catalog's stable failure code while
	// preparing and adding Classical works is blocked.
	CatalogCode string
}

// Empty reports a page with nothing to show.
func (v activityView) Empty() bool {
	return len(v.Attention) == 0 && len(v.InProgress) == 0 && len(v.Done) == 0 && v.DoneHidden == 0 && v.CatalogCode == ""
}

// newActivityView sorts every Book in Reading by its state at now, attaches
// its jobs, and lists the Books that left Reading by their jobs alone. A Book
// that needs action is under Needs attention and a Book in the Wait group
// under In progress, whether or not it has a job; any other Book is Done once
// it has a job, newest first, within the last seven days unless all is set.
func newActivityView(books []domain.MyBook, jobs []domain.BookPreparationJob, now time.Time, all bool, ready domain.ReadyLanguages) activityView {
	view := activityView{Now: now, DoneAll: all, Ready: ready}
	byKey := map[string][]domain.BookPreparationJob{}
	var order []string
	for _, job := range jobs {
		key := activityJobKey(job)
		if _, seen := byKey[key]; !seen {
			order = append(order, key)
		}
		byKey[key] = append(byKey[key], job)
	}
	var done []activityBook
	for i := range books {
		book := books[i]
		entry := activityBook{Key: book.Book.ID, Title: myBookDisplayTitle(book), Book: &book, State: domain.ClassifyBookState(book, now, ready), Jobs: byKey[book.Book.ID]}
		delete(byKey, book.Book.ID)
		switch {
		case entry.State.NeedsAction():
			view.Attention = append(view.Attention, entry)
		case entry.State.Group.Preparing() || activityActiveRow(entry.Jobs) != nil:
			// A readable Book with a live job is still being prepared: the
			// header counts it, so In progress lists it.
			view.InProgress = append(view.InProgress, entry)
		case len(entry.Jobs) > 0:
			done = append(done, entry)
		}
	}
	for _, key := range order {
		if rows, ok := byKey[key]; ok {
			done = append(done, activityBook{Key: key, Title: activityJobTitle(rows[0]), Jobs: rows})
		}
	}
	slices.SortStableFunc(done, func(a, b activityBook) int { return b.latestActivity().Compare(a.latestActivity()) })
	for _, entry := range done {
		if !all && now.Sub(entry.latestActivity()) > activityDoneWindow {
			view.DoneHidden++
			continue
		}
		view.Done = append(view.Done, entry)
	}
	return view
}

// activityJobKey groups a job under its Book, or under its title when the job
// names no Book.
func activityJobKey(job domain.BookPreparationJob) string {
	if job.BookID != "" {
		return job.BookID
	}
	return "untitled:" + strings.TrimSpace(job.BookTitle)
}

// activityJobTitle is the title a job names its Book by.
func activityJobTitle(job domain.BookPreparationJob) string {
	if title := strings.TrimSpace(job.BookTitle); title != "" {
		return title
	}
	return "Untitled Book"
}

// activityBookAnchor is the id of a Book's card, so /jobs/{id} can land on it.
func activityBookAnchor(key string) string {
	return "activity-book-" + strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, key)
}

// activityDoneURL is the Activity page with the Done window.
func activityDoneURL(all bool) string {
	if all {
		return activityPath + "?" + activityDoneParam + "=" + activityDoneAll + "#activity-done"
	}
	return activityPath + "#activity-done"
}

// activityCountHeading is a section heading with its count: "In progress · 1".
func activityCountHeading(label string, count int) string {
	return label + " · " + strconv.Itoa(count)
}

// activityStepState is where one preparation step stands.
type activityStepState string

const (
	activityStepWaiting activityStepState = "waiting"
	activityStepRunning activityStepState = "running"
	activityStepDone    activityStepState = "done"
)

// activityStep is one of the three preparation steps: get the book file,
// analyse the text, finish up.
type activityStep struct {
	Label string
	State activityStepState
	// Percent is the step's real progress; nil when the job reports none.
	Percent *int
	// Detail is the line under the label: "Done · 09:58", "62% · 18 min",
	// "Waiting".
	Detail string
}

// activityStepLabels are the three steps, numbered in the page's order.
var activityStepLabels = [3]string{"1 · Get book file", "2 · Analyse text", "3 · Finish up"}

// activityActiveJob is the job a Book's state reads: its pending Library
// file's acquisition while that applies, otherwise its classified job.
func activityActiveJob(book domain.MyBook) domain.ActiveJob {
	if job := book.PendingLibraryFileJob(); job.Active() {
		return job
	}
	return book.Classification().Job
}

// activityStepsFor is a preparing Book's Step progress at now. The step its job
// belongs to runs with the time elapsed and, for an analysis, the job's real
// percent; the steps before it are done and the steps after it wait. A Book
// with no job yet waits at every step.
func activityStepsFor(entry activityBook, now time.Time) []activityStep {
	current := activityCurrentStep(entry)
	steps := make([]activityStep, len(activityStepLabels))
	for i, label := range activityStepLabels {
		steps[i] = activityStep{Label: label, State: activityStepWaiting, Detail: "Waiting"}
		switch {
		case current < 0:
		case i < current:
			steps[i].State = activityStepDone
			steps[i].Detail = activityStepDoneDetail(entry, i, now)
		case i == current:
			steps[i].State = activityStepRunning
			steps[i].Percent = activityStepPercent(entry, i)
			steps[i].Detail = activityStepRunningDetail(entry, steps[i].Percent, now)
		}
	}
	return steps
}

// activityCurrentStep is the index of the step a preparing Book is on, or -1
// when it has not started. The Book's classified job decides; a readable Book
// whose live job the classification does not read falls back to that job's
// row.
func activityCurrentStep(entry activityBook) int {
	if entry.Book == nil {
		return -1
	}
	if step, ok := activityConditionSteps[entry.State.Condition]; ok {
		return step
	}
	switch activityActiveJob(*entry.Book).Kind {
	case domain.BookJobEPUBAcquisition, domain.BookJobClassicalPreparation:
		return 0
	case domain.BookJobAnalysis:
		return 1
	case domain.BookJobNone:
	}
	if row := activityActiveRow(entry.Jobs); row != nil {
		switch {
		case row.Kind == domain.BookPreparationKindClassicalGeneration:
			// Making a device file is not one of the three preparation steps.
			// The Book is readable whether or not the file exists.
			return -1
		case row.Kind != domain.BookPreparationKindAnalysis:
			return 0
		case row.Stage == domain.BookPreparationStageFinalize:
			return 2
		default:
			return 1
		}
	}
	return -1
}

// activityConditionSteps are the conditions whose step the condition itself
// names: a Book not started is on none, a re-analysis is analysing, and a
// result being published is finishing up.
var activityConditionSteps = map[domain.BookCondition]int{
	domain.ConditionNotStarted:  -1,
	domain.ConditionReanalysing: 1,
	domain.ConditionPublishing:  2,
}

// activityActiveRow is the Book's newest queued or running preparation job
// row, nil when none is live. Device-file generation is excluded: it is not a
// preparation step, so a readable Book whose only live job makes its file
// stays Done rather than reading as "Get book file" in progress.
func activityActiveRow(jobs []domain.BookPreparationJob) *domain.BookPreparationJob {
	for i := range jobs {
		if jobs[i].Lifecycle.Active() && jobs[i].Kind != domain.BookPreparationKindClassicalGeneration {
			return &jobs[i]
		}
	}
	return nil
}

// activityStepDoneDetail is a finished step's line: when the book file
// arrived, where the Book's jobs record it.
func activityStepDoneDetail(entry activityBook, step int, now time.Time) string {
	if step > 0 {
		// The analysis being published finished its NLP inside the same job,
		// which records no separate time for it.
		return "Done"
	}
	for _, job := range entry.Jobs {
		if (job.Kind == domain.BookPreparationKindEPUBAcquisition || job.Kind == domain.BookPreparationKindClassical) &&
			job.Lifecycle == domain.JobLifecycleCompleted && job.FinishedAt != nil {
			return "Done · " + activityClock(*job.FinishedAt, now)
		}
	}
	return "Done"
}

// activityStepPercent is the running analysis job's real percent; the other
// steps report none.
func activityStepPercent(entry activityBook, step int) *int {
	if step != 1 {
		return nil
	}
	for _, job := range entry.Jobs {
		if job.Kind == domain.BookPreparationKindAnalysis && job.Lifecycle.Active() && job.Stage != domain.BookPreparationStageFinalize && job.Progress != nil {
			percent := activityPercent(*job.Progress)
			return &percent
		}
	}
	return nil
}

// activityPercent is a job's progress within 0 to 100.
func activityPercent(progress int) int { return min(max(progress, 0), 100) }

// activityStepRunningDetail is the current step's line: its percent where
// real, whether it runs or waits in the queue, and for how long.
func activityStepRunningDetail(entry activityBook, percent *int, now time.Time) string {
	var parts []string
	if percent != nil {
		parts = append(parts, fmt.Sprintf("%d%%", *percent))
	}
	state, elapsed := activityRunningState(entry, now)
	parts = append(parts, state)
	if elapsed != "" {
		parts = append(parts, elapsed)
	}
	detail := strings.Join(parts, " · ")
	return strings.ToUpper(detail[:1]) + detail[1:]
}

// activityRunningState is the current step's state word ("queued", "running",
// "stopped unexpectedly") and how long it has been so, empty when unknown.
func activityRunningState(entry activityBook, now time.Time) (state, elapsed string) {
	job := activityActiveJob(*entry.Book)
	queued := job.Active() && !job.Running()
	duration, known := job.Elapsed(now)
	if row := activityActiveRow(entry.Jobs); !job.Active() && row != nil {
		// The classification reads no job; the live row says how long.
		queued = row.Lifecycle == domain.JobLifecycleQueued
		duration, known = max(now.Sub(row.CreatedAt), 0), !row.CreatedAt.IsZero()
	}
	switch {
	case job.Orphaned:
		state = "stopped unexpectedly"
	case queued:
		state = "queued"
	default:
		state = "running"
	}
	if known && !job.Orphaned {
		elapsed = bookJobElapsedLabel(duration)
	}
	return state, elapsed
}

// myBookPreparationProgress is a preparing Book's Reading line: its step, the
// step's real percent where the job reports one, and how long it has been at
// it, such as "Step 2 of 3 · 62% · 18 min". It is empty for a Book that has
// not started.
func myBookPreparationProgress(book domain.MyBook, state domain.BookState, jobs []domain.BookPreparationJob, now time.Time) string {
	entry := activityBook{Book: &book, State: state, Jobs: jobs}
	current := activityCurrentStep(entry)
	if current < 0 {
		return ""
	}
	parts := []string{fmt.Sprintf("Step %d of %d", current+1, len(activityStepLabels))}
	if percent := activityStepPercent(entry, current); percent != nil {
		parts = append(parts, fmt.Sprintf("%d%%", *percent))
	}
	if _, elapsed := activityRunningState(entry, now); elapsed != "" {
		parts = append(parts, elapsed)
	}
	return strings.Join(parts, " · ")
}

// activityShowsSteps reports an attention card that shows Step progress: a
// job running longer than usual.
func activityShowsSteps(entry activityBook) bool {
	return entry.Book != nil && entry.State.Condition == domain.ConditionTakingLong
}

// activityTypicalDuration is "Usually takes about 10 minutes" for the Book's
// current job, empty when it has none.
func activityTypicalDuration(entry activityBook) string {
	if entry.Book == nil {
		return ""
	}
	duration, ok := activityActiveJob(*entry.Book).Kind.Duration()
	if !ok {
		return ""
	}
	return "Usually takes " + duration.Typical
}

// activityAddedLine is an In progress Book's line under its title: its author
// and when it was added to Reading.
func activityAddedLine(entry activityBook, now time.Time) string {
	var parts []string
	if author := entry.Author(); author != "" {
		parts = append(parts, author)
	}
	if entry.Book != nil && !entry.Book.Book.CreatedAt.IsZero() {
		parts = append(parts, "added to Reading "+activityWhen(entry.Book.Book.CreatedAt, now))
	}
	return strings.Join(parts, " · ")
}

// activityFoundLine is when a Book's newest settled job ended, the moment its
// problem was found: "Found today, 09:41". It is empty when no job recorded
// it.
func activityFoundLine(entry activityBook, now time.Time) string {
	for _, job := range entry.Jobs {
		if job.FinishedAt != nil && job.Lifecycle != domain.JobLifecycleCompleted {
			return "Found " + activityWhen(*job.FinishedAt, now)
		}
	}
	return ""
}

// activityReadyLine is a Done Book's line: its author, then since when it is
// ready to read, from its newest completed preparation job. A device-file
// generation job runs after the Book is readable, so it never changes that
// date. A Book that left Reading says so instead, and an Unavailable Book
// leaves the line to its state note rather than claiming it is ready.
func activityReadyLine(entry activityBook, now time.Time) string {
	var parts []string
	if author := entry.Author(); author != "" {
		parts = append(parts, author)
	}
	if !entry.InReading() {
		return strings.Join(append(parts, "no longer in Reading"), " · ")
	}
	if entry.State.Group == domain.BookStateUnavailable {
		return strings.Join(parts, " · ")
	}
	if at, ok := activityReadyAt(entry); ok {
		parts = append(parts, "ready since "+activityWhen(at, now))
	}
	return strings.Join(parts, " · ")
}

// activityUnavailableNote is a Done Book's reason when it cannot be prepared,
// so the card says why instead of claiming it is ready to read.
func activityUnavailableNote(entry activityBook) string {
	if entry.State.Group != domain.BookStateUnavailable {
		return ""
	}
	return bookStateStatusLine(entry.State.Condition)
}

// activityTone is a timeline dot's colour.
type activityTone string

const (
	activityToneDone    activityTone = "done"
	activityToneRunning activityTone = "running"
	activityToneFailed  activityTone = "failed"
	activityToneStopped activityTone = "stopped"
)

// activityEvent is one entry in a Book's timeline.
type activityEvent struct {
	Title  string
	Detail string
	When   string
	Tone   activityTone
	// Action is the one recovery the entry itself offers, nil when it offers
	// none. Only a failed device-file generation has one today.
	Action *activityEventAction
}

// activityEventAction is a per-event POST action, rendered as its own form so
// it carries the page's CSRF token.
type activityEventAction struct {
	URL       string
	Label     string
	AriaLabel string
}

// activityTimelineLimit is how many of a Book's latest jobs its timeline
// shows; Technical details lists every one.
const activityTimelineLimit = 5

// activityTimeline is a Book's latest jobs as plain events, oldest first:
// what happened, its outcome in learner words, and when, in local time.
func activityTimeline(entry activityBook, now time.Time) []activityEvent {
	latest := entry.Jobs[:min(len(entry.Jobs), activityTimelineLimit)]
	// Only the Book's newest generation can be retried; an older failed one is
	// history, as Book detail's latest-only notice is.
	newestGeneration := -1
	for i, job := range latest {
		if job.Kind == domain.BookPreparationKindClassicalGeneration {
			newestGeneration = i
			break
		}
	}
	events := make([]activityEvent, 0, len(latest))
	for i, job := range slices.Backward(latest) {
		event := activityJobEvent(job, now)
		if job.Kind == domain.BookPreparationKindClassicalGeneration && i != newestGeneration {
			event.Action = nil
		}
		events = append(events, event)
	}
	return events
}

// activityEarlierEvents says how many older jobs the timeline leaves to
// Technical details, empty when it shows them all.
func activityEarlierEvents(entry activityBook) string {
	earlier := len(entry.Jobs) - activityTimelineLimit
	if earlier <= 0 {
		return ""
	}
	return countNoun(earlier, "earlier job", "earlier jobs") + " in Technical details"
}

// activityJobEvent names one job's outcome. The failure reason is the one
// Reading explains for the same failure; codes stay in Technical details.
func activityJobEvent(job domain.BookPreparationJob, now time.Time) activityEvent {
	event := activityEvent{When: activityJobWhen(job, now), Tone: activityToneFor(job.Lifecycle)}
	titles := activityEventTitles(job)
	switch job.Lifecycle {
	case domain.JobLifecycleCompleted:
		event.Title = titles[0]
		event.Detail = activityCompletedDetail(job)
	case domain.JobLifecycleFailed:
		event.Title = titles[1]
		event.Detail = bookPreparationFailureReason(job)
	case domain.JobLifecycleCancelled:
		event.Title = titles[2]
	case domain.JobLifecycleQueued:
		event.Title = titles[3]
	case domain.JobLifecycleRunning:
		event.Title = titles[4]
		if job.Progress != nil && job.Stage != domain.BookPreparationStageFinalize {
			event.Detail = fmt.Sprintf("%d%%", activityPercent(*job.Progress))
		}
	}
	// A job that published an Analysis update's run carried its decisions
	// over whatever happened to it afterwards.
	event.Detail = joinDetail(event.Detail, activityCarriedOver(job))
	// A failed device file is retried from its own entry; the Book's
	// preparation is untouched and offers no recovery.
	if job.Kind == domain.BookPreparationKindClassicalGeneration && job.Lifecycle == domain.JobLifecycleFailed && job.BookID != "" {
		event.Action = &activityEventAction{
			URL:       classicalGenerationRetryURL(job.BookID),
			Label:     "Retry",
			AriaLabel: "Retry making the device file",
		}
	}
	return event
}

// activityEventTitles are a job kind's titles for completed, failed,
// cancelled, queued and running.
func activityEventTitles(job domain.BookPreparationJob) [5]string {
	switch job.Kind {
	case domain.BookPreparationKindEPUBAcquisition:
		return [5]string{"Book file received", "Couldn't get the book file", "Getting the book file was cancelled", "Waiting to get the book file", "Getting the book file"}
	case domain.BookPreparationKindClassical:
		return [5]string{"Text prepared", "Couldn't prepare the text", "Preparing the text was cancelled", "Waiting to prepare the text", "Preparing the text"}
	case domain.BookPreparationKindAnalysis:
		if job.Stage == domain.BookPreparationStageFinalize {
			return [5]string{"Text analysed", "Couldn't save the analysis", "Saving the analysis was cancelled", "Saving the analysis", "Saving the analysis"}
		}
		return [5]string{"Text analysed", "Analysis failed", "Analysis cancelled", "Waiting to analyse the text", "Analysing text"}
	case domain.BookPreparationKindClassicalGeneration:
		return [5]string{"Made the device file", classicalGenerationFailedTitle, "Making the device file was cancelled", "Waiting to make the device file", "Making the device file"}
	}
	return [5]string{"Preparation finished", "Preparation failed", "Preparation cancelled", "Preparation queued", "Preparing"}
}

// activityCompletedDetail is a completed job's line: how long it took, on
// which try, and the text it kept.
func activityCompletedDetail(job domain.BookPreparationJob) string {
	var parts []string
	if job.Kind == domain.BookPreparationKindEPUBAcquisition && job.PushedFromLibrary != "" {
		parts = append(parts, "From "+job.PushedFromLibrary+" (Calibre)")
	}
	if job.FinishedAt != nil && job.Kind == domain.BookPreparationKindAnalysis {
		parts = append(parts, "Took "+bookJobElapsedLabel(max(job.FinishedAt.Sub(job.CreatedAt), 0)))
	}
	if job.Attempt > 1 {
		parts = append(parts, "succeeded on the "+ordinal(job.Attempt)+" try")
	}
	if job.TextUnchanged {
		parts = append(parts, "text unchanged, the analysis stays")
	}
	return strings.Join(parts, " · ")
}

// activityCarriedOver is how many decisions the job that published an
// Analysis update's run carried over (ADR 0126), whatever its final state: a
// job that failed after publishing still published the run.
func activityCarriedOver(job domain.BookPreparationJob) string {
	if job.DecisionsTotal <= 0 {
		return ""
	}
	return fmt.Sprintf("%d of %d decisions carried over", job.DecisionsCarried, job.DecisionsTotal)
}

// joinDetail joins the non-empty parts of an event's line.
func joinDetail(parts ...string) string {
	kept := parts[:0]
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, " · ")
}

// ordinal is "2nd", "3rd", "11th".
func ordinal(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(n) + suffix
}

func activityToneFor(lifecycle domain.JobLifecycleState) activityTone {
	switch lifecycle {
	case domain.JobLifecycleCompleted:
		return activityToneDone
	case domain.JobLifecycleFailed:
		return activityToneFailed
	case domain.JobLifecycleCancelled:
		return activityToneStopped
	case domain.JobLifecycleQueued, domain.JobLifecycleRunning:
	}
	return activityToneRunning
}

// activityJobWhen is a job's local time: its span from creation to finish,
// or when it was created while it has not finished.
func activityJobWhen(job domain.BookPreparationJob, now time.Time) string {
	start := activityClock(job.CreatedAt, now)
	if job.FinishedAt == nil {
		return start
	}
	if activityClock(*job.FinishedAt, now) == start {
		// It finished within the minute it started.
		return start
	}
	end := activityClock(*job.FinishedAt, now)
	if sameLocalDate(job.CreatedAt.In(domain.StudyLocation()), job.FinishedAt.In(domain.StudyLocation())) {
		// One day's span names its date once: "Nov 15, 16:28 – 16:37".
		end = job.FinishedAt.In(domain.StudyLocation()).Format("15:04")
	}
	return start + " – " + end
}

// activityClock is a local time on a timeline: "08:13" today, otherwise with
// its date, "Dec 1, 08:13".
func activityClock(t, now time.Time) string {
	local, today := t.In(domain.StudyLocation()), now.In(domain.StudyLocation())
	if sameLocalDate(local, today) {
		return local.Format("15:04")
	}
	if local.Year() == today.Year() {
		return local.Format("Jan 2, 15:04")
	}
	return local.Format("Jan 2, 2006, 15:04")
}

// activityWhen is a local moment in a sentence: "today, 09:41", "yesterday,
// 18:02", "Nov 28, 09:41".
func activityWhen(t, now time.Time) string {
	local, today := t.In(domain.StudyLocation()), now.In(domain.StudyLocation())
	switch {
	case sameLocalDate(local, today):
		return "today, " + local.Format("15:04")
	case sameLocalDate(local, today.AddDate(0, 0, -1)):
		return "yesterday, " + local.Format("15:04")
	}
	return activityClock(t, now)
}

// sameLocalDate reports whether a and b fall on the same calendar date in their
// own location; callers convert both to Europe/Berlin first.
func sameLocalDate(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// activityTechnicalKind names a job in Technical details: "Analysis #2",
// "EPUB acquisition".
func activityTechnicalKind(job domain.BookPreparationJob) string {
	if job.Kind == domain.BookPreparationKindAnalysis && job.DisplayNumber > 0 {
		return fmt.Sprintf("Analysis #%d", job.DisplayNumber)
	}
	return bookPreparationKindLabel(job.Kind)
}

// activityTechnicalValue is a raw value or an em dash.
func activityTechnicalValue(value string) string {
	if value == "" {
		return "—"
	}
	return value
}

// activityTechnicalAttempt is "2" or an em dash when the source does not
// record attempts.
func activityTechnicalAttempt(job domain.BookPreparationJob) string {
	if job.Attempt <= 0 {
		return "—"
	}
	return strconv.Itoa(job.Attempt)
}

// activityUTC is a timestamp in UTC for Technical details.
func activityUTC(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "—"
	}
	return t.UTC().Format("2006-01-02 15:04:05")
}

// activityCancellableJob is the queued or running analysis job a preparing
// Book can cancel, through the job's own Cancel route. Finalization is left to
// settle, as it always was.
func activityCancellableJob(entry activityBook) (domain.BookPreparationJob, bool) {
	if entry.Book == nil || entry.State.NeedsAction() {
		return domain.BookPreparationJob{}, false
	}
	for _, job := range entry.Jobs {
		if job.Kind == domain.BookPreparationKindAnalysis && job.Lifecycle.Active() && job.Stage != domain.BookPreparationStageFinalize {
			return job, true
		}
	}
	return domain.BookPreparationJob{}, false
}

// activityStatePhrase is the attention state in a sentence's case: "Analysis
// failed", "Not a usable EPUB".
func activityStatePhrase(condition domain.BookCondition) string {
	phrase := bookStatePhrase(condition)
	if phrase == "" {
		return ""
	}
	return strings.ToUpper(phrase[:1]) + phrase[1:]
}

// activityStatedBook is an Activity Book as the shared state actions read it.
func activityStatedBook(entry activityBook) myBooksStatedBook {
	return myBooksStatedBook{Book: *entry.Book, State: entry.State}
}

// activity serves the Activity page.
func (h *Handler) activity(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	jobs, err := h.services.Store.Jobs.ListBookPreparationJobs(r.Context(), owner)
	if err != nil {
		fail(w, err)
		return
	}
	var books []domain.MyBook
	if h.services.Store.Reading != nil {
		books, err = h.services.Store.Reading.ListMyBooksWithEvidence(r.Context(), owner)
		if err != nil {
			fail(w, err)
			return
		}
	}
	view := newActivityView(books, jobs, h.activityNow(), r.URL.Query().Get(activityDoneParam) == activityDoneAll, h.readyLanguages(r.Context()))
	view.CatalogCode, err = h.classicalCatalogCode(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	shellViewFromContext(r.Context()).primeActivity(books, view)
	query := r.URL.Query()
	render(w, r, ActivityPage(user(r), h.csrf(w, r), view, query.Get("message"), query.Get("error")))
}

// classicalCatalogCode is the Classical catalog's stable code while legacy
// rows block preparing and adding Classical works, otherwise empty.
func (h *Handler) classicalCatalogCode(ctx context.Context) (string, error) {
	legacy, err := h.services.Store.Catalogs.ListLegacyLanguageRows(ctx, classical.Language)
	if err != nil {
		return "", err
	}
	if len(legacy) > 0 {
		return classical.LegacyRowsCode, nil
	}
	return "", nil
}

// redirectJobsToActivity keeps a /jobs bookmark working: it lands on Activity
// with the same query.
func redirectJobsToActivity(w http.ResponseWriter, r *http.Request) {
	target := activityPath
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	redirect(w, r, target)
}

// redirectJobToActivity keeps a /jobs/{id} link, and the polling status
// fragment of a page opened before Activity replaced it, working: both land
// on the job's Book on Activity. An htmx poll is told to navigate instead of
// swapping the page into its fragment. Another learner's job is not found.
func (h *Handler) redirectJobToActivity(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	owner := user(r).ID
	status, err := h.services.Analysis.Get(r.Context(), owner, id)
	if errors.Is(err, analysis.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	target, err := h.activityJobTarget(r.Context(), owner, status.SourceMaterialID)
	if err != nil {
		fail(w, err)
		return
	}
	if r.Header.Get("Hx-Request") != "" {
		w.Header().Set("Hx-Redirect", target)
		w.WriteHeader(http.StatusOK)
		return
	}
	redirect(w, r, target)
}

// activityJobTarget is Activity at the card of the Book an analysis source
// belongs to, with every finished Book listed so the card is there however
// long ago it finished, or Activity itself when the Book no longer resolves.
func (h *Handler) activityJobTarget(ctx context.Context, owner, sourceID string) (string, error) {
	if sourceID == "" || h.services.Store.Reading == nil {
		return activityPath, nil
	}
	detail, err := h.services.Store.Reading.GetBookDetail(ctx, owner, sourceID)
	if errors.Is(err, domain.ErrNotFound) {
		return activityPath, nil
	}
	if err != nil {
		return "", err
	}
	// All, so the card is there however long ago the Book finished.
	return activityPath + "?" + activityDoneParam + "=" + activityDoneAll + "#" + activityBookAnchor(detail.Book.ID), nil
}

// activityRedirectWithMessage returns a job action to Activity with its
// outcome.
func activityRedirectWithMessage(w http.ResponseWriter, r *http.Request, key, text string) {
	redirect(w, r, activityPath+"?"+key+"="+url.QueryEscape(text))
}

// activityDoneEmptyText explains an empty Done section.
func activityDoneEmptyText(view activityView) string {
	if view.DoneHidden > 0 {
		return "Nothing finished in the last 7 days."
	}
	return "Nothing has finished yet."
}

// activityDoneHiddenText offers the older finished Books.
func activityDoneHiddenText(count int) string {
	return countNoun(count, "older Book", "older Books")
}

// activityStepClass is a step's class for its colour.
func activityStepClass(step activityStep) string {
	return "activity-step activity-step--" + string(step.State)
}

// activityStepFill is a running step's filled width.
func activityStepFill(step activityStep) string {
	if step.Percent == nil {
		return ""
	}
	return fmt.Sprintf("width:%d%%", *step.Percent)
}

// activityLeaveNote reassures that the notice will come.
func activityLeaveNote(entry activityBook) string {
	return "You can leave this page. We'll show a notice when " + entry.Title + " is ready to read."
}

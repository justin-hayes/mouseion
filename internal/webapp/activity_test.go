package webapp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubJobsStore is the JobsStore seam for handler tests: one fixed list of
// Book preparation rows and the Books in preparation.
type stubJobsStore struct {
	rows         []domain.BookPreparationJob
	err          error
	preparing    []string
	preparingErr error
}

func (s stubJobsStore) ListBookPreparationJobs(context.Context, string) ([]domain.BookPreparationJob, error) {
	return s.rows, s.err
}

func (s stubJobsStore) BooksInPreparation(context.Context, string) ([]string, error) {
	return s.preparing, s.preparingErr
}

// activityPageRequest runs GET /activity against the handler with the
// session's cookies.
func activityPageRequest(t *testing.T, h http.Handler, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return activityGet(t, h, cookies, activityPath)
}

// activityGet runs one GET with the session's cookies.
func activityGet(t *testing.T, h http.Handler, cookies []*http.Cookie, target string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	return response
}

// activityTestNow is the fixed moment the Activity tests word their fixture
// moments at: midday Berlin time, far enough from midnight that every fixture
// event placed a few hours before it stays on its intended calendar day.
var activityTestNow = time.Date(2026, time.December, 3, 11, 0, 0, 0, time.UTC) // 12:00 in Berlin

// fixtureActivity is the Activity view of the fixture learner at
// activityTestNow, with the fixture store stamped from the same reference.
func fixtureActivity(t *testing.T, all bool) (activityView, time.Time) {
	t.Helper()
	now := activityTestNow
	store := fixtures.NewStoreAt(now)
	books, err := store.ListMyBooksWithEvidence(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	jobs, err := store.ListBookPreparationJobs(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	capabilities, err := fixtures.Capabilities{}.GetCapabilities(t.Context())
	require.NoError(t, err)
	return newActivityView(books, jobs, now, all, domain.NewReadyLanguages(capabilities.ReadyLanguages())), now
}

func activityKeys(books []activityBook) []string {
	keys := make([]string, 0, len(books))
	for _, book := range books {
		keys = append(keys, book.Key)
	}
	return keys
}

func activityEntry(t *testing.T, books []activityBook, key string) activityBook {
	t.Helper()
	for _, book := range books {
		if book.Key == key {
			return book
		}
	}
	require.Failf(t, "missing Book", "%q is not in %v", key, activityKeys(books))
	return activityBook{}
}

func TestNewActivityViewSortsEveryBookIntoOneSection(t *testing.T) {
	t.Parallel()
	view, now := fixtureActivity(t, false)
	store := fixtures.NewStoreAt(now)
	books, err := store.ListMyBooksWithEvidence(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)

	t.Run("Needs your attention is every Book that needs action", func(t *testing.T) {
		assert.Len(t, view.Attention, domain.CountBookStates(books, now, view.Ready).NeedsAction, "the header pill and the section agree")
		for _, entry := range view.Attention {
			assert.True(t, entry.State.NeedsAction(), entry.Key)
		}
		assert.Contains(t, activityKeys(view.Attention), "fixture-failed")
		assert.Contains(t, activityKeys(view.Attention), "fixture-unusable-file")
		failed := activityEntry(t, view.Attention, "fixture-failed")
		require.NotEmpty(t, failed.Jobs, "the Book's jobs come with it")
		for _, job := range failed.Jobs {
			assert.Equal(t, "fixture-failed", job.BookID)
		}
	})

	t.Run("In progress is every Book in the Wait group, with or without a job", func(t *testing.T) {
		assert.Subset(t, activityKeys(view.InProgress), []string{"fixture-running", "fixture-not-analyzed"})
		for _, entry := range view.InProgress {
			assert.True(t, entry.State.Group.Preparing(), entry.Key)
		}
		assert.Empty(t, activityEntry(t, view.InProgress, "fixture-not-analyzed").Jobs)
	})

	t.Run("Done is the other Books with a job, newest first, in the last seven days", func(t *testing.T) {
		assert.Equal(t, []string{fixtures.BookID, "fixture-left-reading"}, activityKeys(view.Done))
		left := view.Done[1]
		assert.False(t, left.InReading(), "a Book that left Reading keeps its history")
		assert.Equal(t, "Ausgelesener Roman", left.Title)
		assert.Equal(t, 1, view.DoneHidden, "the stale Book finished three weeks ago")
		assert.False(t, view.Empty())
	})

	t.Run("All shows the older Books too", func(t *testing.T) {
		all, _ := fixtureActivity(t, true)
		assert.True(t, all.DoneAll)
		assert.Zero(t, all.DoneHidden)
		assert.Contains(t, activityKeys(all.Done), "fixture-stale")
	})
}

func TestNewActivityViewGroupsJobsWithoutABookByTitle(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)
	jobs := []domain.BookPreparationJob{
		{Kind: domain.BookPreparationKindAnalysis, JobID: 2, BookTitle: "Legacy", Lifecycle: domain.JobLifecycleCompleted, CreatedAt: now.Add(-time.Hour)},
		{Kind: domain.BookPreparationKindAnalysis, JobID: 1, BookTitle: "Legacy", Lifecycle: domain.JobLifecycleFailed, CreatedAt: now.Add(-2 * time.Hour)},
		{Kind: domain.BookPreparationKindAnalysis, JobID: 3, Lifecycle: domain.JobLifecycleCompleted, CreatedAt: now.Add(-3 * time.Hour)},
	}
	view := newActivityView(nil, jobs, now, false, nil)
	require.Len(t, view.Done, 2)
	assert.Equal(t, "Legacy", view.Done[0].Title)
	assert.Len(t, view.Done[0].Jobs, 2)
	assert.Equal(t, "Untitled Book", view.Done[1].Title)
	assert.Equal(t, "activity-book-untitled-", activityBookAnchor(view.Done[1].Key))

	empty := newActivityView(nil, nil, now, false, nil)
	assert.True(t, empty.Empty())
	assert.Equal(t, "Nothing has finished yet.", activityDoneEmptyText(empty))
	assert.Equal(t, "Nothing finished in the last 7 days.", activityDoneEmptyText(activityView{DoneHidden: 2}))
}

func TestActivityStepsFollowTheBooksJob(t *testing.T) {
	t.Parallel()
	view, now := fixtureActivity(t, false)
	states := func(steps []activityStep) []activityStepState {
		out := make([]activityStepState, 0, len(steps))
		for _, step := range steps {
			out = append(out, step.State)
		}
		return out
	}

	t.Run("a running analysis shows its file done, its real percent and time elapsed", func(t *testing.T) {
		entry := activityEntry(t, view.InProgress, "fixture-running")
		steps := activityStepsFor(entry, now)
		assert.Equal(t, []activityStepState{activityStepDone, activityStepRunning, activityStepWaiting}, states(steps))
		assert.Regexp(t, `^Done · \d\d:\d\d$`, steps[0].Detail, "the book file arrived at a local time")
		require.NotNil(t, steps[1].Percent)
		assert.Equal(t, 35, *steps[1].Percent)
		assert.Equal(t, "35% · running · 12 min", steps[1].Detail)
		assert.Equal(t, "Waiting", steps[2].Detail)
		assert.Equal(t, "Usually takes about 10 minutes", activityTypicalDuration(entry))
		assert.Equal(t, "width:35%", activityStepFill(steps[1]))
		assert.Empty(t, activityStepFill(steps[0]))
		assert.Equal(t, "activity-step activity-step--running", activityStepClass(steps[1]))
	})

	t.Run("a Book with no job yet waits at every step", func(t *testing.T) {
		entry := activityEntry(t, view.InProgress, "fixture-not-analyzed")
		assert.Equal(t, []activityStepState{activityStepWaiting, activityStepWaiting, activityStepWaiting}, states(activityStepsFor(entry, now)))
		assert.Empty(t, activityTypicalDuration(entry))
	})

	t.Run("a result being published is finishing up", func(t *testing.T) {
		entry := activityEntry(t, view.InProgress, "fixture-publication-pending")
		steps := activityStepsFor(entry, now)
		assert.Equal(t, []activityStepState{activityStepDone, activityStepDone, activityStepRunning}, states(steps))
		assert.Equal(t, "Done", steps[1].Detail)
		assert.Nil(t, steps[2].Percent, "no job reports a percent for publishing")
	})

	t.Run("a job running longer than usual keeps its steps on its attention card", func(t *testing.T) {
		entry := activityEntry(t, view.Attention, "fixture-reanalysis-running")
		assert.True(t, activityShowsSteps(entry))
		steps := activityStepsFor(entry, now)
		assert.Equal(t, activityStepRunning, steps[1].State)
		assert.Equal(t, "Running · 25 min", steps[1].Detail)
	})

	t.Run("an orphaned run says it stopped", func(t *testing.T) {
		entry := activityEntry(t, view.Attention, "fixture-orphaned")
		assert.False(t, activityShowsSteps(entry), "only a job running longer than usual shows steps among the attention cards")
		assert.Equal(t, "Stopped unexpectedly", activityStepsFor(entry, now)[1].Detail)
	})

	t.Run("a queued job says so", func(t *testing.T) {
		entry := activityEntry(t, view.InProgress, "fixture-running")
		acquired := *entry.Book.Acquired
		acquired.Signals.LatestRun = domain.RunQueued
		book := *entry.Book
		book.Acquired = &acquired
		entry.Book = &book
		entry.Jobs = nil
		assert.Equal(t, "Queued · 12 min", activityStepsFor(entry, now)[1].Detail)
	})

	t.Run("a Book that left Reading has no steps", func(t *testing.T) {
		assert.Equal(t, -1, activityCurrentStep(activityBook{}))
		assert.False(t, activityShowsSteps(activityBook{}))
		assert.Empty(t, activityTypicalDuration(activityBook{}))
	})
}

func TestActivityLinesNameTheBooksMomentsInLocalTime(t *testing.T) {
	t.Parallel()
	view, now := fixtureActivity(t, false)
	running := activityEntry(t, view.InProgress, "fixture-running")
	assert.Equal(t, "Nina Weber", activityAddedLine(running, now), "the fixture Book records no time it was added")
	added := *running.Book
	added.Book.CreatedAt = now
	running.Book = &added
	assert.Regexp(t, `^Nina Weber · added to Reading today, \d\d:\d\d$`, activityAddedLine(running, now))
	t.Run("found", func(t *testing.T) {
		for _, tt := range []struct {
			name string
			key  string
			want string
		}{
			{"a dead end found today", "fixture-unusable-file", `^Found today, \d\d:\d\d$`},
			{"an acquisition from 26 hours ago found yesterday", "fixture-acquisition-failed", `^Found yesterday, \d\d:\d\d$`},
		} {
			t.Run(tt.name, func(t *testing.T) {
				require.Regexp(t, tt.want, activityFoundLine(activityEntry(t, view.Attention, tt.key), now))
			})
		}
		t.Run("a Book whose job recorded no moment has no found line", func(t *testing.T) {
			require.Empty(t, activityFoundLine(activityEntry(t, view.Attention, "fixture-orphaned"), now))
		})
	})
	assert.Regexp(t, `^Mara Weiss, .* · ready since today, \d\d:\d\d$`, activityReadyLine(view.Done[0], now))
	assert.Equal(t, "no longer in Reading", activityReadyLine(view.Done[1], now))
	t.Run("a later device-file job never moves ready since", func(t *testing.T) {
		readyAt := now.Add(-2 * time.Hour)
		generationAt := now.Add(-time.Hour)
		entry := activityBook{
			Book: &domain.MyBook{Book: domain.Book{Author: "Mara Weiss"}},
			Jobs: []domain.BookPreparationJob{
				{Kind: domain.BookPreparationKindClassicalGeneration, Lifecycle: domain.JobLifecycleCompleted, FinishedAt: &generationAt},
				{Kind: domain.BookPreparationKindClassical, Lifecycle: domain.JobLifecycleCompleted, FinishedAt: &readyAt},
			},
		}
		assert.Regexp(t, `^Mara Weiss · ready since today, \d\d:\d\d$`, activityReadyLine(entry, now))
		assert.Contains(t, activityReadyLine(entry, now), activityWhen(readyAt, now), "the preparation finish is the ready date")
	})
	assert.Equal(t, "You can leave this page. We'll show a notice when Analyse läuft is ready to read.", activityLeaveNote(activityEntry(t, view.InProgress, "fixture-running")))
	assert.Equal(t, "Analysis failed", activityStatePhrase(domain.ConditionAnalysisFailed))
	assert.Empty(t, activityStatePhrase(domain.ConditionReadable))
}

func TestActivityTimeFormatsUseEuropeBerlin(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 3, 10, 0, 0, 0, time.UTC) // 11:00 in Berlin
	assert.Equal(t, "today, 09:41", activityWhen(time.Date(2026, time.December, 3, 8, 41, 0, 0, time.UTC), now))
	assert.Equal(t, "yesterday, 18:02", activityWhen(time.Date(2026, time.December, 2, 17, 2, 0, 0, time.UTC), now))
	assert.Equal(t, "Nov 28, 09:41", activityWhen(time.Date(2026, time.November, 28, 8, 41, 0, 0, time.UTC), now))
	assert.Equal(t, "Dec 30, 2025, 09:41", activityWhen(time.Date(2025, time.December, 30, 8, 41, 0, 0, time.UTC), now))
	assert.Equal(t, "06:53", activityClock(time.Date(2026, time.December, 3, 5, 53, 0, 0, time.UTC), now))

	created := time.Date(2026, time.December, 3, 5, 53, 34, 0, time.UTC)
	finished := created.Add(80 * time.Minute)
	job := domain.BookPreparationJob{CreatedAt: created}
	assert.Equal(t, "06:53", activityJobWhen(job, now), "an unfinished job shows when it started")
	job.FinishedAt = &finished
	assert.Equal(t, "06:53 – 08:13", activityJobWhen(job, now))
	quick := created.Add(10 * time.Second)
	job.FinishedAt = &quick
	assert.Equal(t, "06:53", activityJobWhen(job, now), "a job finished within its minute shows one time")
	earlier := domain.BookPreparationJob{CreatedAt: created.AddDate(0, 0, -5)}
	end := earlier.CreatedAt.Add(9 * time.Minute)
	earlier.FinishedAt = &end
	assert.Equal(t, "Nov 28, 06:53 – 07:02", activityJobWhen(earlier, now), "one day's span names its date once")
	overnight := domain.BookPreparationJob{CreatedAt: created.AddDate(0, 0, -1).Add(17 * time.Hour)}
	morning := created
	overnight.FinishedAt = &morning
	assert.Equal(t, "Dec 2, 23:53 – 06:53", activityJobWhen(overnight, now))
}

func TestActivityTimelineTellsEachJobInLearnerWords(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 3, 10, 0, 0, 0, time.UTC)
	created := now.Add(-2 * time.Hour)
	finished := created.Add(80 * time.Minute)
	progress := 62
	event := func(job domain.BookPreparationJob) activityEvent {
		job.CreatedAt = created
		return activityJobEvent(job, now)
	}
	analysis := domain.BookPreparationJob{Kind: domain.BookPreparationKindAnalysis, Stage: domain.BookPreparationStageAnalysis}
	acquisition := domain.BookPreparationJob{Kind: domain.BookPreparationKindEPUBAcquisition}
	classicalJob := domain.BookPreparationJob{Kind: domain.BookPreparationKindClassical}

	completed := analysis
	completed.Lifecycle, completed.FinishedAt, completed.Attempt = domain.JobLifecycleCompleted, &finished, 2
	completed.DecisionsCarried, completed.DecisionsTotal = 3, 4
	assert.Equal(t, activityEvent{Title: "Text analysed", Detail: "Took 1 h 20 min · succeeded on the 2nd try · 3 of 4 decisions carried over", When: "09:00 – 10:20", Tone: activityToneDone}, event(completed))

	running := analysis
	running.Lifecycle, running.Progress = domain.JobLifecycleRunning, &progress
	assert.Equal(t, activityEvent{Title: "Analysing text", Detail: "62%", When: "09:00", Tone: activityToneRunning}, event(running))

	queued := analysis
	queued.Lifecycle = domain.JobLifecycleQueued
	assert.Equal(t, "Waiting to analyse the text", event(queued).Title)

	failed := analysis
	failed.Lifecycle, failed.Code = domain.JobLifecycleFailed, domain.BookPreparationCodeDependencyParsingUnavailable
	assert.Equal(t, activityEvent{Title: "Analysis failed", Detail: "Analysis failed because dependency parsing is unavailable.", When: "09:00", Tone: activityToneFailed}, event(failed))

	cancelled := analysis
	cancelled.Lifecycle = domain.JobLifecycleCancelled
	assert.Equal(t, activityEvent{Title: "Analysis cancelled", When: "09:00", Tone: activityToneStopped}, event(cancelled))

	saving := analysis
	saving.Stage, saving.Lifecycle, saving.Progress = domain.BookPreparationStageFinalize, domain.JobLifecycleRunning, &progress
	assert.Equal(t, activityEvent{Title: "Saving the analysis", When: "09:00", Tone: activityToneRunning}, event(saving), "publishing reports no percent")
	saving.Lifecycle = domain.JobLifecycleFailed
	assert.Equal(t, "Couldn't save the analysis", event(saving).Title)

	received := acquisition
	received.Lifecycle, received.TextUnchanged, received.Attempt = domain.JobLifecycleCompleted, true, 1
	assert.Equal(t, activityEvent{Title: "Book file received", Detail: "text unchanged, the analysis stays", When: "09:00", Tone: activityToneDone}, event(received))
	pushed := received
	pushed.PushedFromLibrary = "Justin's Library"
	t.Run("a pushed Book's received file names its library before the other parts", func(t *testing.T) {
		require.Equal(t, "From Justin's Library (Calibre) · text unchanged, the analysis stays", event(pushed).Detail)
		pushed.TextUnchanged = false
		require.Equal(t, "From Justin's Library (Calibre)", event(pushed).Detail)
	})
	for _, lifecycle := range []domain.JobLifecycleState{domain.JobLifecycleQueued, domain.JobLifecycleRunning, domain.JobLifecycleCancelled} {
		t.Run("a "+string(lifecycle)+" acquisition names no origin", func(t *testing.T) {
			pending := acquisition
			pending.Lifecycle, pending.PushedFromLibrary = lifecycle, "Justin's Library"
			require.NotContains(t, event(pending).Detail, "(Calibre)")
		})
	}
	t.Run("a failed acquisition names no origin", func(t *testing.T) {
		failure := acquisition
		failure.Lifecycle, failure.PushedFromLibrary = domain.JobLifecycleFailed, "Justin's Library"
		failure.Stage, failure.Code = domain.BookPreparationStageSource, domain.BookPreparationCodeSourceFormatUnknown
		require.NotContains(t, event(failure).Detail, "From Justin")
	})
	t.Run("an analysis names no origin", func(t *testing.T) {
		done := analysis
		done.Lifecycle, done.PushedFromLibrary = domain.JobLifecycleCompleted, "Justin's Library"
		require.NotContains(t, event(done).Detail, "(Calibre)")
	})
	unusable := acquisition
	unusable.Lifecycle, unusable.Stage, unusable.Code = domain.JobLifecycleFailed, domain.BookPreparationStageSource, domain.BookPreparationCodeSourceFormatUnknown
	assert.Equal(t, "Couldn't get the book file", event(unusable).Title)
	assert.NotEmpty(t, event(unusable).Detail, "the reason Reading explains")
	for lifecycle, title := range map[domain.JobLifecycleState]string{
		domain.JobLifecycleCompleted: "Text prepared",
		domain.JobLifecycleFailed:    "Couldn't prepare the text",
		domain.JobLifecycleCancelled: "Preparing the text was cancelled",
		domain.JobLifecycleQueued:    "Waiting to prepare the text",
		domain.JobLifecycleRunning:   "Preparing the text",
	} {
		job := classicalJob
		job.Lifecycle = lifecycle
		assert.Equal(t, title, event(job).Title)
	}
	unknown := domain.BookPreparationJob{Kind: "other", Lifecycle: domain.JobLifecycleCompleted}
	assert.Equal(t, "Preparation finished", event(unknown).Title)
	for _, lifecycle := range []domain.JobLifecycleState{domain.JobLifecycleCancelled, domain.JobLifecycleRunning} {
		job := acquisition
		job.Lifecycle = lifecycle
		assert.NotEmpty(t, event(job).Title)
	}

	generation := domain.BookPreparationJob{Kind: domain.BookPreparationKindClassicalGeneration, BookID: "book-1"}
	for lifecycle, title := range map[domain.JobLifecycleState]string{
		domain.JobLifecycleCompleted: "Made the device file",
		domain.JobLifecycleFailed:    "Couldn't make the device file",
		domain.JobLifecycleCancelled: "Making the device file was cancelled",
		domain.JobLifecycleQueued:    "Waiting to make the device file",
		domain.JobLifecycleRunning:   "Making the device file",
	} {
		job := generation
		job.Lifecycle = lifecycle
		assert.Equal(t, title, event(job).Title)
	}
	mismatch := generation
	mismatch.Lifecycle, mismatch.Code = domain.JobLifecycleFailed, domain.BookPreparationCodeClassicalGenerationMismatch
	assert.Equal(t, activityEvent{
		Title:  "Couldn't make the device file",
		Detail: "The text no longer matches the published analysis, so no device file was made.",
		When:   "09:00", Tone: activityToneFailed,
		Action: &activityEventAction{URL: "/reading/books/book-1/retry-device-file", Label: "Retry", AriaLabel: "Retry making the device file"},
	}, event(mismatch))
	withdrawn := generation
	withdrawn.Lifecycle, withdrawn.Code = domain.JobLifecycleFailed, domain.BookPreparationCodeDefinitionWithdrawn
	assert.Contains(t, event(withdrawn).Detail, "withdrawn")
	assert.Nil(t, event(generation).Action, "a succeeded generation offers no Retry")
}

func TestActivityTimelineShowsTheLatestJobsOldestFirst(t *testing.T) {
	t.Parallel()
	view, now := fixtureActivity(t, false)
	book := view.Done[0]
	require.Greater(t, len(book.Jobs), activityTimelineLimit)
	events := activityTimeline(book, now)
	require.Len(t, events, activityTimelineLimit)
	assert.Equal(t, "Took 1 h 20 min · succeeded on the 2nd try", events[len(events)-1].Detail, "the newest job is last")
	assert.Equal(t, countNoun(len(book.Jobs)-activityTimelineLimit, "earlier job", "earlier jobs")+" in Technical details", activityEarlierEvents(book))
	assert.Empty(t, activityEarlierEvents(view.Done[1]))
}

func TestOrdinal(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 22: "22nd", 103: "103rd", 111: "111th"} {
		t.Run(want, func(t *testing.T) {
			require.Equal(t, want, ordinal(n))
		})
	}
}

func TestActivityTechnicalValues(t *testing.T) {
	t.Parallel()
	t.Run("times stay in UTC, an unknown one is a dash", func(t *testing.T) {
		at := time.Date(2026, time.December, 3, 5, 53, 34, 0, time.FixedZone("CET", 3600))
		require.Equal(t, "2026-12-03 04:53:34", activityUTC(&at))
		require.Equal(t, "—", activityUTC(nil))
		require.Equal(t, "—", activityUTC(&time.Time{}))
	})
	t.Run("an empty stage or code is a dash", func(t *testing.T) {
		require.Equal(t, "—", activityTechnicalValue(""))
		require.Equal(t, "fetch", activityTechnicalValue("fetch"))
	})
	t.Run("an unrecorded attempt is a dash", func(t *testing.T) {
		require.Equal(t, "—", activityTechnicalAttempt(domain.BookPreparationJob{}))
		require.Equal(t, "2", activityTechnicalAttempt(domain.BookPreparationJob{Attempt: 2}))
	})
	t.Run("an analysis carries its number", func(t *testing.T) {
		require.Equal(t, "Analysis #2", activityTechnicalKind(domain.BookPreparationJob{Kind: domain.BookPreparationKindAnalysis, DisplayNumber: 2}))
		require.Equal(t, "EPUB acquisition", activityTechnicalKind(domain.BookPreparationJob{Kind: domain.BookPreparationKindEPUBAcquisition}))
	})
	t.Run("headings and Done links", func(t *testing.T) {
		require.Equal(t, "Show 1 older Book", "Show "+activityDoneHiddenText(1))
		require.Equal(t, "In progress · 2", activityCountHeading("In progress", 2))
		require.Equal(t, "/activity?done=all#activity-done", activityDoneURL(true))
		require.Equal(t, "/activity#activity-done", activityDoneURL(false))
	})
}

func TestActivityCancellableJobIsTheQueuedOrRunningAnalysis(t *testing.T) {
	t.Parallel()
	view, _ := fixtureActivity(t, false)
	job, ok := activityCancellableJob(activityEntry(t, view.InProgress, "fixture-running"))
	require.True(t, ok)
	assert.Equal(t, int64(59), job.JobID)
	_, ok = activityCancellableJob(activityEntry(t, view.InProgress, "fixture-not-analyzed"))
	assert.False(t, ok)
	_, ok = activityCancellableJob(view.Done[0])
	assert.False(t, ok, "a Done Book cancels nothing")

	book := domain.MyBook{Book: domain.Book{ID: "queued"}}
	for _, tt := range []struct {
		name string
		job  domain.BookPreparationJob
		want bool
	}{
		{"queued analysis", domain.BookPreparationJob{JobID: 7, Kind: domain.BookPreparationKindAnalysis, Stage: domain.BookPreparationStageAnalysis, Lifecycle: domain.JobLifecycleQueued}, true},
		{"queued finalization", domain.BookPreparationJob{JobID: 7, Kind: domain.BookPreparationKindAnalysis, Stage: domain.BookPreparationStageFinalize, Lifecycle: domain.JobLifecycleQueued}, false},
		{"queued acquisition", domain.BookPreparationJob{JobID: 7, Kind: domain.BookPreparationKindEPUBAcquisition, Lifecycle: domain.JobLifecycleQueued}, false},
		{"failed analysis", domain.BookPreparationJob{JobID: 7, Kind: domain.BookPreparationKindAnalysis, Stage: domain.BookPreparationStageAnalysis, Lifecycle: domain.JobLifecycleFailed}, false},
	} {
		entry := activityBook{Book: &book, State: domain.BookState{Group: domain.BookStateWait, Condition: domain.ConditionQueued}, Jobs: []domain.BookPreparationJob{tt.job}}
		_, ok := activityCancellableJob(entry)
		assert.Equal(t, tt.want, ok, tt.name)
	}
}

func TestActivityListsAReadableBookWithALiveJobInProgress(t *testing.T) {
	t.Parallel()
	now := activityTestNow
	store := fixtures.NewStoreAt(now)
	books, err := store.ListMyBooksWithEvidence(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	for _, row := range []struct {
		job  domain.BookPreparationJob
		step int
		want string
	}{
		{domain.BookPreparationJob{Kind: domain.BookPreparationKindClassical, Lifecycle: domain.JobLifecycleRunning}, 0, "Running · 7 min"},
		{domain.BookPreparationJob{Kind: domain.BookPreparationKindAnalysis, Stage: domain.BookPreparationStageAnalysis, Lifecycle: domain.JobLifecycleQueued}, 1, "Queued · 7 min"},
		{domain.BookPreparationJob{Kind: domain.BookPreparationKindAnalysis, Stage: domain.BookPreparationStageFinalize, Lifecycle: domain.JobLifecycleRunning}, 2, "Running · 7 min"},
	} {
		job := row.job
		// The row's own creation says how long it has run.
		job.BookID, job.BookTitle, job.CreatedAt = fixtures.BookID, "Der lange Weg nach Hause", now.Add(-7*time.Minute)
		view := newActivityView(books, []domain.BookPreparationJob{job}, now, false, nil)
		entry := activityEntry(t, view.InProgress, fixtures.BookID)
		assert.Equal(t, domain.BookStateFine, entry.State.Group, "the Book itself is readable")
		steps := activityStepsFor(entry, now)
		assert.Equal(t, activityStepRunning, steps[row.step].State)
		assert.Equal(t, row.want, steps[row.step].Detail)
		assert.NotContains(t, activityKeys(view.Done), fixtures.BookID)
	}
}

func TestActivityKeepsAReadableBookWhoseOnlyLiveJobMakesItsDeviceFileOutOfPreparation(t *testing.T) {
	t.Parallel()
	now := activityTestNow
	store := fixtures.NewStoreAt(now)
	books, err := store.ListMyBooksWithEvidence(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	generation := domain.BookPreparationJob{
		Kind: domain.BookPreparationKindClassicalGeneration, BookID: fixtures.BookID,
		BookTitle: "Der lange Weg nach Hause", CreatedAt: now.Add(-7 * time.Minute), Lifecycle: domain.JobLifecycleRunning,
	}
	view := newActivityView(books, []domain.BookPreparationJob{generation}, now, false, nil)
	assert.NotContains(t, activityKeys(view.InProgress), fixtures.BookID, "making a device file is not preparation")
	assert.Contains(t, activityKeys(view.Done), fixtures.BookID)
	entry := activityEntry(t, view.Done, fixtures.BookID)
	assert.Equal(t, -1, activityCurrentStep(entry), "the Book is not on a preparation step")
}

func TestActivityTimelineOffersRetryOnlyForTheNewestGeneration(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 3, 10, 0, 0, 0, time.UTC)
	book := domain.MyBook{Book: domain.Book{ID: "book-1"}}
	jobs := []domain.BookPreparationJob{
		{Kind: domain.BookPreparationKindClassicalGeneration, JobID: 3, BookID: "book-1", Lifecycle: domain.JobLifecycleFailed, CreatedAt: now.Add(-2 * time.Hour)},
		{Kind: domain.BookPreparationKindAnalysis, JobID: 2, BookID: "book-1", Lifecycle: domain.JobLifecycleCompleted, CreatedAt: now.Add(-3 * time.Hour)},
		{Kind: domain.BookPreparationKindClassicalGeneration, JobID: 1, BookID: "book-1", Lifecycle: domain.JobLifecycleFailed, CreatedAt: now.Add(-4 * time.Hour)},
	}
	events := activityTimeline(activityBook{Key: "book-1", Title: "Anabasis", Book: &book, Jobs: jobs}, now)
	require.Len(t, events, 3)
	assert.Nil(t, events[0].Action, "an older failed generation is history")
	assert.NotNil(t, events[2].Action, "the newest failed generation carries Retry")
}

func TestActivityCoverGeneratesACoverForABookWithoutAnImage(t *testing.T) {
	t.Parallel()
	bare := activityBook{
		Key:   fixtures.BookID,
		Title: "Der lange Weg nach Hause",
		Book: &domain.MyBook{
			Book: domain.Book{ID: fixtures.BookID, Title: "Der lange Weg nach Hause", Author: "Ada Lovelace", LanguageTag: "de"},
		},
	}
	html := renderPattern(t, activityCover(bare), "")
	assert.Contains(t, html, `class="generated-cover generated-cover--greek generated-cover--long"`)
	assert.Contains(t, html, `class="generated-cover__language">DE</span>`)
	assert.Contains(t, html, `class="generated-cover__title" lang="en">Der lange Weg nach Hause</span>`)
	assert.Contains(t, html, `class="generated-cover__author">Ada Lovelace</span>`)
	assert.NotContains(t, html, "<img")
	assert.NotContains(t, html, "activity-card__cover-blank")

	classicalWork := activityBook{
		Key:   "book-iliad",
		Title: "Iliad",
		Book: &domain.MyBook{
			Book:        domain.Book{ID: "book-iliad", Title: "Iliad", Author: "Homer", LanguageTag: "grc"},
			ReadingUnit: &domain.BookReadingUnit{WorkTitle: "Iliad", OriginalTitle: "Ἰλιάς"},
		},
	}
	html = renderPattern(t, activityCover(classicalWork), "")
	assert.Contains(t, html, `class="generated-cover__title" lang="grc">Ἰλιάς</span>`)

	left := activityBook{Key: "Ausgelesener Roman", Title: "Ausgelesener Roman"}
	html = renderPattern(t, activityCover(left), "")
	assert.Contains(t, html, `class="generated-cover__title" lang="en">Ausgelesener Roman</span>`)
	assert.NotContains(t, html, "generated-cover__author")
}

func TestActivityCoverKeepsTheCoverImageWhenThereIsOne(t *testing.T) {
	t.Parallel()
	withCover := activityBook{
		Key:   fixtures.BookID,
		Title: "Der lange Weg nach Hause",
		Book: &domain.MyBook{
			Book:  domain.Book{ID: fixtures.BookID, Title: "Der lange Weg nach Hause", LanguageTag: "de"},
			Cover: domain.BookCover{State: domain.BookCoverAvailable, Width: 52, Height: 76},
		},
	}
	html := renderPattern(t, activityCover(withCover), "")
	assert.Contains(t, html, `class="book-cover-media__image"`)
	assert.NotContains(t, html, "generated-cover")
}

func TestActivityStepsReadThePendingLibraryFileAndAReadableBook(t *testing.T) {
	t.Parallel()
	view, now := fixtureActivity(t, false)
	t.Run("a new pushed file being acquired is on its first step", func(t *testing.T) {
		entry := view.Done[0]
		book := *entry.Book
		book.HasPendingLibraryFile = true
		book.EPUBAcquisition = &domain.EPUBAcquisitionStatus{State: domain.JobLifecycleRunning, Since: now.Add(-3 * time.Minute)}
		entry.Book = &book
		require.Equal(t, 0, activityCurrentStep(entry))
		require.Equal(t, "Running · 3 min", activityStepsFor(entry, now)[0].Detail)
	})
	t.Run("a readable Book with no live job is on no step", func(t *testing.T) {
		require.Equal(t, -1, activityCurrentStep(view.Done[0]))
	})
	t.Run("a Book that needs action cancels nothing", func(t *testing.T) {
		_, ok := activityCancellableJob(activityEntry(t, view.Attention, "fixture-failed"))
		require.False(t, ok)
	})
}

func TestActivityAndTheHeaderPopoverShareADependencyParsingFailureState(t *testing.T) {
	t.Parallel()
	now := activityTestNow
	ready := domain.NewReadyLanguages([]string{"de"})
	signals := domain.AnalysisSignals{
		Content:     domain.ContentCurrentEPUB,
		Published:   domain.PublishedNone,
		LatestRun:   domain.RunFailed,
		FailureCode: domain.BookPreparationCodeDependencyParsingUnavailable,
	}
	german := needsActionBook(signals)
	german.Book.ID = "german"
	french := needsActionBook(signals)
	french.Book.ID = "french"
	french.Book.LanguageTag = "fr"
	books := []domain.MyBook{german, french}

	view := newActivityView(books, nil, now, true, ready)
	require.Len(t, view.Attention, 1)
	assert.Equal(t, domain.BookStateRetry, activityEntry(t, view.Attention, "german").State.Group, "a ready language retries")
	assert.NotContains(t, activityKeys(view.Attention), "french", "an unready language is never attention")
	assert.Empty(t, view.Done, "without a job an Unavailable Book has no Activity row")

	assert.Len(t, view.Attention, domain.CountBookStates(books, now, ready).NeedsAction, "the header pill and Activity agree")
	popover := newActivityPopover(view)
	assert.Equal(t, activityKeys(view.Attention), activityKeys(popover.Attention), "the header popover and Activity agree")
}

func TestActivityListsAFailedUnavailableBookUnderDoneWithItsNote(t *testing.T) {
	t.Parallel()
	now := activityTestNow
	finished := now.Add(-time.Hour)
	book := needsActionBook(domain.AnalysisSignals{
		Content:     domain.ContentCurrentEPUB,
		Published:   domain.PublishedNone,
		LatestRun:   domain.RunFailed,
		FailureCode: domain.BookPreparationCodeDependencyParsingUnavailable,
	})
	book.Book.ID = "french"
	book.Book.Title = "Le livre indisponible"
	book.Book.LanguageTag = "fr"
	// The EPUB acquisition completed, so the ready line would claim the Book is
	// ready to read; its failed analysis makes it Unavailable instead.
	acquired := now.Add(-90 * time.Minute)
	jobs := []domain.BookPreparationJob{
		{
			Kind: domain.BookPreparationKindEPUBAcquisition, JobID: 2, BookID: "french",
			Lifecycle: domain.JobLifecycleCompleted, Stage: domain.BookPreparationStageFetch,
			CreatedAt: now.Add(-2 * time.Hour), FinishedAt: &acquired,
		},
		{
			Kind: domain.BookPreparationKindAnalysis, JobID: 1, BookID: "french",
			Lifecycle: domain.JobLifecycleFailed, Stage: domain.BookPreparationStageAnalysis,
			Code:      domain.BookPreparationCodeDependencyParsingUnavailable,
			CreatedAt: now.Add(-2 * time.Hour), FinishedAt: &finished,
		},
	}

	view := newActivityView([]domain.MyBook{book}, jobs, now, false, domain.NewReadyLanguages([]string{"de"}))
	t.Run("an Unavailable Book never needs attention", func(t *testing.T) {
		require.Empty(t, view.Attention)
	})
	t.Run("the finished Book is listed under Done", func(t *testing.T) {
		require.Len(t, view.Done, 1)
	})

	var out bytes.Buffer
	require.NoError(t, activityDoneCard(view.Done[0], now, "csrf").Render(context.Background(), &out))
	card := out.String()
	t.Run("the card says why the Book cannot be prepared", func(t *testing.T) {
		require.Contains(t, card, "This server can&#39;t analyse this Book&#39;s language. You can still read it without word counts.")
	})
	t.Run("the card does not call it ready to read", func(t *testing.T) {
		require.NotContains(t, card, "Ready to read")
		require.NotContains(t, card, "ready since", "the note takes the ready line's place")
	})
}

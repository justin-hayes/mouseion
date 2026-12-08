package webapp

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readyEntry is a Done Book in Reading whose newest completed job ended at
// finished.
func readyEntry(key string, finished time.Time) activityBook {
	book := domain.MyBook{Book: domain.Book{ID: key, Title: key}}
	return activityBook{Key: key, Title: key, Book: &book, Jobs: []domain.BookPreparationJob{{
		BookID: key, Kind: domain.BookPreparationKindAnalysis, Lifecycle: domain.JobLifecycleCompleted, CreatedAt: finished.Add(-time.Minute), FinishedAt: &finished,
	}}}
}

func TestNewActivityPopoverListsTheBooksReadyInTheLastDayNewestFirstAndCapsThem(t *testing.T) {
	t.Parallel()
	now := activityTestNow
	view := activityView{Now: now, Done: []activityBook{
		readyEntry("older", now.Add(-2*time.Hour)),
		readyEntry("too-old", now.Add(-25*time.Hour)),
		readyEntry("newest", now.Add(-10*time.Minute)),
		readyEntry("third", now.Add(-5*time.Hour)),
		readyEntry("edge", now.Add(-24*time.Hour)),
		{Key: "gone", Title: "gone", Jobs: readyEntry("gone", now.Add(-time.Hour)).Jobs},
	}}
	popover := newActivityPopover(view)
	var keys []string
	for _, ready := range popover.Ready {
		keys = append(keys, ready.Book.Key)
	}
	assert.Equal(t, []string{"newest", "older", "third"}, keys, "newest first, at most three, only within 24 hours, none that left Reading")

	view.Done = view.Done[:2]
	assert.Equal(t, []string{"older"}, []string{newActivityPopover(view).Ready[0].Book.Key}, "a Book older than a day is left out")

	t.Run("an Unavailable Book is never listed as ready", func(t *testing.T) {
		unavailable := readyEntry("unavailable", now.Add(-time.Minute))
		unavailable.State = domain.BookState{Group: domain.BookStateUnavailable, Condition: domain.ConditionLanguageUnsupported}
		require.Empty(t, newActivityPopover(activityView{Now: now, Done: []activityBook{unavailable}}).Ready)
	})
}

func TestNewActivityPopoverSharesActivitysStates(t *testing.T) {
	t.Parallel()
	view, _ := fixtureActivity(t, true)
	popover := newActivityPopover(view)
	assert.Equal(t, activityKeys(view.Attention), activityKeys(popover.Attention))
	assert.Equal(t, activityKeys(view.InProgress), activityKeys(popover.Preparing))
}

func TestActivityPopoverStepLineAgreesWithActivitysSteps(t *testing.T) {
	t.Parallel()
	view, now := fixtureActivity(t, true)
	require.NotEmpty(t, view.InProgress)
	for _, entry := range view.InProgress {
		line, percent := activityPopoverStepLine(entry)
		current := activityCurrentStep(entry)
		if current < 0 {
			assert.Equal(t, "Waiting to start", line, entry.Key)
			assert.Nil(t, percent)
			continue
		}
		assert.Contains(t, line, fmt.Sprintf("step %d of 3", current+1), entry.Key)
		steps := activityStepsFor(entry, now)
		assert.Equal(t, steps[current].Percent, percent, "%s: the percent is the Activity page's, and only where real", entry.Key)
	}
}

func renderPopover(t *testing.T, popover activityPopover) string {
	t.Helper()
	activity := headerActivity{PreparingBooks: []string{"a"}, NeedsAttention: len(popover.Attention), Popover: &popover}
	var output bytes.Buffer
	require.NoError(t, ActivityIndicator(activity, "csrf-token").Render(context.Background(), &output))
	return output.String()
}

func TestActivityIndicatorRendersThePopoverAndKeepsTheCompactLink(t *testing.T) {
	t.Parallel()
	view, _ := fixtureActivity(t, true)
	html := renderPopover(t, newActivityPopover(view))
	requireMarkup(t, html,
		`<span id="site-header-activity" class="site-header__activity site-header__activity--popover"`,
		`<details id="site-header-activity-popover" class="activity-popover" hx-preserve>`,
		`<h2 id="activity-popover-heading" class="activity-popover__heading">Background activity</h2>`,
		`<a class="activity-popover__all" href="/activity">See all</a>`,
		`<a class="activity-pill activity-pill--attention" href="/activity"`,
	)
	assert.Contains(t, html, `How to push again`, "a dead end offers its one action")
	assert.Contains(t, html, `aria-label="Details for Unbrauchbare Datei"`)
	assert.Contains(t, html, `href="/activity#activity-book-fixture-unusable-file"`, "Details lands on the Book's card")
	assert.NotContains(t, html, "/remove", "Remove is never in the popover")
	assert.NotContains(t, html, ">Remove<")
	assert.Contains(t, html, `activity-popover__row--preparing`)
}

func TestActivityPopoverShowsAPercentAndBarOnlyForRealProgress(t *testing.T) {
	t.Parallel()
	view, _ := fixtureActivity(t, true)
	popover := newActivityPopover(view)
	html := renderPopover(t, popover)
	var withPercent int
	for _, entry := range popover.Preparing {
		if _, percent := activityPopoverStepLine(entry); percent != nil {
			withPercent++
		}
	}
	assert.Equal(t, withPercent, bytes.Count([]byte(html), []byte(`class="activity-popover__percent"`)), "one percent per Book that reports one")
	assert.Equal(t, withPercent, bytes.Count([]byte(html), []byte(`class="activity-popover__bar"`)), "one bar per percent")
}

func TestActivityPopoverReadyRowNamesTheLocalTime(t *testing.T) {
	t.Parallel()
	now := activityTestNow
	popover := newActivityPopover(activityView{Now: now, Done: []activityBook{readyEntry("Der ferne Spiegel", now.Add(-4*time.Hour))}})
	html := renderPopover(t, popover)
	requireMarkup(t, html,
		`<strong class="activity-popover__title">Der ferne Spiegel</strong> is ready`,
		`<span class="activity-popover__when">Today, 08:00</span>`,
	)
}

func TestActivityPopoverWithoutRowsSaysSo(t *testing.T) {
	t.Parallel()
	assert.Contains(t, renderPopover(t, activityPopover{Now: activityTestNow}), `class="activity-popover__empty"`)
}

func TestActivityIndicatorWithoutAPopoverIsThePlainLink(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	require.NoError(t, ActivityIndicator(headerActivity{PreparingBooks: []string{"a"}}, "csrf").Render(context.Background(), &output))
	assert.NotContains(t, output.String(), "<details")
	assert.NotContains(t, output.String(), "site-header__activity--popover")
}

func TestActivityPollRefreshesTheOpenPopoverOutOfBand(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, nil)
	response := pollActivity(t, h, cookies, "fixture-running")
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	requireMarkup(t, body,
		`<details id="site-header-activity-popover" class="activity-popover" hx-preserve>`,
		`<span id="activity-popover-pill" class="activity-pill activity-pill--attention" data-activity="attention" hx-swap-oob="true">`,
		`<div id="activity-popover-body" class="activity-popover__body" hx-swap-oob="true">`,
	)
	assert.Contains(t, body, "Analyse läuft", "the running Book is listed")
}

func TestActivityPopoverMovesAFinishedBookFromPreparingToReady(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSessionWith(t, nil)
	require.True(t, store.FinishFixturePreparation("fixture-running", time.Now()))
	body := pollActivity(t, h, cookies, "fixture-running").Body.String()
	assert.Contains(t, body, `<strong class="activity-popover__title">Analyse läuft</strong> is ready`)
	assert.NotContains(t, body, `activity-popover__row--preparing" data-book-key="fixture-running"`)
	assert.Contains(t, body, `activity-popover__row--ready" data-book-key="fixture-running"`)
}

func TestShellPagesCarryThePopoverWhileThePillShows(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, nil)
	for _, path := range []string{"/activity", "/reading", "/catalogs"} {
		t.Run(path, func(t *testing.T) {
			body := catalogPage(t, h, cookies, path).Body.String()
			require.Contains(t, body, `<details id="site-header-activity-popover"`)
			require.Contains(t, body, `Background activity</h2>`)
		})
	}
}

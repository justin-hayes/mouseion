package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// activitySection is the markup of one Activity section.
func activitySection(t *testing.T, body, id string) string {
	t.Helper()
	start := strings.Index(body, `<section id="`+id+`"`)
	require.GreaterOrEqual(t, start, 0, "no section %q", id)
	end := strings.Index(body[start:], "</section>")
	require.GreaterOrEqual(t, end, 0)
	return body[start : start+end]
}

// activityCard is the markup of one Book's card.
func activityCard(t *testing.T, body, key string) string {
	t.Helper()
	start := strings.Index(body, `<article id="`+activityBookAnchor(key)+`"`)
	require.GreaterOrEqual(t, start, 0, "no card for %q", key)
	end := strings.Index(body[start:], "</article>")
	require.GreaterOrEqual(t, end, 0)
	return body[start : start+end]
}

// activityFixtureSession builds the fixture session with the store and both
// clocks pinned to activityTestNow, so the Activity wording it renders is
// deterministic whatever the wall clock.
func activityFixtureSession(t *testing.T) (http.Handler, []*http.Cookie, string, *fixtures.Store) {
	t.Helper()
	return fixtureSessionWithStore(t, fixtures.NewStoreAt(activityTestNow), func(services *Services) {
		services.Clock = func() time.Time { return activityTestNow }
		services.ActivityClock = func() time.Time { return activityTestNow }
	})
}

func TestActivityPageShowsEachSectionGroupedByBook(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := activityFixtureSession(t)
	response := activityPageRequest(t, h, cookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	body := response.Body.String()
	view, _ := fixtureActivity(t, false)

	requireMarkup(t, body,
		`<title>Activity · Mouseion</title>`,
		`<body class="activity-shell">`,
		`<h1>Activity</h1>`,
		`<h2 id="activity-attention-heading" class="activity-section__heading"><span class="activity-section__dot" aria-hidden="true"></span>`+activityCountHeading("Needs your attention", len(view.Attention))+`</h2>`,
		`<h2 id="activity-progress-heading" class="activity-section__heading"><span class="activity-section__dot" aria-hidden="true"></span>`+activityCountHeading("In progress", len(view.InProgress))+`</h2>`,
		`<h2 id="activity-done-heading" class="activity-section__heading">Done</h2>`,
	)
	assert.Less(t, strings.Index(body, `id="activity-attention"`), strings.Index(body, `id="activity-progress"`))
	assert.Less(t, strings.Index(body, `id="activity-progress"`), strings.Index(body, `id="activity-done"`))
	assert.Contains(t, body, `data-navigation-context=""`, "Activity is no section of the main navigation")

	t.Run("a dead end offers Reading's actions back to Activity", func(t *testing.T) {
		card := activityCard(t, activitySection(t, body, "activity-attention"), "fixture-unusable-file")
		requireMarkup(t, card,
			`data-book-state="dead-end"`,
			`<a href="/books/fixture-unusable-file">Unbrauchbare Datei</a>`,
			`status-pill--neutral`, `New file`,
			`<span class="activity-card__phrase">Not a usable EPUB</span>`,
			`The pushed file isn&#39;t a usable EPUB`,
			`href="/devices#calibre-plugin">How to push again</a>`,
			`action="/library/books/fixture-unusable-file/remove"`,
			`<input type="hidden" name="return_to" value="/activity">`,
			`aria-label="Remove Unbrauchbare Datei from Reading">Remove</button>`,
		)
		assert.NotContains(t, card, "Retry")
	})

	t.Run("a failure offers Retry, which returns to Activity", func(t *testing.T) {
		card := activityCard(t, body, "fixture-failed")
		requireMarkup(t, card,
			`action="/reading/books/fixture-failed/reanalyze"`,
			`<input type="hidden" name="return_to" value="/activity">`,
			`>Retry analysis</button>`,
			`aria-label="Details for Fehlgeschlagene Analyse">Details</a>`,
		)
	})

	t.Run("codes, stages and UTC stay behind Technical details", func(t *testing.T) {
		card := activityCard(t, body, "fixture-unusable-file")
		outside, disclosure, found := strings.Cut(card, `<details class="activity-technical">`)
		require.True(t, found, "the card has Technical details")
		requireMarkup(t, disclosure,
			`<summary>Technical details</summary>`,
			`role="region" aria-label="Jobs for Unbrauchbare Datei" tabindex="0"`,
			`<th scope="col">Created (UTC)</th>`,
			`<td>EPUB acquisition</td><td>Failed</td><td>source</td><td>source_format_unknown</td><td>1</td>`,
		)
		assert.NotContains(t, outside, "source_format_unknown")
		assert.NotContains(t, outside, "UTC")
	})

	t.Run("a preparing Book shows its Step progress and Cancel", func(t *testing.T) {
		card := activityCard(t, activitySection(t, body, "activity-progress"), "fixture-running")
		requireMarkup(t, card,
			`<span class="activity-card__typical">Usually takes about 10 minutes</span>`,
			`<ol class="activity-steps" aria-label="Preparation steps">`,
			`<li class="activity-step activity-step--done" data-step-state="done">`,
			`<li class="activity-step activity-step--running" data-step-state="running"><span class="activity-step__bar" aria-hidden="true"><span class="activity-step__fill" style="width:35%;"></span></span>`,
			`<span class="activity-step__label">2 · Analyse text</span> <span class="activity-step__detail">35% · running · 12 min</span>`,
			`<li class="activity-step activity-step--waiting" data-step-state="waiting">`,
			`aria-label="Timeline for Analyse läuft"`,
			`<span class="activity-event__title">Book file received</span>`,
			`<span class="activity-event__title">Couldn&#39;t make the device file</span>`,
			`The text no longer matches the published analysis, so no device file was made.`,
			`action="/reading/books/fixture-running/retry-device-file"`,
			`aria-label="Retry making the device file">Retry</button>`,
			`You can leave this page. We&#39;ll show a notice when Analyse läuft is ready to read.`,
			`action="/jobs/59/cancel"`,
			`aria-label="Cancel analysis of Analyse läuft">Cancel analysis</button>`,
		)
	})

	t.Run("a Book with no job offers Start now back to Activity", func(t *testing.T) {
		card := activityCard(t, body, "fixture-not-analyzed")
		requireMarkup(t, card, `action="/reading/books/fixture-not-analyzed/reanalyze"`, `value="/activity"`, `>Start now</button>`)
		assert.NotContains(t, card, "activity-timeline", "no job, no timeline")
	})

	t.Run("Done shows each Book ready to read with its timeline", func(t *testing.T) {
		done := activitySection(t, body, "activity-done")
		card := activityCard(t, done, fixtures.BookID)
		requireMarkup(t, card,
			`<span class="activity-ready">`, `Ready to read`,
			`succeeded on the 2nd try`,
			`in Technical details</p>`,
		)
		left := activityCard(t, done, "fixture-left-reading")
		assert.Contains(t, left, `<h3 id="activity-book-fixture-left-reading-title" class="activity-card__title">Ausgelesener Roman</h3>`, "a Book that left Reading has no link")
		assert.Contains(t, left, "no longer in Reading")
		assert.Contains(t, left, "From Justin&#39;s Library (Calibre)", "the origin is read from the job, so a Book that left Reading keeps it")
		assert.NotContains(t, card, "(Calibre)", "a Book with no push provenance shows no origin")
		assert.NotContains(t, left, "Ready to read")
		requireMarkup(t, done,
			`<nav class="segmented activity-done-window" aria-label="Show finished Books">`,
			`href="/activity#activity-done" aria-current="page">Last 7 days</a>`,
			`<a href="/activity?done=all#activity-done">Show 1 older Book</a>`,
		)
		assert.NotContains(t, done, "fixture-stale")
	})

	t.Run("All lists the older Books", func(t *testing.T) {
		all := activityGet(t, h, cookies, "/activity?done=all")
		require.Equal(t, http.StatusOK, all.Code)
		done := activitySection(t, all.Body.String(), "activity-done")
		assert.Contains(t, done, `href="/activity?done=all#activity-done" aria-current="page">All</a>`)
		assert.Contains(t, done, `id="activity-book-fixture-stale"`)
		assert.NotContains(t, done, "older Book")
	})

	t.Run("an outcome message shows above the sections", func(t *testing.T) {
		page := activityGet(t, h, cookies, "/activity?message="+url.QueryEscape("Analysis cancelled.")+"&error="+url.QueryEscape("This analysis could not be cancelled."))
		assert.Contains(t, page.Body.String(), "Analysis cancelled.")
		assert.Contains(t, page.Body.String(), "This analysis could not be cancelled.")
	})
}

func TestActivityPageRendersEmptyAndCatalogStates(t *testing.T) {
	t.Parallel()
	render := func(view activityView) string {
		var output bytes.Buffer
		require.NoError(t, ActivityPage(domain.User{Username: "learner"}, "csrf", view, "", "").Render(context.Background(), &output))
		return output.String()
	}
	empty := render(activityView{})
	requireMarkup(t, empty, `<h2>All quiet</h2>`, `href="/catalogs">Browse the Catalog</a>`)
	// Activity is a sub-page of Reading: the compact header leads back there.
	requireMarkup(t, empty, `<a class="site-header__back" href="/reading" aria-label="Back to Reading">`)
	assert.NotContains(t, empty, `id="activity-done"`)

	catalog := render(activityView{CatalogCode: "classical_catalog_legacy_rows"})
	requireMarkup(t, catalog, `Classical catalog unavailable`, `<summary>Technical details</summary>`, `<code>classical_catalog_legacy_rows</code>`)
	assert.NotContains(t, catalog, "Nothing in the background")

	older := render(activityView{DoneHidden: 2})
	requireMarkup(t, older, `Nothing finished in the last 7 days.`, `Show 2 older Books`)
}

func TestActivityPageFailsWhenItsReadsFail(t *testing.T) {
	t.Parallel()
	t.Run("jobs", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Jobs = stubJobsStore{err: errors.New("database down")}
		})
		assert.Equal(t, http.StatusInternalServerError, activityPageRequest(t, h, cookies).Code)
	})
	t.Run("Books", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Reading = failingBooksReadingStore{services.Store.Reading}
		})
		assert.Equal(t, http.StatusInternalServerError, activityPageRequest(t, h, cookies).Code)
	})
	t.Run("catalog", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Catalogs = failingLegacyCatalogsStore{services.Store.Catalogs}
		})
		assert.Equal(t, http.StatusInternalServerError, activityPageRequest(t, h, cookies).Code)
	})
}

type failingBooksReadingStore struct{ ReadingStore }

func (failingBooksReadingStore) ListMyBooksWithEvidence(context.Context, string) ([]domain.MyBook, error) {
	return nil, errors.New("database down")
}

func (failingBooksReadingStore) GetBookDetail(context.Context, string, string) (domain.MyBook, error) {
	return domain.MyBook{}, errors.New("database down")
}

type failingLegacyCatalogsStore struct{ CatalogsStore }

func (failingLegacyCatalogsStore) ListLegacyLanguageRows(context.Context, string) ([]domain.LegacyLanguageRows, error) {
	return nil, errors.New("database down")
}

func TestActivityPageShowsTheBlockedClassicalCatalog(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Catalogs = legacyCatalogsStore{services.Store.Catalogs}
	})
	response := activityPageRequest(t, h, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), "<code>classical_catalog_legacy_rows</code>")
}

type legacyCatalogsStore struct{ CatalogsStore }

func (legacyCatalogsStore) ListLegacyLanguageRows(context.Context, string) ([]domain.LegacyLanguageRows, error) {
	return []domain.LegacyLanguageRows{{}}, nil
}

func TestJobsAddressesRedirectToActivity(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	cases := map[string]string{
		"/jobs":                "/activity",
		"/jobs?message=Queued": "/activity?message=Queued",
		"/jobs/42":             "/activity?done=all#activity-book-fixture-book",
		"/jobs/59":             "/activity?done=all#activity-book-fixture-running",
		"/jobs/43/status":      "/activity?done=all#activity-book-fixture-failed",
	}
	for path, want := range cases {
		response := activityGet(t, h, cookies, path)
		assert.Equal(t, http.StatusSeeOther, response.Code, path)
		assert.Equal(t, want, response.Header().Get("Location"), path)
	}

	t.Run("a job page's open poll navigates instead of swapping", func(t *testing.T) {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/jobs/59/status", nil)
		request.Header.Set("Hx-Request", "true")
		for _, cookie := range cookies {
			request.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		h.ServeHTTP(response, request)
		assert.Equal(t, http.StatusOK, response.Code)
		assert.Equal(t, "/activity?done=all#activity-book-fixture-running", response.Header().Get("Hx-Redirect"))
		assert.Empty(t, response.Body.String())
	})
	t.Run("an id that is no number is not found", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, activityGet(t, h, cookies, "/jobs/latest").Code)
	})
	t.Run("a signed-out request is sent to sign in", func(t *testing.T) {
		assert.NotEqual(t, http.StatusOK, activityGet(t, h, nil, "/jobs/42").Code)
		assert.NotEqual(t, http.StatusOK, activityGet(t, h, nil, "/activity").Code)
	})
}

// analysisLookup overrides the fixture analysis Get.
type analysisLookup struct {
	fixtures.Analysis
	status analysis.Status
	err    error
}

func (a analysisLookup) Get(context.Context, string, int64) (analysis.Status, error) {
	return a.status, a.err
}

func TestJobRedirectResolvesTheJobsBook(t *testing.T) {
	t.Parallel()
	session := func(t *testing.T, lookup analysisLookup, configure func(*Services)) (http.Handler, []*http.Cookie) {
		t.Helper()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Analysis = lookup
			if configure != nil {
				configure(services)
			}
		})
		return h, cookies
	}
	t.Run("another learner's job is not found", func(t *testing.T) {
		t.Parallel()
		h, cookies := session(t, analysisLookup{err: analysis.ErrNotFound}, nil)
		assert.Equal(t, http.StatusNotFound, activityGet(t, h, cookies, "/jobs/7").Code)
	})
	t.Run("a failed read fails", func(t *testing.T) {
		t.Parallel()
		h, cookies := session(t, analysisLookup{err: errors.New("database down")}, nil)
		assert.Equal(t, http.StatusInternalServerError, activityGet(t, h, cookies, "/jobs/7").Code)
	})
	t.Run("a job without a source lands on Activity", func(t *testing.T) {
		t.Parallel()
		h, cookies := session(t, analysisLookup{}, nil)
		assert.Equal(t, "/activity", activityGet(t, h, cookies, "/jobs/7").Header().Get("Location"))
	})
	t.Run("a job whose Book left Reading lands on Activity", func(t *testing.T) {
		t.Parallel()
		h, cookies := session(t, analysisLookup{status: analysis.Status{SourceMaterialID: "no-such-source"}}, nil)
		assert.Equal(t, "/activity", activityGet(t, h, cookies, "/jobs/7").Header().Get("Location"))
	})
	t.Run("a failed Book read fails", func(t *testing.T) {
		t.Parallel()
		h, cookies := session(t, analysisLookup{status: analysis.Status{SourceMaterialID: "fixture-running"}}, func(services *Services) {
			services.Store.Reading = failingBooksReadingStore{services.Store.Reading}
		})
		assert.Equal(t, http.StatusInternalServerError, activityGet(t, h, cookies, "/jobs/7").Code)
	})
}

func TestJobActionsReturnToActivity(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSession(t)
	post := func(path string) *httptest.ResponseRecorder {
		return performReadingRequest(t, h, http.MethodPost, path, url.Values{"csrf_token": {csrf}}, cookies)
	}
	cancelled := post("/jobs/59/cancel")
	require.Equal(t, http.StatusSeeOther, cancelled.Code)
	assert.Equal(t, "/activity?message=Analysis+cancelled.", cancelled.Header().Get("Location"))
	assert.Equal(t, http.StatusNotFound, post("/jobs/59/cancel").Code, "a job that no longer runs is not found")
	retried := post("/jobs/43/retry")
	require.Equal(t, http.StatusSeeOther, retried.Code)
	assert.Equal(t, "/activity?message=Analysis+retry+submitted.", retried.Header().Get("Location"))

	t.Run("a refused action says so on Activity", func(t *testing.T) {
		h, cookies, csrf, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Analysis = refusingJobActions{}
		})
		post := func(path string) *httptest.ResponseRecorder {
			return performReadingRequest(t, h, http.MethodPost, path, url.Values{"csrf_token": {csrf}}, cookies)
		}
		assert.Equal(t, "/activity?error=This+analysis+could+not+be+cancelled.", post("/jobs/59/cancel").Header().Get("Location"))
		assert.Equal(t, "/activity?error=This+analysis+is+not+available+for+retry.", post("/jobs/43/retry").Header().Get("Location"))
	})
}

// refusingJobActions refuses every Cancel and Retry.
type refusingJobActions struct{ fixtures.Analysis }

func (refusingJobActions) Cancel(context.Context, string, int64) (analysis.Status, error) {
	return analysis.Status{}, errors.New("not running")
}

func (refusingJobActions) Retry(context.Context, string, int64) (analysis.Handle, error) {
	return analysis.Handle{}, errors.New("not retryable")
}

func TestBookActionsFromActivityReturnThere(t *testing.T) {
	t.Parallel()
	t.Run("a recovery returns to Activity", func(t *testing.T) {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/reading/books/b/reanalyze", strings.NewReader("return_to=%2Factivity"))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		require.Equal(t, activityPath, bookActionPath(request, "b"))
	})
	t.Run("a removal returns to Activity itself only", func(t *testing.T) {
		require.Equal(t, activityPath, myBooksReturnURL("/activity"))
		require.Equal(t, "/reading", myBooksReturnURL("/activity?x=1"))
	})
}

// TestDeviceFileRetrySaysWhenNothingWasQueued covers the race where the Book
// left Reading after the Retry form rendered: nothing is queued and the page
// says so instead of claiming a submission.
func TestDeviceFileRetrySaysWhenNothingWasQueued(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSession(t)
	response := performReadingRequest(t, h, http.MethodPost, "/reading/books/fixture-running/retry-device-file", url.Values{
		"csrf_token": {csrf}, "return_to": {activityPath},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, activityPath+"?error="+url.QueryEscape(classicalGenerationNotInReadingMessage), response.Header().Get("Location"))
}

func TestActivityPagePrimesTheHeaderAttentionCount(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := activityFixtureSession(t)
	body := activityPageRequest(t, h, cookies).Body.String()
	view, _ := fixtureActivity(t, false)
	assert.Contains(t, body, attentionPillLabel(len(view.Attention)), "the pill counts what Needs your attention lists")
}

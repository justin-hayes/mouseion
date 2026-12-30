package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// renderShellWith renders the shell's primary navigation with a shell view.
func renderShellWith(t *testing.T, view *shellView) string {
	t.Helper()
	ctx := context.WithValue(context.Background(), shellViewContextKey{}, view)
	var output bytes.Buffer
	require.NoError(t, ShellLayout("Shell test", &domain.User{Username: "justin"}, "csrf", NavigationReading).Render(ctx, &output))
	return renderedPrimaryNavigation(t, output.String())
}

func germanShellView() *shellView {
	return &shellView{LastLanguage: "de", Options: []activeStudyLanguageOption{{Language: "de", DisplayName: "German", HasBooks: true}}}
}

func TestAccountMenuListsItsItemsInOrder(t *testing.T) {
	t.Parallel()
	navigation := renderShellWith(t, germanShellView())
	ordered := []string{
		`<summary aria-label="Account: justin">`,
		`<strong class="account-menu__name">justin</strong>`,
		`<span class="account-menu__context">Studying German</span>`,
		`href="/devices"`, `Devices &amp; sync</a>`,
		`href="/activity"`, `Activity</a>`,
		`href="/de/study/reports"`, `Reported words</a>`,
		`action="/logout"`, `Log out</button>`,
	}
	previous := -1
	for _, fragment := range ordered {
		position := strings.Index(navigation, fragment)
		require.GreaterOrEqual(t, position, 0, "account menu missing %q: %s", fragment, navigation)
		require.Greater(t, position, previous, "account menu moved %q before the prior item", fragment)
		previous = position
	}
	assert.Equal(t, 1, strings.Count(navigation, `href="/devices"`), "Devices lives only in the account menu")
}

func TestAccountMenuWithoutStudyLanguageOmitsReportedWords(t *testing.T) {
	t.Parallel()
	for name, view := range map[string]*shellView{"no study language": {}, "no shell view": nil} {
		t.Run(name, func(t *testing.T) {
			navigation := renderShellWith(t, view)
			assert.NotContains(t, navigation, "Reported words")
			assert.NotContains(t, navigation, "Studying")
			assert.Contains(t, navigation, "Devices &amp; sync")
			assert.Contains(t, navigation, "Log out")
		})
	}
}

func TestAccountMenuNamesThePageLanguage(t *testing.T) {
	t.Parallel()
	view := germanShellView()
	view.Options = append(view.Options, activeStudyLanguageOption{Language: "it", DisplayName: "Italian", HasBooks: true})
	view.PageLanguage = "it"
	navigation := renderShellWith(t, view)
	assert.Contains(t, navigation, `Studying Italian`)
	assert.Contains(t, navigation, `href="/it/study/reports"`)
}

func TestAccountInitial(t *testing.T) {
	t.Parallel()
	for username, want := range map[string]string{"justin": "J", "ölmann": "Ö", "  ada": "A", "": "?", "λύκος": "Λ"} {
		assert.Equal(t, want, accountInitial(username), username)
	}
}

func TestActivityIndicatorShowsOnlyWhileBooksArePreparingOrNeedAttention(t *testing.T) {
	t.Parallel()
	render := func(t *testing.T, activity headerActivity) string {
		t.Helper()
		var output bytes.Buffer
		require.NoError(t, ActivityIndicator(activity, "csrf").Render(context.Background(), &output))
		return output.String()
	}
	t.Run("one Book preparing", func(t *testing.T) {
		html := render(t, headerActivity{PreparingBooks: []string{"book-a"}})
		assert.Contains(t, html, `<a class="activity-pill" href="/activity" aria-label="Background activity: preparing 1 book" data-activity="preparing">`)
		assert.Contains(t, html, `<span class="activity-pill__text">Preparing 1 book</span>`)
		assert.Contains(t, html, `hx-get="/shell/activity?preparing=book-a"`)
		assert.Contains(t, html, `hx-trigger="every 5s"`)
		assert.Contains(t, html, `hx-swap="outerHTML"`)
	})
	t.Run("several Books preparing", func(t *testing.T) {
		html := render(t, headerActivity{PreparingBooks: []string{"book-a", "book-b", "book-c"}})
		assert.Contains(t, html, `aria-label="Background activity: preparing 3 books"`)
		assert.Contains(t, html, `Preparing 3 books`)
	})
	t.Run("one Book needs attention and nothing runs", func(t *testing.T) {
		html := render(t, headerActivity{NeedsAttention: 1})
		assert.Contains(t, html, `<a class="activity-pill activity-pill--attention" href="/activity" aria-label="Background activity: 1 book needs attention" data-activity="attention">`)
		assert.Contains(t, html, `<span class="activity-pill__text">1 book needs attention</span>`)
		assert.NotContains(t, html, "hx-get", "an error pill with nothing running stays still")
	})
	t.Run("attention replaces the running pill and keeps polling", func(t *testing.T) {
		html := render(t, headerActivity{PreparingBooks: []string{"book-a", "book-b"}, NeedsAttention: 3})
		assert.Contains(t, html, `3 books need attention`)
		assert.NotContains(t, html, "Preparing 2 books")
		assert.Contains(t, html, `hx-get="/shell/activity?preparing=book-a&amp;preparing=book-b"`)
	})
	t.Run("nothing running renders a placeholder that stops polling", func(t *testing.T) {
		html := render(t, headerActivity{})
		assert.Equal(t, `<span id="site-header-activity" class="site-header__activity" hidden></span>`, html)
	})
}

func TestShellActivityPillReadsTheCountsOncePerPage(t *testing.T) {
	t.Parallel()
	var reads, evidenceReads atomic.Int32
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Jobs = countingJobsStore{stubJobsStore{preparing: []string{"book-a", "book-b"}}, &reads}
		services.Store.Reading = countingReadingStore{ReadingStore: services.Store.Reading, reads: &evidenceReads}
	})
	response := activityPageRequest(t, h, cookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `data-activity="attention"`, "the fixture has Books that need action")
	assert.Contains(t, response.Body.String(), `hx-get="/shell/activity?preparing=book-a&amp;preparing=book-b"`, "Books in preparation keep the pill polling, naming them")
	assert.Equal(t, int32(1), reads.Load(), "one preparation read per page load")
	assert.Equal(t, int32(1), evidenceReads.Load(), "one evidence read per page load")
}

func TestShellActivityPillOnReadingReusesTheReadingEvidence(t *testing.T) {
	t.Parallel()
	var evidenceReads atomic.Int32
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Reading = countingReadingStore{ReadingStore: services.Store.Reading, reads: &evidenceReads}
	})
	response := catalogPage(t, h, cookies, "/reading")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `data-activity="attention"`)
	assert.Zero(t, evidenceReads.Load(), "the header counts the Books Reading's browse read already supplied")
}

func TestShellActivityPillHidesWhenTheCountsFail(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Jobs = stubJobsStore{preparingErr: errors.New("database down")}
		services.Store.Reading = countingReadingStore{ReadingStore: services.Store.Reading, reads: new(atomic.Int32), err: errors.New("database down")}
	})
	response := catalogPage(t, h, cookies, "/catalogs")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `<span id="site-header-activity" class="site-header__activity" hidden></span>`)
}

func TestShellActivityPillShowsTheFixtureAttention(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, nil)
	response := activityPageRequest(t, h, cookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Regexp(t, `aria-label="Background activity: \d+ books need attention"`, response.Body.String())
}

func TestShellActivityPillShowsTheRunningVariantWithNothingToFix(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Reading = countingReadingStore{ReadingStore: services.Store.Reading, reads: new(atomic.Int32), books: []domain.MyBook{}}
	})
	response := activityPageRequest(t, h, cookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `aria-label="Background activity: preparing 1 book"`)
}

func TestActivityIndicatorEndpoint(t *testing.T) {
	t.Parallel()
	get := func(t *testing.T, h http.Handler, cookies []*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, activityIndicatorPath, nil)
		request.Header.Set("Hx-Request-Type", "partial")
		for _, cookie := range cookies {
			request.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		h.ServeHTTP(response, request)
		return response
	}
	t.Run("Books that need action render the error pill fragment", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Jobs = stubJobsStore{preparing: []string{"book-a", "book-b"}}
		})
		body := get(t, h, cookies).Body.String()
		assert.Contains(t, body, `data-activity="attention"`)
		assert.Contains(t, body, `hx-get="/shell/activity?preparing=book-a&amp;preparing=book-b"`)
	})
	t.Run("running Books render the pill fragment", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Jobs = stubJobsStore{preparing: []string{"book-a", "book-b"}}
			services.Store.Reading = countingReadingStore{ReadingStore: services.Store.Reading, reads: new(atomic.Int32), books: []domain.MyBook{}}
		})
		response := get(t, h, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		assert.Equal(t, "no-store", response.Header().Get("Cache-Control"))
		body := response.Body.String()
		assert.True(t, strings.HasPrefix(body, `<span id="site-header-activity"`), body)
		assert.Contains(t, body, `Preparing 2 books`)
		assert.NotContains(t, body, "<html", "the poll returns the fragment only")
	})
	t.Run("nothing running renders the placeholder", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Jobs = stubJobsStore{}
			services.Store.Reading = countingReadingStore{ReadingStore: services.Store.Reading, reads: new(atomic.Int32), books: []domain.MyBook{}}
		})
		response := get(t, h, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		assert.NotContains(t, response.Body.String(), "hx-get")
		assert.Contains(t, response.Body.String(), "hidden")
	})
	t.Run("a failed read answers 500 so the pill keeps its state", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Jobs = stubJobsStore{preparingErr: errors.New("database down")}
		})
		assert.Equal(t, http.StatusInternalServerError, get(t, h, cookies).Code)
	})
	t.Run("a signed-out poll is refused, not redirected", func(t *testing.T) {
		t.Parallel()
		h, _, _, _ := readingFixtureSessionWith(t, nil)
		assert.Equal(t, http.StatusUnauthorized, get(t, h, nil).Code)
	})
}

// countingJobsStore counts the activity reads one page makes.
type countingJobsStore struct {
	stubJobsStore
	reads *atomic.Int32
}

func (s countingJobsStore) BooksInPreparation(ctx context.Context, owner string) ([]string, error) {
	s.reads.Add(1)
	return s.stubJobsStore.BooksInPreparation(ctx, owner)
}

// countingReadingStore counts the evidence reads one page makes and can
// replace their result or fail them.
type countingReadingStore struct {
	ReadingStore
	reads *atomic.Int32
	books []domain.MyBook
	err   error
}

func (s countingReadingStore) ListMyBooksWithEvidence(ctx context.Context, owner string) ([]domain.MyBook, error) {
	s.reads.Add(1)
	if s.err != nil {
		return nil, s.err
	}
	if s.books != nil {
		return s.books, nil
	}
	return s.ReadingStore.ListMyBooksWithEvidence(ctx, owner)
}

// pollActivity runs the pill's poll as the open page sends it, naming the
// Books that were in preparation when the pill rendered.
func pollActivity(t *testing.T, h http.Handler, cookies []*http.Cookie, previous ...string) *httptest.ResponseRecorder {
	t.Helper()
	target := activityIndicatorPath
	if len(previous) > 0 {
		target += "?" + url.Values{activityPollParam: previous}.Encode()
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	request.Header.Set("Hx-Request-Type", "partial")
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	return response
}

func TestActivityPollNoticesABookThatBecameReady(t *testing.T) {
	t.Parallel()
	t.Run("a Book that finished since the last poll gets a ready notice", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, store := readingFixtureSessionWith(t, nil)
		require.True(t, store.FinishFixturePreparation("fixture-running", time.Now()))
		response := pollActivity(t, h, cookies, "fixture-running")
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.True(t, strings.HasPrefix(body, `<span id="site-header-activity"`), "the pill comes first: %s", body)
		requireMarkup(t, body,
			`<div hx-swap-oob="beforeend:#book-ready-notices">`,
			`<div class="ready-notice" data-ready-notice="fixture-running">`,
			`<strong class="ready-notice__title">Analyse läuft</strong> is ready to read`,
			`<a class="ready-notice__view" href="/books/fixture-running" aria-label="View Analyse läuft">View</a>`,
			`<button class="ready-notice__dismiss" type="button" aria-label="Dismiss" data-dismiss-ready-notice>`,
		)
		assert.NotContains(t, body, "hx-get", "nothing is preparing any more, so the pill stops polling")
	})
	t.Run("a Book still preparing gets no notice", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, nil)
		body := pollActivity(t, h, cookies, "fixture-running").Body.String()
		assert.NotContains(t, body, "ready-notice")
		assert.Contains(t, body, `hx-get="/shell/activity?preparing=fixture-running"`)
	})
	t.Run("a Book that failed instead gets no notice", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, nil)
		assert.NotContains(t, pollActivity(t, h, cookies, "fixture-running", "fixture-failed").Body.String(), "ready-notice")
	})
	t.Run("an unknown Book gets no notice", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, nil)
		assert.NotContains(t, pollActivity(t, h, cookies, "fixture-running", "no-such-book").Body.String(), "ready-notice")
	})
	t.Run("a failed evidence read shows no notice", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Reading = countingReadingStore{ReadingStore: services.Store.Reading, reads: new(atomic.Int32), err: errors.New("database down")}
		})
		require.True(t, store.FinishFixturePreparation("fixture-running", time.Now()))
		response := pollActivity(t, h, cookies, "fixture-running")
		require.Equal(t, http.StatusOK, response.Code)
		assert.NotContains(t, response.Body.String(), "ready-notice")
	})
	t.Run("a poll reads the evidence once, however many Books it names", func(t *testing.T) {
		t.Parallel()
		var evidenceReads atomic.Int32
		h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Reading = countingReadingStore{ReadingStore: services.Store.Reading, reads: &evidenceReads}
		})
		require.True(t, store.FinishFixturePreparation("fixture-running", time.Now()))
		assert.NotContains(t, pollActivity(t, h, cookies).Body.String(), "ready-notice", "a first render never notices")
		assert.Contains(t, pollActivity(t, h, cookies, "fixture-running", "fixture-book", "fixture-failed").Body.String(), `data-ready-notice="fixture-running"`)
		assert.Equal(t, int32(2), evidenceReads.Load())
	})
}

func TestReadyBooksAnnounceOnlyACompletedPreparation(t *testing.T) {
	t.Parallel()
	books, err := fixtures.NewStore().ListMyBooksWithEvidence(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	now := time.Now()
	t.Run("a readable Book with a completed run is ready", func(t *testing.T) {
		require.Equal(t, []readyBook{{ID: fixtures.BookID, Title: "Der lange Weg nach Hause"}}, readyBooks(books, []string{fixtures.BookID}, now, nil))
	})
	t.Run("a cancelled re-analysis beside a published analysis is not", func(t *testing.T) {
		cancelled := slices.Clone(books)
		for i := range cancelled {
			if cancelled[i].Book.ID == fixtures.BookID {
				acquired := *cancelled[i].Acquired
				acquired.Signals.LatestRun = domain.RunCancelled
				cancelled[i].Acquired = &acquired
			}
		}
		require.Empty(t, readyBooks(cancelled, []string{fixtures.BookID}, now, nil))
	})
	t.Run("nothing named, nothing ready", func(t *testing.T) {
		require.Empty(t, readyBooks(books, nil, now, nil))
	})
}

func TestFinishedPreparingComparesThePollWithTheCurrentBooks(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a", "c"}, finishedPreparing([]string{"a", "b", "", "c", "a"}, []string{"b"}))
	assert.Empty(t, finishedPreparing(nil, []string{"b"}))
	many := make([]string, activityPollLimit+10)
	for i := range many {
		many[i] = strconv.Itoa(i)
	}
	assert.Len(t, finishedPreparing(many, nil), activityPollLimit, "a poll compares a bounded number of Books")
}

func TestShellHeaderKeepsTheStudyLanguageSelectorOutOfCorpus(t *testing.T) {
	t.Parallel()
	view := &shellView{
		LastLanguage: "de",
		PageLanguage: "de",
		PageKind:     pageKindVocabulary,
		Options:      []activeStudyLanguageOption{{Language: "de", DisplayName: "German", HasBooks: true}},
	}
	render := func(destination NavigationContext) string {
		ctx := contextWithShellView(view)
		var output bytes.Buffer
		require.NoError(t, ShellLayout("Shell test", &domain.User{Username: "learner"}, "csrf", destination).Render(ctx, &output))
		return output.String()
	}
	t.Run("Corpus pages carry their selector in the page header", func(t *testing.T) {
		require.NotContains(t, render(NavigationCorpus), `id="active-study-language"`, "Corpus pages carry their selector in the page header (ADR 0213 §2)")
	})
	t.Run("Study pages keep the selector in the top bar", func(t *testing.T) {
		require.Contains(t, render(NavigationStudy), `id="active-study-language"`)
	})
}

func contextWithShellView(view *shellView) context.Context {
	return context.WithValue(context.Background(), shellViewContextKey{}, view)
}

func TestShellLayoutHasTheReadyNoticeRegionForASignedInLearner(t *testing.T) {
	t.Parallel()
	render := func(user *domain.User) string {
		var output bytes.Buffer
		require.NoError(t, ShellLayout("Shell test", user, "csrf", NavigationReading).Render(context.Background(), &output))
		return output.String()
	}
	html := render(&domain.User{Username: "justin"})
	assert.Contains(t, html, `<div id="book-ready-notices" class="ready-notices" role="status" aria-live="polite"></div>`, "the region is empty on load")
	assert.Contains(t, html, `<script src="/static/ready-notice.js" defer></script>`)
	assert.NotContains(t, render(nil), `id="book-ready-notices"`, "a signed-out page polls nothing")
}

package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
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
		`<span class="account-menu__context">Studying Deutsch</span>`,
		`href="/devices"`, `Devices &amp; sync</a>`,
		`href="/jobs"`, `Activity</a>`,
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
	assert.Contains(t, navigation, `Studying Italiano`)
	assert.Contains(t, navigation, `href="/it/study/reports"`)
}

func TestAccountInitial(t *testing.T) {
	t.Parallel()
	for username, want := range map[string]string{"justin": "J", "ölmann": "Ö", "  ada": "A", "": "?", "λύκος": "Λ"} {
		assert.Equal(t, want, accountInitial(username), username)
	}
}

func TestActivityIndicatorShowsOnlyWhileBooksArePreparing(t *testing.T) {
	t.Parallel()
	render := func(t *testing.T, count int) string {
		t.Helper()
		var output bytes.Buffer
		require.NoError(t, ActivityIndicator(count).Render(context.Background(), &output))
		return output.String()
	}
	t.Run("one Book", func(t *testing.T) {
		html := render(t, 1)
		assert.Contains(t, html, `<a class="activity-pill" href="/jobs" aria-label="Background activity: preparing 1 book">`)
		assert.Contains(t, html, `<span class="activity-pill__text">Preparing 1 book</span>`)
		assert.Contains(t, html, `hx-get="/shell/activity" hx-trigger="every 5s" hx-swap="outerHTML"`)
	})
	t.Run("several Books", func(t *testing.T) {
		html := render(t, 3)
		assert.Contains(t, html, `aria-label="Background activity: preparing 3 books"`)
		assert.Contains(t, html, `Preparing 3 books`)
	})
	t.Run("nothing running renders a placeholder that stops polling", func(t *testing.T) {
		html := render(t, 0)
		assert.Equal(t, `<span id="site-header-activity" class="site-header__activity" hidden></span>`, html)
	})
}

func TestShellActivityPillReadsTheCountOncePerPage(t *testing.T) {
	t.Parallel()
	var reads atomic.Int32
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Jobs = countingJobsStore{preparing: 2, reads: &reads}
	})
	response := jobsPageRequest(t, h, cookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `aria-label="Background activity: preparing 2 books"`)
	assert.Equal(t, int32(1), reads.Load(), "one count read per page load")
}

func TestShellActivityPillHidesWhenTheCountFails(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Jobs = stubJobsStore{countErr: errors.New("database down")}
	})
	response := jobsPageRequest(t, h, cookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `<span id="site-header-activity" class="site-header__activity" hidden></span>`)
}

func TestShellActivityPillShowsTheFixtureRunningJob(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, nil)
	response := jobsPageRequest(t, h, cookies)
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
	t.Run("running Books render the pill fragment", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Jobs = stubJobsStore{preparing: 2}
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
		})
		response := get(t, h, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		assert.NotContains(t, response.Body.String(), "hx-get")
	})
	t.Run("a failed read answers 500 so the pill keeps its state", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Jobs = stubJobsStore{countErr: errors.New("database down")}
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

func (s countingJobsStore) CountBooksInPreparation(ctx context.Context, owner string) (int, error) {
	s.reads.Add(1)
	return s.stubJobsStore.CountBooksInPreparation(ctx, owner)
}

package webapp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShellLayoutUsesSingleBundledFrontendFoundation(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	require.NoError(t, ShellLayout("Foundations", nil, "", NavigationReading).Render(context.Background(), &output))

	html := output.String()
	for _, want := range []string{
		`href="/static/app.css"`,
		`src="/static/vendor/htmx-4.0.0.min.js"`,
		`<script src="/static/layout.js"></script>`,
	} {
		assert.Contains(t, html, want, "layout missing bundled asset %q", want)
	}
	assert.NotContains(t, html, "<script>", "the layout must not carry an inline script")
	assert.NotContains(t, html, "cdn.jsdelivr.net", "layout must not depend on the jsDelivr CDN")
	// The page is drawn under the notch and home indicator; the CSS gutters
	// and the tab bar pad for the safe-area insets.
	assert.Contains(t, html, `<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">`)

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/static/app.css", nil)
	response := httptest.NewRecorder()
	StaticHandler().ServeHTTP(response, request)
	assert.Equal(t, http.StatusOK, response.Code)
	for _, want := range []string{"--ground:", ".login-screen", ".library-search__controls", ".btn-primary", ".corpus-shell", "*::before"} {
		assert.Contains(t, response.Body.String(), want, "unified asset is missing %q", want)
	}
	picoRequest := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/static/vendor/pico-2.1.1.min.css", nil)
	picoResponse := httptest.NewRecorder()
	StaticHandler().ServeHTTP(picoResponse, picoRequest)
	assert.Equal(t, http.StatusNotFound, picoResponse.Code, "retired Pico asset must not be served")

	for _, path := range []string{"/static/login.css", "/static/my-books.css", "/static/catalog-ops.css", "/static/vocabulary.css"} {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		response := httptest.NewRecorder()
		StaticHandler().ServeHTTP(response, request)
		assert.Equal(t, http.StatusNotFound, response.Code, "retired split stylesheet %s must not be served", path)
	}
}

func TestLoginStylesAreRouteScopedAndDoNotResetUnmigratedPages(t *testing.T) {
	t.Parallel()
	var login, library bytes.Buffer
	require.NoError(t, LoginPage("csrf", "", "/reading", false).Render(context.Background(), &login))
	require.NoError(t, ShellLayout("Reading", &domain.User{Username: "learner"}, "csrf", NavigationReading).Render(context.Background(), &library))

	assert.Contains(t, login.String(), `href="/static/app.css"`)
	assert.Contains(t, login.String(), `rel="preload" href="/static/vendor/fonts/commissioner-latin-wght-normal.woff2"`)
	assert.Contains(t, login.String(), `class="login-screen`)
	assert.Contains(t, library.String(), `href="/static/app.css"`)
	assert.Contains(t, library.String(), `href="/static/app.css"`)
	assert.NotContains(t, library.String(), `pico-2.1.1.min.css`)
}

func TestMyBooksAndReadingUseOwnedStylesWithoutPico(t *testing.T) {
	t.Parallel()
	var myBooks, reading bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", nil, "", "", MyBooksBrowseState{}).Render(context.Background(), &myBooks))
	require.NoError(t, readingPageForTest(domain.User{Username: "learner"}, "csrf", readingPageView{}).Render(context.Background(), &reading))

	assert.Contains(t, myBooks.String(), `href="/static/app.css"`)
	assert.Contains(t, myBooks.String(), `class="site-nav__link site-nav__link--current"`)
	assert.NotContains(t, myBooks.String(), `site-nav__link site-nav__link--current btn-primary`)
	assert.NotContains(t, myBooks.String(), `href="/static/vendor/pico-2.1.1.min.css"`)
	assert.Contains(t, reading.String(), `class="reading-list-shell"`)
	assert.NotContains(t, reading.String(), `href="/static/vendor/pico-2.1.1.min.css"`)
}

func TestOperationalAndTaskPagesLoadCompiledStylesOnTheirHostPages(t *testing.T) {
	t.Parallel()
	var catalogs, jobs, reading bytes.Buffer
	require.NoError(t, CatalogPage(domain.User{Username: "learner"}, "csrf", "", "", catalogBrowseView{}).Render(context.Background(), &catalogs))
	require.NoError(t, ActivityPage(domain.User{Username: "learner"}, "csrf", activityView{}, "", "").Render(context.Background(), &jobs))
	require.NoError(t, readingPageForTest(domain.User{Username: "learner"}, "csrf", readingPageView{}).Render(context.Background(), &reading))

	for _, html := range []string{catalogs.String(), jobs.String(), reading.String()} {
		assert.Contains(t, html, `href="/static/app.css"`)
		assert.NotContains(t, html, `href="/static/catalog-ops.css"`)
	}
}

func TestReadingPagesUseCompiledFoundationAndRetainMouseionStyles(t *testing.T) {
	t.Parallel()
	pages := []struct {
		name      string
		component templ.Component
	}{
		{name: "current reading", component: readingPageForTest(domain.User{Username: "learner"}, "csrf", readingPageView{})},
	}
	for _, page := range pages {
		t.Run(page.name, func(t *testing.T) {
			var output bytes.Buffer
			require.NoError(t, page.component.Render(context.Background(), &output))
			html := output.String()
			assert.Contains(t, html, `href="/static/app.css"`)
			assert.NotContains(t, html, `href="/static/catalog-ops.css"`)
			assert.Regexp(t, `class="(reading-list|reading)-shell"`, html)
			assert.NotContains(t, html, `href="/static/vendor/pico-`)
		})
	}

	var current bytes.Buffer
	currentReading := testReadingBook("book-1", "Current book", testNoContent)
	require.NoError(t, readingPageForTest(domain.User{}, "csrf", readingPageView{CurrentReading: &currentReading}).Render(context.Background(), &current))
	assert.NotContains(t, current.String(), "Mark reading finished", "Finish is retired")
	assert.NotContains(t, current.String(), "/reading/switch", "the Switch page is retired")
}

func TestVocabularyBrowseUsesOwnedStylesAndHasNoRetiredWorkflow(t *testing.T) {
	t.Parallel()
	var reading bytes.Buffer
	words := bookWordSummaryView{BookID: "book-1", HasCurrentAnalysis: true, Language: "de", Page: domain.VocabularyBrowsePage{Books: []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Current Book", HasCurrentAnalysis: true}}}}
	detail := bookDetailView{Book: domain.MyBook{Book: domain.Book{ID: "book-1", Title: "Current Book", LanguageTag: "de"}}, Words: &words}
	require.NoError(t, BookDetailPage(domain.User{Username: "learner"}, "csrf", detail, "", "").Render(context.Background(), &reading))
	html := reading.String()
	assert.Contains(t, html, `href="/static/app.css"`)
	assert.NotContains(t, html, `href="/static/vocabulary.css"`)
	assert.NotContains(t, html, `href="/static/catalog-ops.css"`)
	assert.Contains(t, html, `class="reading-shell"`)
	assert.NotContains(t, html, `href="/static/vendor/pico-2.1.1.min.css"`)
	for _, retired := range []string{"Browse selection", "Custom deck", "/corpus/selection", "/corpus/decks"} {
		assert.NotContains(t, html, retired)
	}

	var concordance bytes.Buffer
	require.NoError(t, VocabularyConcordancePageView(domain.User{Username: "learner"}, "csrf", "de", domain.ConcordanceLookup{}, domain.ConcordanceResult{}, false, false, "", "", browseOrigin{}, time.Now()).Render(context.Background(), &concordance))
	assert.Contains(t, concordance.String(), `class="corpus-shell"`)
	assert.NotContains(t, concordance.String(), `href="/static/vendor/pico-2.1.1.min.css"`)

	var sentenceStudy, concordanceError, concordanceChanged bytes.Buffer
	require.NoError(t, VocabularySentenceStudyPageView(domain.User{Username: "learner"}, "csrf", domain.SentenceStudy{}, "/corpus/concordance", "").Render(context.Background(), &sentenceStudy))
	require.NoError(t, VocabularyConcordanceErrorPageView(domain.User{Username: "learner"}, "csrf", "de", domain.ConcordanceLookup{}, false, browseOrigin{}).Render(context.Background(), &concordanceError))
	require.NoError(t, VocabularyConcordanceChangedPageView(domain.User{Username: "learner"}, "csrf", "de", domain.ConcordanceLookup{}, browseOrigin{}).Render(context.Background(), &concordanceChanged))
	for _, html := range []string{sentenceStudy.String(), concordanceError.String(), concordanceChanged.String()} {
		assert.Contains(t, html, `href="/static/app.css"`)
		assert.NotContains(t, html, `href="/static/vocabulary.css"`)
		assert.NotContains(t, html, `href="/static/vendor/pico-2.1.1.min.css"`)
	}
	assert.Contains(t, sentenceStudy.String(), `class="corpus-shell"`)
}

func TestLoginOnboardingAndRecoveryKeepNativeFormsAndAccessibleFeedback(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name       string
		message    string
		onboarding bool
		want       []string
		avoid      []string
	}{
		{
			name:    "invalid credentials",
			message: "Invalid credentials",
			want:    []string{`role="alert"`, `class="alert alert-error login-screen__error"`, "Invalid credentials", `action="/login"`, `autocomplete="current-password"`, `name="next" value="/reading"`, `name="csrf_token" value="csrf"`, "Learn a language one book at a time.", `<span class="login-brand__wordmark" lang="grc">Μουσεῖον</span><span class="login-brand__submark" lang="und-fonipa">/muˈsi.on/</span>`, `<main id="main-content"`, `class="login-shell"`, "<h1>Sign in</h1>"},
			avoid:   []string{`class="site-header`, "Create your account", `action="/onboarding"`, `<span class="login-brand__wordmark">Mouseion</span>`},
		},
		{
			name:       "first account",
			onboarding: true,
			want:       []string{`action="/onboarding"`, `autocomplete="new-password"`, `minlength="8"`, "Use at least 8 characters.", "<h1>Create your account</h1>", "Set up the first learner account", "Learn a language one book at a time.", `<main id="main-content"`},
			avoid:      []string{`role="alert"`, `action="/login"`, `name="next"`, "<h1>Sign in</h1>"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			require.NoError(t, LoginPage("csrf", test.message, "/reading", test.onboarding).Render(context.Background(), &output))
			for _, want := range test.want {
				assert.Contains(t, output.String(), want)
			}
			for _, avoid := range test.avoid {
				assert.NotContains(t, output.String(), avoid)
			}
		})
	}
}

func TestAppStylesExposeMouseionFoundations(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/static/app.css", nil)
	response := httptest.NewRecorder()
	StaticHandler().ServeHTTP(response, request)

	assert.Equal(t, http.StatusOK, response.Code)

	css := response.Body.String()
	for _, want := range []string{
		"--ground:",
		"--muted:",
		"--line:",
		"--ink-blue:",
		"--mature:",
		"--in-study-text:",
		"--danger:",
		"--font-sans:",
		"--font-serif:",
		"--mouseion-space-1:",
		"--mouseion-space-8:",
		"--mouseion-width-reading:",
		"--mouseion-width-data:",
		".bibliographic-title",
		".reading-text",
		".metadata",
		".numeric",
		".table-region",
		"overflow-x: auto",
		".table-region td",
		"@media (max-width: 40rem)",
	} {
		assert.Contains(t, css, want, "application CSS missing foundation %q", want)
	}
}

func TestTypographyAssetsAreEmbeddedAndServedLocally(t *testing.T) {
	t.Parallel()
	for _, path := range []string{
		"/static/vendor/fonts/commissioner-latin-wght-normal.woff2",
		"/static/vendor/fonts/commissioner-latin-ext-wght-normal.woff2",
		"/static/vendor/fonts/commissioner-greek-wght-normal.woff2",
		"/static/vendor/fonts/literata-latin-opsz-normal.woff2",
		"/static/vendor/fonts/literata-latin-ext-opsz-normal.woff2",
		"/static/vendor/fonts/literata-greek-opsz-normal.woff2",
		"/static/vendor/fonts/literata-greek-ext-opsz-normal.woff2",
		"/static/vendor/fonts/literata-greek-ext-opsz-italic.woff2",
	} {
		t.Run(path, func(t *testing.T) {
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
			response := httptest.NewRecorder()
			StaticHandler().ServeHTTP(response, request)
			assert.Equal(t, http.StatusOK, response.Code)
			assert.Equal(t, "font/woff2", response.Header().Get("Content-Type"))
			assert.NotEmpty(t, response.Body.Bytes())
		})
	}

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/static/app.css", nil)
	response := httptest.NewRecorder()
	StaticHandler().ServeHTTP(response, request)
	css := response.Body.String()
	assert.Contains(t, css, `font-family: "Commissioner Variable"`)
	assert.Contains(t, css, `font-family: "Literata Variable"`)
	assert.Contains(t, css, `url("/static/vendor/fonts/commissioner-greek-wght-normal.woff2")`)
	assert.Contains(t, css, `url("/static/vendor/fonts/literata-greek-opsz-normal.woff2")`)
	assert.Contains(t, css, `url("/static/vendor/fonts/literata-greek-ext-opsz-normal.woff2")`)
	assert.Contains(t, css, `url("/static/vendor/fonts/literata-greek-ext-opsz-italic.woff2")`)
	assert.Equal(t, 2, strings.Count(css, "unicode-range: U+1F00-1FFF;"), "both Greek Extended faces must be range-restricted")
	assert.NotRegexp(t, `url\(https?://`, css, "font CSS must not make third-party requests")
}

func TestLibraryAppliesBibliographicAndMetadataRoles(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	book := domain.SourceMaterialSummary{
		Source: domain.SourceMaterial{
			ID:        "book-1",
			Title:     "Die Verwandlung",
			Language:  "de",
			CreatedAt: time.Date(2026, time.August, 28, 0, 0, 0, 0, time.UTC),
		},
		Signals: testNoContent,
	}
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", []domain.MyBook{{Book: domain.Book{ID: "book-1", Title: "Die Verwandlung", LanguageTag: "de"}, Acquired: &book}}, "", "", MyBooksBrowseState{}).Render(context.Background(), &output))

	html := output.String()
	for _, pattern := range []string{`class="library-masthead"`, `class="library-books"`, `class="library-book__identity-link"`} {
		assert.Contains(t, html, pattern, "library missing shared pattern %q", pattern)
	}
	assert.Contains(t, html, `class="bibliographic-title"`, "book title must use the bibliographic typography role")
	assert.NotContains(t, html, `role="grid"`, "library must use native list semantics")
}

func TestLibraryUsesSharedFeedbackAndEmptyState(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", nil, "Book added", "", MyBooksBrowseState{}).Render(context.Background(), &output))

	html := output.String()
	for _, pattern := range []string{
		`class="feedback feedback--success"`,
		`class="empty-state"`,
		`class="empty-state__actions"`,
	} {
		assert.Contains(t, html, pattern, "library missing shared pattern %q", pattern)
	}
}

func TestShellLayoutExposesAccessibleApplicationShell(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	require.NoError(t, ShellLayout("Mouseion", nil, "csrf-token", NavigationReading).Render(context.Background(), &output))
	for _, pattern := range []string{`class="skip-link"`, `href="#main-content"`, `aria-label="Primary navigation"`, `id="main-content"`, `tabindex="-1"`} {
		assert.Contains(t, output.String(), pattern, "application shell missing %q: %s", pattern, output.String())
	}
}

func TestVocabularyHeaderShowsPeerViews(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		current      studyLanguagePageKind
		currentLabel string
		otherLabel   string
	}{
		{name: "vocabulary", current: pageKindVocabulary, currentLabel: "Vocabulary", otherLabel: "Concordance"},
		{name: "concordance", current: pageKindConcordance, currentLabel: "Concordance", otherLabel: "Vocabulary"},
	} {
		t.Run(test.name, func(t *testing.T) {
			view := &shellView{
				LastLanguage: "de",
				PageLanguage: "de",
				PageKind:     test.current,
				Options: []activeStudyLanguageOption{
					{Language: "de", DisplayName: "German", HasBooks: true},
					{Language: "it", DisplayName: "Italian", HasBooks: true},
				},
			}
			ctx := context.WithValue(context.Background(), shellViewContextKey{}, view)
			var output bytes.Buffer
			require.NoError(t, VocabularyPageHeader("de", test.current, "").Render(ctx, &output))
			html := output.String()
			assert.Contains(t, html, `<h1>Corpus</h1>`)
			assert.Contains(t, html, `<nav class="corpus-tabs" aria-label="Corpus views">`)
			assert.Greater(t, strings.Index(html, `id="active-study-language"`), strings.Index(html, `<h1>Corpus</h1>`), "the language selector follows the page title")
			assert.Less(t, strings.Index(html, `id="active-study-language"`), strings.Index(html, `<nav class="corpus-tabs"`), "the language selector shares the title row before the view switch")
			assert.Contains(t, html, `href="/de/corpus/vocabulary"`)
			assert.Contains(t, html, `href="/de/corpus/concordance"`)
			assert.Contains(t, html, test.currentLabel)
			assert.Contains(t, html, test.otherLabel)
			assert.Contains(t, html, `<span class="site-header__language-label">Study language</span>`)
			assert.Contains(t, html, `<select id="active-study-language" name="lang" required onchange="this.form.submit()">`)
			assert.Contains(t, html, `<input type="hidden" name="to" value="`+string(test.current)+`">`)
			assert.Less(t, strings.Index(html, `id="active-study-language"`), strings.Index(html, `aria-label="Corpus views"`), "the language selector follows the title and precedes the view switch")
			currentLink := regexp.MustCompile(`<a class="corpus-tab" href="[^"]+" aria-current="page">\s*` + test.currentLabel + `</a>`)
			assert.True(t, currentLink.MatchString(html), "the current view carries aria-current")
			otherLink := regexp.MustCompile(`<a class="corpus-tab" href="[^"]+">\s*` + test.otherLabel + `</a>`)
			assert.True(t, otherLink.MatchString(html), "only the current view carries aria-current")
			assert.NotContains(t, html, "/corpus/import", "the retired import surface is not linked")
			heldLink := `<a class="vocabulary-action-link" href="/de/corpus/held#study-discards-heading">Discarded and Marked known</a>`
			if test.current == pageKindVocabulary {
				assert.Contains(t, html, heldLink, "Vocabulary links to the held page")
				assert.Greater(t, strings.Index(html, heldLink), strings.Index(html, `aria-label="Corpus views"`), "the held link sits below the view switch")
			} else {
				assert.NotContains(t, html, heldLink, "Concordance does not link to the held page")
			}
		})
	}
}

func browseTestServices(store allStoreCapabilities) Services {
	return Services{Store: storeDependencies(store)}
}

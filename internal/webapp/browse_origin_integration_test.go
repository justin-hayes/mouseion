//go:build integration

package webapp

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	originBackPattern   = regexp.MustCompile(`id="concordance-origin-return" href="([^"]+)"`)
	originStudyPattern  = regexp.MustCompile(`class="concordance-study-link"[^>]* href="([^"]+)"`)
	originReturnPattern = regexp.MustCompile(`<a href="([^"]+)">Return to Concordance results</a>`)
	originParamPattern  = regexp.MustCompile(`(?i)(?:href|action)="[^"]*from_|name="from_`)
)

func assertRetiredOriginDropped(t *testing.T, body, label string) {
	t.Helper()
	assert.NotContains(t, body, `id="concordance-origin-return"`, label)
	assert.NotRegexp(t, originParamPattern, body, label)
}

func assertSameReturnAddress(t *testing.T, want, got string) {
	t.Helper()
	wantURL, err := url.Parse(want)
	require.NoError(t, err)
	gotURL, err := url.Parse(got)
	require.NoError(t, err)
	assert.Equal(t, wantURL.Path, gotURL.Path)
	assert.Equal(t, wantURL.Fragment, gotURL.Fragment)
	assert.Equal(t, wantURL.Query(), gotURL.Query())
	for key := range gotURL.Query() {
		assert.False(t, strings.HasPrefix(key, "from_"), "return address repeats origin parameter %q", key)
	}
}

func sentenceStudyMain(body string) string {
	_, main, found := strings.Cut(body, "Return to Concordance results</a></p>")
	if !found {
		return ""
	}
	return main
}

func studyLink(t *testing.T, body string) string {
	t.Helper()
	match := originStudyPattern.FindStringSubmatch(body)
	require.NotNil(t, match, "the Concordance page offers Study this sentence")
	return html.UnescapeString(match[1])
}

func studyReturnLink(t *testing.T, body string) string {
	t.Helper()
	match := originReturnPattern.FindStringSubmatch(body)
	require.NotNil(t, match, "Sentence study offers its return link")
	return html.UnescapeString(match[1])
}

// TestRetiredBookOriginIsDropped covers the retired Book word-list origin: any
// Concordance or Sentence study address carrying from_book (valid, empty,
// repeated, unknown or beside other origin values) opens normally with the same
// results, no origin return link and no origin parameter in any link or form.
func TestRetiredBookOriginIsDropped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "retired-origin")
	words := make([]testutil.CorpusWord, 26)
	for i := range words {
		words[i] = testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"}
	}
	book := seedWordList(t, ctx, store, owner.ID, "retired-origin", "Retired origin", words...)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "retired-origin")
	bookID := book.book.ID

	baselinePath := "/de/corpus/concordance?term=haus&as=lemma&upos=NOUN&page=1"
	baseline := perform(t, h, http.MethodGet, baselinePath, nil, cookies)
	require.Equal(t, http.StatusOK, baseline.Code, baseline.Body.String())
	baselineBody := baseline.Body.String()
	baselineHeading := concordanceHeadingText(baselineBody)
	require.Equal(t, "Forms of haus · noun", baselineHeading)
	baselineResults := lookupResults(baselineBody)
	require.NotEmpty(t, baselineResults)

	t.Run("Concordance addresses", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			raw  string
		}{
			{
				name: "valid Book with Book origin filters",
				raw:  baselinePath + "&from_book=" + bookID + "&from_q=ha&from_state=mature&from_page=2&from_row=NOUN%3Ahaus&from_rev=rev-1&from_upcoming=1&from_all=1",
			},
			{name: "empty Book", raw: baselinePath + "&from_book="},
			{name: "repeated Book", raw: baselinePath + "&from_book=" + bookID + "&from_book=" + bookID},
			{name: "unknown Book", raw: baselinePath + "&from_book=missing-book"},
			{
				name: "Book beside Vocabulary marker",
				raw:  baselinePath + "&from_book=" + bookID + "&from_vocabulary=1&from_books=" + bookID + "&from_state=mature",
			},
			{name: "malformed encoding", raw: baselinePath + "&from_book=" + bookID + "&from_q=%ZZ"},
			{name: "malformed Book", raw: baselinePath + "&from_book=%ZZ"},
			{name: "malformed Book and legacy origins", raw: baselinePath + "&from_book=%ZZ&from_q=%ZZ&from_all=%ZZ"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				response := perform(t, h, http.MethodGet, tc.raw, nil, cookies)
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				body := response.Body.String()
				assert.Equal(t, baselineHeading, concordanceHeadingText(body))
				assert.Equal(t, baselineResults, lookupResults(body))
				assertRetiredOriginDropped(t, body, tc.name)
			})
		}
	})

	baselineStudyHref := studyLink(t, baselineBody)
	baselineStudy := perform(t, h, http.MethodGet, baselineStudyHref, nil, cookies)
	require.Equal(t, http.StatusOK, baselineStudy.Code, baselineStudy.Body.String())
	baselineStudyBody := baselineStudy.Body.String()
	baselineReturn := studyReturnLink(t, baselineStudyBody)
	baselineMain := sentenceStudyMain(baselineStudyBody)
	require.NotEmpty(t, baselineMain)

	studyWithBook := func(t *testing.T, mutate func(url.Values)) string {
		t.Helper()
		parsed, err := url.Parse(baselineStudyHref)
		require.NoError(t, err)
		query := parsed.Query()
		mutate(query)
		parsed.RawQuery = query.Encode()
		return parsed.String()
	}

	t.Run("Sentence study addresses carrying a retired Book origin", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			mutate func(url.Values)
		}{
			{name: "valid Book", mutate: func(v url.Values) { v.Set("from_book", bookID) }},
			{name: "empty Book", mutate: func(v url.Values) { v.Set("from_book", "") }},
			{name: "repeated Book", mutate: func(v url.Values) { v.Add("from_book", bookID); v.Add("from_book", bookID) }},
			{name: "unknown Book", mutate: func(v url.Values) { v.Set("from_book", "missing-book") }},
			{name: "Book beside Vocabulary marker", mutate: func(v url.Values) {
				v.Set("from_book", bookID)
				v.Set("from_vocabulary", "1")
				v.Set("from_books", bookID)
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				href := studyWithBook(t, tc.mutate)
				response := perform(t, h, http.MethodGet, href, nil, cookies)
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				body := response.Body.String()
				assert.Equal(t, baselineMain, sentenceStudyMain(body))
				assert.Equal(t, baselineReturn, studyReturnLink(t, body))
				assertRetiredOriginDropped(t, body, tc.name)
			})
		}
		t.Run("malformed encoding", func(t *testing.T) {
			response := perform(t, h, http.MethodGet, baselineStudyHref+"&from_book=%ZZ", nil, cookies)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			body := response.Body.String()
			assert.Equal(t, baselineMain, sentenceStudyMain(body))
			assert.Equal(t, baselineReturn, studyReturnLink(t, body))
			assertRetiredOriginDropped(t, body, "malformed encoding")
		})
		t.Run("malformed encoding beside legacy origins", func(t *testing.T) {
			response := perform(t, h, http.MethodGet, baselineStudyHref+"&from_book=%ZZ&from_q=%ZZ&from_all=%ZZ", nil, cookies)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			body := response.Body.String()
			assert.Equal(t, baselineMain, sentenceStudyMain(body))
			assert.Equal(t, baselineReturn, studyReturnLink(t, body))
			assertRetiredOriginDropped(t, body, "malformed encoding beside legacy origins")
		})
	})

	t.Run("Sentence study returns through a Concordance address carrying a retired Book origin", func(t *testing.T) {
		baselineURL, err := url.Parse(baselineReturn)
		require.NoError(t, err)
		for _, tc := range []struct {
			name   string
			mutate func(url.Values)
		}{
			{
				name: "valid Book and filters",
				mutate: func(v url.Values) {
					v.Set("from_book", bookID)
					v.Set("from_q", "ha")
					v.Set("from_state", "mature")
					v.Set("from_page", "2")
					v.Set("from_row", "NOUN:haus")
					v.Set("from_rev", "rev-1")
					v.Set("from_upcoming", "1")
					v.Set("from_all", "1")
				},
			},
			{
				name: "Book beside Vocabulary marker",
				mutate: func(v url.Values) {
					v.Set("from_book", bookID)
					v.Set("from_vocabulary", "1")
					v.Set("from_books", bookID)
				},
			},
			{name: "empty Book", mutate: func(v url.Values) { v.Set("from_book", "") }},
			{name: "repeated Book", mutate: func(v url.Values) { v.Add("from_book", bookID); v.Add("from_book", bookID) }},
			{name: "unknown Book", mutate: func(v url.Values) { v.Set("from_book", "missing-book") }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				retired := *baselineURL
				query := baselineURL.Query()
				tc.mutate(query)
				retired.RawQuery = query.Encode()
				href := studyWithBook(t, func(v url.Values) { v.Set("return", retired.String()) })
				response := perform(t, h, http.MethodGet, href, nil, cookies)
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				body := response.Body.String()
				assert.Equal(t, baselineMain, sentenceStudyMain(body))
				returned := studyReturnLink(t, body)
				assertSameReturnAddress(t, baselineReturn, returned)
				assertRetiredOriginDropped(t, body, tc.name)
			})
		}
	})
}

// TestSentenceStudyReturnsToAConcordanceAddressWithARetiredBookOrigin follows
// Sentence study back through a Concordance address that still carries
// from_book and other origin parameters: the return link opens the same lookup
// and page with every origin parameter stripped.
func TestSentenceStudyReturnsToAConcordanceAddressWithARetiredBookOrigin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "retired-origin-page")
	words := make([]testutil.CorpusWord, 26)
	for i := range words {
		words[i] = testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"}
	}
	book := seedWordList(t, ctx, store, owner.ID, "retired-origin-page", "Retired origin page", words...)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "retired-origin-page")

	page2Path := "/de/corpus/concordance?term=haus&as=lemma&upos=NOUN&page=2"
	baseline := perform(t, h, http.MethodGet, page2Path, nil, cookies)
	require.Equal(t, http.StatusOK, baseline.Code, baseline.Body.String())
	baselineBody := baseline.Body.String()
	require.Equal(t, "Forms of haus · noun", concordanceHeadingText(baselineBody))
	require.Equal(t, 1, lookupRowCount(baselineBody))

	studyHref := studyLink(t, baselineBody)
	studyURL, err := url.Parse(studyHref)
	require.NoError(t, err)
	baselineReturn := studyURL.Query().Get("return")
	baselineReturnURL, err := url.Parse(baselineReturn)
	require.NoError(t, err)
	assert.Equal(t, "2", baselineReturnURL.Query().Get("page"))
	focus := baselineReturnURL.Query().Get("focus")
	require.NotEmpty(t, focus)
	assert.Equal(t, focus, baselineReturnURL.Fragment)

	retired := *baselineReturnURL
	query := baselineReturnURL.Query()
	query.Set("from_book", book.book.ID)
	query.Set("from_q", "ha")
	query.Set("from_state", "mature")
	query.Set("from_page", "2")
	query.Set("from_row", "NOUN:haus")
	query.Set("from_rev", "rev-1")
	query.Set("from_upcoming", "1")
	query.Set("from_all", "1")
	retired.RawQuery = query.Encode()

	withRawOrigin := func(extra string) string {
		base, fragment, hasFragment := strings.Cut(baselineReturn, "#")
		separator := "&"
		if !strings.Contains(base, "?") {
			separator = "?"
		}
		if hasFragment {
			return base + separator + extra + "#" + fragment
		}
		return base + separator + extra
	}

	for _, tc := range []struct {
		name     string
		returnTo string
	}{
		{name: "encoded retired Book origin", returnTo: retired.String()},
		{name: "malformed Book", returnTo: withRawOrigin("from_book=%ZZ")},
		{
			name:     "valid Book with malformed legacy origin",
			returnTo: withRawOrigin("from_book=" + book.book.ID + "&from_q=%ZZ&from_all=%ZZ"),
		},
		{
			name:     "malformed Book beside Vocabulary origin",
			returnTo: withRawOrigin("from_book=%ZZ&from_vocabulary=1&from_books=" + book.book.ID),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			studyAddress, parseErr := url.Parse(studyHref)
			require.NoError(t, parseErr)
			studyQuery := studyAddress.Query()
			studyQuery.Set("return", tc.returnTo)
			studyAddress.RawQuery = studyQuery.Encode()

			study := perform(t, h, http.MethodGet, studyAddress.String(), nil, cookies)
			require.Equal(t, http.StatusOK, study.Code, study.Body.String())
			returned := studyReturnLink(t, study.Body.String())
			assertSameReturnAddress(t, baselineReturn, returned)

			returnedURL, parseErr := url.Parse(returned)
			require.NoError(t, parseErr)
			assert.Equal(t, "haus", returnedURL.Query().Get("term"))
			assert.Equal(t, "lemma", returnedURL.Query().Get("as"))
			assert.Equal(t, "NOUN", returnedURL.Query().Get("upos"))
			assert.Equal(t, "2", returnedURL.Query().Get("page"))
			assert.Equal(t, focus, returnedURL.Query().Get("focus"))
			assert.Equal(t, focus, returnedURL.Fragment)
			for key := range returnedURL.Query() {
				assert.False(t, strings.HasPrefix(key, "from_"), "return address repeats origin parameter %q", key)
			}

			followed := perform(t, h, http.MethodGet, strings.SplitN(returned, "#", 2)[0], nil, cookies)
			require.Equal(t, http.StatusOK, followed.Code, followed.Body.String())
			followedBody := followed.Body.String()
			assert.Equal(t, "Forms of haus · noun", concordanceHeadingText(followedBody))
			assert.Equal(t, 1, lookupRowCount(followedBody))
			assert.Contains(t, followedBody, "Results 26–26")
			assert.Contains(t, followedBody, `id="`+focus+`"`)
			assertRetiredOriginDropped(t, followedBody, tc.name)
		})
	}
}

func returnWithParam(t *testing.T, raw, key, value string) string {
	t.Helper()
	parsed, err := url.Parse(raw)
	require.NoError(t, err)
	query := parsed.Query()
	query.Set(key, value)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

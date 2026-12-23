package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookWordStateNamesTheStoreStudyState(t *testing.T) {
	t.Parallel()
	assert.Equal(t, studyStateMature, studyStateOf(domain.VocabularyBrowseRow{StudyState: domain.VocabularyStudyMature}))
	assert.Equal(t, studyStateInStudy, studyStateOf(domain.VocabularyBrowseRow{StudyState: domain.VocabularyStudyInStudy}))
	assert.Equal(t, studyStateNotIntroduced, studyStateOf(domain.VocabularyBrowseRow{StudyState: domain.VocabularyStudyNotIntroduced}))
	assert.Equal(t, studyStateDiscarded, studyStateOf(domain.VocabularyBrowseRow{StudyState: domain.VocabularyStudyDiscarded}))
	assert.Equal(t, studyStateMarkedKnown, studyStateOf(domain.VocabularyBrowseRow{StudyState: domain.VocabularyStudyMarkedKnown}))
	assert.Equal(t, studyStateNotIntroduced, studyStateOf(domain.VocabularyBrowseRow{}))
}

func TestKnownMarkBatchNoticeNamesWhatWasDone(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Marked 1 word known.", knownMarkBatchNotice(domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark, Count: 1}))
	assert.Equal(t, "Marked 2 words known.", knownMarkBatchNotice(domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark, Count: 2}))
	assert.Equal(t, "Unmarked 1 word.", knownMarkBatchNotice(domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionUnmark, Count: 1}))
	assert.Equal(t, "Unmarked 2 words.", knownMarkBatchNotice(domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionUnmark, Count: 2}))
}

func TestBookDetailSummarisesItsWordsFromTheFixtureVocabulary(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `id="vocabulary-workflow"`)
	assert.Contains(t, body, `id="book-detail-analysis"`)
	assert.NotContains(t, body, "data-boost-book", "the title page offers no Boost action")
	assert.NotContains(t, body, "book-detail-boost", "and no Boost panel")
	assert.Contains(t, body, "Words in this book")
	assert.Contains(t, body, `<p class="book-words__lede numeric" data-lemma-count>3 lemmas</p>`)
	for _, link := range []string{
		`<a href="/de/corpus/vocabulary?book=fixture-book&amp;state=not-introduced">Not yet introduced, 1 word</a>`,
		`<a href="/de/corpus/vocabulary?book=fixture-book&amp;state=in-study">In study, 1 word</a>`,
		`<a href="/de/corpus/vocabulary?book=fixture-book&amp;state=mature">Mature, 1 word</a>`,
	} {
		assert.Contains(t, body, link)
	}
	assert.Contains(t, body, `<span>Marked known, 0 words</span>`)
	assert.Contains(t, body, `<span>Discarded, 0 words</span>`)
	assert.Contains(t, body, "Most frequent, not yet introduced")
	assert.Contains(t, body, `data-book-word-preview`)
	assert.Contains(t, body, `>gehen</a>`)
	assert.Contains(t, body, "3× in this book")
	for _, origin := range []string{"from_vocabulary=1", "from_books=fixture-book", "from_state=not-introduced", "from_row=VERB%3Agehen", "from_rev=fixture-current-reading-vocabulary-v1"} {
		assert.Contains(t, body, origin)
	}
	assert.Contains(t, body, `href="/de/corpus/vocabulary?book=fixture-book">Browse all words</a>`)
	assert.Contains(t, body, `href="/de/corpus/vocabulary?book=fixture-book&amp;upcoming=1">Coming up</a>`)
	_, card, found := strings.Cut(body, `id="vocabulary-workflow"`)
	require.True(t, found)
	card, _, _ = strings.Cut(card, `</section>`)
	assert.NotContains(t, card, "<form", "the summary has no forms")
	for _, retired := range []string{"data-study-state", "data-book-word-select", "data-looked-up", "data-met", "Mark as known", "Unmark", "Known vocabulary"} {
		assert.NotContains(t, card, retired)
	}
}

func TestBookDetailMovesOldWordListAddressesToVocabulary(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	for address, want := range map[string]string{
		bookDetailURL(fixtures.BookID) + "?rev=old":          "/de/corpus/vocabulary?book=fixture-book",
		bookDetailURL(fixtures.BookID) + "?page=zero":        "/de/corpus/vocabulary?book=fixture-book",
		bookDetailURL(fixtures.BookID) + "?q=ha&state=known": "/de/corpus/vocabulary?book=fixture-book&q=ha&state=known",
	} {
		response := performReadingRequest(t, h, http.MethodGet, address, nil, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code, address)
		assert.Equal(t, want, response.Header().Get("Location"), address)
	}
}

func TestRetiredWorkingDeskAddressesMoveToTheBookDetailPageOrServeReading(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	moved := map[string]string{
		"/reading?reading=" + fixtures.BookID: "/books/" + fixtures.BookID,
		"/reading?reading=" + fixtures.BookID + "&q=ha&page=2&rev=r1&row=NOUN%3Ahaus&state=mature&upcoming=1&all=1&snapshot=stale": "/books/" + fixtures.BookID + "?q=ha",
		"/reading?reading=" + fixtures.BookID + "&q=&page=2":                                                                       "/books/" + fixtures.BookID + "?q=",
		"/reading?reading=" + fixtures.BookID + "&q=ha&q=":                                                                         "/books/" + fixtures.BookID + "?q=ha&q=",
		"/reading?reading=" + fixtures.BookID + "&q=%ZZ&page=2":                                                                    "/books/" + fixtures.BookID + "?q=%ZZ",
	}
	for address, want := range moved {
		t.Run(address, func(t *testing.T) {
			response := performReadingRequest(t, h, http.MethodGet, address, nil, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			require.Equal(t, want, response.Header().Get("Location"))
		})
	}
	// Without a named Book the address is the Reading page itself.
	require.Equal(t, http.StatusOK, performReadingRequest(t, h, http.MethodGet, "/reading?page=1", nil, cookies).Code)
}

func TestBookDetailOpensForNoBookThatIsNotInMyBooks(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	for _, address := range []string{"/books/" + url.PathEscape("../x"), "/books/missing"} {
		assert.Equal(t, http.StatusNotFound, performReadingRequest(t, h, http.MethodGet, address, nil, cookies).Code, address)
	}
}

func TestBookDetailHostsTheBookRetryAction(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL("fixture-failed"), nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	_, analysis, found := strings.Cut(response.Body.String(), `id="book-detail-analysis"`)
	require.True(t, found)
	assert.Contains(t, analysis, `action="/reading/books/fixture-failed/reanalyze"`, "the Book's retry lives on its detail page")
	assert.Contains(t, analysis, `name="csrf_token"`)
}

func TestBookDetailOffersNoRemoveAtEitherWidth(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL("fixture-failed"), nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	compact, rest, found := strings.Cut(body, `id="book-detail-summary"`)
	require.True(t, found)
	assert.Equal(t, 0, strings.Count(compact, "Remove from Reading"), "compact: More actions has no Remove")
	assert.Contains(t, compact, `id="book-more-actions"`)
	_, wide, found := strings.Cut(rest, `id="book-detail-analysis"`)
	require.True(t, found)
	assert.Equal(t, 0, strings.Count(wide, "Remove from Reading"), "wide: the Analysis card has no Remove")
	assert.Equal(t, 1, strings.Count(body, `id="book-more-actions"`))
}

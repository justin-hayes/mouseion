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
	assert.Equal(t, bookWordMature, bookWordStateOf(domain.VocabularyBrowseRow{StudyState: domain.VocabularyStudyMature}))
	assert.Equal(t, bookWordInStudy, bookWordStateOf(domain.VocabularyBrowseRow{StudyState: domain.VocabularyStudyInStudy}))
	assert.Equal(t, bookWordNotIntroduced, bookWordStateOf(domain.VocabularyBrowseRow{StudyState: domain.VocabularyStudyNotIntroduced}))
	assert.Equal(t, bookWordDiscarded, bookWordStateOf(domain.VocabularyBrowseRow{StudyState: domain.VocabularyStudyDiscarded}))
	assert.Equal(t, bookWordMarkedKnown, bookWordStateOf(domain.VocabularyBrowseRow{StudyState: domain.VocabularyStudyMarkedKnown}))
	assert.Equal(t, bookWordNotIntroduced, bookWordStateOf(domain.VocabularyBrowseRow{}))
}

func TestKnownMarkBatchNoticeNamesWhatWasDone(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Marked 1 word known.", knownMarkBatchNotice(domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark, Count: 1}))
	assert.Equal(t, "Marked 2 words known.", knownMarkBatchNotice(domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark, Count: 2}))
	assert.Equal(t, "Unmarked 1 word.", knownMarkBatchNotice(domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionUnmark, Count: 1}))
	assert.Equal(t, "Unmarked 2 words.", knownMarkBatchNotice(domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionUnmark, Count: 2}))
	offer := &bookKnownMarkOffer{Notice: "Marked 1 word known."}
	assert.Equal(t, "Marked 1 word known.", bookDetailNotice("", offer))
	assert.Equal(t, "Marked Haus (noun) known everywhere in German.", bookDetailNotice("Marked Haus (noun) known everywhere in German.", offer))
	assert.Empty(t, bookDetailNotice("", nil))
}

func TestBookDetailListsWordsByStudyStateAndOffersMarkAsKnownOnEligibleWords(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `id="vocabulary-workflow"`)
	assert.Contains(t, body, `id="book-detail-analysis"`)
	assert.NotContains(t, body, "data-boost-book", "the title page offers no Boost action")
	assert.NotContains(t, body, "book-detail-boost", "and no Boost panel")
	for _, state := range []string{"Mature", "In study", "Not yet introduced"} {
		assert.Contains(t, body, `data-study-state>`+state+`</span>`, state)
	}
	assert.Contains(t, body, `href="/de/corpus/concordance?`, "each word opens its Concordance")
	assert.Contains(t, body, `from_book=`+fixtures.BookID, "Concordance knows the way back to this Book")
	for _, retired := range []string{"Known", "Reserved", "Unknown", "Show already accounted-for words", "Browse selection"} {
		assert.NotContains(t, body, retired)
	}
	_, list, found := strings.Cut(body, `id="vocabulary-workflow"`)
	require.True(t, found)
	list, _, _ = strings.Cut(list, `class="book-page__side"`)
	assert.Equal(t, 5, strings.Count(list, "<form"), "the list holds its GET search form, its bulk form and one Mark as known form per eligible row")
	assert.Equal(t, 4, strings.Count(list, `method="post"`))
	assert.Equal(t, 4, strings.Count(list, `action="/study/known-marks"`))
	assert.Contains(t, list, `id="book-known-mark-bulk"`, "the bulk form posts the checked rows of the page")
	assert.Contains(t, list, `formaction="/study/known-marks/unmark"`, "the bulk Unmark button posts to its own route")
	assert.Equal(t, 3, strings.Count(list, `data-book-word-select`), "each word row has a checkbox")
	assert.Equal(t, 3, strings.Count(list, `form="book-known-mark-bulk"`))
	assert.Contains(t, list, "data-book-select-page hidden", "the select-page checkbox is hidden until JavaScript reveals it")
	for _, label := range []string{"Mark as known for recognition gehen (verb)", "Mark as known for recognition Haus (noun)", "Mark as known for recognition lesen (verb)"} {
		assert.Contains(t, list, `aria-label="`+label+`"`)
	}
	assert.Contains(t, list, `>Mark as known for recognition</button>`, "the bulk and row buttons name the recognition-only action")
	for _, label := range []string{"Select gehen (verb)", "Select Haus (noun)", "Select lesen (verb)"} {
		assert.Contains(t, list, label)
	}
	assert.NotContains(t, list, `/restore`, "nothing is discarded")
}

func TestBookDetailRefusesAStaleRevisionAndAPageOutOfRange(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	stale := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?rev=old", nil, cookies)
	assert.Equal(t, http.StatusConflict, stale.Code)
	assert.Contains(t, stale.Body.String(), "Current evidence changed")
	malformed := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?page=zero", nil, cookies)
	assert.Equal(t, http.StatusBadRequest, malformed.Code)
	beyond := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?page=9", nil, cookies)
	assert.Equal(t, http.StatusNotFound, beyond.Code)
}

func TestRetiredWorkingDeskAddressesMoveToTheBookDetailPageOrServeReading(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	moved := map[string]string{
		"/reading?reading=" + fixtures.BookID: "/books/" + fixtures.BookID,
		"/reading?reading=" + fixtures.BookID + "&q=ha&page=2&rev=r1&row=NOUN%3Ahaus&all=1&snapshot=stale": "/books/" + fixtures.BookID + "?page=2&q=ha&rev=r1&row=NOUN%3Ahaus",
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

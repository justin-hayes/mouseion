package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func knownMarkForm(csrf, language, word, back string) url.Values {
	return url.Values{
		"csrf_token": {csrf}, "language": {language}, "word": {word}, "back": {back},
	}
}

// knownMarkErrorStore answers the one write the mark route makes.
type knownMarkErrorStore struct {
	StudyStore
	err error
}

func (s knownMarkErrorStore) MarkStudyWordsKnown(context.Context, string, string, []domain.StudyItem, time.Time) (domain.StudyKnownMarkBatch, error) {
	return domain.StudyKnownMarkBatch{}, s.err
}

func (s knownMarkErrorStore) UnmarkStudyWords(context.Context, string, string, []domain.StudyItem, time.Time) (domain.StudyKnownMarkBatch, error) {
	return domain.StudyKnownMarkBatch{}, s.err
}

func fixtureDiscards(t *testing.T, store *fixtures.Store) []domain.StudyDiscard {
	t.Helper()
	discards, err := store.ListStudyDiscards(context.Background(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	return discards
}

func TestStudyKnownMarkRefusesAForgedMalformedOrUnknownRequest(t *testing.T) {
	t.Parallel()
	runStudyKnownMarkRefusals(t, "/study/known-marks")
}

func TestStudyUnmarkRefusesAForgedMalformedOrUnknownRequest(t *testing.T) {
	t.Parallel()
	runStudyKnownMarkRefusals(t, "/study/known-marks/unmark")
}

func runStudyKnownMarkRefusals(t *testing.T, path string) {
	t.Helper()
	back := "/books/" + fixtures.BookID
	t.Run("a forged token is refused", func(t *testing.T) {
		h, cookies, _, store := readingFixtureSession(t)
		response := readingTestRequest(t, h, path, knownMarkForm("forged", "de", "NOUN:haus", back), cookies)
		assert.Equal(t, http.StatusForbidden, response.Code)
		assert.Empty(t, fixtureDiscards(t, store))
	})
	t.Run("malformed words are bad requests", func(t *testing.T) {
		h, cookies, csrf, store := readingFixtureSession(t)
		cases := map[string]url.Values{
			"missing word":                   {"csrf_token": {csrf}, "language": {"de"}, "back": {back}},
			"empty word":                     knownMarkForm(csrf, "de", "", back),
			"empty lemma":                    knownMarkForm(csrf, "de", "NOUN:", back),
			"empty upos":                     knownMarkForm(csrf, "de", ":haus", back),
			"an Idiom":                       knownMarkForm(csrf, "de", ":ins gras beissen", back),
			"no separator":                   knownMarkForm(csrf, "de", "haus", back),
			"empty lemma with discriminator": knownMarkForm(csrf, "de", "NOUN::furniture", back),
		}
		two := knownMarkForm(csrf, "de", "NOUN:haus", back)
		two.Add("word", "VERB:gehen")
		cases["two words"] = two
		for name, form := range cases {
			t.Run(name, func(t *testing.T) {
				response := readingTestRequest(t, h, path, form, cookies)
				assert.Equal(t, http.StatusBadRequest, response.Code, name)
			})
		}
		assert.Empty(t, fixtureDiscards(t, store))
	})
	t.Run("an unserved language is not found", func(t *testing.T) {
		h, cookies, csrf, store := readingFixtureSessionWith(t, func(services *Services) {
			services.StudyAvailable = func(language string) bool { return language == "de" }
		})
		response := readingTestRequest(t, h, path, knownMarkForm(csrf, "it", "NOUN:haus", back), cookies)
		assert.Equal(t, http.StatusNotFound, response.Code)
		assert.Empty(t, fixtureDiscards(t, store))
	})
	t.Run("a store failure is a server error", func(t *testing.T) {
		h, cookies, csrf, store := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Study = knownMarkErrorStore{StudyStore: services.Store.Study, err: errors.New("database down")}
		})
		response := readingTestRequest(t, h, path, knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
		assert.Empty(t, fixtureDiscards(t, store))
	})
}

func TestStudyKnownMarkMarksAWordAndReturnsToTheCurrentListPosition(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	back := "/books/" + fixtures.BookID + "?q=ha&rev=fixture-current-reading-vocabulary-v1&row=NOUN%3Ahaus"
	response := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/books/"+fixtures.BookID, location.Path)
	query := location.Query()
	assert.Equal(t, "ha", query.Get("q"))
	assert.Equal(t, "fixture-current-reading-vocabulary-v1", query.Get("rev"))
	assert.Equal(t, "NOUN:haus", query.Get("row"))
	assert.Equal(t, "Marked Haus (noun) known everywhere in German.", query.Get("message"))

	discards := fixtureDiscards(t, store)
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
	assert.Equal(t, domain.WordItem("de", "haus", "NOUN", ""), discards[0].StudyItem)

	page := performReadingRequest(t, h, http.MethodGet, location.RequestURI(), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Marked Haus (noun) known everywhere in German.")
	row := renderedBookWordRow(t, body, "haus")
	assert.Contains(t, row, `data-study-state>Marked known</span>`)
	assert.Contains(t, row, `book-word__dot--marked-known`)
	assert.Contains(t, row, `action="/study/known-marks/unmark"`)
	assert.Contains(t, row, `aria-label="Unmark Haus (noun)"`)

	filtered := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?state=marked-known", nil, cookies)
	require.Equal(t, http.StatusOK, filtered.Code)
	filteredBody := filtered.Body.String()
	assert.Contains(t, filteredBody, `data-study-state>Marked known</span>`)
	assert.Contains(t, filteredBody, `1 word in this Book · Marked known`)
	assert.Contains(t, filteredBody, `<option value="marked-known" selected>Marked known</option>`)

	// A repeated tap is a no-op and changes nothing more.
	again := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Len(t, fixtureDiscards(t, store), 1)
}

func TestStudyKnownUnmarkUnmarksAWordAndReturnsToTheCurrentListPosition(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	back := "/books/" + fixtures.BookID + "?q=ha&rev=fixture-current-reading-vocabulary-v1&row=NOUN%3Ahaus"
	marked := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, marked.Code)
	require.Len(t, fixtureDiscards(t, store), 1)

	response := readingTestRequest(t, h, "/study/known-marks/unmark", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/books/"+fixtures.BookID, location.Path)
	query := location.Query()
	assert.Equal(t, "ha", query.Get("q"))
	assert.Equal(t, "fixture-current-reading-vocabulary-v1", query.Get("rev"))
	assert.Equal(t, "NOUN:haus", query.Get("row"))
	assert.Equal(t, "Unmarked Haus (noun); Study can offer it again.", query.Get("message"))
	assert.Empty(t, fixtureDiscards(t, store), "the Marked known row is deleted")

	page := performReadingRequest(t, h, http.MethodGet, location.RequestURI(), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Unmarked Haus (noun); Study can offer it again.")
	row := renderedBookWordRow(t, body, "haus")
	assert.Contains(t, row, `data-study-state>Mature</span>`)
	assert.Contains(t, row, `action="/study/known-marks"`)
	assert.NotContains(t, row, `/study/known-marks/unmark`)

	// A repeated Unmark changes nothing more.
	again := readingTestRequest(t, h, "/study/known-marks/unmark", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Empty(t, fixtureDiscards(t, store))
}

func TestStudyKnownMarkBackIsNeverAnOpenRedirect(t *testing.T) {
	t.Parallel()
	for _, back := range []string{
		"https://evil.test/books/" + fixtures.BookID,
		"//evil.test/books/" + fixtures.BookID,
		"/books/" + fixtures.BookID + "/extra",
		"/books/" + fixtures.BookID + "#fragment",
		"/activity",
	} {
		t.Run(back, func(t *testing.T) {
			h, cookies, csrf, store := readingFixtureSession(t)
			response := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			location, err := url.Parse(response.Header().Get("Location"))
			require.NoError(t, err)
			assert.Empty(t, location.Host)
			assert.NotContains(t, response.Header().Get("Location"), "evil.test")
			assert.False(t, strings.HasPrefix(location.Path, "/books/"+fixtures.BookID+"/"))
			assert.Equal(t, "Marked Haus (noun) known everywhere in German.", location.Query().Get("message"))
			assert.Len(t, fixtureDiscards(t, store), 1)
		})
	}
}

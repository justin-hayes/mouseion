package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// highlightsStub answers BookHighlights with its page and error and records the
// offset it was asked for.
type highlightsStub struct {
	page   domain.BookHighlightsPage
	err    error
	offset int
}

func (s *highlightsStub) BookHighlights(_ context.Context, _, _ string, offset, _ int) (domain.BookHighlightsPage, error) {
	s.offset = offset
	return s.page, s.err
}

func TestBookHighlightsOfferStudyOnlyInALanguageTheLearnerIsStudying(t *testing.T) {
	t.Parallel()
	handler := &Handler{services: Services{Store: StoreDependencies{Highlights: &highlightsStub{}}}}
	view := &shellView{Options: []activeStudyLanguageOption{{Language: "de"}}}
	for language, want := range map[string]string{"de": "de", "it": "", "": ""} {
		t.Run("language "+language, func(t *testing.T) {
			request := httptest.NewRequestWithContext(context.WithValue(t.Context(), shellViewContextKey{}, view), http.MethodGet, "/books/b", nil)

			require.Equal(t, want, handler.loadBookHighlights(request, "owner", "b", language).StudyLanguage)
		})
	}
}

func TestBookHighlightsPageNumberClampsTheQuery(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, value string
		want        int
	}{
		{"missing", "", 1},
		{"malformed", "two", 1},
		{"zero", "0", 1},
		{"negative", "-4", 1},
		{"a page", "3", 3},
		{"beyond int64", "99999999999999999999", 1},
		{"huge", "9223372036854775807", maxBookHighlightsPage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, bookHighlightsPageNumber(tt.value))
		})
	}
}

func TestBookDetailKeepsServingWhenTheHighlightsCannotBeRead(t *testing.T) {
	t.Parallel()
	stub := &highlightsStub{err: errors.New("database down")}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.Highlights = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `id="book-detail-highlights"`)
	assert.Contains(t, body, "The Highlights could not be loaded")
	assert.Contains(t, body, `id="book-detail-analysis"`, "the rest of the Book page is served")
}

func TestBookDetailBoundsTheHighlightsOffset(t *testing.T) {
	t.Parallel()
	stub := &highlightsStub{}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.Highlights = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?highlights=9223372036854775807", nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, (maxBookHighlightsPage-1)*bookHighlightsPageSize, stub.offset)
	assert.Contains(t, response.Body.String(), "There are no Highlights on this page")
	assert.NotContains(t, performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies).Body.String(), `id="book-detail-highlights"`, "a Book with no Highlights shows no section")
}

func TestBookHighlightsShowThePassageAsAQuotationWithItsNoteChapterDeviceAndDate(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	full := domain.BookHighlight{DeviceName: "Palma", Text: "Habe nun, ach!", Note: "Der Anfang", Chapter: "Nacht", CreatedAt: at}
	bare := domain.BookHighlight{DeviceName: "Palma", Text: "Ohne Kapitel", CreatedAt: at}
	stub := &highlightsStub{page: domain.BookHighlightsPage{Highlights: []domain.BookHighlight{full, bare}}}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.Highlights = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `<blockquote class="book-quote__text" lang="de" data-highlight-text>Habe nun, ach!</blockquote>`)
	assert.Contains(t, body, `Note: Der Anfang`)
	assert.Contains(t, body, `data-highlight-chapter>Nacht<`)
	assert.Contains(t, body, `<time datetime="2026-11-01T09:00:00Z" title="November 1, 2026, 10:00">Nov 1, 2026</time>`, "the date is local (Europe/Berlin)")
	assert.Equal(t, 1, strings.Count(body, "data-highlight-chapter"), "a Highlight with no chapter lists none")
	assert.Equal(t, 1, strings.Count(body, "data-highlight-note"), "a Highlight with no note lists none")
}

func TestBookHighlightsSayWhyAHighlightIsNotInTheBooksText(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	mk := func(text string, resolution domain.HighlightResolution) domain.BookHighlight {
		return domain.BookHighlight{DeviceName: "Palma", Text: text, CreatedAt: at, Resolution: resolution}
	}
	stub := &highlightsStub{page: domain.BookHighlightsPage{Highlights: []domain.BookHighlight{
		mk("found", domain.HighlightResolution{Tried: true, Resolved: true}),
		mk("untried", domain.HighlightResolution{}),
		mk("no text", domain.HighlightResolution{Tried: true, Reason: domain.HighlightNoText}),
		mk("edited", domain.HighlightResolution{Tried: true, Reason: domain.HighlightTextEdited}),
		mk("twice", domain.HighlightResolution{Tried: true, Reason: domain.HighlightAmbiguous}),
		mk("across", domain.HighlightResolution{Tried: true, Reason: domain.HighlightCrossesChapters}),
		mk("front matter", domain.HighlightResolution{Tried: true, Reason: domain.HighlightOutsideAnalysedText}),
		mk("missing", domain.HighlightResolution{Tried: true, Reason: domain.HighlightNotFound}),
	}}}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.Highlights = stub })

	body := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies).Body.String()

	assert.Equal(t, 7, strings.Count(body, "data-highlight-unresolved"), "a found Highlight gives no reason")
	for _, reason := range []string{
		"Waiting to be matched to the Book&#39;s text", "Needs the Book&#39;s text: add it to To Read", "Text edited on the device",
		"Matches more than once in the Book&#39;s text", "Runs across chapters", "Outside the analysed text", "Not found in the Book&#39;s text",
	} {
		t.Run("says "+reason, func(t *testing.T) {
			require.Contains(t, body, reason)
		})
	}
}

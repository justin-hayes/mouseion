package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookDetailCarryKeepsOnlyTheNamedListsParameters(t *testing.T) {
	t.Parallel()
	query := url.Values{"q": {"ha"}, "lookups": {"2", "3"}, "reading_days": {"4"}, "message": {"Saved"}}
	carry := bookDetailCarry(query, bookLookupsParams, bookWordsParams)
	assert.Equal(t, url.Values{"q": {"ha"}, "lookups": {"2", "3"}}, carry)

	carry["lookups"][0] = "9"
	assert.Equal(t, "2", query.Get("lookups"), "the carry is a copy")
	assert.Empty(t, bookDetailCarry(url.Values{}, bookWordsParams))
}

func TestBookDetailAddressPutsTheListsOwnParametersOverTheCarried(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "/books/b1", bookDetailAddress("b1", nil, nil, ""))
	assert.Equal(t, "/books/b1#book-detail-lookups", bookDetailAddress("b1", nil, nil, "book-detail-lookups"))
	assert.Equal(t, "/books/b1?lookups=3&q=ha",
		bookDetailAddress("b1", url.Values{"lookups": {"3"}}, url.Values{"lookups": {"2"}, "q": {"ha"}}, ""))
}

func TestBookListPageLinksCarryTheOtherLists(t *testing.T) {
	t.Parallel()
	lookups := bookLookupsView{BookID: "b1", Carry: url.Values{"q": {"ha"}, "reading_days": {"2"}}}
	assert.Equal(t, "/books/b1?lookups=2&q=ha&reading_days=2#book-detail-lookups", bookLookupsPageURL(lookups, 2))
	assert.Equal(t, "/books/b1?q=ha&reading_days=2", bookLookupsPageRequest(lookups, 1))

	days := bookReadingTimeView{BookID: "b1", Carry: url.Values{"lookups": {"3"}}}
	assert.Equal(t, "/books/b1?lookups=3&reading_days=2#book-detail-reading-time", bookReadingDaysPageURL(days, 2))
	assert.Equal(t, "/books/b1?lookups=3", bookReadingDaysPageRequest(days, 1))

	highlights := bookHighlightsView{BookID: "b1", Carry: url.Values{"lookups": {"3"}}}
	assert.Equal(t, "/books/b1?highlights=2&lookups=3#book-detail-highlights", bookHighlightsPagerURL(highlights, 2))
	assert.Equal(t, "/books/b1?lookups=3", bookHighlightsPageRequest(highlights, 1))
	assert.Equal(t, "/books/b1#book-detail-highlights", bookHighlightsPageURL("b1", 1), "the Sentence study return stays plain")

	words := bookWordsView{BookID: "b1", Prefix: "ha", Carry: url.Values{"lookups": {"3"}}}
	assert.Equal(t, "/books/b1?lookups=3&page=2&q=ha", bookWordsPageURL(2, words))
}

func TestBookDetailListsCarryEachOthersPagesFromTheRequest(t *testing.T) {
	t.Parallel()
	stub := &readingTimeStub{
		time: domain.BookReadingTime{Total: time.Hour, Visits: 2},
		days: domain.BookReadingDays{Count: 30, Last: "2026-03-10", More: true, Days: []domain.ReadingDayTime{{Day: "2026-03-10", Total: time.Hour}}},
	}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.ReadingTime = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?reading_days=2&lookups=3&q=zz&message=Saved", nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()

	next := "/books/" + fixtures.BookID + "?lookups=3&amp;q=zz&amp;reading_days=3"
	assert.Contains(t, body, `href="`+next+`#book-detail-reading-time"`, "the Reading days page link carries Lookups and Words")
	assert.Contains(t, body, `hx-get="`+next+`"`, "htmx requests it without the fragment")
	assert.Contains(t, body, `hx-target="#book-detail-reading-time" hx-select="#book-detail-reading-time" hx-swap="outerHTML" hx-push-url="true"`)
	assert.Contains(t, body, `<input type="hidden" name="lookups" value="3" data-carried>`, "the word filter carries the Lookups page")
	assert.Contains(t, body, `<input type="hidden" name="reading_days" value="2" data-carried>`, "and the Reading days page")
	assert.NotContains(t, body, "message=Saved&amp;", "a one-time message is not carried")
}

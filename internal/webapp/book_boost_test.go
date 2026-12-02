package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookDetailOffersBoostAndListsItsProgress(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSession(t)
	before := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies).Body.String()
	assert.Contains(t, before, `id="book-detail-boost"`)
	assert.Contains(t, before, `action="`+bookBoostURL(fixtures.BookID)+`"`)
	assert.NotContains(t, before, "data-book-boost>")

	form := url.Values{"csrf_token": {csrf}, "return_to": {bookDetailURL(fixtures.BookID)}}
	response := performReadingRequest(t, h, http.MethodPost, bookBoostURL(fixtures.BookID), form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	assert.Contains(t, location, bookDetailURL(fixtures.BookID)+"?message=Boosted+")

	after := performReadingRequest(t, h, http.MethodGet, location, nil, cookies).Body.String()
	assert.Contains(t, after, "Boosted ")
	assert.Contains(t, after, "data-book-boost>0 of ")

	again := performReadingRequest(t, h, http.MethodPost, bookBoostURL(fixtures.BookID), form, cookies)
	assert.Equal(t, bookDetailURL(fixtures.BookID)+"?error=Every+word+of+this+Book+is+already+in+study.", again.Header().Get("Location"))
}

func TestBoostBookRefusesAForgedRequestAndAnUnknownBook(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := readingFixtureSession(t)
	forged := performReadingRequest(t, h, http.MethodPost, bookBoostURL(fixtures.BookID), url.Values{}, cookies)
	assert.Equal(t, http.StatusForbidden, forged.Code)
	unknown := performReadingRequest(t, h, http.MethodPost, bookBoostURL("no-such-book"), url.Values{"csrf_token": {csrf}}, cookies)
	assert.Equal(t, http.StatusNotFound, unknown.Code)
}

func TestBoostMessages(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Boosted 1 word.", boostedMessage(1))
	assert.Equal(t, "Boosted 14 words.", boostedMessage(14))
	assert.Equal(t, "Boosted 1 word. Waiting: German is Maintaining.", boostedWaitingMessage(1, boostWaitingText("German", domain.StudyStatusMaintaining)))
	assert.Equal(t, "Boosted 14 words. Waiting: German is Paused.", boostedWaitingMessage(14, boostWaitingText("German", domain.StudyStatusPaused)))
}

func TestBoostProgressTextIsDoneOfTotal(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "14 of 50", boostProgressText(domain.BoostProgress{Done: 14, Total: 50}))
}

func TestBoostRemoveLabelTellsTwoBoostsOfOneBookApart(t *testing.T) {
	t.Parallel()
	boosts := []domain.BoostProgress{ // newest first
		{ID: "c", BookID: "b1", BookTitle: "Faust"},
		{ID: "b", BookID: "b2", BookTitle: "Effi Briest"},
		{ID: "a", BookID: "b1", BookTitle: "Faust"},
	}
	assert.Equal(t, "the Boost of Faust (Boost 2 of 2 for this Book)", boostRemoveLabel(boosts, 0))
	assert.Equal(t, "the Boost of Effi Briest", boostRemoveLabel(boosts, 1))
	assert.Equal(t, "the Boost of Faust (Boost 1 of 2 for this Book)", boostRemoveLabel(boosts, 2))
}

package webapp

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lookupsStub answers BookLookups with its page and error and records the
// offset it was asked for.
type lookupsStub struct {
	page   domain.BookLookupsPage
	err    error
	offset int
}

func (s *lookupsStub) BookLookups(_ context.Context, _, _ string, offset, _ int) (domain.BookLookupsPage, error) {
	s.offset = offset
	return s.page, s.err
}

func TestBookLookupsPageNumberClampsTheQuery(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int
	}{
		{"missing", "", 1},
		{"malformed", "two", 1},
		{"zero", "0", 1},
		{"negative", "-4", 1},
		{"a page", "3", 3},
		{"beyond int64", "99999999999999999999", 1},
		{"huge", "9223372036854775807", maxBookLookupsPage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, bookLookupsPageNumber(tt.value))
		})
	}
}

func TestBookDetailKeepsServingWhenTheLookupsCannotBeRead(t *testing.T) {
	stub := &lookupsStub{err: errors.New("database down")}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.Lookups = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `id="book-detail-lookups"`)
	assert.Contains(t, body, "The Lookups could not be loaded")
	assert.Contains(t, body, `id="book-detail-analysis"`, "the rest of the Book page is served")
}

func TestBookDetailBoundsTheLookupsOffsetAndExplainsAnEmptyPage(t *testing.T) {
	stub := &lookupsStub{}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.Lookups = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?lookups=9223372036854775807", nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, (maxBookLookupsPage-1)*bookLookupsPageSize, stub.offset)
	body := response.Body.String()
	assert.Contains(t, body, "There are no Lookups on this page")
	assert.Contains(t, body, `href="`+bookDetailURL(fixtures.BookID)+`#book-detail-lookups"`, "a link back to the first page")

	first := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?lookups=-3", nil, cookies)
	require.Equal(t, http.StatusOK, first.Code)
	assert.Zero(t, stub.offset)
	assert.NotContains(t, first.Body.String(), `id="book-detail-lookups"`, "a Book with no Lookups shows no section")
}

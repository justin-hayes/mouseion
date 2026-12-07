package webapp

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
)

// recentLookupsStub holds the Current reading's Lookups and records whether
// Reading reads them.
type recentLookupsStub struct {
	page  domain.BookLookupsPage
	calls int
}

func (s *recentLookupsStub) BookLookups(context.Context, string, string, int, int) (domain.BookLookupsPage, error) {
	s.calls++
	return s.page, nil
}

// The Current reading's Lookups belong to Book detail, which its All lookups
// link already led to, so Reading never shows the panel or reads them.
func TestReadingRendersNoRecentLookups(t *testing.T) {
	t.Parallel()
	stub := &recentLookupsStub{page: domain.BookLookupsPage{Lookups: []domain.BookLookup{
		bookLookupOf("Haus", "", "das", "am See", domain.LookupResolution{Tried: true, Reason: domain.LookupNotFound}),
	}}}
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(s *Services) { s.Store.Lookups = stub })

	response := getAs(t, h, "/reading", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, "Der lange Weg nach Hause", "the Current reading hero renders")
	assert.NotContains(t, body, "Recent lookups")
	assert.NotContains(t, body, "All lookups")
	assert.NotContains(t, body, `id="reading-recent-lookups"`)
	assert.Zero(t, stub.calls, "Reading does not read the Book's Lookups")
}

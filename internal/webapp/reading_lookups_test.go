package webapp

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
)

// The Current reading's Lookups belong to Book detail, which its All lookups
// link already led to, so Reading never shows the panel or reads them.
func TestReadingRendersNoRecentLookups(t *testing.T) {
	t.Parallel()
	stub := &lookupsStub{page: domain.BookLookupsPage{Lookups: []domain.BookLookup{
		bookLookupOf("Haus", "", "das", "am See", domain.LookupResolution{Tried: true, Reason: domain.LookupNotFound}),
	}}}
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(s *Services) { s.Store.Lookups = stub })

	response := getAs(t, h, "/reading", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()

	t.Run("the Current reading hero renders", func(t *testing.T) {
		require.Contains(t, body, "Der lange Weg nach Hause")
	})
	t.Run("the Recent lookups panel is absent", func(t *testing.T) {
		require.NotContains(t, body, "Recent lookups")
		require.NotContains(t, body, "All lookups")
		require.NotContains(t, body, `id="reading-recent-lookups"`)
	})
	t.Run("Reading does not read the Book's Lookups", func(t *testing.T) {
		require.Zero(t, stub.calls)
	})
}

package webapp

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBrowseOriginCarriesTheUpcomingFilter(t *testing.T) {
	t.Parallel()

	t.Run("valid origin carries the filter and return restores it", func(t *testing.T) {
		origin := parseBrowseOrigin(url.Values{originKeyBook: {"book"}, originKeyUpcoming: {"1"}, originKeyState: {"in-study"}, originKeyPage: {"2"}})
		require.True(t, origin.Active())
		require.True(t, origin.Upcoming)
		require.Equal(t, "1", origin.Values().Get(originKeyUpcoming))
		require.Equal(t, "/books/book?page=2&state=in-study&upcoming=1", origin.ReturnURL())
	})

	t.Run("malformed upcoming drops the whole origin", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			values url.Values
		}{
			{name: "zero", values: url.Values{originKeyBook: {"book"}, originKeyUpcoming: {"0"}}},
			{name: "empty", values: url.Values{originKeyBook: {"book"}, originKeyUpcoming: {""}}},
			{name: "repeated conflicting", values: url.Values{originKeyBook: {"book"}, originKeyUpcoming: {"1", "0"}}},
			{name: "repeated same", values: url.Values{originKeyBook: {"book"}, originKeyUpcoming: {"1", "1"}}},
			{name: "present without a value", values: url.Values{originKeyBook: {"book"}, originKeyUpcoming: {}}},
			{name: "partial origin", values: url.Values{originKeyUpcoming: {"1"}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				require.False(t, parseBrowseOrigin(tc.values).Active())
			})
		}
	})

	t.Run("filter off emits no upcoming field", func(t *testing.T) {
		off := parseBrowseOrigin(url.Values{originKeyBook: {"book"}})
		require.False(t, off.Upcoming)
		require.False(t, off.Values().Has(originKeyUpcoming))
	})

	t.Run("safe Concordance return validates it with the origin", func(t *testing.T) {
		require.True(t, safeConcordanceReturnKeys(url.Values{"term": {"haus"}, originKeyBook: {"book"}, originKeyUpcoming: {"1"}}))
		valid := "/de/corpus/concordance?term=haus&page=1&focus=x&from_book=book&from_upcoming=1#x"
		require.Equal(t, valid, safeConcordanceReturnURL(valid, "de"))
		require.Equal(t, "/de/corpus/concordance", safeConcordanceReturnURL("/de/corpus/concordance?term=haus&page=1&focus=x&from_book=book&from_upcoming=0#x", "de"))
		require.Equal(t, "/de/corpus/concordance", safeConcordanceReturnURL("/de/corpus/concordance?term=haus&page=1&focus=x&from_book=book&from_upcoming=1&from_upcoming=0#x", "de"))
		require.Equal(t, "/de/corpus/concordance", safeConcordanceReturnURL("/de/corpus/concordance?term=haus&page=1&focus=x&from_upcoming=1#x", "de"), "partial origin is dropped")
	})
}

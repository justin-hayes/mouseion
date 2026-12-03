package webapp

import (
	"bytes"
	"context"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMyBooksMostReadableSortIsKeptInTheAddress(t *testing.T) {
	t.Parallel()
	request, ok := parseMyBooksBrowseRequest(&url.URL{RawQuery: "sort=readable&q=faust"})
	assert.True(t, ok)
	assert.True(t, request.mostReadable)

	request, ok = parseMyBooksBrowseRequest(&url.URL{RawQuery: "q=faust"})
	assert.True(t, ok)
	assert.False(t, request.mostReadable)

	_, ok = parseMyBooksBrowseRequest(&url.URL{RawQuery: "sort=bogus"})
	assert.False(t, ok, "an unknown sort value is not Reading")

	browse := MyBooksBrowseState{Language: "de", MostReadable: true, Query: "faust"}
	assert.Equal(t, "/de/reading?q=faust&sort=readable", myBooksResultsURL(browse))
	assert.Equal(t, "/de/reading?sort=readable", myBooksClearSearchURL(browse))
	assert.Equal(t, "/de/reading?q=faust", myBooksSortToggleURL(browse), "the toggle returns to the default title order")
	assert.Equal(t, "/de/reading?q=faust&sort=readable", myBooksSortToggleURL(MyBooksBrowseState{Language: "de", Query: "faust"}))

	// The sort composes with the segmented filter in one address.
	filtered := MyBooksBrowseState{Language: "de", Filter: myBooksFilterNeedsAction, MostReadable: true, Query: "faust"}
	assert.Equal(t, "/de/reading?filter=needs-action&q=faust&sort=readable", myBooksResultsURL(filtered))
	assert.Equal(t, "/de/reading?q=faust&sort=readable", myBooksFilterURL(filtered, myBooksFilterAll), "All keeps the sort")

	returned := myBooksReturnURL("/de/reading?sort=readable&disposition=to_read", "de")
	assert.Equal(t, "/de/reading?sort=readable", returned)
}

func TestMyBooksSortControlOffersMostReadableOnTheToReadTab(t *testing.T) {
	t.Parallel()
	render := func(state MyBooksBrowseState) string {
		var output bytes.Buffer
		books := []domain.MyBook{browseBook("book", domain.ReadingBucketToRead, "A Book")}
		require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", state).Render(context.Background(), &output))
		return output.String()
	}

	toRead := MyBooksBrowseState{Enabled: true, Language: "de", LanguageLabel: "German", AllCount: 1, ScopeTotal: 1, Total: 1}
	body := render(toRead)
	assert.Contains(t, body, "Most readable first")
	assert.Contains(t, body, "/de/reading?sort=readable", "the sort control is an address")
	assert.NotContains(t, body, `name="sort"`, "the default order carries no sort field")

	sorted := render(MyBooksBrowseState{Enabled: true, Language: "de", LanguageLabel: "German", AllCount: 1, ScopeTotal: 1, Total: 1, MostReadable: true})
	assert.Contains(t, sorted, "Title order")
	assert.Contains(t, sorted, `name="sort" value="readable"`, "a search keeps the sort")

	read := MyBooksBrowseState{Enabled: true, Language: "de", LanguageLabel: "German", AllCount: 1, ScopeTotal: 1, Total: 1}
	books := []domain.MyBook{browseBook("read-book", domain.ReadingBucketRead, "Read book")}
	var output bytes.Buffer
	require.NoError(t, MyBooksPage(domain.User{Username: "learner"}, "csrf", books, "", "", read).Render(context.Background(), &output))
	assert.Contains(t, output.String(), "Most readable first", "the sort remains available above the sections")
}

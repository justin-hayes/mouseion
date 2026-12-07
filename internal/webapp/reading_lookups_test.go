package webapp

import (
	"context"
	"errors"
	"html"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
)

// recentLookupsStub answers BookLookups with its page and error and records the
// Book and limit it was asked for.
type recentLookupsStub struct {
	page   domain.BookLookupsPage
	err    error
	bookID string
	limit  int
	calls  int
}

func (s *recentLookupsStub) BookLookups(_ context.Context, _, bookID string, _, limit int) (domain.BookLookupsPage, error) {
	s.calls++
	s.bookID, s.limit = bookID, limit
	return s.page, s.err
}

func readingWithLookups(t *testing.T, stub BookLookupsStore) string {
	t.Helper()
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(s *Services) { s.Store.Lookups = stub })
	response := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	return response.Body.String()
}

func TestReadingShowsTheCurrentReadingsRecentLookups(t *testing.T) {
	t.Parallel()
	resolved := bookLookupOf("Eingehen", "einzugehen", "", "", domain.LookupResolution{
		Tried: true, Resolved: true,
		Sentence: domain.LookupSentence{Before: "Er wollte darauf ", Surface: "einzugehen", After: " versuchen."},
		Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "eingehen", UPOS: "VERB"},
	})
	unresolved := bookLookupOf("Haus", "", "das", "am See", domain.LookupResolution{Tried: true, Reason: domain.LookupNotFound})
	stub := &recentLookupsStub{page: domain.BookLookupsPage{Lookups: []domain.BookLookup{resolved, unresolved}}}

	body := readingWithLookups(t, stub)

	assert.Equal(t, 5, stub.limit, "Reading asks for the five newest")
	assert.Contains(t, body, `id="reading-recent-lookups-heading"`)
	assert.Contains(t, body, ">Recent lookups<")
	assert.Contains(t, body, `href="`+bookLookupsPageURL(stub.bookID, 1)+`">All lookups</a>`)
	assert.Contains(t, body, `href="/books/`+stub.bookID+`#book-detail-lookups"`)
	assert.Contains(t, body, `href="`+html.EscapeString(lookupWordURL(*resolved.Resolution.Identity))+`"`, "a resolved word links to its Concordance")
	assert.Contains(t, body, `data-lookup-word`)
	assert.Contains(t, body, `<mark>Haus</mark>`)
	assert.Contains(t, body, "<time datetime=")
	assert.Contains(t, body, `class="book-quote__word" lang="de" data-lookup-word`)
}

func TestReadingRecentLookupsLinkOnlyResolvedWords(t *testing.T) {
	t.Parallel()
	unresolved := bookLookupOf("Haus", "", "das", "am See", domain.LookupResolution{Tried: true, Reason: domain.LookupNotFound})
	body := readingWithLookups(t, &recentLookupsStub{page: domain.BookLookupsPage{Lookups: []domain.BookLookup{unresolved}}})

	assert.Contains(t, body, `data-lookup-word>Haus</span>`, "an unresolved Lookup shows the text alone")
	assert.NotContains(t, body, "vocabulary-lemma-link")
}

func TestReadingOmitsRecentLookupsWithNone(t *testing.T) {
	t.Parallel()
	body := readingWithLookups(t, &recentLookupsStub{})

	assert.NotContains(t, body, "Recent lookups")
	assert.NotContains(t, body, "All lookups")
}

// noCurrentReadingStore answers that no Book is the Current reading.
type noCurrentReadingStore struct{ ReadingStore }

func (noCurrentReadingStore) GetCurrentReadingAcrossLanguages(context.Context, string) (domain.CurrentReading, error) {
	return domain.CurrentReading{}, nil
}

func TestReadingOmitsRecentLookupsWithoutACurrentReading(t *testing.T) {
	t.Parallel()
	stub := &recentLookupsStub{page: domain.BookLookupsPage{Lookups: []domain.BookLookup{
		bookLookupOf("Haus", "", "das", "am See", domain.LookupResolution{}),
	}}}
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(s *Services) {
		s.Store.Lookups = stub
		s.Store.Reading = noCurrentReadingStore{ReadingStore: s.Store.Reading}
	})

	body := getAs(t, h, "/reading", cookies).Body.String()

	assert.NotContains(t, body, "Recent lookups")
	assert.Zero(t, stub.calls, "no Book is asked for Lookups")
}

func TestReadingRecentLookupsFailureLeavesTheRestOfReading(t *testing.T) {
	t.Parallel()
	body := readingWithLookups(t, &recentLookupsStub{err: errors.New("database down")})

	assert.Contains(t, body, "Recent lookups")
	assert.Contains(t, body, `<p role="alert">The Lookups could not be loaded.`)
	assert.Contains(t, body, "All lookups", "the way to the Book's Lookups stays")
	assert.Contains(t, body, "Your books", "the rest of Reading still renders")
}

func TestLoadRecentLookupsReadsNothingWithoutAStoreOrABook(t *testing.T) {
	t.Parallel()
	stub := &recentLookupsStub{page: domain.BookLookupsPage{Lookups: []domain.BookLookup{{Word: "Haus"}}}}
	withStore := &Handler{services: Services{Store: StoreDependencies{Lookups: stub}}}
	withoutStore := &Handler{}

	assert.Empty(t, withStore.loadRecentLookups(t.Context(), "owner", "", "de").Page.Lookups, "no Book")
	assert.Empty(t, withoutStore.loadRecentLookups(t.Context(), "owner", "book", "de").Page.Lookups, "no store")
	assert.Zero(t, stub.calls)
}

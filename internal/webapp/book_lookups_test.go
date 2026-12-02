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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// bookLookupOf is a Device's Lookup with its resolution.
func bookLookupOf(word, selection, before, after string, resolution domain.LookupResolution) domain.BookLookup {
	lookup := domain.BookLookup{DeviceName: "Palma", Resolution: resolution}
	lookup.Word, lookup.Selection, lookup.ContextBefore, lookup.ContextAfter = word, selection, before, after
	return lookup
}

func lookupBodyFor(t *testing.T, lookups ...domain.BookLookup) string {
	t.Helper()
	stub := &lookupsStub{page: domain.BookLookupsPage{Lookups: lookups}}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.Lookups = stub })
	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	return response.Body.String()
}

func TestBookLookupsShowAResolvedLookupAsItsWordAndSentence(t *testing.T) {
	t.Parallel()
	body := lookupBodyFor(t, bookLookupOf("Eingehen", "einzugehen", "raw before", "raw after", domain.LookupResolution{
		Tried: true, Resolved: true,
		Sentence: domain.LookupSentence{Before: "Es ist schwer, darauf ", Surface: "einzugehen", After: " und zu schweigen."},
		Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "eingehen", UPOS: "VERB"},
	}))

	t.Run("the sentence has the surface emphasised", func(t *testing.T) {
		require.Contains(t, body, `Es ist schwer, darauf <strong>einzugehen</strong> und zu schweigen.`)
	})
	t.Run("the resolved word is listed and links where the word list links", func(t *testing.T) {
		require.Contains(t, body, `data-lookup-resolved-word`)
		require.Contains(t, body, `eingehen</a>`)
		require.Contains(t, body, `/concordance`)
	})
	t.Run("the sentence replaces the raw context", func(t *testing.T) {
		require.NotContains(t, body, "raw before")
	})
	t.Run("the resolved word replaces the raw word", func(t *testing.T) {
		require.NotContains(t, body, "data-lookup-word")
	})
}

func TestBookLookupsShowAResolvedLookupWithNoIdentityAsNoWord(t *testing.T) {
	t.Parallel()
	body := lookupBodyFor(t, bookLookupOf("Berlin", "", "", "", domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "In ", Surface: "Berlin", After: " regnet es."},
	}))

	t.Run("it is listed as no word", func(t *testing.T) {
		require.Contains(t, body, `data-lookup-no-word>no word<`)
	})
	t.Run("its sentence is shown", func(t *testing.T) {
		require.Contains(t, body, `In <strong>Berlin</strong> regnet es.`)
	})
}

func TestBookLookupsShowAClassicalWordAsItsCitationHeadword(t *testing.T) {
	t.Parallel()
	body := lookupBodyFor(t, bookLookupOf("δέω", "", "", "", domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "", Surface: "δέω", After: " τὸν ἵππον."},
		Identity: &domain.LookupIdentity{Language: "grc", CanonicalLemma: "δεω2", UPOS: "VERB", Headword: "δέω"},
	}))

	t.Run("the headword is shown", func(t *testing.T) {
		require.Contains(t, body, `>δέω</a>`)
	})
	t.Run("the stored canonical key is not", func(t *testing.T) {
		require.NotContains(t, body, `>δεω2</a>`)
	})
}

func TestBookLookupsShowAnUnresolvedLookupWithItsReason(t *testing.T) {
	t.Parallel()
	tests := []struct {
		reason domain.LookupUnresolvedReason
		want   string
	}{
		{domain.LookupNoText, "Needs the Book&#39;s text: add it to To Read"},
		{domain.LookupNoAnalysis, "Waiting for the Book&#39;s analysis"},
		{domain.LookupNotFound, "Not found in the Book&#39;s text"},
		{domain.LookupAmbiguous, "Matches more than once in the Book&#39;s text"},
	}
	for _, tt := range tests {
		t.Run(string(tt.reason), func(t *testing.T) {
			body := lookupBodyFor(t, bookLookupOf("Haus", "", "das", "am See", domain.LookupResolution{Tried: true, Reason: tt.reason}))

			require.Contains(t, body, tt.want)
			require.Contains(t, body, `das <strong>Haus</strong> am See`, "the raw strings stay")
		})
	}
}

func TestBookLookupsShowALookupNotTriedYetAsItsRawStrings(t *testing.T) {
	t.Parallel()
	body := lookupBodyFor(t, bookLookupOf("Haus", "", "das", "am See", domain.LookupResolution{}))

	assert.Contains(t, body, `das <strong>Haus</strong> am See`)
	assert.NotContains(t, body, "data-lookup-unresolved")
}

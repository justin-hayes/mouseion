package webapp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lookupsStub answers BookLookups with its page and error and records the
// offset it was asked for and how many times it was called.
type lookupsStub struct {
	page   domain.BookLookupsPage
	err    error
	offset int
	calls  int
}

func (s *lookupsStub) BookLookups(_ context.Context, _, _ string, offset, _ int) (domain.BookLookupsPage, error) {
	s.offset = offset
	s.calls++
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
	stub := &lookupsStub{page: domain.BookLookupsPage{Total: 1}}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.Lookups = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?lookups=9223372036854775807", nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, (maxBookLookupsPage-1)*bookLookupsPageSize, stub.offset)
	body := response.Body.String()
	assert.Contains(t, body, "There are no Lookups on this page")
	assert.Contains(t, body, `href="`+bookDetailURL(fixtures.BookID)+`#book-detail-lookups"`, "a link back to the first page")
}

func TestBookDetailShowsNoLookupsSectionWhenEveryLookupIsHidden(t *testing.T) {
	t.Parallel()
	stub := &lookupsStub{}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.Lookups = stub })

	for _, query := range []string{"", "?lookups=2"} {
		response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+query, nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		assert.NotContains(t, response.Body.String(), `id="book-detail-lookups"`,
			"a Book whose Lookups are all hidden shows no section on %q", query)
	}
}

// bookLookupOf is a Device's Lookup with its resolution.
func bookLookupOf(word, selection, before, after string, resolution domain.LookupResolution) domain.BookLookup {
	lookup := domain.BookLookup{DeviceName: "Palma", Resolution: resolution}
	lookup.Word, lookup.Selection, lookup.ContextBefore, lookup.ContextAfter = word, selection, before, after
	return lookup
}

// bookLookupFrequencyTable is the small table the Lookup badge tests write, so
// their fixtures state their own numbers instead of reading the real wordfreq
// data (spec #3375 Testing Decisions).
var bookLookupFrequencyTable = domain.StudyFrequencyTable{
	"ablaßhändler": 2.6, // below the Zipf 3.0 floor
	"theologie":    5.0,
	"zu":           6.0,
	"der":          7.0,
	"eingehen":     4.0,
}

// bookLookupFrequencies is that table for German; every other language has no
// table.
func bookLookupFrequencies(language string) domain.StudyFrequencyTable {
	if language == "de" {
		return bookLookupFrequencyTable
	}
	return nil
}

func lookupBodyFor(t *testing.T, lookups ...domain.BookLookup) string {
	t.Helper()
	stub := &lookupsStub{page: domain.BookLookupsPage{Lookups: lookups}}
	store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(s *Services) { s.Store.Lookups = stub })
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

	t.Run("the sentence has the surface marked", func(t *testing.T) {
		require.Contains(t, body, `Es ist schwer, darauf <mark>einzugehen</mark> und zu schweigen.`)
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

func TestBookLookupsDoNotMarkAWordAlreadyInStudy(t *testing.T) {
	t.Parallel()
	stub := &lookupsStub{page: domain.BookLookupsPage{Lookups: []domain.BookLookup{bookLookupOf("Ablaßhändler", "", "", "", domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "Er liest über ", Surface: "Ablaßhändler", After: "."},
		Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "ablaßhändler", UPOS: "NOUN"},
	})}}}
	h, cookies, _, store := fixtureSessionWithStore(t, fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies), func(s *Services) { s.Store.Lookups = stub })
	store.SeedMatureStudyWord(fixtures.OwnerID, domain.WordItem("de", "ablaßhändler", "NOUN", ""), domain.StudyMaterialReadyContent{}, time.Now())

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), "data-lookup-too-rare", "a word in study keeps its progress instead")
}

func TestBookLookupsDoNotMarkAWordAboveTheFloor(t *testing.T) {
	t.Parallel()
	body := lookupBodyFor(t, bookLookupOf("Theologie", "Theologie", "", "", domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "und leider auch ", Surface: "Theologie", After: " durchaus studiert"},
		Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "theologie", UPOS: "NOUN"},
	}))

	assert.NotContains(t, body, "data-lookup-too-rare")
	assert.NotContains(t, body, "Too rare to study")
}

// TestBookLookupsDoNotMarkAWordWithoutAFrequencyTable holds that a Book's
// language with no frequency table has no floor, so its Lookups carry no badge
// (ADR 0160 decision 6).
func TestBookLookupsDoNotMarkAWordWithoutAFrequencyTable(t *testing.T) {
	t.Parallel()
	stub := &lookupsStub{page: domain.BookLookupsPage{Lookups: []domain.BookLookup{bookLookupOf("Puella", "", "", "", domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "", Surface: "Puella", After: " rosam amat."},
		Identity: &domain.LookupIdentity{Language: "la", CanonicalLemma: "puella", UPOS: "NOUN"},
	})}}}
	noTables := func(string) domain.StudyFrequencyTable { return nil }
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore().WithStudyFrequencies(noTables), func(s *Services) { s.Store.Lookups = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, "data-lookup-resolved-word", "the resolved word is still listed")
	assert.NotContains(t, body, "data-lookup-too-rare", "a language with no frequency table has no floor")
}

func TestBookLookupsMarkEachWordOfAMultiwordLookupOnItsOwn(t *testing.T) {
	t.Parallel()
	body := lookupBodyFor(t, bookLookupOf("zum", "zum", "Er geht", "Haus.", domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "Er geht ", Surface: "zum", After: " Haus."},
		Words: []domain.LookupWord{
			{Surface: "zu", Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "ablaßhändler", UPOS: "ADP"}},
			{Surface: "dem", Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "der", UPOS: "DET"}},
		},
	}))

	require.Equal(t, 1, strings.Count(body, "data-lookup-too-rare"), "only the rare word is marked")
	zu, badge, dem := strings.Index(body, ">zu<"), strings.Index(body, "data-lookup-too-rare"), strings.Index(body, ">dem<")
	require.GreaterOrEqual(t, zu, 0)
	require.Greater(t, badge, zu, "the badge sits beside zu")
	require.Greater(t, dem, badge, "the badge is not beside dem")
}

func TestBookLookupsDoNotLabelAResolvedOccurrenceWithNoWord(t *testing.T) {
	t.Parallel()
	// The store leaves a resolved occurrence with no word out of the list, so a
	// card like this never reaches the template; it must not invent a label.
	body := lookupBodyFor(t, bookLookupOf("Berlin", "", "", "", domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "In ", Surface: "Berlin", After: " regnet es."},
	}))

	assert.NotContains(t, body, `data-lookup-no-word`)
	assert.NotContains(t, body, "no word")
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

func TestBookLookupsMarkAWordTooRareToStudy(t *testing.T) {
	t.Parallel()
	body := lookupBodyFor(t, bookLookupOf("Ablaßhändler", "", "", "", domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "Er liest über ", Surface: "Ablaßhändler", After: "."},
		Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "ablaßhändler", UPOS: "NOUN"},
	}))

	t.Run("the neutral badge is shown beside the word", func(t *testing.T) {
		require.Contains(t, body, `data-lookup-too-rare`)
		require.Contains(t, body, "Too rare to study")
		require.Contains(t, body, `class="status-badge__shape status-badge__shape--ring" aria-hidden="true"`)
	})
	t.Run("its title names the Book's language", func(t *testing.T) {
		require.Contains(t, body, `title="Used less than about once per million words of German"`)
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
			require.Contains(t, body, `das <mark>Haus</mark> am See`, "the raw strings stay")
			assert.NotContains(t, body, "data-lookup-too-rare")
		})
	}
}

func TestBookLookupsShowALookupNotTriedYetAsItsRawStrings(t *testing.T) {
	t.Parallel()
	body := lookupBodyFor(t, bookLookupOf("Haus", "", "das", "am See", domain.LookupResolution{}))

	assert.Contains(t, body, `das <mark>Haus</mark> am See`)
	assert.NotContains(t, body, "data-lookup-unresolved")
}

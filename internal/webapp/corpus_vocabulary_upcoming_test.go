package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func startedAnalyzedVocabularyBook(id, title string) domain.MyBook {
	book := analyzedVocabularyBook(id, title)
	book.ReadingBucket = domain.ReadingBucketStarted
	return book
}

// vocabularyUpcomingStore serves fixed Book options and page while satisfying
// the rest of the store interface through the fixture store.
type vocabularyUpcomingStore struct {
	*fixtures.Store
	options []domain.MyBook
	page    domain.VocabularyBrowsePage
}

func (s vocabularyUpcomingStore) ListVocabularyBrowseBooks(context.Context, string, string) ([]domain.MyBook, error) {
	return s.options, nil
}

func (s vocabularyUpcomingStore) ListVocabularyBrowsePage(_ context.Context, _, language string, _ domain.VocabularyBrowseQuery) (domain.VocabularyBrowsePage, error) {
	page := s.page
	page.Language = language
	return page, nil
}

func TestVocabularyUpcomingAddress(t *testing.T) {
	t.Parallel()

	t.Run("upcoming=1 round trips and omits defaults", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{
			"book": {"book-1"}, "upcoming": {"1"},
		})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, vocabularyAddress{Books: []string{"book-1"}, Page: 1, Upcoming: true}, address)
		assert.Equal(t, "/de/corpus/vocabulary?book=book-1&upcoming=1", vocabularyURL("de", address))
	})

	t.Run("a valid sort is ignored as the order while upcoming=1 and kept dormant in links", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{
			"book": {"book-1"}, "page": {"2"}, "rev": {"r"}, "sort": {"lemma"}, "upcoming": {"1"},
		})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, vocabularyAddress{Books: []string{"book-1"}, Page: 2, Revision: "r", Sort: "lemma", Upcoming: true}, address)
		assert.Equal(t, "/de/corpus/vocabulary?book=book-1&page=2&rev=r&sort=lemma&upcoming=1", vocabularyURL("de", address),
			"links that keep Coming up carry the dormant sort")
	})

	for _, tc := range []struct {
		name   string
		values url.Values
	}{
		{name: "empty", values: url.Values{"upcoming": {""}}},
		{name: "zero", values: url.Values{"upcoming": {"0"}}},
		{name: "true", values: url.Values{"upcoming": {"true"}}},
		{name: "padded leading", values: url.Values{"upcoming": {" 1"}}},
		{name: "padded trailing", values: url.Values{"upcoming": {"1 "}}},
		{name: "zero padded", values: url.Values{"upcoming": {"01"}}},
		{name: "repeated same", values: url.Values{"upcoming": {"1", "1"}}},
		{name: "repeated conflicting", values: url.Values{"upcoming": {"1", "0"}}},
		{name: "no value", values: url.Values{"upcoming": {}}},
	} {
		t.Run("malformed upcoming: "+tc.name, func(t *testing.T) {
			address, problem, status := parseVocabularyAddress(tc.values)
			require.Equal(t, vocabularyUpcomingMalformed, problem)
			require.Equal(t, http.StatusBadRequest, status)
			assert.False(t, address.Upcoming)
		})
	}

	t.Run("malformed sort still wins over upcoming=1 and its recovery keeps upcoming", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{
			"book": {"book-1"}, "page": {"2"}, "rev": {"r"}, "q": {"ha"}, "sort": {"bogus"}, "upcoming": {"1"},
		})
		require.Equal(t, vocabularySortMalformed, problem)
		require.Equal(t, http.StatusBadRequest, status)
		assert.True(t, address.Upcoming, "the valid upcoming value stays for recovery")
		assert.Equal(t, "/de/corpus/vocabulary?book=book-1&q=ha&upcoming=1",
			vocabularyDefaultSortURL(vocabularyView{Language: "de", Address: address}))
	})

	t.Run("malformed upcoming keeps every other valid parameter on recovery", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{
			"book": {"book-1"}, "page": {"2"}, "rev": {"r"}, "q": {"ha"}, "state": {"mature"},
			"pos": {"NOUN"}, "sort": {"lemma"}, "upcoming": {"0"},
		})
		require.Equal(t, vocabularyUpcomingMalformed, problem)
		require.Equal(t, http.StatusBadRequest, status)
		assert.Equal(t, vocabularyAddress{
			Books: []string{"book-1"}, Page: 2, Revision: "r", Prefix: "ha", State: "mature",
			POS: []string{"NOUN"}, Sort: "lemma",
		}, address)
		assert.Equal(t, "/de/corpus/vocabulary?book=book-1&pos=NOUN&q=ha&sort=lemma&state=mature",
			vocabularyUpcomingRecoveryURL(vocabularyView{Language: "de", Address: address}))
	})

	t.Run("unoffered upcoming keeps a valid sort on recovery", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{
			"book": {"book-1", "book-2"}, "page": {"2"}, "rev": {"r"}, "sort": {"lemma"}, "upcoming": {"1"},
		})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, "lemma", address.Sort)
		assert.True(t, address.Upcoming)
		assert.Equal(t, "/de/corpus/vocabulary?book=book-1&book=book-2&sort=lemma",
			vocabularyUpcomingRecoveryURL(vocabularyView{Language: "de", Address: address}))
	})

	t.Run("syntax checks keep page, state, pos, sort, upcoming order", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			values url.Values
			want   vocabularyProblem
		}{
			{name: "page before upcoming", values: url.Values{"page": {"abc"}, "upcoming": {"0"}}, want: vocabularyPageMalformed},
			{name: "state before upcoming", values: url.Values{"state": {"known"}, "upcoming": {"0"}}, want: vocabularyStateMalformed},
			{name: "pos before upcoming", values: url.Values{"pos": {"bad"}, "upcoming": {"0"}}, want: vocabularyPOSMalformed},
			{name: "sort before upcoming", values: url.Values{"sort": {"bad"}, "upcoming": {"0"}}, want: vocabularySortMalformed},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, problem, status := parseVocabularyAddress(tc.values)
				assert.Equal(t, tc.want, problem)
				assert.Equal(t, http.StatusBadRequest, status)
			})
		}
	})
}

func TestVocabularyUpcomingQueryAndAvailability(t *testing.T) {
	t.Parallel()

	t.Run("an offered upcoming address reads through the Coming up path", func(t *testing.T) {
		address := vocabularyAddress{
			Books: []string{"book-1"}, Page: 2, Revision: "r", Prefix: "ha", State: "mature",
			POS: []string{"NOUN"}, Sort: "lemma", Upcoming: true,
		}
		query := vocabularyQuery("de", address)
		assert.Equal(t, "book-1", query.CurrentBookID)
		assert.Equal(t, "book-1", query.ReadingBookID)
		assert.True(t, query.Upcoming)
		assert.Equal(t, vocabularySortOccurrences, query.Sort, "Coming up replaces a valid sort while it is on")
		assert.Equal(t, []string{"book-1"}, query.BookIDs)
		assert.Equal(t, "ha", query.Prefix)
		assert.Equal(t, domain.VocabularyStudyState("mature"), query.StudyState)
		assert.Equal(t, []string{"NOUN"}, query.UPOS)
		assert.Equal(t, 2, query.Page)
		assert.Equal(t, "r", query.Revision)
	})

	t.Run("upcoming off keeps the ordinary selected-Books read", func(t *testing.T) {
		query := vocabularyQuery("de", vocabularyAddress{Books: []string{"book-1"}, Sort: "lemma"})
		assert.Empty(t, query.CurrentBookID)
		assert.Empty(t, query.ReadingBookID)
		assert.False(t, query.Upcoming)
		assert.Equal(t, vocabularySortLemma, query.Sort)
		assert.Equal(t, []string{"book-1"}, query.BookIDs)
	})

	options := []domain.MyBook{
		startedAnalyzedVocabularyBook("started", "Started Book"),
		startedAnalyzedVocabularyBook("started-2", "Second Started Book"),
		{Book: domain.Book{ID: "to-read", Title: "To Read Book", LanguageTag: "de"}},
	}
	for _, tc := range []struct {
		name    string
		address vocabularyAddress
		want    bool
	}{
		{name: "one started analyzed Book is offered", address: vocabularyAddress{Books: []string{"started"}}, want: true},
		{name: "no Book is not offered", address: vocabularyAddress{}},
		{name: "two Books are not offered", address: vocabularyAddress{Books: []string{"started", "started-2"}}},
		{name: "a To Read Book is not offered", address: vocabularyAddress{Books: []string{"to-read"}}},
		{name: "an unknown Book is not offered", address: vocabularyAddress{Books: []string{"other"}}},
	} {
		t.Run("offer: "+tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, vocabularyComingUpOffered(tc.address, options))
		})
	}
}

func TestVocabularyComingUpView(t *testing.T) {
	t.Parallel()
	readyBook := []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Started Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}}

	t.Run("offered link is a chip that turns on and off without page or revision", func(t *testing.T) {
		view := vocabularyView{
			Language:          "de",
			Address:           vocabularyAddress{Books: []string{"book-1"}, Page: 2, Revision: "old", Sort: "lemma"},
			BookOptions:       []domain.MyBook{startedAnalyzedVocabularyBook("book-1", "Started Book")},
			UpcomingAvailable: true,
			Page: domain.VocabularyBrowsePage{
				Language: "de", Books: readyBook, AnalyzedBooks: 1, Total: 26, Page: 2, CorpusRevision: "rev-1",
				Rows: []domain.VocabularyBrowseRow{{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 2, BookCount: 1}},
			},
			Rows: []vocabularyRow{{
				domain.VocabularyBrowseRow{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 2, BookCount: 1}, studyStateNotIntroduced,
			}},
		}
		html := renderVocabularyView(t, view)
		assert.Contains(t, html, `class="corpus-form"`)
		assert.Contains(t, html, `role="group" aria-label="Filter words"`)
		assert.NotContains(t, html, `>Filter</p>`, "the Filter label is visibly gone")
		assert.Contains(t, html, `>Sort</p>`, "the Sort label stays visible")
		link := vocabularyAnchorForLabel(t, html, "Coming up")
		assert.Contains(t, link, `href="/de/corpus/vocabulary?book=book-1&amp;sort=lemma&amp;upcoming=1"`, "turning it on drops page and rev and carries the dormant sort")
		assert.NotContains(t, link, `aria-current`)
		assert.NotContains(t, html, `data-upcoming`, "filter off shows no coming up mark")
		assert.Contains(t, html, `role="group" aria-label="Sort words"`)

		view.Address = vocabularyAddress{Books: []string{"book-1"}, Page: 2, Revision: "old", Sort: "lemma", Upcoming: true}
		view.Rows[0].UpcomingCount = 2
		html = renderVocabularyView(t, view)
		link = vocabularyAnchorForLabel(t, html, "Coming up")
		assert.Contains(t, link, `href="/de/corpus/vocabulary?book=book-1&amp;sort=lemma"`, "turning it off drops page and rev and restores the chosen sort")
		assert.Contains(t, link, `aria-current="true"`)
		assert.NotContains(t, html, `aria-label="Sort words"`, "sort links are hidden while Coming up is on")
		previous := vocabularyAnchorForLabel(t, html, "Previous")
		assert.Contains(t, previous, `upcoming=1`, "paging keeps Coming up")
		assert.Contains(t, previous, `sort=lemma`, "paging keeps the dormant sort")
		assert.Contains(t, html, `name="sort" value="lemma"`, "the filter form carries the dormant sort")
		backMatch := regexp.MustCompile(`name="back" value="([^"]+)"`).FindStringSubmatch(html)
		require.Len(t, backMatch, 2)
		assert.NotContains(t, backMatch[1], `sort=`, "row actions that keep Coming up omit sort")
		assert.Contains(t, html, `<small data-upcoming>coming up 2×</small>`)
		assert.Equal(t, "26 words · Page 2 of 2 · coming up", vocabularyHeadingText(html))
	})

	t.Run("the link is absent when the offer is unavailable", func(t *testing.T) {
		view := vocabularyView{
			Language: "de",
			Address:  vocabularyAddress{Books: []string{"book-1", "book-2"}},
			Page: domain.VocabularyBrowsePage{
				Language: "de", Books: readyBook, AnalyzedBooks: 1, Total: 1, Page: 1, CorpusRevision: "rev-1",
			},
		}
		html := renderVocabularyView(t, view)
		assert.NotContains(t, html, `>Coming up</a>`)
	})

	t.Run("no upcoming matches uses the Book list Coming up message and Clear filters", func(t *testing.T) {
		view := vocabularyView{
			Language:          "de",
			Address:           vocabularyAddress{Books: []string{"book-1"}, Prefix: "zz", State: "mature", POS: []string{"NOUN"}, Page: 2, Revision: "rev", Upcoming: true},
			BookOptions:       []domain.MyBook{startedAnalyzedVocabularyBook("book-1", "Started Book")},
			UpcomingAvailable: true,
			Page: domain.VocabularyBrowsePage{
				Language: "de", Books: readyBook, AnalyzedBooks: 1, Total: 0, Page: 2, CorpusRevision: "rev-1",
			},
		}
		html := renderVocabularyView(t, view)
		assert.Contains(t, html, "No words coming up in this Book match these filters.")
		assert.Contains(t, html, `href="/de/corpus/vocabulary?book=book-1"`)
		assert.Contains(t, html, `>Clear filters</a>`)
		assert.Equal(t, "0 words · coming up · noun · Mature · starting with “zz”", vocabularyHeadingText(html))

		view.Address.Sort = "lemma"
		html = renderVocabularyView(t, view)
		assert.Contains(t, html, `href="/de/corpus/vocabulary?book=book-1&amp;sort=lemma"`, "Clear filters keeps the chosen dormant sort")
		assert.Contains(t, html, `>Clear filters</a>`)
	})

	t.Run("malformed upcoming renders 400 with Show all words", func(t *testing.T) {
		store := vocabularyUpcomingStore{
			Store: fixtures.NewStore(),
			options: []domain.MyBook{
				startedAnalyzedVocabularyBook("started", "Started Book"),
				startedAnalyzedVocabularyBook("started-2", "Second Started Book"),
				{Book: domain.Book{ID: "to-read", Title: "To Read Book", LanguageTag: "de"}},
			},
		}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?book=started&page=2&rev=old&upcoming=0")
		require.Equal(t, http.StatusBadRequest, status)
		require.Contains(t, html, "The Coming up view is not available")
		require.Contains(t, html, "The Coming up filter takes only the value 1. &#34;0&#34; cannot be applied here. No results were substituted.")
		require.Contains(t, html, `href="/de/corpus/vocabulary?book=started">Show all words</a>`)
		require.NotContains(t, html, "data-book-word")
		require.NotContains(t, html, `id="vocabulary-results-heading"`)
	})

	t.Run("unoffered upcoming redirects 303 turning it off on the same address", func(t *testing.T) {
		base := fixtures.NewStore()
		store := vocabularyUpcomingStore{
			Store: base,
			options: []domain.MyBook{
				startedAnalyzedVocabularyBook("started", "Started Book"),
				startedAnalyzedVocabularyBook("started-2", "Second Started Book"),
				{Book: domain.Book{ID: "to-read", Title: "To Read Book", LanguageTag: "de"}},
			},
		}
		h, cookies, _, _ := fixtureSessionWithStore(t, base, func(services *Services) {
			services.Store.VocabularyBooks = store
		})
		for _, tc := range []struct {
			name         string
			target       string
			wantLocation string
		}{
			{
				name:         "no Book",
				target:       "/de/corpus/vocabulary?upcoming=1&page=2&rev=old",
				wantLocation: "/de/corpus/vocabulary",
			},
			{
				name:         "two Books",
				target:       "/de/corpus/vocabulary?book=started&book=started-2&q=ha&upcoming=1&page=2&rev=old",
				wantLocation: "/de/corpus/vocabulary?book=started&book=started-2&q=ha",
			},
			{
				name:         "To Read Book",
				target:       "/de/corpus/vocabulary?book=to-read&upcoming=1",
				wantLocation: "/de/corpus/vocabulary?book=to-read",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				response := getAs(t, h, tc.target, cookies)
				require.Equal(t, http.StatusSeeOther, response.Code)
				require.Equal(t, tc.wantLocation, response.Header().Get("Location"))
			})
		}
	})
}

func TestVocabularyComingUpLoadSetsAvailabilityAndRequestedValue(t *testing.T) {
	t.Parallel()
	store := vocabularyUpcomingStore{
		Store: fixtures.NewStore(),
		options: []domain.MyBook{
			startedAnalyzedVocabularyBook("started", "Started Book"),
		},
		page: domain.VocabularyBrowsePage{
			Books:         []domain.VocabularyBrowseBook{{ID: "started", Title: "Started Book", HasCurrentAnalysis: true}},
			AnalyzedBooks: 1, Total: 0, CorpusRevision: "rev-1",
		},
	}
	h := &Handler{services: browseTestServices(store)}
	request := newTestGetRequest("/de/corpus/vocabulary?book=started&upcoming=1")
	view, status := h.loadVocabularyView(request.Context(), request, "owner-1", "de")
	require.Equal(t, http.StatusOK, status)
	assert.True(t, view.UpcomingAvailable)
	assert.True(t, view.Address.Upcoming)
	assert.Equal(t, "started", view.Query.CurrentBookID)
	assert.Equal(t, vocabularySortOccurrences, view.Query.Sort)
	assert.True(t, view.Query.Upcoming)

	absent := newTestGetRequest("/de/corpus/vocabulary?upcoming=0")
	view, status = h.loadVocabularyView(absent.Context(), absent, "owner-1", "de")
	require.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, "0", view.RequestedUpcoming)
	assert.Equal(t, vocabularyUpcomingMalformed, view.Problem)

	unoffered := newTestGetRequest("/de/corpus/vocabulary?upcoming=1&page=2&rev=old")
	unofferedView, status := h.loadVocabularyView(unoffered.Context(), unoffered, "owner-1", "de")
	require.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/de/corpus/vocabulary", unofferedView.Redirect)
}

func TestVocabularyComingUpRenderingHelpers(t *testing.T) {
	t.Parallel()
	view := vocabularyView{
		Language: "de",
		Address:  vocabularyAddress{Books: []string{"book-1"}, Page: 2, Revision: "old", Sort: "lemma"},
	}
	assert.Equal(t, "/de/corpus/vocabulary?book=book-1&sort=lemma&upcoming=1", vocabularyUpcomingURL(view),
		"turning Coming up on carries the chosen sort")
	view.Address.Upcoming = true
	view.Address.Sort = ""
	assert.Equal(t, "/de/corpus/vocabulary?book=book-1", vocabularyUpcomingURL(view))
	assert.Equal(t, "true", vocabularyUpcomingChipAttributes("/x", true)["aria-current"])
	assert.NotContains(t, vocabularyUpcomingChipAttributes("/x", false), "aria-current")
	assert.Equal(t, "#vocabulary-workflow", vocabularyUpcomingChipAttributes("/x", false)["hx-target"])
}

// newTestGetRequest builds a GET request for the Vocabulary view.
func newTestGetRequest(target string) *http.Request {
	return httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
}

package fixtures

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysisinsights"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFixtureGetBookDetailResolvesBookAndSourceIDs(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	store.books = append(store.books, domain.SourceMaterialSummary{
		Source:  domain.SourceMaterial{ID: "fixture-detail-source", OwnerID: OwnerID, Language: "de", Title: "Distinct fixture identities"},
		BookID:  "fixture-detail-book",
		Signals: notAnalyzedSignals,
	})

	for _, id := range []string{BookID, SourceID, "fixture-metadata-only", "fixture-detail-book", "fixture-detail-source"} {
		detail, err := store.GetBookDetail(ctx, OwnerID, id)
		require.NoError(t, err, "GetBookDetail(%q): %v", id, err)
		if id == SourceID || id == "fixture-detail-source" {
			wantBookID := BookID
			if id == "fixture-detail-source" {
				wantBookID = "fixture-detail-book"
			}
			assert.Equal(t, wantBookID, detail.Book.ID, "source resolution=%+v", detail)
			require.NotNil(t, detail.Acquired, "source resolution=%+v", detail)
		} else {
			assert.Equal(t, id, detail.Book.ID, "GetBookDetail(%q) book=%q", id, detail.Book.ID)
		}
	}

	detail, err := store.GetBookDetail(ctx, OwnerID, BookID)
	require.NoError(t, err, "acquired detail=%+v err=%v", detail, err)
	require.NotNil(t, detail.Acquired, "acquired detail=%+v err=%v", detail, err)
	assert.Equal(t, domain.BookAnalyzed, detail.EvidenceState(), "acquired detail=%+v err=%v", detail, err)
	missingDetails := []struct {
		name   string
		owner  string
		bookID string
	}{
		{"cross-owner detail is not found", "other-owner", BookID},
		{"unknown detail is not found", OwnerID, "unknown"},
	}
	for _, tc := range missingDetails {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.GetBookDetail(ctx, tc.owner, tc.bookID)
			require.ErrorIs(t, err, domain.ErrNotFound)
		})
	}
}

func TestFixtureConcordanceLemmaMatchSkipsOtherLemmasAndExcludedRows(t *testing.T) {
	store := NewStore()
	result, err := store.ListVocabularyConcordance(context.Background(), OwnerID, "de", domain.ConcordanceLookup{Term: "Haus", Page: 1})
	require.NoError(t, err)
	assert.Equal(t, domain.ConcordanceMatchLemma, result.Match)
	// Of the 27 fixture rows, one resolves to another lemma and one is excluded,
	// leaving 25 occurrences that fit on the first page.
	assert.Len(t, result.Occurrences, 25)
}

func TestStoreStudyLanguagesDeriveFromFixtureBooks(t *testing.T) {
	store := NewStore()
	store.supported = []domain.SupportedLanguage{{Language: " DE ", DisplayName: "German"}}
	store.books = []domain.SourceMaterialSummary{
		{Source: domain.SourceMaterial{OwnerID: OwnerID, Language: " DE "}},
		{Source: domain.SourceMaterial{OwnerID: OwnerID, Language: "it_IT"}},
		{Source: domain.SourceMaterial{OwnerID: "another-owner", Language: "fr"}},
	}
	store.myBooks = []domain.MyBook{
		{Book: domain.Book{OwnerID: OwnerID, LanguageTag: "pt-BR"}},
		{Book: domain.Book{OwnerID: "another-owner", LanguageTag: "nl"}},
	}

	languages, err := store.ListStudyLanguages(context.Background(), OwnerID)
	require.NoError(t, err)
	want := []domain.StudyLanguage{
		{Language: "de", DisplayName: "German"},
		{Language: "it", DisplayName: "it"},
		{Language: "pt", DisplayName: "pt"},
	}
	require.Len(t, languages, len(want), "study languages=%+v, want %+v", languages, want)
	for i := range want {
		assert.Equal(t, want[i], languages[i], "study language[%d]=%+v, want %+v", i, languages[i], want[i])
	}
}

func TestStoreActiveStudyLanguageIsStoredAndNullable(t *testing.T) {
	store := NewStore()
	ctx := context.Background()
	got, err := store.GetStoredActiveStudyLanguage(ctx, OwnerID)
	require.NoError(t, err, "initial active language=%q err=%v", got, err)
	assert.Equal(t, "de", got, "initial active language=%q err=%v", got, err)
	err = store.SetActiveStudyLanguage(ctx, OwnerID, "IT_it")
	require.NoError(t, err)
	got, err = store.GetStoredActiveStudyLanguage(ctx, OwnerID)
	require.NoError(t, err, "stored active language=%q err=%v", got, err)
	assert.Equal(t, "it", got, "stored active language=%q err=%v", got, err)
	err = store.SetActiveStudyLanguage(ctx, OwnerID, "")
	require.NoError(t, err)
	got, err = store.GetStoredActiveStudyLanguage(ctx, OwnerID)
	require.NoError(t, err, "cleared active language=%q err=%v", got, err)
	assert.Empty(t, got, "cleared active language=%q err=%v", got, err)
}

func TestStoreStudyProgressOnlyLanguageRemainsSelectable(t *testing.T) {
	store := NewStore()
	progress, err := store.ListStudyProgressLanguages(context.Background(), OwnerID)
	require.NoError(t, err)
	require.Len(t, progress, 1, "study progress languages=%+v", progress)
	assert.Equal(t, "fr", progress[0].Language)
	languages, err := store.ListStudyLanguages(context.Background(), OwnerID)
	require.NoError(t, err)
	for _, language := range languages {
		assert.NotEqual(t, "fr", language.Language, "French has no Book")
	}
}

func TestStoreMyBooksBrowseUsesCanonicalLanguageIdentity(t *testing.T) {
	store := NewStore()
	store.books = nil
	store.myBooks = []domain.MyBook{
		{Book: domain.Book{ID: "regional", OwnerID: OwnerID, Title: "Regional", LanguageTag: "de-DE"}},
	}
	result, err := store.ListMyBooksBrowse(context.Background(), OwnerID, "", "DE_de", "", false, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, 1, result.Total, "canonical browse result=%+v", result)
	require.Len(t, result.Items, 1, "canonical browse result=%+v", result)
	assert.Equal(t, "de", normalizeFixtureLanguage(result.Items[0].Book.LanguageTag), "canonical browse result=%+v", result)
}

func TestStoreMyBooksBrowseUsesCurrentReadingWorkflowBucket(t *testing.T) {
	store := NewStore()
	toRead, err := store.ListMyBooksBrowse(context.Background(), OwnerID, "", "de", string(domain.MyBookBucketToRead), false, 0, 25)
	require.NoError(t, err)
	assert.NotContains(t, fixtureBookIDs(toRead.Items), BookID, "a Started Book is not To Read")
	// The To Read filter selects exactly the To Read bucket.
	all, err := store.ListMyBooksBrowse(context.Background(), OwnerID, "", "de", "", false, 0, 25)
	require.NoError(t, err)
	var current domain.MyBook
	for _, book := range all.Items {
		if book.Book.ID == BookID {
			current = book
		}
	}
	assert.True(t, current.IsCurrentReading)
	assert.Equal(t, domain.MyBookBucketStarted, current.WorkflowBucket())
}

// TestStoreMyBooksBrowseSearchesTitlesAndPages holds the search and pagination
// steps: a trimmed case-insensitive title substring, clamped caller-supplied
// paging, and the same overflow guard the PostgreSQL store keeps.
func TestStoreMyBooksBrowseSearchesTitlesAndPages(t *testing.T) {
	store := NewStore()
	store.books = nil
	store.myBooks = []domain.MyBook{
		{Book: domain.Book{ID: "browse-alpha", OwnerID: OwnerID, Title: "Alpha", LanguageTag: "de"}},
		{Book: domain.Book{ID: "browse-alpha-two", OwnerID: OwnerID, Title: "ALPHA two", LanguageTag: "de"}},
		{Book: domain.Book{ID: "browse-beta", OwnerID: OwnerID, Title: "Beta", LanguageTag: "de"}},
		{Book: domain.Book{ID: "browse-alphabet", OwnerID: OwnerID, Title: "alphabet", LanguageTag: "de"}},
	}
	search, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "  ALPHA ", "de", "", false, 0, 25)
	require.NoError(t, err)
	t.Run("search is a trimmed case-insensitive title substring", func(t *testing.T) {
		assert.Equal(t, 3, search.Total)
		assert.Equal(t, []string{"browse-alpha", "browse-alpha-two", "browse-alphabet"}, fixtureBookIDs(search.Items))
	})

	first, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", "de", "", false, 0, 2)
	require.NoError(t, err)
	t.Run("the first page takes the leading matches", func(t *testing.T) {
		assert.Equal(t, 4, first.Total)
		assert.Equal(t, []string{"browse-alpha", "browse-alpha-two"}, fixtureBookIDs(first.Items))
	})

	second, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", "de", "", false, 2, 2)
	require.NoError(t, err)
	t.Run("the offset selects the next page", func(t *testing.T) {
		assert.Equal(t, 4, second.Total)
		assert.Equal(t, []string{"browse-alphabet", "browse-beta"}, fixtureBookIDs(second.Items))
	})

	beyond, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", "de", "", false, 10, 2)
	require.NoError(t, err)
	t.Run("an offset beyond the collection is empty", func(t *testing.T) {
		assert.Equal(t, 4, beyond.Total)
		assert.Empty(t, beyond.Items)
	})

	clamped, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", "de", "", false, -3, -1)
	require.NoError(t, err)
	t.Run("negative offset and limit clamp to an empty page", func(t *testing.T) {
		assert.Equal(t, 4, clamped.Total)
		assert.Empty(t, clamped.Items)
	})

	overflow, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", "de", "", false, 1, math.MaxInt)
	require.NoError(t, err)
	t.Run("an overflowing page end falls back to the collection end", func(t *testing.T) {
		assert.Equal(t, []string{"browse-alpha-two", "browse-alphabet", "browse-beta"}, fixtureBookIDs(overflow.Items))
	})
}

// TestStoreMyBooksBrowseCountsSkipUnchosenMembers pins that a legacy member
// with no chosen workflow role is absent from the list and from every count.
func TestStoreMyBooksBrowseCountsSkipUnchosenMembers(t *testing.T) {
	store := NewStore()
	store.books = nil
	store.myBooks = []domain.MyBook{
		{Book: domain.Book{ID: "unchosen-de", OwnerID: OwnerID, Title: "Unchosen", LanguageTag: "de"}},
		{Book: domain.Book{ID: "unchosen-it", OwnerID: OwnerID, Title: "Unchosen Italian", LanguageTag: "it"}},
	}
	store.unchosen[fixtureBookKey(OwnerID, "unchosen-de")] = true
	store.unchosen[fixtureBookKey(OwnerID, "unchosen-it")] = true

	for _, language := range []string{"", "de"} {
		result, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", language, "", false, 0, 25)
		require.NoError(t, err)
		assert.Zero(t, result.AllCount, "language %q", language)
		assert.Zero(t, result.ScopeTotal, "language %q", language)
		assert.Zero(t, result.Total, "language %q", language)
	}
}

// TestStoreMyBooksBrowseCountsWorkflow holds the To Read and Read tab counts,
// the To Read tab filter, and the active-language scope.
func TestStoreMyBooksBrowseCountsWorkflow(t *testing.T) {
	store := NewStore()
	store.books = nil
	store.myBooks = []domain.MyBook{
		{Book: domain.Book{ID: "browse-de-toread", OwnerID: OwnerID, Title: "To Read", LanguageTag: "de"}},
		{Book: domain.Book{ID: "browse-de-read", OwnerID: OwnerID, Title: "Read", LanguageTag: "de"}},
		{Book: domain.Book{ID: "browse-unknown", OwnerID: OwnerID, Title: "Unknown", LanguageTag: "fr"}},
		{Book: domain.Book{ID: "browse-it-toread", OwnerID: OwnerID, Title: "Italian", LanguageTag: "it"}},
	}
	store.importedHistory[fixtureBookKey(OwnerID, "browse-de-read")] = domain.ReadingCompletion{
		OwnerID: OwnerID, BookID: "browse-de-read", CompletedAt: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
		Source: domain.ReadingCompletionPreviouslyRead,
	}

	all, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", "", "", false, 0, 25)
	require.NoError(t, err)
	t.Run("the visible collection drives every count", func(t *testing.T) {
		assert.Equal(t, 4, all.AllCount)
		assert.Equal(t, 4, all.ScopeTotal)
		assert.Equal(t, 4, all.Total)
	})

	history, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", "", "", true, 0, 25)
	require.NoError(t, err)
	t.Run("Read selects the Read bucket only", func(t *testing.T) {
		assert.Equal(t, 1, history.Total)
		assert.Equal(t, []string{"browse-de-read"}, fixtureBookIDs(history.Items))
	})

	toRead, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", "", string(domain.MyBookBucketToRead), false, 0, 25)
	require.NoError(t, err)
	t.Run("the To Read tab selects that bucket", func(t *testing.T) {
		assert.Equal(t, 3, toRead.Total)
		assert.Equal(t, []string{"browse-it-toread", "browse-de-toread", "browse-unknown"}, fixtureBookIDs(toRead.Items))
	})

	deOnly, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", "de", "", false, 0, 25)
	require.NoError(t, err)
	t.Run("the active language excludes another language's Book", func(t *testing.T) {
		assert.Equal(t, 2, deOnly.Total)
		assert.Equal(t, 2, deOnly.ScopeTotal)
		assert.Equal(t, []string{"browse-de-read", "browse-de-toread"}, fixtureBookIDs(deOnly.Items))
	})

	unknownScope, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", "unknown", "", false, 0, 25)
	require.NoError(t, err)
	t.Run("the retired unknown scope is no longer a language", func(t *testing.T) {
		assert.Zero(t, unknownScope.Total)
		assert.Zero(t, unknownScope.ScopeTotal)
		assert.Empty(t, unknownScope.Items)
	})
}

// TestStoreMyBooksBrowseOrdersDeterministically holds the ordering step:
// lowercased title, then exact title, then Book ID.
func TestStoreMyBooksBrowseOrdersDeterministically(t *testing.T) {
	store := NewStore()
	store.books = nil
	store.myBooks = []domain.MyBook{
		{Book: domain.Book{ID: "browse-lower", OwnerID: OwnerID, Title: "beta", LanguageTag: "de"}},
		{Book: domain.Book{ID: "browse-upper", OwnerID: OwnerID, Title: "Beta", LanguageTag: "de"}},
		{Book: domain.Book{ID: "browse-tie-b", OwnerID: OwnerID, Title: "Tie", LanguageTag: "de"}},
		{Book: domain.Book{ID: "browse-tie-a", OwnerID: OwnerID, Title: "Tie", LanguageTag: "de"}},
	}
	result, err := store.ListMyBooksBrowse(t.Context(), OwnerID, "", "de", "", false, 0, 25)
	require.NoError(t, err)
	assert.Equal(t, []string{"browse-upper", "browse-lower", "browse-tie-a", "browse-tie-b"}, fixtureBookIDs(result.Items), "case-insensitive title, then exact title, then ID")
}

// TestStoreMyBooksProjectsReadingHistoryEvidence holds the completion evidence
// the My Books projection derives: an imported previously-read completion and
// every finish in reading history each count once, the most recent completion
// supplies LatestCompletionAt and LatestCompletionSource, and another owner's
// history never leaks in.
func TestStoreMyBooksProjectsReadingHistoryEvidence(t *testing.T) {
	store := NewStore()
	store.books = nil
	store.myBooks = []domain.MyBook{
		{Book: domain.Book{ID: "history-imported", OwnerID: OwnerID, Title: "Imported", LanguageTag: "de"}},
		{Book: domain.Book{ID: "history-finished", OwnerID: OwnerID, Title: "Finished", LanguageTag: "de"}},
		{Book: domain.Book{ID: "history-quiet", OwnerID: OwnerID, Title: "Quiet", LanguageTag: "de"}},
	}
	importedAt := time.Date(2026, time.March, 1, 9, 0, 0, 0, time.UTC)
	store.importedHistory[fixtureBookKey(OwnerID, "history-imported")] = domain.ReadingCompletion{
		OwnerID: OwnerID, BookID: "history-imported", CompletedAt: importedAt, Source: domain.ReadingCompletionPreviouslyRead,
	}
	earlier := time.Date(2026, time.April, 1, 9, 0, 0, 0, time.UTC)
	later := time.Date(2026, time.May, 1, 9, 0, 0, 0, time.UTC)
	store.readingHistory["finish-earlier"] = domain.ReadingCompletion{
		OwnerID: OwnerID, BookID: "history-finished", CompletedAt: earlier, Source: domain.ReadingCompletionSource("primary_goal"),
	}
	// Two completions share the latest timestamp so the projection always sees
	// a completion that does not advance LatestCompletionAt.
	store.readingHistory["finish-later-a"] = domain.ReadingCompletion{
		OwnerID: OwnerID, BookID: "history-finished", CompletedAt: later, Source: domain.ReadingCompletionSource("primary_goal"),
	}
	store.readingHistory["finish-later-b"] = domain.ReadingCompletion{
		OwnerID: OwnerID, BookID: "history-finished", CompletedAt: later, Source: domain.ReadingCompletionSource("primary_goal"),
	}
	store.readingHistory["finish-other-owner"] = domain.ReadingCompletion{
		OwnerID: "another-owner", BookID: "history-finished", CompletedAt: later.Add(time.Hour), Source: domain.ReadingCompletionSource("primary_goal"),
	}

	books, err := store.ListMyBooksWithEvidence(t.Context(), OwnerID)
	require.NoError(t, err)
	byID := make(map[string]domain.MyBook, len(books))
	for _, book := range books {
		byID[book.Book.ID] = book
	}

	t.Run("an imported previously-read completion counts and dates the Book", func(t *testing.T) {
		imported := byID["history-imported"]
		assert.Equal(t, 1, imported.CompletionCount)
		require.NotNil(t, imported.LatestCompletionAt)
		assert.Equal(t, importedAt, *imported.LatestCompletionAt)
		assert.Equal(t, domain.ReadingCompletionPreviouslyRead, imported.LatestCompletionSource)
	})

	t.Run("reading-history finishes count and the latest supplies the date", func(t *testing.T) {
		finished := byID["history-finished"]
		assert.Equal(t, 3, finished.CompletionCount, "every owned completion counts and another owner's is ignored")
		require.NotNil(t, finished.LatestCompletionAt)
		assert.Equal(t, later, *finished.LatestCompletionAt, "the later completion wins")
		assert.Equal(t, domain.ReadingCompletionSource("primary_goal"), finished.LatestCompletionSource)
	})

	t.Run("a Book with no history reports no completion", func(t *testing.T) {
		quiet := byID["history-quiet"]
		assert.Zero(t, quiet.CompletionCount)
		assert.Nil(t, quiet.LatestCompletionAt)
	})
}

func fixtureBookIDs(books []domain.MyBook) []string {
	ids := make([]string, 0, len(books))
	for _, book := range books {
		ids = append(ids, book.Book.ID)
	}
	return ids
}

func TestStoreHasOneCurrentReadingAcrossLanguages(t *testing.T) {
	ctx := context.Background()
	store := NewStore()

	// The German Book wins the fixture's tie, so it is the one Current reading.
	current, err := store.GetCurrentReadingAcrossLanguages(ctx, OwnerID)
	require.NoError(t, err)
	assert.Equal(t, BookID, current.BookID)
}

func TestFixtureToReadBooksExposeDeterministicCoverStates(t *testing.T) {
	store := NewStore()
	books, err := store.ListMyBooksWithEvidence(context.Background(), OwnerID)
	require.NoError(t, err)

	want := map[string]domain.BookCoverState{
		BookID:             domain.BookCoverAvailable,
		"fixture-failed":   domain.BookCoverPending,
		routeMatchBookID:   domain.BookCoverAvailable,
		routeDiffersBookID: domain.BookCoverNone,
		routeTieABookID:    domain.BookCoverUnavailable,
		routeTieBBookID:    domain.BookCoverPending,
		ItalianGoalBookID:  domain.BookCoverAvailable,
		"fixture-empty":    domain.BookCoverNone,
	}
	for _, book := range books {
		if expected, ok := want[book.Book.ID]; ok {
			assert.Equal(t, expected, book.Cover.State, book.Book.ID)
		}
	}
}

func TestFixtureReadModelKeepsCanonicalTitleSeparateFromAcquisitionTitle(t *testing.T) {
	store := NewStore()
	store.books[0].Source.Title = "Acquisition-internal title"
	store.books[0].BookTitle = "Refreshed catalogue title"

	books, err := store.ListMyBooksWithEvidence(context.Background(), OwnerID)
	require.NoError(t, err)
	for _, book := range books {
		if book.Book.ID != BookID {
			continue
		}
		assert.Equal(t, "Refreshed catalogue title", book.Book.Title, "fixture read model=%+v", book)
		require.NotNil(t, book.Acquired, "fixture read model=%+v", book)
		assert.Equal(t, "Refreshed catalogue title", book.Acquired.BookTitle, "fixture read model=%+v", book)
		assert.Equal(t, "Acquisition-internal title", book.Acquired.Source.Title, "fixture read model=%+v", book)
		return
	}
	require.Failf(t, "fixture book not found", "fixture book %q not found", BookID)
}

func TestMigrationFixturesPinTheMetadataOnlyBook(t *testing.T) {
	store := NewStore()
	ctx := context.Background()

	books, err := store.ListMyBooksWithEvidence(ctx, OwnerID)
	require.NoError(t, err)
	for _, book := range books {
		if book.Book.ID != "fixture-metadata-only" {
			continue
		}
		assert.Nil(t, book.Acquired, "metadata-only fixture acquired evidence=%+v", book)
		assert.Equal(t, domain.BookNotAcquired, book.EvidenceState(), "metadata-only fixture acquired evidence=%+v", book)
	}
}

func TestVocabularyBrowseComingUpFilterOrdersCountsAndShowsCounts(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	query := domain.VocabularyBrowseQuery{Language: "de", CurrentBookID: BookID, ReadingBookID: BookID, Page: 1}
	browse := func(t *testing.T, query domain.VocabularyBrowseQuery) domain.VocabularyBrowsePage {
		t.Helper()
		page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", query)
		require.NoError(t, err)
		return page
	}

	t.Run("filter off keeps the fixture order and sets no count", func(t *testing.T) {
		page := browse(t, query)
		require.Equal(t, int64(3), page.Total)
		require.Len(t, page.Rows, 3)
		require.Equal(t, "gehen", page.Rows[0].CanonicalLemma, "filter off keeps the fixture order")
		require.Zero(t, page.Rows[0].UpcomingCount, "filter off sets no upcoming count")
	})

	upcoming := query
	upcoming.Upcoming = true
	t.Run("filter on keeps only upcoming words in count order", func(t *testing.T) {
		page := browse(t, upcoming)
		require.Equal(t, int64(2), page.Total, "gehen is not in the upcoming text")
		require.Equal(t, int64(3), page.InventoryTotal)
		require.Equal(t, int64(3), page.ScopedInventoryTotal)
		require.Len(t, page.Rows, 2)
		require.Equal(t, "lesen", page.Rows[0].CanonicalLemma, "the higher upcoming count leads")
		require.Equal(t, int64(3), page.Rows[0].UpcomingCount)
		require.Equal(t, "haus", page.Rows[1].CanonicalLemma)
		require.Equal(t, int64(2), page.Rows[1].UpcomingCount)
	})

	t.Run("prefix narrows the kept upcoming words", func(t *testing.T) {
		prefixed := upcoming
		prefixed.Prefix = "ha"
		page := browse(t, prefixed)
		require.Equal(t, int64(1), page.Total)
		require.Len(t, page.Rows, 1)
		require.Equal(t, "haus", page.Rows[0].CanonicalLemma)
	})

	t.Run("state narrows the kept upcoming words", func(t *testing.T) {
		mature := upcoming
		mature.StudyState = domain.VocabularyStudyMature
		page := browse(t, mature)
		require.Equal(t, int64(1), page.Total)
		require.Len(t, page.Rows, 1)
		require.Equal(t, "haus", page.Rows[0].CanonicalLemma)
	})

	t.Run("paging rows order by count then earliest first occurrence", func(t *testing.T) {
		paging := domain.VocabularyBrowseQuery{Language: "de", CurrentBookID: BookID, ReadingBookID: BookID, Prefix: "paging", Page: 1, Upcoming: true}
		page := browse(t, paging)
		require.Equal(t, int64(4), page.Total)
		require.Equal(t, int64(26), page.InventoryTotal)
		require.Len(t, page.Rows, 4)
		require.Equal(t, []string{"paging02", "paging01", "paging00", "paging03"}, []string{
			page.Rows[0].CanonicalLemma, page.Rows[1].CanonicalLemma, page.Rows[2].CanonicalLemma, page.Rows[3].CanonicalLemma,
		}, "count descending, then earliest first occurrence")
		require.Equal(t, int64(3), page.Rows[0].UpcomingCount)
		require.Equal(t, int64(2), page.Rows[1].UpcomingCount)
		require.Equal(t, int64(2), page.Rows[2].UpcomingCount)
	})
}

func TestFixtureNoAnalysisScenarioAgreesBetweenDetailAndBrowse(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	require.NoError(t, store.SetVocabularyBrowseScenario(VocabularyBrowseScenarioNoAnalysis))
	t.Run("the no-analysis scenario hides the completed analysis in detail and Browse", func(t *testing.T) {
		detail, err := store.GetBookDetail(ctx, OwnerID, BookID)
		require.NoError(t, err)
		require.False(t, detail.Classification().CompletedAnalysis(), "Book detail offers no Upcoming text in the no-analysis scenario")
		page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", domain.VocabularyBrowseQuery{CurrentBookID: BookID, Page: 1})
		require.NoError(t, err)
		require.Len(t, page.Books, 1)
		require.False(t, page.Books[0].HasCurrentAnalysis)
	})
	require.NoError(t, store.SetVocabularyBrowseScenario(VocabularyBrowseScenarioDefault))
	t.Run("the default fixture Book has a completed analysis", func(t *testing.T) {
		detail, err := store.GetBookDetail(ctx, OwnerID, BookID)
		require.NoError(t, err)
		require.True(t, detail.Classification().CompletedAnalysis(), "the default fixture Book has a completed analysis")
	})
}

func TestVocabularyBrowseScenariosSetTheWorkingDeskStates(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	query := domain.VocabularyBrowseQuery{Language: "de", CurrentBookID: BookID, ReadingBookID: BookID, Page: 1}
	browse := func(t *testing.T, query domain.VocabularyBrowseQuery) domain.VocabularyBrowsePage {
		t.Helper()
		page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", query)
		require.NoError(t, err)
		return page
	}

	page := browse(t, query)
	assert.Equal(t, int64(3), page.Total, "the default fixture shows every identity with its Study state")
	require.Len(t, page.Rows, 3)
	assert.Equal(t, domain.VocabularyStudyNotIntroduced, page.Rows[0].StudyState)
	assert.Equal(t, domain.VocabularyStudyMature, page.Rows[1].StudyState)
	assert.Equal(t, domain.VocabularyStudyInStudy, page.Rows[2].StudyState)

	require.NoError(t, store.SetVocabularyBrowseScenario(VocabularyBrowseScenarioNoAnalysis))
	page = browse(t, query)
	require.Len(t, page.Books, 1)
	assert.False(t, page.Books[0].HasCurrentAnalysis)
	assert.Empty(t, page.Rows)

	require.NoError(t, store.SetVocabularyBrowseScenario(VocabularyBrowseScenarioNoVocabulary))
	page = browse(t, query)
	assert.True(t, page.Books[0].HasCurrentAnalysis)
	assert.Zero(t, page.InventoryTotal)

	require.NoError(t, store.SetVocabularyBrowseScenario(VocabularyBrowseScenarioCountsUpdating))
	assert.True(t, browse(t, query).BrowseCountsUpdating)

	require.NoError(t, store.SetVocabularyBrowseScenario(VocabularyBrowseScenarioCountsUnavailable))
	page = browse(t, query)
	assert.True(t, page.BrowseCountsUnavailable)
	assert.Empty(t, page.Rows, "unavailable counts must not leak rows")

	require.Error(t, store.SetVocabularyBrowseScenario("unlisted"))
	require.NoError(t, store.SetVocabularyBrowseScenario(VocabularyBrowseScenarioDefault))
	assert.Equal(t, int64(3), browse(t, query).Total, "the empty scenario restores the default fixture")
}

// TestVocabularyBrowsePagesTheFixtureAndClampsPages holds how Browse serves the
// deliberately multi-page fixture and clamps pages: the "paging" prefix gives a
// multi-page fixture, and an ordinary prefix filters the default rows and clamps
// a stale page back into range.
func TestVocabularyBrowsePagesTheFixtureAndClampsPages(t *testing.T) {
	store := NewStore()
	ctx := t.Context()
	paging := func(page int) domain.VocabularyBrowseQuery {
		return domain.VocabularyBrowseQuery{Language: "de", CurrentBookID: BookID, ReadingBookID: BookID, Prefix: "paging", Page: page}
	}
	cases := []struct {
		name      string
		query     domain.VocabularyBrowseQuery
		wantPage  int
		wantTotal int64
		wantRows  int
		wantFirst string
	}{
		{name: "the first page serves the leading fixture rows", query: paging(1), wantPage: 1, wantTotal: 26, wantRows: 25, wantFirst: "paging00"},
		{name: "the second page serves the final fixture row", query: paging(2), wantPage: 2, wantTotal: 26, wantRows: 1, wantFirst: "paging25"},
		{name: "a page beyond the fixture clamps to the last page", query: paging(99), wantPage: 2, wantTotal: 26, wantRows: 1, wantFirst: "paging25"},
		{name: "a page below one becomes the first page", query: paging(0), wantPage: 1, wantTotal: 26, wantRows: 25, wantFirst: "paging00"},
		{
			name:      "an ordinary prefix filters the default rows and clamps the page",
			query:     domain.VocabularyBrowseQuery{Language: "de", CurrentBookID: BookID, ReadingBookID: BookID, Prefix: "  GE ", Page: 5},
			wantPage:  1,
			wantTotal: 1,
			wantRows:  1,
			wantFirst: "gehen",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", tc.query)
			require.NoError(t, err)
			assert.Equal(t, tc.wantPage, page.Page)
			assert.Equal(t, tc.wantTotal, page.Total)
			require.Len(t, page.Rows, tc.wantRows)
			assert.Equal(t, tc.wantFirst, page.Rows[0].CanonicalLemma)
		})
	}
}

// TestVocabularyBrowseServesAllBooksWhenNoCurrentBookIsNamed holds the
// fixture scopes: without a current Book the all-Books read lists the
// language's Books and seeded rows, a selection scopes the Books and rows,
// and another current Book yields an empty page that still names that Book.
func TestVocabularyBrowseServesAllBooksWhenNoCurrentBookIsNamed(t *testing.T) {
	store := NewStore()
	ctx := t.Context()
	query := domain.VocabularyBrowseQuery{Language: "de", Page: 1}

	unscoped, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", query)
	require.NoError(t, err)
	assert.Empty(t, unscoped.CurrentBookID)
	require.NotEmpty(t, unscoped.Books)
	analyzed := 0
	for _, book := range unscoped.Books {
		if book.ID == BookID {
			assert.True(t, book.HasCurrentAnalysis)
		}
		if book.ID == "fixture-not-analyzed" {
			assert.False(t, book.HasCurrentAnalysis)
		}
		if book.HasCurrentAnalysis {
			analyzed++
		}
	}
	assert.Equal(t, int64(analyzed), unscoped.AnalyzedBooks)
	assert.Equal(t, int64(len(unscoped.Books)-analyzed), unscoped.BooksWithoutCurrentAnalysis)
	assert.Equal(t, int64(26), unscoped.Total)
	require.Len(t, unscoped.Rows, 25)

	require.NoError(t, store.SetVocabularyBrowseScenario(VocabularyBrowseScenarioNoAnalysis))
	scenario, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", query)
	require.NoError(t, err)
	require.NotEmpty(t, scenario.Books)
	for _, book := range scenario.Books {
		assert.False(t, book.HasCurrentAnalysis)
	}
	assert.Zero(t, scenario.AnalyzedBooks)
	assert.Empty(t, scenario.Rows)
	require.NoError(t, store.SetVocabularyBrowseScenario(VocabularyBrowseScenarioDefault))

	selected, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", domain.VocabularyBrowseQuery{
		Language: "de", BookIDs: []string{BookID, routeMatchBookID}, Page: 1,
	})
	require.NoError(t, err)
	require.Len(t, selected.Books, 2)
	assert.Equal(t, int64(2), selected.AnalyzedBooks)
	assert.Equal(t, int64(3), selected.Total)
	require.Len(t, selected.Rows, 3)

	unanalyzed, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", domain.VocabularyBrowseQuery{
		Language: "de", BookIDs: []string{"fixture-not-analyzed"}, Page: 1,
	})
	require.NoError(t, err)
	require.Len(t, unanalyzed.Books, 1)
	assert.False(t, unanalyzed.Books[0].HasCurrentAnalysis)
	assert.Zero(t, unanalyzed.AnalyzedBooks)
	assert.Empty(t, unanalyzed.Rows)

	query.CurrentBookID = routeMatchBookID
	other, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", query)
	require.NoError(t, err)
	assert.Equal(t, routeMatchBookID, other.CurrentBookID)
	assert.Empty(t, other.Books)
	assert.Empty(t, other.Rows)
}

// TestVocabularyBrowseLibraryCountsPerSelectedScope holds the library views'
// counts: "In selected Books" sums only the selected Books, "All Books" sums
// every analyzed Book in the language, and "Books" counts the selected Books
// that contain the word.
func TestVocabularyBrowseLibraryCountsPerSelectedScope(t *testing.T) {
	store := NewStore()
	ctx := t.Context()
	browse := func(query domain.VocabularyBrowseQuery) domain.VocabularyBrowsePage {
		t.Helper()
		query.Language = "de"
		page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", query)
		require.NoError(t, err)
		return page
	}
	rowFor := func(page domain.VocabularyBrowsePage, lemma string) domain.VocabularyBrowseRow {
		t.Helper()
		for _, row := range page.Rows {
			if row.CanonicalLemma == lemma {
				return row
			}
		}
		require.Failf(t, "row absent", "no %s row in %+v", lemma, page.Rows)
		return domain.VocabularyBrowseRow{}
	}

	all := browse(domain.VocabularyBrowseQuery{Sort: "occurrences", Page: 1})
	gehen := rowFor(all, "gehen")
	assert.Equal(t, int64(8), gehen.OccurrenceCount)
	assert.Equal(t, int64(8), gehen.AcrossBooksOccurrenceCount)
	assert.Equal(t, int64(2), gehen.BookCount)
	lesen := rowFor(all, "lesen")
	assert.Equal(t, int64(6), lesen.OccurrenceCount)
	assert.Equal(t, int64(3), lesen.BookCount)
	haus := rowFor(all, "haus")
	assert.Equal(t, int64(3), haus.OccurrenceCount)
	assert.Equal(t, int64(2), haus.BookCount)

	selected := browse(domain.VocabularyBrowseQuery{BookIDs: []string{routeMatchBookID}, Sort: "occurrences", Page: 1})
	assert.Equal(t, []string{"gehen", "lesen", "haus"}, fixtureVocabularyRowLemmas(selected.Rows))
	gehen = rowFor(selected, "gehen")
	assert.Equal(t, int64(5), gehen.OccurrenceCount)
	assert.Equal(t, int64(8), gehen.AcrossBooksOccurrenceCount)
	assert.Equal(t, int64(1), gehen.BookCount, "one selected Book contains the word")
	lesen = rowFor(selected, "lesen")
	assert.Equal(t, int64(3), lesen.OccurrenceCount)
	assert.Equal(t, int64(6), lesen.AcrossBooksOccurrenceCount)
	assert.Equal(t, int64(1), lesen.BookCount)
	haus = rowFor(selected, "haus")
	assert.Equal(t, int64(1), haus.OccurrenceCount)
	assert.Equal(t, int64(3), haus.AcrossBooksOccurrenceCount)
	assert.Equal(t, int64(1), haus.BookCount)

	twoBooks := browse(domain.VocabularyBrowseQuery{BookIDs: []string{BookID, routeMatchBookID}, Sort: "occurrences", Page: 1})
	gehen = rowFor(twoBooks, "gehen")
	assert.Equal(t, int64(8), gehen.OccurrenceCount)
	assert.Equal(t, int64(2), gehen.BookCount)
	lesen = rowFor(twoBooks, "lesen")
	assert.Equal(t, int64(5), lesen.OccurrenceCount)
	assert.Equal(t, int64(2), lesen.BookCount)
	haus = rowFor(twoBooks, "haus")
	assert.Equal(t, int64(3), haus.OccurrenceCount)
	assert.Equal(t, int64(2), haus.BookCount)
}

func fixtureVocabularyRowLemmas(rows []domain.VocabularyBrowseRow) []string {
	lemmas := make([]string, 0, len(rows))
	for _, row := range rows {
		lemmas = append(lemmas, row.CanonicalLemma)
	}
	return lemmas
}

// TestVocabularyBrowseLibraryAppliesEachSort holds the three sorts the library
// views apply, including the shared tie order.
func TestVocabularyBrowseLibraryAppliesEachSort(t *testing.T) {
	t.Parallel()
	store := NewStore()
	ctx := t.Context()
	browse := func(query domain.VocabularyBrowseQuery) []string {
		t.Helper()
		query.Language = "de"
		page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", query)
		require.NoError(t, err)
		return fixtureVocabularyRowLemmas(page.Rows)
	}

	assert.Equal(t, []string{"gehen", "lesen", "haus"}, browse(domain.VocabularyBrowseQuery{Sort: "occurrences", Page: 1})[:3])
	assert.Equal(t, []string{"lesen", "gehen", "haus"}, browse(domain.VocabularyBrowseQuery{Sort: "books", Page: 1})[:3],
		"most Books first, then lemma on a Books tie")
	assert.Equal(t, []string{"gehen", "haus", "lesen"}, browse(domain.VocabularyBrowseQuery{Sort: "lemma", Page: 1})[:3])

	selected := browse(domain.VocabularyBrowseQuery{BookIDs: []string{routeMatchBookID}, Sort: "books", Page: 1})
	assert.Equal(t, []string{"gehen", "haus", "lesen"}, selected, "one selected Book ties every Books count and falls back to lemma")
	selected = browse(domain.VocabularyBrowseQuery{BookIDs: []string{routeMatchBookID}, Sort: "lemma", Page: 1})
	assert.Equal(t, []string{"gehen", "haus", "lesen"}, selected)
}

func TestFixtureVocabularySortedRowsSharesTieOrder(t *testing.T) {
	t.Parallel()
	rows := []domain.VocabularyBrowseRow{
		{CanonicalLemma: "delta", UPOS: "VERB", LexicalDiscriminator: "b", OccurrenceCount: 2, BookCount: 1},
		{CanonicalLemma: "delta", UPOS: "NOUN", LexicalDiscriminator: "b", OccurrenceCount: 2, BookCount: 1},
		{CanonicalLemma: "delta", UPOS: "VERB", LexicalDiscriminator: "a", OccurrenceCount: 2, BookCount: 1},
		{CanonicalLemma: "alpha", UPOS: "NOUN", OccurrenceCount: 2, BookCount: 2},
	}
	for _, tc := range []struct {
		name, sort string
		want       []string
	}{
		{name: "occurrences", sort: "occurrences", want: []string{"alpha", "delta", "delta", "delta"}},
		{name: "books", sort: "books", want: []string{"alpha", "delta", "delta", "delta"}},
		{name: "lemma", sort: "lemma", want: []string{"alpha", "delta", "delta", "delta"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sorted := fixtureVocabularySortedRows(rows, tc.sort)
			assert.Equal(t, tc.want, fixtureVocabularyRowLemmas(sorted))
			assert.Equal(t, "NOUN", string(sorted[1].UPOS), "same lemma ties by part of speech")
			assert.Equal(t, "VERB", string(sorted[2].UPOS), "same lemma ties by part of speech")
			assert.Equal(t, "a", sorted[2].LexicalDiscriminator, "same lemma and part of speech tie by discriminator")
			assert.Equal(t, "b", sorted[3].LexicalDiscriminator, "same lemma and part of speech tie by discriminator")
		})
	}
}

// TestFixtureGetBookResolvesUntaggedSourceAndReportsMissing holds how GetBook
// projects a source entry and what it does when no Book matches.
func TestFixtureGetBookResolvesUntaggedSourceAndReportsMissing(t *testing.T) {
	store := NewStore()
	ctx := t.Context()
	store.books = append(store.books, domain.SourceMaterialSummary{
		Source: domain.SourceMaterial{ID: "fixture-untagged-source", OwnerID: OwnerID, Title: "Untagged"},
		BookID: "fixture-untagged-book",
	})

	t.Run("a source with a blank language is an error", func(t *testing.T) {
		_, err := store.GetBook(ctx, OwnerID, "fixture-untagged-book")
		require.Error(t, err, "a source without a Book language names no Book")
	})

	t.Run("a source with a blank language makes the collection listing fail", func(t *testing.T) {
		_, err := store.ListMyBooksWithEvidence(ctx, OwnerID)
		require.Error(t, err, "a source without a Book language names no Book")
	})

	t.Run("a source with no resolved Book ID is addressed by its source ID", func(t *testing.T) {
		resolved, err := store.GetBook(ctx, OwnerID, "fixture-empty")
		require.NoError(t, err)
		assert.Equal(t, "fixture-empty", resolved.ID)
	})

	t.Run("an unknown Book is not found", func(t *testing.T) {
		_, err := store.GetBook(ctx, OwnerID, "missing")
		require.ErrorIs(t, err, domain.ErrNotFound)
	})
}

// TestReadPathsReportASourceWithoutABookLanguage holds spec #3543 for a store
// that somehow holds a source with no Book language: every read path that
// assembles the owner's Books reports an error, so the source never surfaces as
// a Book with no language.
func TestReadPathsReportASourceWithoutABookLanguage(t *testing.T) {
	ctx := t.Context()
	const (
		blankSourceID = "fixture-blank-language-source"
		blankBookID   = "fixture-blank-language-book"
		blankDigest   = "fixture-blank-language-digest"
	)
	blankStore := func(t *testing.T) *Store {
		t.Helper()
		store := NewStore()
		store.books = append(store.books, domain.SourceMaterialSummary{
			Source: domain.SourceMaterial{ID: blankSourceID, OwnerID: OwnerID, Title: "Blank language"},
			BookID: blankBookID,
		})
		return store
	}

	t.Run("Book detail", func(t *testing.T) {
		_, err := blankStore(t).GetBookDetail(ctx, OwnerID, BookID)
		require.Error(t, err)
	})
	t.Run("Collection browser", func(t *testing.T) {
		_, err := blankStore(t).ListMyBooksBrowse(ctx, OwnerID, "", "", "", false, 0, 25)
		require.Error(t, err)
	})
	t.Run("Book cover", func(t *testing.T) {
		_, err := blankStore(t).GetBookCoverResource(ctx, OwnerID, BookID)
		require.Error(t, err)
		cover, err := NewStore().GetBookCoverResource(ctx, OwnerID, BookID)
		require.NoError(t, err)
		assert.Equal(t, BookID, cover.BookID)
	})
	t.Run("Book preparation jobs", func(t *testing.T) {
		_, err := blankStore(t).ListBookPreparationJobs(ctx, OwnerID)
		require.Error(t, err)
	})
	t.Run("Books in preparation", func(t *testing.T) {
		_, err := blankStore(t).BooksInPreparation(ctx, OwnerID)
		require.Error(t, err)
	})
	t.Run("Confirmed document links", func(t *testing.T) {
		_, err := blankStore(t).ListConfirmedDocumentLinks(ctx, OwnerID)
		require.Error(t, err)
	})
	t.Run("Ambiguous documents", func(t *testing.T) {
		store := blankStore(t)
		store.kosyncProgress = map[kosyncKey]fixtureKosyncDocument{{owner: OwnerID, document: blankDigest}: {}}
		store.bookDocumentDigests = []fixtureBookDigest{
			{owner: OwnerID, bookID: blankBookID, digest: blankDigest},
			{owner: OwnerID, bookID: BookID, digest: blankDigest},
		}
		_, err := store.ListAmbiguousDocuments(ctx, OwnerID)
		require.Error(t, err)
	})
	t.Run("Ambiguous document names a Book outside My Books", func(t *testing.T) {
		store := NewStore()
		store.kosyncProgress = map[kosyncKey]fixtureKosyncDocument{{owner: OwnerID, document: "fixture-ghost-digest"}: {}}
		store.bookDocumentDigests = []fixtureBookDigest{
			{owner: OwnerID, bookID: "fixture-ghost-book", digest: "fixture-ghost-digest"},
			{owner: OwnerID, bookID: BookID, digest: "fixture-ghost-digest"},
		}
		documents, err := store.ListAmbiguousDocuments(ctx, OwnerID)
		require.NoError(t, err)
		require.Len(t, documents, 1)
		assert.Contains(t, documents[0].Candidates, domain.AmbiguousCandidate{BookID: "fixture-ghost-book", Title: "fixture-ghost-book"})
	})
	t.Run("Mark previously read", func(t *testing.T) {
		require.Error(t, blankStore(t).MarkBookPreviouslyRead(ctx, OwnerID, blankBookID, time.Now()))
	})
	t.Run("Import previously read", func(t *testing.T) {
		_, err := blankStore(t).ImportPreviouslyRead(ctx, OwnerID, blankBookID, time.Now())
		require.Error(t, err)
	})
	t.Run("Classical previously read", func(t *testing.T) {
		store := blankStore(t)
		_, err := store.MarkClassicalReadingUnitPreviouslyRead(ctx, OwnerID, "fixture-odyssey", time.Now())
		require.Error(t, err, "the new Book's assertion assembles the owner's Books")
		_, err = store.MarkClassicalReadingUnitPreviouslyRead(ctx, OwnerID, "fixture-odyssey", time.Now())
		require.Error(t, err, "the existing Book's assertion assembles the owner's Books")
	})
	t.Run("Classical previously read is idempotent", func(t *testing.T) {
		store := NewStore()
		_, err := store.MarkClassicalReadingUnitPreviouslyRead(ctx, OwnerID, "fixture-odyssey", time.Now())
		require.NoError(t, err)
		result, err := store.MarkClassicalReadingUnitPreviouslyRead(ctx, OwnerID, "fixture-odyssey", time.Now())
		require.NoError(t, err)
		assert.False(t, result.Changed, "a Book already read keeps its existing state")
	})
	t.Run("Current reading", func(t *testing.T) {
		_, err := blankStore(t).GetCurrentReadingAcrossLanguages(ctx, OwnerID)
		require.Error(t, err)
	})
	t.Run("Link unlinked document", func(t *testing.T) {
		require.Error(t, blankStore(t).LinkUnlinkedDocument(ctx, OwnerID, "missing", blankBookID))
	})
	t.Run("Resolve ambiguous document", func(t *testing.T) {
		store := blankStore(t)
		store.kosyncProgress = map[kosyncKey]fixtureKosyncDocument{{owner: OwnerID, document: blankDigest}: {}}
		require.Error(t, store.ResolveAmbiguousDocument(ctx, OwnerID, blankDigest, blankBookID))
	})
	t.Run("Resolve by alias", func(t *testing.T) {
		store := blankStore(t)
		store.aliases = []domain.BookAlias{{OwnerID: OwnerID, Namespace: "isbn", Value: "978", BookID: BookID}}
		_, _, err := store.ResolveBookByAlias(ctx, OwnerID, "isbn", "978")
		require.Error(t, err)
		normal := NewStore()
		normal.aliases = []domain.BookAlias{{OwnerID: OwnerID, Namespace: "isbn", Value: "978", BookID: BookID}}
		resolved, found, err := normal.ResolveBookByAlias(ctx, OwnerID, "isbn", "978")
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, BookID, resolved.ID)
	})
	t.Run("Book in reading", func(t *testing.T) {
		store := blankStore(t)
		_, ok := store.bookInReadingLocked(OwnerID, blankBookID)
		assert.False(t, ok)
		store.unchosen[fixtureBookKey(OwnerID, BookID)] = true
		_, ok = store.bookInReadingLocked(OwnerID, BookID)
		assert.False(t, ok, "an unchosen Book is not in Reading")
	})
	t.Run("Update an unknown Book", func(t *testing.T) {
		_, err := NewStore().UpdateBookMetadata(ctx, OwnerID, "missing", "Title", "Author", "de")
		require.ErrorIs(t, err, domain.ErrNotFound)
	})
}

// TestShippedFixturesCarryABookLanguage holds spec #3543: every Book the
// fixtures ship, and every source they derive one from, carries a canonical
// Book language, so no scenario starts from a Book the stores would refuse.
func TestShippedFixturesCarryABookLanguage(t *testing.T) {
	store := NewStore()
	for _, source := range store.books {
		language, err := fixtureSourceBookLanguage(source)
		require.NoError(t, err, "source %q", source.Source.ID)
		assert.Equal(t, language, normalizeFixtureLanguage(source.Source.Language), "source %q", source.Source.ID)
	}
	for _, book := range store.myBooks {
		assert.NotEmpty(t, book.Book.LanguageTag, "Book %q", book.Book.ID)
		assert.Equal(t, book.Book.LanguageTag, normalizeFixtureLanguage(book.Book.LanguageTag), "Book %q", book.Book.ID)
	}
}

// TestStoreStudyLanguagesIgnoreTagsThatNormalizeAway holds that a raw tag which
// trims to something but canonicalizes to no base language never becomes a study
// language.
func TestStoreStudyLanguagesIgnoreTagsThatNormalizeAway(t *testing.T) {
	store := NewStore()
	store.books = append(store.books, domain.SourceMaterialSummary{
		Source: domain.SourceMaterial{ID: "fixture-empty-tag-source", OwnerID: OwnerID, Language: "-"},
	})
	store.myBooks = append(store.myBooks, domain.MyBook{
		Book: domain.Book{ID: "fixture-empty-tag-book", OwnerID: OwnerID, LanguageTag: "-"},
	})

	languages, err := store.ListStudyLanguages(t.Context(), OwnerID)
	require.NoError(t, err)
	got := make([]string, 0, len(languages))
	for _, language := range languages {
		got = append(got, language.Language)
	}
	assert.Equal(t, []string{"de", "it"}, got, "a tag that normalizes away is not a study language")
}

// TestFixtureLemmaDecisionRejectsAStaleOccurrenceClaim holds the decision
// write's precondition: a decision whose occurrence carries a correction the
// stored occurrence does not have is refused as not found and stores nothing.
func TestFixtureLemmaDecisionRejectsAStaleOccurrenceClaim(t *testing.T) {
	store := NewStore()
	ctx := t.Context()
	occurrences, err := store.ListLemmaReviewOccurrences(ctx, OwnerID, routeMatchBookID, "Weg")
	require.NoError(t, err)
	require.NotEmpty(t, occurrences)

	stale := occurrences[0]
	stale.CorrectedLemma = "pfad" // the stored occurrence carries no correction
	err = store.PutLemmaDecisions(ctx, []domain.LemmaReviewDecision{{Occurrence: stale, CanonicalLemma: "pfad"}})
	require.ErrorIs(t, err, domain.ErrNotFound)

	unchanged, err := store.ListLemmaReviewOccurrences(ctx, OwnerID, routeMatchBookID, "Weg")
	require.NoError(t, err)
	assert.Empty(t, unchanged[0].CorrectedLemma, "a rejected decision persists nothing")
}

func TestClassicalFixtureStartsWithNoOwnedUnitsAndRefusesUnknownUnits(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	legacy, err := store.ListLegacyLanguageRows(ctx, "grc")
	require.NoError(t, err)
	assert.Empty(t, legacy)
	owned, err := store.ListOwnedClassicalReadingUnits(ctx, OwnerID)
	require.NoError(t, err)
	assert.Empty(t, owned)
	_, err = store.AddClassicalReadingUnits(ctx, OwnerID, []string{"not-in-the-fixture-release"})
	require.ErrorContains(t, err, "not current")
}

func TestClassicalFixtureListsNoPreparationJobs(t *testing.T) {
	store := NewStore()
	jobs, err := store.ListBookPreparationJobs(context.Background(), OwnerID)
	require.NoError(t, err)
	for _, job := range jobs {
		assert.NotEqual(t, domain.BookPreparationKindClassical, job.Kind, "the browser harness binds no River queue")
	}
}

func TestInsightsCoverageHasDegradedStatesForTwoBooks(t *testing.T) {
	t.Run("counts updating", func(t *testing.T) {
		_, err := Insights{}.Coverage(t.Context(), OwnerID, CountsUpdatingCorpusID)
		require.ErrorIs(t, err, analysisinsights.ErrCountsUpdating)
	})
	t.Run("statistics unavailable", func(t *testing.T) {
		_, err := Insights{}.Coverage(t.Context(), OwnerID, StatisticsUnavailableCorpusID)
		require.ErrorIs(t, err, analysisinsights.ErrStatisticsUnavailable)
	})
	t.Run("ordinary Book", func(t *testing.T) {
		coverage, err := Insights{}.Coverage(t.Context(), OwnerID, "fixture-corpus")
		require.NoError(t, err)
		assert.Equal(t, int64(123456), coverage.AnalyzableTokenCount)
	})
}

func TestVocabularyBrowseShowsADiscardedWordWithItsRestoreId(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	store.studyDiscards = append(store.studyDiscards, domain.StudyDiscard{ID: "fixture-discard", OwnerID: OwnerID, StudyItem: domain.WordItem("de", "haus", "NOUN", "")})
	page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", domain.VocabularyBrowseQuery{CurrentBookID: BookID, ReadingBookID: BookID, Page: 1})
	require.NoError(t, err)
	require.Len(t, page.Rows, 3)
	assert.Equal(t, domain.VocabularyStudyDiscarded, page.Rows[1].StudyState, "a discard wins over the fixture's Mature state")
	assert.Equal(t, "fixture-discard", page.Rows[1].DiscardID)
	assert.Empty(t, page.Rows[0].DiscardID)
}

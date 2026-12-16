package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

var fixtureCoverPNG = []byte{137, 80, 78, 71, 13, 10, 26, 10, 0, 0, 0, 13, 73, 72, 68, 82, 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 31, 21, 196, 137, 0, 0, 0, 13, 73, 68, 65, 84, 120, 156, 99, 248, 207, 192, 240, 31, 0, 5, 0, 1, 255, 137, 153, 61, 29, 0, 0, 0, 0, 73, 69, 78, 68, 174, 66, 96, 130}

func fixtureCover(bookID string) domain.BookCover {
	switch bookID {
	case BookID, SourceID, routeMatchBookID, ItalianGoalBookID, StandInBookID, ReportedBookID,
		readingSixItalianBookID, readingSixGermanBookID, readingSixOdysseyBookID,
		readingSixCaesarBookID, readingSixAnabasisBookID, readingSixOvidBookID:
		return domain.BookCover{State: domain.BookCoverAvailable, Width: 600, Height: 900}
	case "fixture-failed", routeTieBBookID:
		return domain.BookCover{State: domain.BookCoverPending}
	case routeTieABookID:
		return domain.BookCover{State: domain.BookCoverUnavailable}
	default:
		return domain.BookCover{State: domain.BookCoverNone}
	}
}

func (s *Store) ListSourceMaterials(_ context.Context, owner string) ([]domain.SourceMaterialSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []domain.SourceMaterialSummary
	for _, book := range s.books {
		if book.Source.OwnerID == owner {
			if book.BookTitle == "" {
				book.BookTitle = book.Source.Title
			}
			result = append(result, book)
		}
	}
	return result, nil
}

func (s *Store) ListMyBooksWithEvidence(_ context.Context, owner string) ([]domain.MyBook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.myBooksForOwner(owner)
}

func (s *Store) GetBookDetail(_ context.Context, owner, id string) (domain.MyBook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	book, err := s.bookDetailLocked(owner, id)
	if err != nil {
		return domain.MyBook{}, err
	}
	// The generic detail read is lean, as in Postgres: no coverage.
	book.CoverageMatureTokens, book.CoverageInStudyTokens, book.CoverageTotalTokens = 0, 0, 0
	return book, nil
}

// GetBookDetailWithChapter is GetBookDetail with the Reading position's
// chapter, or the reason there is none, and the Book's coverage, as the
// Postgres store adds them.
func (s *Store) GetBookDetailWithChapter(_ context.Context, owner, id string) (domain.MyBook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	book, err := s.bookDetailLocked(owner, id)
	if err != nil {
		return domain.MyBook{}, err
	}
	if err := s.attachReadingChapterLocked(&book); err != nil {
		return domain.MyBook{}, err
	}
	return book, nil
}

func (s *Store) bookDetailLocked(owner, id string) (domain.MyBook, error) {
	books, err := s.myBooksForOwner(owner)
	if err != nil {
		return domain.MyBook{}, err
	}
	for _, book := range books {
		if book.Book.ID == id {
			return book, nil
		}
	}
	for _, book := range books {
		if book.Acquired != nil && book.Acquired.Source.ID == id {
			return book, nil
		}
	}
	return domain.MyBook{}, errNotFound
}

// myBooksForOwner assembles and decorates the owner's Books. A source with no
// Book language makes it fail, as the collection listing does.
func (s *Store) myBooksForOwner(owner string) ([]domain.MyBook, error) {
	out, err := s.fixtureAssembledBooksLocked(owner)
	if err != nil {
		return nil, err
	}
	projection := s.readingProjectionLocked(out)
	buckets := make(map[string]domain.ReadingBucket, len(projection.Books))
	lastReads := make(map[string]*time.Time, len(projection.Books))
	for _, book := range projection.Books {
		buckets[book.BookID] = book.Bucket
		lastReads[book.BookID] = book.LastRead
	}
	current := readingCurrentBookIDs(projection)
	s.applyFixtureBookEvidence(out, buckets, current, lastReads)
	for i := range out {
		out[i].ReadingPosition = s.readingPositionLocked(out[i].Book.OwnerID, out[i].Book.ID)
		out[i].DocumentLinks = s.documentLinksLocked(out[i].Book.OwnerID, out[i].Book.ID)
	}
	return out, nil
}

// fixtureAssembledBooksLocked builds the owner's active Books without the
// evidence the read model decorates them with. Callers hold s.mu.
func (s *Store) fixtureAssembledBooksLocked(owner string) ([]domain.MyBook, error) {
	all, err := s.fixtureBooksFromSources(owner)
	if err != nil {
		return nil, err
	}
	all = append(all, s.fixtureBooksFromMetadata(owner)...)
	out := make([]domain.MyBook, 0, len(all))
	for _, book := range all {
		if s.unchosen[fixtureBookKey(book.Book.OwnerID, book.Book.ID)] {
			continue
		}
		out = append(out, book)
	}
	return out, nil
}

// fixtureBooksFromSources builds the acquired-source entries of an owner's
// collection: one entry per acquired source, scoped to the owner when one is
// given. A source with no Book language names no Book (spec #3543), so it is
// an error here, as GetBook reports for the same source.
func (s *Store) fixtureBooksFromSources(owner string) ([]domain.MyBook, error) {
	out := make([]domain.MyBook, 0, len(s.books))
	for i := range s.books {
		source := s.books[i]
		if owner != "" && source.Source.OwnerID != owner {
			continue
		}
		language, err := fixtureSourceBookLanguage(source)
		if err != nil {
			return nil, err
		}
		out = append(out, fixtureMyBookFromSource(source, language))
	}
	return out, nil
}

// fixtureSourceBookLanguage is the canonical Book language a source entry
// carries. A source with no language names no Book.
func fixtureSourceBookLanguage(source domain.SourceMaterialSummary) (string, error) {
	language := normalizeFixtureLanguage(source.Source.Language)
	if language == "" {
		return "", fmt.Errorf("fixtures: source %q has no Book language", source.Source.ID)
	}
	return language, nil
}

// fixtureMyBookFromSource derives one acquired-source entry from the Book its
// source identifies and the source's canonical Book language, preferring the
// resolved Book ID over the source ID and falling back to the source title.
func fixtureMyBookFromSource(source domain.SourceMaterialSummary, language string) domain.MyBook {
	book := fixtureBookFromSource(source.Source.OwnerID, source, language)
	if source.BookTitle == "" {
		source.BookTitle = source.Source.Title
	}
	return domain.MyBook{
		Book:     book,
		Cover:    fixtureCover(book.ID),
		Acquired: &source,
	}
}

// fixtureBooksFromMetadata builds the metadata-only entries of an owner's
// collection. The reading state projection supplies each Book's bucket.
func (s *Store) fixtureBooksFromMetadata(owner string) []domain.MyBook {
	out := make([]domain.MyBook, 0, len(s.myBooks))
	for _, book := range s.myBooks {
		if owner != "" && book.Book.OwnerID != owner {
			continue
		}
		out = append(out, book)
	}
	return out
}

// applyFixtureBookEvidence decorates the assembled collection with the evidence
// the fixture models per Book: deck coverage and state, the projection's bucket
// and Current reading, and reading completions from both the imported and
// current-reading histories. The latest completion across both histories
// supplies LatestCompletionAt and LatestCompletionSource.
func (s *Store) applyFixtureBookEvidence(books []domain.MyBook, buckets map[string]domain.ReadingBucket, current map[string]bool, lastReads map[string]*time.Time) {
	for i := range books {
		s.applyFixtureBookEvidenceLocked(&books[i], buckets, current, lastReads)
	}
}

// applyFixtureBookEvidenceLocked decorates one assembled Book with the evidence
// the fixture models. Callers hold s.mu.
func (s *Store) applyFixtureBookEvidenceLocked(book *domain.MyBook, buckets map[string]domain.ReadingBucket, current map[string]bool, lastReads map[string]*time.Time) {
	s.applyEPUBAcquisitionFailure(book)
	if book.Book.ID == BookID && s.browseScenario == VocabularyBrowseScenarioNoAnalysis && book.Acquired != nil {
		// Keep Book detail's eligibility consistent with the scenario's withheld
		// Browse page: the fixture Book has no completed analysis.
		book.Acquired.Signals = notAnalyzedSignals
	}
	if book.Book.ID == BookID {
		book.CoverageMatureTokens = 974
		book.CoverageTotalTokens = 1000
	}
	if coverage, ok := readingSixCoverage[book.Book.ID]; ok {
		book.CoverageMatureTokens = coverage.mature
		book.CoverageInStudyTokens = coverage.withInStudy
		book.CoverageTotalTokens = coverage.total
	}
	// A classical Book represents completed preparation once it is To Read.
	// The evidence is a read-model projection; Add still stores a metadata-only
	// Book. Recorded preparation evidence takes precedence, so a seeded failure
	// is presented rather than hidden behind a synthetic analysis.
	if book.ReadingUnit != nil && buckets[book.Book.ID] == domain.ReadingBucketToRead && book.Acquired == nil && book.ClassicalPreparation == nil {
		book.Acquired = fixtureClassicalSource(book.Book.OwnerID, book.Book.ID, *book.ReadingUnit)
	}
	book.ReadingBucket = buckets[book.Book.ID]
	book.LastRead = lastReads[book.Book.ID]
	book.IsCurrentReading = current[book.Book.ID]
	s.applyFixtureBookCompletions(book)
}

// fixtureReadingProjectionLocked assembles the owner's Books and projects the
// fixture's stored reading facts (ADR 0153), as the PostgreSQL loader does.
// Callers hold s.mu.
func (s *Store) fixtureReadingProjectionLocked(owner string) (domain.ReadingProjection, error) {
	books, err := s.fixtureAssembledBooksLocked(owner)
	if err != nil {
		return domain.ReadingProjection{}, err
	}
	return s.readingProjectionLocked(books), nil
}

// readingProjectionLocked projects the fixture's stored reading facts for the
// given assembled Books (ADR 0153). Callers hold s.mu.
func (s *Store) readingProjectionLocked(books []domain.MyBook) domain.ReadingProjection {
	facts := domain.ReadingFacts{Books: make([]domain.BookReadingFacts, 0, len(books))}
	index := make(map[string]int, len(books))
	for _, book := range books {
		language := normalizeFixtureLanguage(book.Book.LanguageTag)
		index[book.Book.ID] = len(facts.Books)
		facts.Books = append(facts.Books, domain.BookReadingFacts{
			BookID:    book.Book.ID,
			Language:  language,
			Classical: book.ReadingUnit != nil,
		})
	}
	s.appendFixtureReadingCompletions(index, facts.Books)
	s.appendFixtureReadingStatusReports(index, facts.Books)
	s.appendFixtureReadingSpans(index, facts.Books)
	return domain.ProjectReadingState(facts)
}

func (s *Store) appendFixtureReadingCompletions(index map[string]int, books []domain.BookReadingFacts) {
	for key, completion := range s.importedHistory {
		if i, ok := index[fixtureKeyBookID(key)]; ok {
			books[i].Completions = append(books[i].Completions, completion)
		}
	}
	for _, completion := range s.readingHistory {
		if i, ok := index[completion.BookID]; ok {
			books[i].Completions = append(books[i].Completions, completion)
		}
	}
}

func (s *Store) appendFixtureReadingStatusReports(index map[string]int, books []domain.BookReadingFacts) {
	for _, report := range s.bookStatusReports {
		bookID, linked := s.linkedBookLocked(report.owner, report.digest)
		if !linked {
			continue
		}
		i, ok := index[bookID]
		if !ok {
			continue
		}
		books[i].StatusReports = append(books[i].StatusReports, domain.BookStatusReport{
			Digest: report.digest, DeviceID: report.deviceID, Status: report.status,
			StatusDate: report.statusDate.Format(time.DateOnly), ObservedAt: report.observedAt,
		})
	}
}

func (s *Store) appendFixtureReadingSpans(index map[string]int, books []domain.BookReadingFacts) {
	visits := make([][]domain.PageVisit, len(books))
	for _, stored := range s.pageVisits {
		bookID, linked := s.linkedBookLocked(stored.owner, stored.visit.Digest)
		if !linked {
			continue
		}
		i, ok := index[bookID]
		if !ok {
			continue
		}
		visits[i] = append(visits[i], domain.PageVisit{
			Start: stored.visit.Start, Duration: stored.visit.Duration,
		})
	}
	for i := range books {
		books[i].Spans = domain.SummarizeReadingDays(visits[i])
	}
}

// readingCurrentBookIDs is the projection's one Current reading, keyed by
// Book ID.
func readingCurrentBookIDs(projection domain.ReadingProjection) map[string]bool {
	current := make(map[string]bool, 1)
	if projection.CurrentAcrossLanguages != nil {
		current[projection.CurrentAcrossLanguages.BookID] = true
	}
	return current
}

// fixtureKeyBookID is the Book ID in a fixture key: owner, separator, Book ID.
func fixtureKeyBookID(key string) string {
	if _, bookID, ok := strings.CutLast(key, "\x00"); ok {
		return bookID
	}
	return key
}

// applyFixtureBookCompletions counts the imported and current-reading history of
// one Book and dates it from its latest completion. Callers hold s.mu.
func (s *Store) applyFixtureBookCompletions(book *domain.MyBook) {
	if imported, ok := s.importedHistory[fixtureBookKey(book.Book.OwnerID, book.Book.ID)]; ok {
		book.CompletionCount++
		book.LatestCompletionAt = &imported.CompletedAt
		book.LatestCompletionSource = domain.ReadingCompletionPreviouslyRead
	}
	for _, completion := range s.readingHistory {
		if completion.OwnerID != book.Book.OwnerID || completion.BookID != book.Book.ID {
			continue
		}
		book.CompletionCount++
		if book.LatestCompletionAt == nil || completion.CompletedAt.After(*book.LatestCompletionAt) {
			completedAt := completion.CompletedAt
			book.LatestCompletionAt = &completedAt
			book.LatestCompletionSource = completion.Source
			book.LatestCompletionDeviceName = s.deviceNames[completion.DeviceID]
		}
	}
}

func fixtureBookKey(owner, bookID string) string { return owner + "\x00" + bookID }

// ListMyBooksBrowse mirrors the production collection browser in memory for
// the shared browser fixture store: literal case-insensitive title substring
// search, one language filter, lowercased deterministic title ordering, and
// counts over the complete active owner collection. The projection is
// assembled from named steps that read like the PostgreSQL store's equivalent:
// normalize the request, count what the view offers, filter to the selected
// scope, order, and page.
func (s *Store) ListMyBooksBrowse(_ context.Context, owner, query, language, disposition string, history bool, offset, limit int) (domain.MyBooksBrowseResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	query, language, disposition = normalizeFixtureBrowseInputs(query, language, disposition)
	everything, err := s.myBooksForOwner(owner)
	if err != nil {
		return domain.MyBooksBrowseResult{}, err
	}
	result := domain.MyBooksBrowseResult{AllCount: len(everything)}
	filtered, scopeTotal := filterFixtureBooks(everything, query, language, disposition, history)
	result.ScopeTotal = scopeTotal
	sortFixtureBrowseBooks(filtered)
	result.Total = len(filtered)
	result.Items = fixtureBrowsePage(filtered, offset, limit)
	return result, nil
}

// normalizeFixtureBrowseInputs trims the search and the scope selectors and
// always canonicalizes the language: a Book matches a non-empty language only
// when its language is chosen and equal, and the retired unknown scope is
// gone.
func normalizeFixtureBrowseInputs(query, language, disposition string) (string, string, string) {
	query = strings.ToLower(strings.TrimSpace(query))
	language = strings.TrimSpace(language)
	disposition = strings.TrimSpace(disposition)
	language = normalizeFixtureLanguage(language)
	return query, language, disposition
}

// filterFixtureBooks applies the search, language, and workflow filters to the
// visible Books and returns the selected scope size alongside the matches.
func filterFixtureBooks(books []domain.MyBook, query, language, disposition string, history bool) ([]domain.MyBook, int) {
	filtered := make([]domain.MyBook, 0, len(books))
	var scopeTotal int
	for _, book := range books {
		inLanguage := fixtureBookInLanguage(book, language)
		if inLanguage {
			scopeTotal++
		}
		if query != "" && !strings.Contains(strings.ToLower(book.Book.Title), query) {
			continue
		}
		if !inLanguage {
			continue
		}
		if !book.WorkflowBucket().MatchesBrowseFilter(disposition, history) {
			continue
		}
		filtered = append(filtered, book)
	}
	return filtered, scopeTotal
}

// fixtureBookInLanguage reports whether a Book belongs to the selected
// language scope: every Book when the language is empty, and a canonical tag
// match otherwise.
func fixtureBookInLanguage(book domain.MyBook, language string) bool {
	switch language {
	case "":
		return true
	default:
		return normalizeFixtureLanguage(book.Book.LanguageTag) == language
	}
}

// sortFixtureBrowseBooks orders a page the way the PostgreSQL browse query
// does: lowercased title, then exact title, then Book ID.
func sortFixtureBrowseBooks(books []domain.MyBook) {
	sort.Slice(books, func(i, j int) bool {
		left, right := books[i].Book, books[j].Book
		leftTitle, rightTitle := strings.ToLower(left.Title), strings.ToLower(right.Title)
		if leftTitle != rightTitle {
			return leftTitle < rightTitle
		}
		if left.Title != right.Title {
			return left.Title < right.Title
		}
		return left.ID < right.ID
	})
}

// fixtureBrowsePage clamps caller-supplied pagination and returns the selected
// page, guarding the integer overflow the PostgreSQL store also guards.
func fixtureBrowsePage(books []domain.MyBook, offset, limit int) []domain.MyBook {
	if offset < 0 {
		offset = 0
	}
	if limit < 0 {
		limit = 0
	}
	if offset >= len(books) {
		return nil
	}
	end := offset + limit
	if end < offset || end > len(books) {
		end = len(books)
	}
	return books[offset:end]
}

func (s *Store) IsMetadataOnlyMyBook(_ context.Context, owner, bookID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, source := range s.books {
		if source.Source.OwnerID == owner && (source.Source.ID == bookID || source.BookID == bookID) {
			return false, nil
		}
	}
	for _, book := range s.myBooks {
		if book.Book.OwnerID == owner && book.Book.ID == bookID {
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) GetSourceMaterial(_ context.Context, o, id string) (domain.SourceMaterial, error) {
	for _, b := range s.books {
		if b.Source.ID == id && b.Source.OwnerID == o {
			return b.Source, nil
		}
	}
	return domain.SourceMaterial{}, errNotFound
}

// ListMyBooks returns no Books. My Books persistence is intentionally small in
// the browser fixture; these methods cover the learner-facing metadata controls
// without a database.
func (s *Store) ListMyBooks(context.Context, string) ([]domain.Book, error) { return nil, nil }

func (s *Store) GetBookCoverResource(_ context.Context, owner, bookID string) (domain.BookCoverResource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	books, err := s.myBooksForOwner(owner)
	if err != nil {
		return domain.BookCoverResource{}, err
	}
	for _, book := range books {
		if book.Book.ID == bookID && book.Cover.State == domain.BookCoverAvailable {
			return domain.BookCoverResource{OwnerID: owner, BookID: bookID, MediaType: "image/png", ContentHash: "fixture-cover-v1", Bytes: append([]byte(nil), fixtureCoverPNG...), Width: book.Cover.Width, Height: book.Cover.Height}, nil
		}
	}
	return domain.BookCoverResource{}, errNotFound
}

func (s *Store) GetActiveBookCoverResource(ctx context.Context, owner, bookID string) (domain.BookCoverResource, error) {
	return s.GetBookCoverResource(ctx, owner, bookID)
}

func (s *Store) GetBook(_ context.Context, owner, bookID string) (domain.Book, error) {
	for _, book := range s.myBooks {
		if book.Book.OwnerID == owner && book.Book.ID == bookID {
			return book.Book, nil
		}
	}
	for _, source := range s.books {
		if source.Source.OwnerID == owner && (source.Source.ID == bookID || source.BookID == bookID) {
			language, err := fixtureSourceBookLanguage(source)
			if err != nil {
				return domain.Book{}, err
			}
			return fixtureBookFromSource(owner, source, language), nil
		}
	}
	return domain.Book{}, errNotFound
}

// fixtureBookFromSource derives the Book a source entry identifies: the
// resolved Book ID prefers BookID over the source ID, the language is the
// source's canonical Book language, and the title falls back to the source
// title.
func fixtureBookFromSource(owner string, source domain.SourceMaterialSummary, language string) domain.Book {
	resolvedBookID := source.BookID
	if resolvedBookID == "" {
		resolvedBookID = source.Source.ID
	}
	title := source.BookTitle
	if title == "" {
		title = source.Source.Title
	}
	return domain.Book{ID: resolvedBookID, OwnerID: owner, Title: title, Author: source.BookAuthor, LanguageTag: language}
}

// CreateBook creates a To Read Book, as the PostgreSQL store does: My Books
// holds only chosen Books (ADR 0117), and a Book without a canonical Book
// language is refused (spec #3543).
func (s *Store) CreateBook(_ context.Context, book domain.Book) (domain.Book, error) {
	book.Title = strings.TrimSpace(book.Title)
	book.Author = strings.TrimSpace(book.Author)
	book.LanguageTag = strings.TrimSpace(book.LanguageTag)
	if err := book.Validate(); err != nil {
		return domain.Book{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	book.ID = fmt.Sprintf("fixture-metadata-%d", len(s.myBooks)+1)
	s.myBooks = append(s.myBooks, domain.MyBook{Book: book})
	return book, nil
}

// UpdateBookMetadata replaces a metadata-only Book's title, author and Book
// language, normalising its tag and refusing a Book the domain does not
// validate, matching the PostgreSQL store's checks. An acquired Book derives
// its metadata from its source, so it is not updated here.
func (s *Store) UpdateBookMetadata(_ context.Context, owner, bookID, title, author, languageTag string) (domain.Book, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.myBooks {
		book := &s.myBooks[i]
		if book.Book.OwnerID != owner || book.Book.ID != bookID {
			continue
		}
		candidate := book.Book
		candidate.Title, candidate.Author = strings.TrimSpace(title), strings.TrimSpace(author)
		candidate.LanguageTag = normalizeFixtureLanguage(languageTag)
		if err := candidate.Validate(); err != nil {
			return domain.Book{}, err
		}
		book.Book = candidate
		return candidate, nil
	}
	return domain.Book{}, errNotFound
}

// DeleteBooks drops the named Books and their analysis and preparation jobs
// from the fixture store's in-memory state. A browser scenario that needs a
// learner without those Books uses it.
func (s *Store) DeleteBooks(bookIDs ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	drop := make(map[string]struct{}, len(bookIDs))
	for _, bookID := range bookIDs {
		drop[bookID] = struct{}{}
	}
	s.books = slices.DeleteFunc(s.books, func(entry domain.SourceMaterialSummary) bool {
		if _, removed := drop[entry.BookID]; removed {
			return true
		}
		_, removed := drop[entry.Source.ID]
		return removed
	})
	s.myBooks = slices.DeleteFunc(s.myBooks, func(book domain.MyBook) bool {
		_, removed := drop[book.Book.ID]
		return removed
	})
	s.jobs = slices.DeleteFunc(s.jobs, func(job domain.AnalysisJob) bool {
		_, removed := drop[job.BookID]
		return removed
	})
	s.preparationJobs = slices.DeleteFunc(s.preparationJobs, func(job domain.BookPreparationJob) bool {
		_, removed := drop[job.BookID]
		return removed
	})
}

func (s *Store) ResolveBookByAlias(_ context.Context, owner, namespace, value string) (domain.Book, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, alias := range s.aliases {
		if alias.OwnerID == owner && alias.Namespace == namespace && alias.Value == value {
			books, err := s.myBooksForOwner(owner)
			if err != nil {
				return domain.Book{}, false, err
			}
			for _, book := range books {
				if book.Book.ID == alias.BookID {
					return book.Book, true, nil
				}
			}
		}
	}
	return domain.Book{}, false, nil
}

func (s *Store) AddBookAlias(context.Context, string, string, string, string, string) error {
	return nil
}

func (s *Store) LinkSourceToBook(context.Context, string, string, string) error { return nil }

// ResolveOrCreateBookForAcquisition returns the Book a connectionless source
// alias names or creates a To Read acquisition Book. Without an alias the
// identifier is not recorded, as in PostgreSQL, where ingest links the source
// after the Book exists.
func (s *Store) ResolveOrCreateBookForAcquisition(_ context.Context, owner, sourceIdentifier, language, title string) (string, error) {
	owner, sourceIdentifier, language, title = strings.TrimSpace(owner), strings.TrimSpace(sourceIdentifier), strings.TrimSpace(language), strings.TrimSpace(title)
	if owner == "" || sourceIdentifier == "" || language == "" || title == "" {
		return "", errors.New("fixtures: acquisition book identity is incomplete")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, alias := range s.aliases {
		if alias.OwnerID == owner && alias.Namespace == domain.NamespaceSourceIdentifier && alias.Value == sourceIdentifier {
			return alias.BookID, nil
		}
	}
	book := domain.Book{
		ID:                 fmt.Sprintf("fixture-acquisition-%d", len(s.myBooks)+1),
		OwnerID:            owner,
		Title:              title,
		MetadataProvenance: domain.MetadataProvenanceAcquisition,
		LanguageTag:        language,
	}
	s.myBooks = append(s.myBooks, domain.MyBook{Book: book})
	return book.ID, nil
}

func (s *Store) ResolveBookID(_ context.Context, owner, id string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bookID := s.fixtureBookID(owner, id)
	return bookID, bookID != "", nil
}

func (s *Store) fixtureBookExists(owner, bookID string) bool {
	return s.fixtureBookID(owner, bookID) != ""
}

func (s *Store) fixtureBookID(owner, id string) string {
	for _, source := range s.books {
		if source.Source.OwnerID == owner && (source.Source.ID == id || source.BookID == id) {
			if source.BookID != "" {
				return source.BookID
			}
			return source.Source.ID
		}
	}
	for _, book := range s.myBooks {
		if book.Book.OwnerID == owner && book.Book.ID == id {
			return book.Book.ID
		}
	}
	return ""
}

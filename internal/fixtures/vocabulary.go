package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// Vocabulary Browse scenarios put the Working desk into the degraded and
// Study-state states that the in-memory store cannot reach on its own. They
// are set only by the fixture server, for browser acceptance.
const (
	VocabularyBrowseScenarioDefault           = ""
	VocabularyBrowseScenarioNoAnalysis        = "no-analysis"
	VocabularyBrowseScenarioNoVocabulary      = "no-vocabulary"
	VocabularyBrowseScenarioCountsUpdating    = "counts-updating"
	VocabularyBrowseScenarioCountsUnavailable = "counts-unavailable"
)

// SetVocabularyBrowseScenario selects the Browse scenario for every later Browse
// read. The empty name restores the default fixture.
func (s *Store) SetVocabularyBrowseScenario(name string) error {
	switch name {
	case VocabularyBrowseScenarioDefault, VocabularyBrowseScenarioNoAnalysis, VocabularyBrowseScenarioNoVocabulary,
		VocabularyBrowseScenarioCountsUpdating, VocabularyBrowseScenarioCountsUnavailable:
	default:
		return fmt.Errorf("unknown vocabulary Browse scenario %q", name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.browseScenario = name
	return nil
}

func (s *Store) vocabularyBrowseScenario() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.browseScenario
}

// ListVocabularyBrowseBooks returns the learner's Books in one study language
// for the Vocabulary Book selector, including Books without a current completed
// analysis, ordered case-insensitively by title and then Book id.
func (s *Store) ListVocabularyBrowseBooks(_ context.Context, owner, language string) ([]domain.MyBook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	books, err := s.myBooksForOwner(owner)
	if err != nil {
		return nil, err
	}
	wanted := normalizeFixtureLanguage(language)
	if wanted == "" {
		return nil, nil
	}
	scenario := s.browseScenario
	options := make([]domain.MyBook, 0, len(books))
	for _, book := range books {
		if normalizeFixtureLanguage(book.Book.LanguageTag) != wanted {
			continue
		}
		if scenario == VocabularyBrowseScenarioNoAnalysis {
			book = fixtureBookWithoutCurrentAnalysis(book)
		}
		options = append(options, book)
	}
	sort.SliceStable(options, func(i, j int) bool {
		left, right := strings.ToLower(options[i].Book.Title), strings.ToLower(options[j].Book.Title)
		if left != right {
			return left < right
		}
		return options[i].Book.ID < options[j].Book.ID
	})
	return options, nil
}

// fixtureBookWithoutCurrentAnalysis strips a fixture Book's acquired analysis
// evidence for the No analysis scenario, without mutating the stored Book.
func fixtureBookWithoutCurrentAnalysis(book domain.MyBook) domain.MyBook {
	if book.Acquired == nil {
		return book
	}
	acquired := *book.Acquired
	acquired.Signals = notAnalyzedSignals
	book.Acquired = &acquired
	return book
}

// ListVocabularyBrowsePage provides representative browser-smoke rows for the
// default Current reading. It is fixture content, not simulated NLP output.
func (s *Store) ListVocabularyBrowsePage(ctx context.Context, owner, language string, query domain.VocabularyBrowseQuery) (domain.VocabularyBrowsePage, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	page := domain.VocabularyBrowsePage{
		Page: query.Page, SelectedBooks: query.BookIDs,
		StudyStateCounts: fixtureVocabularyStudyStateCounts(nil),
	}
	page.CurrentBookID = query.CurrentBookID
	scenario := s.vocabularyBrowseScenario()
	if query.CurrentBookID != "" {
		if query.Upcoming && query.CurrentBookID != BookID {
			// Coming up from the Vocabulary view reads the selected Book's
			// fixture options; other Current reading requests keep the Book
			// detail fixture's single-Book contract.
			if len(query.BookIDs) == 0 {
				query.BookIDs = []string{query.CurrentBookID}
			}
			return s.libraryVocabularyBrowsePage(ctx, owner, language, query, page, scenario)
		}
		return s.fixtureBookVocabularyBrowsePage(owner, language, query, page, scenario)
	}
	return s.libraryVocabularyBrowsePage(ctx, owner, language, query, page, scenario)
}

// fixtureBookVocabularyBrowsePage serves the Book detail word list for the
// single fixture Book; another current Book keeps its empty page.
func (s *Store) fixtureBookVocabularyBrowsePage(owner, language string, query domain.VocabularyBrowseQuery, page domain.VocabularyBrowsePage, scenario string) (domain.VocabularyBrowsePage, error) {
	if query.CurrentBookID != BookID {
		return page, nil
	}
	page.Books = []domain.VocabularyBrowseBook{{ID: BookID, Title: "Der lange Weg nach Hause", HasCurrentAnalysis: true, HasVocabularyEvidence: true}}
	page.AnalyzedBooks = 1
	page.CorpusRevision = "fixture-current-reading-vocabulary-v1"
	if fixtureVocabularyBrowseScenario(&page, scenario) {
		return page, nil
	}
	if query.Prefix == "paging" {
		return fixtureVocabularyBrowsePaging(page, query), nil
	}
	return s.fixtureVocabularyBrowsePageRows(owner, language, query, fixtureVocabularyBrowseRows(), page, false), nil
}

// libraryVocabularyBrowsePage serves the all-Books or selected-Books Corpus
// Vocabulary list, describing the scope's Books and their analysis status.
func (s *Store) libraryVocabularyBrowsePage(ctx context.Context, owner, language string, query domain.VocabularyBrowseQuery, page domain.VocabularyBrowsePage, scenario string) (domain.VocabularyBrowsePage, error) {
	options, err := s.ListVocabularyBrowseBooks(ctx, owner, language)
	if err != nil {
		return page, err
	}
	scope := fixtureVocabularyBrowseScope(options, query.BookIDs)
	page.Books, page.AnalyzedBooks = fixtureVocabularyBrowseBookStatuses(scope)
	page.BooksWithoutCurrentAnalysis = int64(len(page.Books)) - page.AnalyzedBooks
	page.CorpusRevision = "fixture-current-reading-vocabulary-v1"
	if fixtureVocabularyBrowseScenario(&page, scenario) {
		return page, nil
	}
	if query.Prefix == "paging" {
		return fixtureVocabularyBrowsePaging(page, query), nil
	}
	rows := fixtureVocabularyBrowseRowsForScope(
		fixtureVocabularyAnalyzedBookIDs(options),
		fixtureVocabularyAnalyzedBookIDs(scope),
	)
	return s.fixtureVocabularyBrowsePageRows(owner, language, query, rows, page, true), nil
}

// fixtureVocabularyAnalyzedBookIDs lists the analyzed Books among options.
func fixtureVocabularyAnalyzedBookIDs(options []domain.MyBook) []string {
	ids := make([]string, 0, len(options))
	for _, option := range options {
		if fixtureBookHasCurrentAnalysis(option) {
			ids = append(ids, option.Book.ID)
		}
	}
	return ids
}

// fixtureVocabularyBrowseScope narrows the title-ordered options to the
// selected Book ids, preserving their order.
func fixtureVocabularyBrowseScope(options []domain.MyBook, selected []string) []domain.MyBook {
	if len(selected) == 0 {
		return options
	}
	wanted := make(map[string]struct{}, len(selected))
	for _, id := range selected {
		wanted[id] = struct{}{}
	}
	scope := make([]domain.MyBook, 0, len(selected))
	for _, option := range options {
		if _, ok := wanted[option.Book.ID]; ok {
			scope = append(scope, option)
		}
	}
	return scope
}

// fixtureVocabularyBrowseBookStatuses describes each scoped Book and counts
// the analyzed ones.
func fixtureVocabularyBrowseBookStatuses(scope []domain.MyBook) ([]domain.VocabularyBrowseBook, int64) {
	books := make([]domain.VocabularyBrowseBook, 0, len(scope))
	var analyzed int64
	for _, option := range scope {
		hasAnalysis := fixtureBookHasCurrentAnalysis(option)
		books = append(books, domain.VocabularyBrowseBook{
			ID: option.Book.ID, Title: option.Book.Title, HasCurrentAnalysis: hasAnalysis, HasVocabularyEvidence: hasAnalysis,
		})
		if hasAnalysis {
			analyzed++
		}
	}
	return books, analyzed
}

// fixtureVocabularyBrowsePageRows applies the fixture filters, paging and
// reading marks to the selected rows. The library views sort the rows by the
// requested order before filtering, paging and Coming up's own order.
func (s *Store) fixtureVocabularyBrowsePageRows(owner, language string, query domain.VocabularyBrowseQuery, rows []domain.VocabularyBrowseRow, page domain.VocabularyBrowsePage, sortRows bool) domain.VocabularyBrowsePage {
	marked := s.markDiscardedVocabularyRows(owner, language, rows)
	page.StudyStateCounts = fixtureVocabularyStudyStateCounts(marked)
	if sortRows {
		marked = fixtureVocabularySortedRows(marked, query.Sort)
	}
	total, inventoryTotal, scopedInventoryTotal, filtered := fixtureVocabularyBrowseFilteredRows(marked, query)
	page.Total, page.InventoryTotal, page.ScopedInventoryTotal = total, inventoryTotal, scopedInventoryTotal
	pageSize := int(domain.VocabularyBrowsePageSize)
	lastPage := max(1, (int(total)+pageSize-1)/pageSize)
	if page.Page > lastPage {
		page.Page = lastPage
	}
	start := min((page.Page-1)*pageSize, len(filtered))
	end := min(start+pageSize, len(filtered))
	page.Rows = filtered[start:end]
	bookIDs := fixtureVocabularyMarkBookIDs(query, page)
	fixtureApplyLookedUpBookScope(bookIDs, &page)
	s.markEncounteredWords(owner, language, bookIDs, &page)
	return page
}

// fixtureVocabularyMarkBookIDs is the Books whose reading marks the fixture
// Vocabulary rows show: the one Book whose word list is open, the selected
// Books, or with no selection every analyzed Book in the scope.
func fixtureVocabularyMarkBookIDs(query domain.VocabularyBrowseQuery, page domain.VocabularyBrowsePage) []string {
	if query.CurrentBookID != "" {
		return []string{query.CurrentBookID}
	}
	if len(query.BookIDs) > 0 {
		return query.BookIDs
	}
	books := make([]string, 0, len(page.Books))
	for _, book := range page.Books {
		if book.HasCurrentAnalysis {
			books = append(books, book.ID)
		}
	}
	return books
}

// fixtureApplyLookedUpBookScope keeps the fixture's seeded Lookup mark only
// when the fixture Book whose word list carries it is in scope.
func fixtureApplyLookedUpBookScope(bookIDs []string, page *domain.VocabularyBrowsePage) {
	if slices.Contains(bookIDs, BookID) {
		return
	}
	for i := range page.Rows {
		page.Rows[i].LookedUpCount = 0
	}
}

// fixtureBookHasCurrentAnalysis reports whether the fixture Book's evidence
// classifies as a current completed analysis.
func fixtureBookHasCurrentAnalysis(book domain.MyBook) bool {
	classification := book.Classification()
	return classification.AnalysisInEffect() && classification.Evidence == domain.BookAnalyzed
}

// fixtureVocabularyBookWords is the per-Book vocabulary backing the library
// views: each Book's identity occurrences, Study state and the fixture Book's
// looked-up seed. The 23 paging words live in another analyzed Book so the
// all-Books list pages while a single-Book selection stays small.
type fixtureVocabularyBookWord struct {
	CanonicalLemma string
	UPOS           domain.UPOS
	Occurrences    int64
	StudyState     domain.VocabularyStudyState
	LookedUpCount  int64
}

func fixtureVocabularyBookWords() map[string][]fixtureVocabularyBookWord {
	paging := make([]fixtureVocabularyBookWord, 0, 23)
	for i := range 23 {
		paging = append(paging, fixtureVocabularyBookWord{
			CanonicalLemma: fmt.Sprintf("paging%02d", i), UPOS: "NOUN", Occurrences: 1,
			StudyState: domain.VocabularyStudyNotIntroduced,
		})
	}
	return map[string][]fixtureVocabularyBookWord{
		BookID: {
			{CanonicalLemma: "gehen", UPOS: "VERB", Occurrences: 3, StudyState: domain.VocabularyStudyNotIntroduced},
			{CanonicalLemma: "haus", UPOS: "NOUN", Occurrences: 2, StudyState: domain.VocabularyStudyMature},
			{CanonicalLemma: "lesen", UPOS: "VERB", Occurrences: 2, StudyState: domain.VocabularyStudyInStudy, LookedUpCount: 3},
		},
		routeMatchBookID: {
			{CanonicalLemma: "gehen", UPOS: "VERB", Occurrences: 5, StudyState: domain.VocabularyStudyNotIntroduced},
			{CanonicalLemma: "haus", UPOS: "NOUN", Occurrences: 1, StudyState: domain.VocabularyStudyMature},
			{CanonicalLemma: "lesen", UPOS: "VERB", Occurrences: 3, StudyState: domain.VocabularyStudyInStudy, LookedUpCount: 3},
		},
		LemmaFlagBookID: {
			{CanonicalLemma: "lesen", UPOS: "VERB", Occurrences: 1, StudyState: domain.VocabularyStudyInStudy},
		},
		routeDiffersBookID: paging,
	}
}

type fixtureVocabularyRowIdentity struct {
	lemma, upos string
}

// fixtureVocabularyBrowseRowsForScope computes the Vocabulary rows for the
// selected analyzed Books: "In selected Books" sums only those Books, "All
// Books" sums every analyzed Book in the language, and "Books" counts the
// selected Books that contain the word.
func fixtureVocabularyBrowseRowsForScope(allBooks, selectedBooks []string) []domain.VocabularyBrowseRow {
	bookWords := fixtureVocabularyBookWords()
	type aggregate struct {
		row                 domain.VocabularyBrowseRow
		allOccurrences      int64
		selectedOccurrences int64
		selectedBooks       int64
	}
	selected := make(map[fixtureVocabularyRowIdentity]*aggregate)
	order := make([]fixtureVocabularyRowIdentity, 0)
	for _, bookID := range selectedBooks {
		for _, word := range bookWords[bookID] {
			key := fixtureVocabularyRowIdentity{lemma: word.CanonicalLemma, upos: string(word.UPOS)}
			entry, ok := selected[key]
			if !ok {
				entry = &aggregate{row: domain.VocabularyBrowseRow{
					CanonicalLemma: word.CanonicalLemma, UPOS: word.UPOS,
					StudyState: word.StudyState, LookedUpCount: word.LookedUpCount,
				}}
				selected[key] = entry
				order = append(order, key)
			}
			entry.selectedOccurrences += word.Occurrences
			entry.row.LookedUpCount = max(entry.row.LookedUpCount, word.LookedUpCount)
			entry.selectedBooks++
		}
	}
	for _, bookID := range allBooks {
		for _, word := range bookWords[bookID] {
			entry, ok := selected[fixtureVocabularyRowIdentity{lemma: word.CanonicalLemma, upos: string(word.UPOS)}]
			if !ok {
				continue
			}
			entry.allOccurrences += word.Occurrences
		}
	}
	rows := make([]domain.VocabularyBrowseRow, 0, len(order))
	for _, key := range order {
		entry := selected[key]
		entry.row.OccurrenceCount = entry.selectedOccurrences
		entry.row.AcrossBooksOccurrenceCount = entry.allOccurrences
		entry.row.BookCount = entry.selectedBooks
		rows = append(rows, entry.row)
	}
	return rows
}

// fixtureVocabularySortedRows orders rows by the requested Vocabulary sort
// with the spec's tie order: lemma, part of speech, then discriminator.
func fixtureVocabularySortedRows(rows []domain.VocabularyBrowseRow, order string) []domain.VocabularyBrowseRow {
	sorted := append([]domain.VocabularyBrowseRow(nil), rows...)
	slices.SortStableFunc(sorted, func(left, right domain.VocabularyBrowseRow) int {
		if c := cmp.Compare(fixtureVocabularySortRank(right, order), fixtureVocabularySortRank(left, order)); c != 0 {
			return c
		}
		if c := cmp.Compare(left.CanonicalLemma, right.CanonicalLemma); c != 0 {
			return c
		}
		if c := cmp.Compare(string(left.UPOS), string(right.UPOS)); c != 0 {
			return c
		}
		return cmp.Compare(left.LexicalDiscriminator, right.LexicalDiscriminator)
	})
	return sorted
}

// fixtureVocabularySortRank is the descending primary key of one row for the
// chosen order; every order shares the lemma, part of speech and discriminator
// tie order.
func fixtureVocabularySortRank(row domain.VocabularyBrowseRow, order string) int64 {
	switch order {
	case "books":
		return row.BookCount
	case "lemma":
		return 0
	default:
		return row.OccurrenceCount
	}
}

// markEncounteredWords sets the seeded Encounter count of each row from the
// asked-for Books' Reading, as the Postgres reader marks a page.
func (s *Store) markEncounteredWords(owner, language string, bookIDs []string, page *domain.VocabularyBrowsePage) {
	counts := s.encounterCountsForBooks(owner, language, bookIDs)
	for i := range page.Rows {
		row := &page.Rows[i]
		row.EncounterCount = counts[domain.LookupIdentity{
			Language: language, CanonicalLemma: row.CanonicalLemma, UPOS: row.UPOS, LexicalDiscriminator: row.LexicalDiscriminator,
		}]
	}
}

// fixtureVocabularyBrowseScenario applies a named Browse scenario to the page
// and reports whether it replaces the ordinary rows.
func fixtureVocabularyBrowseScenario(page *domain.VocabularyBrowsePage, scenario string) bool {
	switch scenario {
	case VocabularyBrowseScenarioNoAnalysis:
		for i := range page.Books {
			page.Books[i].HasCurrentAnalysis, page.Books[i].HasVocabularyEvidence = false, false
		}
		page.BooksWithoutCurrentAnalysis = int64(len(page.Books))
		page.AnalyzedBooks = 0
	case VocabularyBrowseScenarioNoVocabulary:
		for i := range page.Books {
			page.Books[i].HasVocabularyEvidence = false
		}
	case VocabularyBrowseScenarioCountsUpdating:
		page.BrowseCountsUpdating = true
	case VocabularyBrowseScenarioCountsUnavailable:
		page.BrowseCountsUnavailable = true
	default:
		return false
	}
	return true
}

// fixtureVocabularyBrowsePaging serves the deliberately multi-page fixture the
// browser interaction checks page through.
func fixtureVocabularyBrowsePaging(page domain.VocabularyBrowsePage, query domain.VocabularyBrowseQuery) domain.VocabularyBrowsePage {
	all := make([]domain.VocabularyBrowseRow, 0, 26)
	for i := range 26 {
		all = append(all, domain.VocabularyBrowseRow{CanonicalLemma: fmt.Sprintf("paging%02d", i), UPOS: "NOUN", OccurrenceCount: 1, AcrossBooksOccurrenceCount: 1})
	}
	page.StudyStateCounts = fixtureVocabularyStudyStateCounts(all)
	if query.Upcoming {
		total, inventoryTotal, scopedInventoryTotal, filtered := fixtureVocabularyBrowseFilteredRows(all, query)
		page.Total, page.InventoryTotal, page.ScopedInventoryTotal = total, inventoryTotal, scopedInventoryTotal
		pageSize := int64(domain.VocabularyBrowsePageSize)
		lastPage := max(1, int((total+pageSize-1)/pageSize))
		page.Page = min(page.Page, lastPage)
		start := (page.Page - 1) * domain.VocabularyBrowsePageSize
		end := min(start+domain.VocabularyBrowsePageSize, len(filtered))
		if start > len(filtered) {
			start = len(filtered)
		}
		page.Rows = filtered[start:end]
		return page
	}
	page.Total, page.InventoryTotal, page.ScopedInventoryTotal = 26, 26, 26
	page.Page = min(page.Page, 2)
	start := (page.Page - 1) * domain.VocabularyBrowsePageSize
	page.Rows = all[start:min(start+domain.VocabularyBrowsePageSize, 26)]
	return page
}

// fixtureVocabularyStudyStateCounts counts the given rows by Study state, with
// every state present and an unknown state treated as Not yet introduced.
func fixtureVocabularyStudyStateCounts(rows []domain.VocabularyBrowseRow) map[domain.VocabularyStudyState]int64 {
	counts := map[domain.VocabularyStudyState]int64{
		domain.VocabularyStudyNotIntroduced: 0,
		domain.VocabularyStudyInStudy:       0,
		domain.VocabularyStudyMature:        0,
		domain.VocabularyStudyMarkedKnown:   0,
		domain.VocabularyStudyDiscarded:     0,
	}
	for _, row := range rows {
		state := row.StudyState
		switch state {
		case domain.VocabularyStudyNotIntroduced, domain.VocabularyStudyInStudy, domain.VocabularyStudyMature, domain.VocabularyStudyMarkedKnown, domain.VocabularyStudyDiscarded:
		default:
			state = domain.VocabularyStudyNotIntroduced
		}
		counts[state]++
	}
	return counts
}

// fixtureVocabularyBrowseRows returns the representative rows with mixed Study
// states so browser acceptance can read each label. "lesen" is one the learner
// looked up three times.
func fixtureVocabularyBrowseRows() []domain.VocabularyBrowseRow {
	return []domain.VocabularyBrowseRow{
		{CanonicalLemma: "gehen", UPOS: "VERB", OccurrenceCount: 5, AcrossBooksOccurrenceCount: 8, BookCount: 2, StudyState: domain.VocabularyStudyNotIntroduced},
		{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 2, AcrossBooksOccurrenceCount: 2, BookCount: 1, StudyState: domain.VocabularyStudyMature},
		{CanonicalLemma: "lesen", UPOS: "VERB", OccurrenceCount: 3, AcrossBooksOccurrenceCount: 3, BookCount: 1, StudyState: domain.VocabularyStudyInStudy, LookedUpCount: 3},
	}
}

// fixtureVocabularyBrowseFilteredRows applies the prefix, Study state and
// Coming up filters and returns the totals it drives alongside the surviving
// rows.
func fixtureVocabularyBrowseFilteredRows(rows []domain.VocabularyBrowseRow, query domain.VocabularyBrowseQuery) (total, inventoryTotal, scopedInventoryTotal int64, filtered []domain.VocabularyBrowseRow) {
	inventoryTotal = int64(len(rows))
	rows = fixtureVocabularyBrowsePrefixRows(rows, query.Prefix)
	rows = fixtureVocabularyBrowseStateRows(rows, query.StudyState)
	rows = fixtureVocabularyBrowseUPOSRows(rows, query.UPOS)
	if query.Upcoming {
		rows = fixtureVocabularyBrowseUpcomingRows(rows)
	}
	return int64(len(rows)), inventoryTotal, inventoryTotal, rows
}

func fixtureVocabularyBrowseUPOSRows(rows []domain.VocabularyBrowseRow, upos []string) []domain.VocabularyBrowseRow {
	if len(upos) == 0 {
		return rows
	}
	allowed := make(map[string]bool, len(upos))
	for _, value := range upos {
		allowed[value] = true
	}
	filtered := make([]domain.VocabularyBrowseRow, 0, len(rows))
	for _, row := range rows {
		if allowed[string(row.UPOS)] {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

func fixtureVocabularyBrowsePrefixRows(rows []domain.VocabularyBrowseRow, raw string) []domain.VocabularyBrowseRow {
	prefix := strings.ToLower(strings.TrimSpace(raw))
	if prefix == "" {
		return rows
	}
	filtered := make([]domain.VocabularyBrowseRow, 0, len(rows))
	for _, row := range rows {
		if strings.HasPrefix(strings.ToLower(row.CanonicalLemma), prefix) {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

func fixtureVocabularyBrowseStateRows(rows []domain.VocabularyBrowseRow, state domain.VocabularyStudyState) []domain.VocabularyBrowseRow {
	if state == "" {
		return rows
	}
	filtered := make([]domain.VocabularyBrowseRow, 0, len(rows))
	for _, row := range rows {
		if row.StudyState == state {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

// fixtureVocabularyBrowseUpcomingRows keeps the fixture Book's words that come
// up, sets their counts and orders them by count then earliest first occurrence.
func fixtureVocabularyBrowseUpcomingRows(rows []domain.VocabularyBrowseRow) []domain.VocabularyBrowseRow {
	kept := make([]domain.UpcomingBrowseRow, 0, len(rows))
	for _, row := range rows {
		count, first := fixtureUpcomingOf(row)
		if count < 1 {
			continue
		}
		row.UpcomingCount = int64(count)
		kept = append(kept, domain.UpcomingBrowseRow{Row: row, First: first})
	}
	domain.SortUpcomingBrowseRows(kept)
	filtered := make([]domain.VocabularyBrowseRow, len(kept))
	for i := range kept {
		filtered[i] = kept[i].Row
	}
	return filtered
}

// fixtureUpcomingOf returns the fixture Book's upcoming count and earliest
// first-occurrence index for one identity. lesen comes up most and haus soonest,
// while gehen is not in the upcoming text; the paging rows exercise a tie broken
// by first occurrence.
func fixtureUpcomingOf(row domain.VocabularyBrowseRow) (count, first int) {
	if row.LexicalDiscriminator != "" {
		return 0, 0
	}
	key := strings.ToLower(row.CanonicalLemma) + "|" + strings.ToUpper(string(row.UPOS))
	switch key {
	case "lesen|VERB":
		return 3, 5
	case "haus|NOUN":
		return 2, 1
	case "paging02|NOUN":
		return 3, 2
	case "paging00|NOUN":
		return 2, 1
	case "paging01|NOUN":
		return 2, 0
	case "paging03|NOUN":
		return 1, 3
	default:
		return 0, 0
	}
}

// ListVocabularyConcordance serves deterministic synthetic evidence so browser
// smoke tests can exercise KWIC presentation without PostgreSQL or NLP.
func (s *Store) ListVocabularyConcordance(ctx context.Context, owner, language string, query domain.ConcordanceLookup) (domain.ConcordanceResult, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	result := domain.ConcordanceResult{Page: query.Page, HasPrevious: query.Page > 1}
	if query.Revision == "fixture-stale-revision" {
		result.Stale = true
		return result, nil
	}
	switch query.Term {
	case "fixture-server-error":
		return domain.ConcordanceResult{}, errors.New("fixture Concordance server error")
	case "fixture-server-timeout":
		return domain.ConcordanceResult{}, context.DeadlineExceeded
	}
	if strings.EqualFold(strings.TrimSpace(query.Term), "fixture-books") {
		return fixtureMultiBookConcordance(result), nil
	}
	if strings.EqualFold(strings.TrimSpace(query.Term), "krieg") {
		return fixtureFormsConcordance(result, query), nil
	}
	if strings.EqualFold(strings.TrimSpace(query.Term), "fixture-whole-line") {
		return fixtureWholeLineConcordance(result), nil
	}
	if strings.EqualFold(strings.TrimSpace(query.Term), "fixture-poetry") {
		return fixturePoetryConcordance(result), nil
	}
	if strings.EqualFold(strings.TrimSpace(query.Term), "fixture-syntax") {
		return fixtureSyntaxConcordance(result), nil
	}
	if query.Match == domain.ConcordanceMatchConstruction {
		return fixtureConstructionConcordance(result, query), nil
	}
	lemma := strings.ToLower(strings.TrimSpace(query.Term))
	// Mirror the persisted lookup: an evidenced effective lemma wins and
	// expands its forms; any other term matches only that source form.
	result.Match, result.Term = fixtureConcordanceMatch(query.Match, lemma), lemma
	if query.Priority == BookID {
		// The fixture corpus is a single Book, so a captured priority always matches.
		result.PriorityBookID, result.PriorityTitle = BookID, "Der lange Weg nach Hause"
		result.PriorityState = domain.ConcordancePriorityMatches
	}
	matches := fixtureConcordanceMatches(result.Match, lemma, query.UPOS)
	if query.ReadByYou {
		matches = s.readByYouMatches(ctx, owner, language, matches)
	}
	fixtureConcordancePage(&result, matches, query.Page)
	s.attachConcordanceEncounters(ctx, owner, language, &result, query.OmitLookupCounts)
	return result, nil
}

// readByYouMatches keeps the occurrences the seeded Encounters met, as the
// persisted reader keeps the occurrences a counting Read span showed, and
// before paging so the page and its next link see the filtered set.
func (s *Store) readByYouMatches(ctx context.Context, owner, language string, occurrences []domain.ConcordanceResultOccurrence) []domain.ConcordanceResultOccurrence {
	if len(occurrences) == 0 {
		return nil
	}
	stats, err := s.IdentityEncounters(ctx, owner, fixtureConcordanceIdentities(language, occurrences))
	if err != nil {
		return nil
	}
	met := make([]domain.ConcordanceResultOccurrence, 0, len(occurrences))
	for _, occurrence := range occurrences {
		stat := stats[fixtureConcordanceIdentity(language, occurrence)]
		if _, ok := stat.OccurrenceLast[domain.EncounterOccurrenceKey{
			BookID: occurrence.BookID, UnitID: occurrence.UnitID,
			Start: occurrence.UnitStartOffset, End: occurrence.UnitEndOffset,
		}]; ok {
			met = append(met, occurrence)
		}
	}
	return met
}

// attachConcordanceEncounters sets the seeded last-met markers on every
// occurrence, and the seeded summary on a lemma result, as the Postgres reader
// does. A form or construction result shows no summary. omitLookupCounts skips
// the seeded Lookup total, as Study's reads do (ADR 0194 §1, §5).
func (s *Store) attachConcordanceEncounters(ctx context.Context, owner, language string, result *domain.ConcordanceResult, omitLookupCounts bool) {
	if len(result.Occurrences) == 0 {
		return
	}
	stats, err := s.IdentityEncounters(ctx, owner, fixtureConcordanceIdentities(language, result.Occurrences))
	if err != nil {
		return
	}
	seen := make(map[domain.LookupIdentity]struct{}, len(stats))
	for i := range result.Occurrences {
		occurrence := &result.Occurrences[i]
		identity := fixtureConcordanceIdentity(language, *occurrence)
		stat, met := stats[identity]
		if !met {
			continue
		}
		markSeededOccurrenceMet(occurrence, stat)
		if result.Match != domain.ConcordanceMatchLemma {
			continue
		}
		if _, added := seen[identity]; added || stat.Count == 0 {
			continue
		}
		seen[identity] = struct{}{}
		var lookups int64
		if !omitLookupCounts {
			lookups = s.concordanceLookupTotal(owner, identity)
		}
		result.EncounterSummaries = append(result.EncounterSummaries, domain.ConcordanceEncounterSummary{
			Identity: identity, Count: stat.Count, BookCount: stat.BookCount,
			First: stat.First, Last: stat.Last, Lookups: lookups,
		})
	}
}

// fixtureConcordanceIdentity is the effective identity an occurrence renders.
func fixtureConcordanceIdentity(language string, occurrence domain.ConcordanceResultOccurrence) domain.LookupIdentity {
	return domain.LookupIdentity{Language: language, CanonicalLemma: occurrence.EffectiveLemma, UPOS: occurrence.UPOS}
}

// fixtureConcordanceIdentities lists the occurrences' identities, once each, in
// page order.
func fixtureConcordanceIdentities(language string, occurrences []domain.ConcordanceResultOccurrence) []domain.LookupIdentity {
	identities := make([]domain.LookupIdentity, 0, len(occurrences))
	requested := make(map[domain.LookupIdentity]struct{}, len(occurrences))
	for _, occurrence := range occurrences {
		identity := fixtureConcordanceIdentity(language, occurrence)
		if _, ok := requested[identity]; ok {
			continue
		}
		requested[identity] = struct{}{}
		identities = append(identities, identity)
	}
	return identities
}

// markSeededOccurrenceMet sets when the seeded Encounters last met the
// occurrence, when they did.
func markSeededOccurrenceMet(occurrence *domain.ConcordanceResultOccurrence, stat domain.EncounterStats) {
	if last, ok := stat.OccurrenceLast[domain.EncounterOccurrenceKey{
		BookID: occurrence.BookID, UnitID: occurrence.UnitID, Start: occurrence.UnitStartOffset, End: occurrence.UnitEndOffset,
	}]; ok {
		occurrence.LastMet = last
	}
}

// fixtureConcordanceMatch applies the supplied interpretation, recognizing the
// fixture's evidenced lemmas as lemma matches when none is supplied.
func fixtureConcordanceMatch(supplied, lemma string) string {
	if supplied != "" {
		return supplied
	}
	if lemma == "haus" || lemma == "heim" || lemma == "gewissen" {
		return domain.ConcordanceMatchLemma
	}
	return domain.ConcordanceMatchForm
}

// fixtureConcordanceMatches returns the synthetic occurrences the applied
// interpretation selects, skipping the deliberately excluded row.
func fixtureConcordanceMatches(match, lemma string, upos domain.UPOS) []domain.ConcordanceResultOccurrence {
	if lemma == "gewissen" {
		return fixtureReadByYouMatches()
	}
	fixtureRows := []domain.ConcordanceResultOccurrence{
		fixtureConcordanceOccurrence("heim", true, false),
		fixtureConcordanceOccurrence("haus", false, true),
		fixtureConcordanceOccurrence("haus", false, false),
	}
	for i := 3; i < 28; i++ {
		fixtureRows = append(fixtureRows, fixtureConcordanceOccurrence("haus", false, false))
	}
	var matches []domain.ConcordanceResultOccurrence
	for i, occurrence := range fixtureRows {
		// Each synthetic row represents a distinct sentence occurrence; keep IDs
		// unique just as the persisted corpus query does.
		occurrence.SentenceOrdinal = int64(i)
		if fixtureConcordanceRowMatched(occurrence, match, lemma, upos) {
			matches = append(matches, occurrence)
		}
	}
	return matches
}

// fixtureReadByYouMatches returns one occurrence per row: 27 of the 30 the
// scenario's Read spans met, so Read by you narrows the set and still pages.
// The last three are read nowhere.
func fixtureReadByYouMatches() []domain.ConcordanceResultOccurrence {
	occurrences := make([]domain.ConcordanceResultOccurrence, 0, fixtureReadByYouTotal)
	for i := range fixtureReadByYouTotal {
		occurrence := fixtureConcordanceOccurrence("gewissen", false, false)
		occurrence.Surface = "Gewissen"
		occurrence.SentenceText = "Das Gewissen meldet sich."
		occurrence.SentenceStartOffset = 4
		occurrence.SentenceEndOffset = 12
		// Every row is its own occurrence, so a seeded Read span marks the row
		// it covers and not the others.
		occurrence.UnitStartOffset = int64(fixtureReadByYouFirstStart + i*fixtureReadByYouStride)
		occurrence.UnitEndOffset = occurrence.UnitStartOffset + 8
		// The fixture sentence study serves ordinals up to 27, so the last rows
		// reuse the early sentences.
		occurrence.SentenceOrdinal = int64(i % 27)
		occurrence.TokenOrdinal = int64(i)
		occurrences = append(occurrences, occurrence)
	}
	return occurrences
}

// fixtureReadByYouTotal, fixtureReadByYouMet and the occurrence keys below seed
// the Read by you browser scenario: 27 of 30 occurrences were met.
const (
	fixtureReadByYouTotal      = 30
	fixtureReadByYouMet        = 27
	fixtureReadByYouFirstStart = 4
	fixtureReadByYouStride     = 10
)

// ReadByYouFixtureEncounter is the Encounter history of the Read by you browser
// scenario: the first fixtureReadByYouMet occurrences were met at last, and the
// rest of fixtureReadByYouMatches was read nowhere. The caller sets First.
func ReadByYouFixtureEncounter(last time.Time) SeededEncounter {
	occurrences := make([]SeededEncounterOccurrence, 0, fixtureReadByYouMet)
	for i := range fixtureReadByYouMet {
		start := int64(fixtureReadByYouFirstStart + i*fixtureReadByYouStride)
		occurrences = append(occurrences, SeededEncounterOccurrence{
			UnitID: "fixture-concordance-unit", Start: start, End: start + 8, Last: last,
		})
	}
	return SeededEncounter{CanonicalLemma: "gewissen", UPOS: "NOUN", Count: fixtureReadByYouMet, Last: last, Occurrences: occurrences}
}

// fixtureConcordanceRowMatched reports whether one occurrence fits the applied
// interpretation and requested part of speech.
func fixtureConcordanceRowMatched(occurrence domain.ConcordanceResultOccurrence, match, lemma string, upos domain.UPOS) bool {
	if occurrence.Excluded {
		return false
	}
	switch match {
	case domain.ConcordanceMatchLemma:
		return lemma == occurrence.EffectiveLemma && (upos == "" || upos == occurrence.UPOS)
	case domain.ConcordanceMatchForm:
		return lemma == strings.ToLower(occurrence.Surface)
	}
	return false
}

// fixtureConcordancePage pages the matches onto result.
func fixtureConcordancePage(result *domain.ConcordanceResult, matches []domain.ConcordanceResultOccurrence, page int) {
	const pageSize = 25
	start := (page - 1) * pageSize
	if start >= len(matches) {
		return
	}
	end := min(start+pageSize, len(matches))
	result.HasNext = end < len(matches)
	result.Occurrences = matches[start:end]
}

func (s *Store) GetVocabularySentenceStudy(_ context.Context, _, book, _, _, unit string, sentence, target int64, targetSurface string) (domain.SentenceStudy, error) {
	if (book != BookID && book != LemmaFlagBookID && !strings.HasPrefix(book, "fixture-kwic-")) || sentence < 0 || sentence > 27 {
		return domain.SentenceStudy{}, errors.New("sentence study not found")
	}
	switch unit {
	case "fixture-concordance-unit", "fixture-concordance-whole-line-unit":
	case "fixture-poetry-unit":
		return fixturePoetryStudy(book, sentence, target, targetSurface), nil
	case "fixture-stage-unit":
		return fixtureStageStudy(book, sentence, target, targetSurface), nil
	case fixtureSyntaxUnit:
		return fixtureSyntaxStudy(book, sentence, target, targetSurface), nil
	case fixtureSyntaxLongUnit:
		return fixtureSyntaxLongStudy(book, sentence, target, targetSurface), nil
	default:
		return domain.SentenceStudy{}, errors.New("sentence study not found")
	}
	study := fixtureSentenceStudy(book, sentence, target, targetSurface)
	if unit == "fixture-concordance-whole-line-unit" {
		// The stored sentence bounds disagree with the immutable unit text, so
		// the reader withholds the morphology line and opens the text
		// alternative by default.
		study.UnitText = "Ganz anderer gespeicherter Text."
		study.SentenceEndOffset = 4
	}
	return study, nil
}

// fixtureSentenceStudy builds the default, fully aligned fixture sentence so
// every sentence-study scenario starts from the same evidence.
func fixtureSentenceStudy(book string, sentence, target int64, targetSurface string) domain.SentenceStudy {
	return domain.SentenceStudy{
		BookID: book, BookTitle: "Der lange Weg nach Hause", ChapterTitle: "Kapitel 1", TargetSurface: targetSurface,
		SentenceText: "Das Haus sieht gut aus.", UnitText: "Das Haus sieht gut aus.",
		SentenceStartOffset: 0, SentenceEndOffset: 23, SentenceOrdinal: sentence, TargetOrdinal: target,
		Tokens: []domain.SentenceStudyToken{
			{Surface: "Das", RawLemma: "der", EffectiveLemma: "der", UPOS: "DET", Dependency: "det", HeadOrdinal: 2, HeadSurface: "sieht", Ordinal: 0, StartOffset: 0, EndOffset: 3, Morphology: map[string]string{"Case": "Nom", "Gender": "Neut", "Number": "Sing"}},
			{Surface: "Haus", RawLemma: "haus", EffectiveLemma: "heim", UPOS: "NOUN", Dependency: "obj", HeadOrdinal: 2, HeadSurface: "sieht", Ordinal: 1, Corrected: true, StartOffset: 4, EndOffset: 8, Morphology: map[string]string{"Case": "Nom", "Gender": "Neut", "Number": "Sing"}},
			{Surface: "sieht", RawLemma: "sehen", EffectiveLemma: "sehen", UPOS: "VERB", Dependency: "root", HeadOrdinal: 2, HeadSurface: "sieht", Ordinal: 2, StartOffset: 9, EndOffset: 14, Morphology: map[string]string{"Mood": "Ind", "Number": "Sing", "Person": "3", "Tense": "Pres", "VerbForm": "Fin"}},
			{Surface: "gut", RawLemma: "gut", EffectiveLemma: "gut", UPOS: "ADV", Dependency: "advmod", HeadOrdinal: 2, HeadSurface: "sieht", Ordinal: 3, StartOffset: 15, EndOffset: 18},
			{Surface: "aus", RawLemma: "aus", EffectiveLemma: "aus", UPOS: "PART", Dependency: "compound:prt", HeadOrdinal: 2, HeadSurface: "sieht", Ordinal: 4, StartOffset: 19, EndOffset: 22, Morphology: map[string]string{"PartType": "Sep"}},
			{Surface: ".", RawLemma: ".", EffectiveLemma: ".", UPOS: "PUNCT", Dependency: "punct", HeadOrdinal: 2, HeadSurface: "sieht", Ordinal: 5, StartOffset: 22, EndOffset: 23},
		},
	}
}

// fixturePoetrySentence is a short synthetic verse excerpt with four authorial
// source lines, used only to exercise source-line presentation in the fixture
// server.
const fixturePoetrySentence = "Der Geist der Medicin ist leicht zu fassen;\nIhr durchstudirt die groß’ und kleine Welt,\nUm es am Ende gehn zu lassen,\nWie’s Gott gefällt."

// fixturePoetryConcordance returns an occurrence whose sentence has authorial
// breaks, so browser acceptance can see the one-line summary and expanded
// source lines without PostgreSQL or NLP.
func fixturePoetryConcordance(result domain.ConcordanceResult) domain.ConcordanceResult {
	result.Match, result.Term = domain.ConcordanceMatchForm, "fixture-poetry"
	occurrence := fixtureConcordanceOccurrence("Geist", false, false)
	occurrence.BookID = "fixture-kwic-poetry"
	occurrence.BookTitle = "Faust: Eine Tragödie [erster Teil]"
	occurrence.ChapterTitle = "Studirzimmer"
	occurrence.SentenceText = fixturePoetrySentence
	occurrence.SentenceStartOffset = 4
	occurrence.SentenceEndOffset = 9
	occurrence.Surface = "Geist"
	occurrence.UnitID = "fixture-poetry-unit"
	occurrence.TokenOrdinal = 1
	occurrence.Attribution = domain.SourceAttribution{Kind: domain.AttributionSpeaker, Speaker: "Mephistopheles"}
	result.Occurrences = []domain.ConcordanceResultOccurrence{occurrence}
	return result
}

// fixturePoetryStudy serves the aligned verse excerpt and its quiet speaker
// attribution. The speaker is name-only; nested directions never leave the
// structural role span.
func fixturePoetryStudy(book string, sentence, target int64, targetSurface string) domain.SentenceStudy {
	return domain.SentenceStudy{
		BookID: book, BookTitle: "Faust: Eine Tragödie [erster Teil]", ChapterTitle: "Studirzimmer",
		TargetSurface: targetSurface, SentenceText: fixturePoetrySentence, UnitText: fixturePoetrySentence,
		SentenceStartOffset: 0, SentenceEndOffset: int64(len([]rune(fixturePoetrySentence))),
		SentenceOrdinal: sentence, TargetOrdinal: target,
		Attribution: domain.SourceAttribution{Kind: domain.AttributionSpeaker, Speaker: "Mephistopheles"},
		Tokens:      fixturePoetryTokens(),
	}
}

// fixturePoetryTokens keeps every verse word in source order so the fixture
// proves per-source-line morphology and target emphasis inside the right line.
func fixturePoetryTokens() []domain.SentenceStudyToken {
	return []domain.SentenceStudyToken{
		{Surface: "Der", RawLemma: "der", EffectiveLemma: "der", UPOS: "DET", Dependency: "det", HeadOrdinal: 1, HeadSurface: "Geist", Ordinal: 0, StartOffset: 0, EndOffset: 3, Morphology: map[string]string{"Case": "Nom", "Gender": "Masc", "Number": "Sing"}},
		{Surface: "Geist", RawLemma: "Geist", EffectiveLemma: "Geist", UPOS: "NOUN", Dependency: "nsubj", HeadOrdinal: 4, HeadSurface: "ist", Ordinal: 1, StartOffset: 4, EndOffset: 9, Morphology: map[string]string{"Case": "Nom", "Gender": "Masc", "Number": "Sing"}},
		{Surface: "der", RawLemma: "der", EffectiveLemma: "der", UPOS: "DET", Dependency: "det", HeadOrdinal: 3, HeadSurface: "Medicin", Ordinal: 2, StartOffset: 10, EndOffset: 13, Morphology: map[string]string{"Case": "Gen", "Gender": "Fem", "Number": "Sing"}},
		{Surface: "Medicin", RawLemma: "Medicin", EffectiveLemma: "Medicin", UPOS: "NOUN", Dependency: "nmod", HeadOrdinal: 1, HeadSurface: "Geist", Ordinal: 3, StartOffset: 14, EndOffset: 21, Morphology: map[string]string{"Case": "Gen", "Gender": "Fem", "Number": "Sing"}},
		{Surface: "ist", RawLemma: "sein", EffectiveLemma: "sein", UPOS: "AUX", Dependency: "cop", HeadOrdinal: 1, HeadSurface: "Geist", Ordinal: 4, StartOffset: 22, EndOffset: 25, Morphology: map[string]string{"Mood": "Ind", "Number": "Sing", "Person": "3", "Tense": "Pres", "VerbForm": "Fin"}},
		{Surface: "leicht", RawLemma: "leicht", EffectiveLemma: "leicht", UPOS: "ADJ", Dependency: "advmod", HeadOrdinal: 7, HeadSurface: "fassen", Ordinal: 5, StartOffset: 26, EndOffset: 32, Morphology: map[string]string{"Degree": "Pos"}},
		{Surface: "zu", RawLemma: "zu", EffectiveLemma: "zu", UPOS: "PART", Dependency: "mark", HeadOrdinal: 7, HeadSurface: "fassen", Ordinal: 6, StartOffset: 33, EndOffset: 35},
		{Surface: "fassen", RawLemma: "fassen", EffectiveLemma: "fassen", UPOS: "VERB", Dependency: "xcomp", HeadOrdinal: 4, HeadSurface: "ist", Ordinal: 7, StartOffset: 36, EndOffset: 42, Morphology: map[string]string{"VerbForm": "Inf"}},
		{Surface: ";", RawLemma: ";", EffectiveLemma: ";", UPOS: "PUNCT", Dependency: "punct", HeadOrdinal: 4, HeadSurface: "ist", Ordinal: 8, StartOffset: 42, EndOffset: 43},
		{Surface: "Ihr", RawLemma: "ihr", EffectiveLemma: "ihr", UPOS: "PRON", Dependency: "nsubj", HeadOrdinal: 10, HeadSurface: "durchstudirt", Ordinal: 9, StartOffset: 44, EndOffset: 47, Morphology: map[string]string{"Case": "Nom", "Number": "Plur", "Person": "2"}},
		{Surface: "durchstudirt", RawLemma: "durchstudiren", EffectiveLemma: "durchstudiren", UPOS: "VERB", Dependency: "root", HeadOrdinal: 10, HeadSurface: "durchstudirt", Ordinal: 10, StartOffset: 48, EndOffset: 60, Morphology: map[string]string{"Mood": "Ind", "Number": "Plur", "Person": "2", "Tense": "Pres", "VerbForm": "Fin"}},
		{Surface: "die", RawLemma: "der", EffectiveLemma: "der", UPOS: "DET", Dependency: "det", HeadOrdinal: 12, HeadSurface: "Welt", Ordinal: 11, StartOffset: 61, EndOffset: 64, Morphology: map[string]string{"Case": "Acc", "Gender": "Fem", "Number": "Sing"}},
		{Surface: "groß’", RawLemma: "groß", EffectiveLemma: "groß", UPOS: "ADJ", Dependency: "amod", HeadOrdinal: 12, HeadSurface: "Welt", Ordinal: 12, StartOffset: 65, EndOffset: 70, Morphology: map[string]string{"Case": "Acc", "Gender": "Fem", "Number": "Sing"}},
		{Surface: "und", RawLemma: "und", EffectiveLemma: "und", UPOS: "CCONJ", Dependency: "cc", HeadOrdinal: 14, HeadSurface: "Welt", Ordinal: 13, StartOffset: 71, EndOffset: 74},
		{Surface: "kleine", RawLemma: "klein", EffectiveLemma: "klein", UPOS: "ADJ", Dependency: "amod", HeadOrdinal: 14, HeadSurface: "Welt", Ordinal: 14, StartOffset: 75, EndOffset: 81, Morphology: map[string]string{"Case": "Acc", "Gender": "Fem", "Number": "Sing"}},
		{Surface: "Welt", RawLemma: "Welt", EffectiveLemma: "Welt", UPOS: "NOUN", Dependency: "obj", HeadOrdinal: 10, HeadSurface: "durchstudirt", Ordinal: 15, StartOffset: 82, EndOffset: 86, Morphology: map[string]string{"Case": "Acc", "Gender": "Fem", "Number": "Sing"}},
		{Surface: ",", RawLemma: ",", EffectiveLemma: ",", UPOS: "PUNCT", Dependency: "punct", HeadOrdinal: 10, HeadSurface: "durchstudirt", Ordinal: 16, StartOffset: 86, EndOffset: 87},
		{Surface: "Um", RawLemma: "um", EffectiveLemma: "um", UPOS: "ADP", Dependency: "mark", HeadOrdinal: 21, HeadSurface: "lassen", Ordinal: 17, StartOffset: 88, EndOffset: 90},
		{Surface: "es", RawLemma: "es", EffectiveLemma: "es", UPOS: "PRON", Dependency: "obj", HeadOrdinal: 21, HeadSurface: "lassen", Ordinal: 18, StartOffset: 91, EndOffset: 93, Morphology: map[string]string{"Case": "Acc", "Gender": "Neut", "Number": "Sing"}},
		{Surface: "am", RawLemma: "an", EffectiveLemma: "an", UPOS: "ADP", Dependency: "case", HeadOrdinal: 20, HeadSurface: "Ende", Ordinal: 19, StartOffset: 94, EndOffset: 96},
		{Surface: "Ende", RawLemma: "Ende", EffectiveLemma: "Ende", UPOS: "NOUN", Dependency: "obl", HeadOrdinal: 21, HeadSurface: "lassen", Ordinal: 20, StartOffset: 97, EndOffset: 101, Morphology: map[string]string{"Case": "Dat", "Gender": "Neut", "Number": "Sing"}},
		{Surface: "gehn", RawLemma: "gehen", EffectiveLemma: "gehen", UPOS: "VERB", Dependency: "xcomp", HeadOrdinal: 21, HeadSurface: "lassen", Ordinal: 21, StartOffset: 102, EndOffset: 106, Morphology: map[string]string{"VerbForm": "Inf"}},
		{Surface: "zu", RawLemma: "zu", EffectiveLemma: "zu", UPOS: "PART", Dependency: "mark", HeadOrdinal: 21, HeadSurface: "lassen", Ordinal: 22, StartOffset: 107, EndOffset: 109},
		{Surface: "lassen", RawLemma: "lassen", EffectiveLemma: "lassen", UPOS: "VERB", Dependency: "conj", HeadOrdinal: 10, HeadSurface: "durchstudirt", Ordinal: 23, StartOffset: 110, EndOffset: 116, Morphology: map[string]string{"VerbForm": "Inf"}},
		{Surface: ",", RawLemma: ",", EffectiveLemma: ",", UPOS: "PUNCT", Dependency: "punct", HeadOrdinal: 10, HeadSurface: "durchstudirt", Ordinal: 24, StartOffset: 116, EndOffset: 117},
		{Surface: "Wie’s", RawLemma: "wie", EffectiveLemma: "wie", UPOS: "PRON", Dependency: "nsubj", HeadOrdinal: 27, HeadSurface: "gefällt", Ordinal: 25, StartOffset: 118, EndOffset: 123},
		{Surface: "Gott", RawLemma: "Gott", EffectiveLemma: "Gott", UPOS: "PROPN", Dependency: "nsubj", HeadOrdinal: 27, HeadSurface: "gefällt", Ordinal: 26, StartOffset: 124, EndOffset: 128, Morphology: map[string]string{"Case": "Nom", "Gender": "Masc", "Number": "Sing"}},
		{Surface: "gefällt", RawLemma: "gefallen", EffectiveLemma: "gefallen", UPOS: "VERB", Dependency: "root", HeadOrdinal: 27, HeadSurface: "gefällt", Ordinal: 27, StartOffset: 129, EndOffset: 136, Morphology: map[string]string{"Mood": "Ind", "Number": "Sing", "Person": "3", "Tense": "Pres", "VerbForm": "Fin"}},
		{Surface: ".", RawLemma: ".", EffectiveLemma: ".", UPOS: "PUNCT", Dependency: "punct", HeadOrdinal: 27, HeadSurface: "gefällt", Ordinal: 28, StartOffset: 136, EndOffset: 137},
	}
}

// fixtureStageStudy serves a standalone direction sentence with the agreed
// Stage direction slot and a separable verb target.
func fixtureStageStudy(book string, sentence, target int64, targetSurface string) domain.SentenceStudy {
	const text = "Er schlägt das Buch auf und erblickt das Zeichen des Makrokosmus."
	return domain.SentenceStudy{
		BookID: book, BookTitle: "Faust: Eine Tragödie [erster Teil]", ChapterTitle: "Nacht",
		TargetSurface: targetSurface, SentenceText: text, UnitText: text,
		SentenceStartOffset: 0, SentenceEndOffset: int64(len([]rune(text))),
		SentenceOrdinal: sentence, TargetOrdinal: target,
		Attribution: domain.SourceAttribution{Kind: domain.AttributionStageDirection},
		Tokens: []domain.SentenceStudyToken{
			{Surface: "Er", RawLemma: "er", EffectiveLemma: "er", UPOS: "PRON", Ordinal: 0, StartOffset: 0, EndOffset: 2, Morphology: map[string]string{"Case": "Nom", "Gender": "Masc", "Number": "Sing", "Person": "3"}},
			{Surface: "schlägt", RawLemma: "schlagen", EffectiveLemma: "schlagen", UPOS: "VERB", Ordinal: 1, StartOffset: 3, EndOffset: 10, Morphology: map[string]string{"Mood": "Ind", "Number": "Sing", "Person": "3", "Tense": "Pres", "VerbForm": "Fin"}},
			{Surface: "das", RawLemma: "der", EffectiveLemma: "der", UPOS: "DET", Ordinal: 2, StartOffset: 11, EndOffset: 14, Morphology: map[string]string{"Case": "Acc", "Gender": "Neut", "Number": "Sing"}},
			{Surface: "Buch", RawLemma: "Buch", EffectiveLemma: "Buch", UPOS: "NOUN", Ordinal: 3, StartOffset: 15, EndOffset: 19, Morphology: map[string]string{"Case": "Acc", "Gender": "Neut", "Number": "Sing"}},
			{Surface: "auf", RawLemma: "auf", EffectiveLemma: "auf", UPOS: "PART", Ordinal: 4, StartOffset: 20, EndOffset: 23, Morphology: map[string]string{"PartType": "Sep"}},
			{Surface: "und", RawLemma: "und", EffectiveLemma: "und", UPOS: "CCONJ", Ordinal: 5, StartOffset: 24, EndOffset: 27},
			{Surface: "erblickt", RawLemma: "erblicken", EffectiveLemma: "erblicken", UPOS: "VERB", Ordinal: 6, StartOffset: 28, EndOffset: 36, Morphology: map[string]string{"Mood": "Ind", "Number": "Sing", "Person": "3", "Tense": "Pres", "VerbForm": "Fin"}},
			{Surface: "Zeichen", RawLemma: "Zeichen", EffectiveLemma: "Zeichen", UPOS: "NOUN", Ordinal: 7, StartOffset: 41, EndOffset: 48, Morphology: map[string]string{"Case": "Acc", "Gender": "Neut", "Number": "Sing"}},
			{Surface: "Makrokosmus", RawLemma: "Makrokosmus", EffectiveLemma: "Makrokosmus", UPOS: "NOUN", Ordinal: 8, StartOffset: 53, EndOffset: 64, Morphology: map[string]string{"Case": "Gen", "Gender": "Masc", "Number": "Sing"}},
			{Surface: ".", RawLemma: ".", EffectiveLemma: ".", UPOS: "PUNCT", Ordinal: 9, StartOffset: 64, EndOffset: 65},
		},
	}
}

// fixtureWholeLineConcordance points Study at the fixture sentence whose stored
// bounds disagree with its immutable source text, exercising whole-line
// fallback through the browser journey.
func fixtureWholeLineConcordance(result domain.ConcordanceResult) domain.ConcordanceResult {
	result.Match, result.Term = domain.ConcordanceMatchForm, "fixture-whole-line"
	occurrence := fixtureConcordanceOccurrence("haus", false, false)
	occurrence.UnitID = "fixture-concordance-whole-line-unit"
	result.Occurrences = []domain.ConcordanceResultOccurrence{occurrence}
	return result
}

// fixtureMultiBookConcordance returns one page spanning several Books: a
// long-title multi-hit Book, two adjacent one-hit Books, and a short-title
// two-hit Book, so browser tests can check that quiet source labels never
// size rows or leave gaps after a one-hit Book.
func fixtureMultiBookConcordance(result domain.ConcordanceResult) domain.ConcordanceResult {
	books := []struct {
		id, title string
		hits      int
	}{
		{"fixture-kwic-long", "Die außerordentlich lange und ausführliche Geschichte vom Haus am Ende der Welt: Ein Roman in drei Büchern", 3},
		{"fixture-kwic-one-a", "Kurz", 1},
		{"fixture-kwic-one-b", "Noch ein sehr langer Titel für ein einziges Vorkommen im Korpus", 1},
		{"fixture-kwic-two", "Zwei Treffer", 2},
	}
	result.Match, result.Term = domain.ConcordanceMatchForm, "fixture-books"
	ordinal := int64(0)
	for _, book := range books {
		for range book.hits {
			occurrence := fixtureConcordanceOccurrence("haus", false, false)
			occurrence.BookID, occurrence.BookTitle = book.id, book.title
			occurrence.SentenceOrdinal = ordinal
			ordinal++
			result.Occurrences = append(result.Occurrences, occurrence)
		}
	}
	return result
}

func fixtureConcordanceOccurrence(effectiveLemma string, corrected, excluded bool) domain.ConcordanceResultOccurrence {
	return domain.ConcordanceResultOccurrence{
		Surface: "Haus", CanonicalLemma: "haus", UPOS: "NOUN", Dependency: "obj",
		HeadOrdinal: 1, HeadSurface: "sieht", SentenceText: "Das Haus sieht gut aus.",
		SentenceStartOffset: 4, SentenceEndOffset: 8,
		// Every synthetic row stands for the same written occurrence of the
		// fixture sentence, so a seeded Read span's mark reaches the page.
		UnitStartOffset: 4, UnitEndOffset: 8, BookID: BookID,
		BookTitle: "Der lange Weg nach Hause", SourceMaterialID: SourceID,
		AnalysisRunID: ResultRunID, CorpusID: "fixture-corpus",
		UnitID: "fixture-concordance-unit", ChapterTitle: "Kapitel 1", UnitOrder: 0,
		SentenceOrdinal: 0, TokenOrdinal: 1,
		RawLemma: "haus", EffectiveLemma: effectiveLemma, Corrected: corrected, Excluded: excluded,
	}
}

// corpusVocabulary provides deterministic fixture facts for the coverage
// summary without involving a real analyzer.
func (s *Store) corpusVocabulary(corpusID string) (domain.AnalysisCorpusVocabulary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var source domain.SourceMaterialSummary
	for _, book := range s.books {
		if book.CorpusID == corpusID {
			source = book
			break
		}
	}
	if source.CorpusID == "" {
		return domain.AnalysisCorpusVocabulary{}, errNotFound
	}
	knownTokens := fixtureKnownCorpusTokens(corpusID)
	sharedTokens := int64(5)
	if knownTokens+sharedTokens > 100 {
		sharedTokens = max(100-knownTokens, 0)
	}
	lemmas := []domain.LemmaOccurrence{}
	if knownTokens > 0 {
		lemmas = append(lemmas, domain.LemmaOccurrence{Language: source.Source.Language, CanonicalLemma: "Haus", UPOS: "NOUN", OccurrenceCount: knownTokens})
	}
	if sharedTokens > 0 {
		lemmas = append(lemmas, domain.LemmaOccurrence{Language: source.Source.Language, CanonicalLemma: "fixture-recurring", UPOS: "NOUN", OccurrenceCount: sharedTokens})
	}
	if remaining := 100 - knownTokens - sharedTokens; remaining > 0 {
		lemmas = append(lemmas, domain.LemmaOccurrence{Language: source.Source.Language, CanonicalLemma: "fixture-" + corpusID, UPOS: "NOUN", OccurrenceCount: remaining})
	}
	return domain.AnalysisCorpusVocabulary{
		CorpusID: corpusID, SourceMaterialID: source.Source.ID, AnalysisRunID: source.AnalysisRunID,
		Statistics: &domain.AnalysisStatistics{AnalyzableTokenCount: 100, DistinctLemmaCount: int64(len(lemmas))}, Lemmas: lemmas,
	}, nil
}

// GetProjectedCorpusVocabulary supplies the fixture Book's projected effective
// counts as data, always ready, so coverage never depends on a real projection.
func (s *Store) GetProjectedCorpusVocabulary(_ context.Context, _, corpusID string) (domain.ProjectedCorpusVocabulary, error) {
	vocabulary, err := s.corpusVocabulary(corpusID)
	if err != nil {
		return domain.ProjectedCorpusVocabulary{}, err
	}
	return domain.ProjectedCorpusVocabulary{AnalysisCorpusVocabulary: vocabulary, Ready: true}, nil
}

func fixtureKnownCorpusTokens(corpusID string) int64 {
	switch corpusID {
	case "fixture-corpus", "fixture-route-match-corpus":
		return 90
	case "fixture-route-differs-corpus":
		return 20
	case "fixture-route-tie-a-corpus", "fixture-route-tie-b-corpus":
		return 50
	case "fixture-italian-goal-corpus":
		return 60
	default:
		return 0
	}
}

const (
	fixtureSyntaxUnit = "fixture-syntax-unit"
	// fixtureSyntaxLongUnit holds one long synthetic Greek sentence, so browser
	// acceptance can check that an extract wraps without page overflow.
	fixtureSyntaxLongUnit = "fixture-syntax-long-unit"
	fixtureSyntaxSentence = "λέγει ὅτι ἄνδρας, καλούς."
	// fixtureSyntaxRunID and fixtureSyntaxBookID are the origin of the synthetic
	// construction parallels: the analysis run and Book of the syntax sentence.
	fixtureSyntaxRunID  = SyntaxRunID
	fixtureSyntaxBookID = SyntaxBookID
)

// The synthetic Greek syntax sentence's identities, for tests that drive the
// fixture store directly.
const (
	SyntaxRunID  = "00000000-0000-4000-8000-0000000000a1"
	SyntaxBookID = "fixture-kwic-syntax"
	SyntaxUnitID = fixtureSyntaxUnit
)

// fixtureSyntaxConcordance returns one Greek occurrence whose Sentence study
// is a native_agdt run, so browser acceptance can open Word relations without
// PostgreSQL or NLP.
func fixtureSyntaxConcordance(result domain.ConcordanceResult) domain.ConcordanceResult {
	result.Match, result.Term = domain.ConcordanceMatchForm, "fixture-syntax"
	occurrence := fixtureConcordanceOccurrence("ὅτι", false, false)
	occurrence.BookID = "fixture-kwic-syntax"
	occurrence.BookTitle = "Synthetic Greek syntax"
	occurrence.ChapterTitle = "Synthetic 1.1"
	occurrence.Citations = fixtureSyntaxCitations
	occurrence.SentenceText = fixtureSyntaxSentence
	occurrence.SentenceStartOffset = 6
	occurrence.SentenceEndOffset = 9
	occurrence.Surface = "ὅτι"
	occurrence.CanonicalLemma, occurrence.RawLemma = "ὅτι", "ὅτι"
	occurrence.UPOS, occurrence.Dependency = "SCONJ", "AuxC"
	occurrence.HeadOrdinal, occurrence.HeadSurface = 0, "λέγει"
	occurrence.UnitID = fixtureSyntaxUnit
	occurrence.TokenOrdinal = 1
	result.Occurrences = []domain.ConcordanceResultOccurrence{occurrence}
	return result
}

// fixtureSyntaxCitations are the two sections the synthetic Greek sentence
// cites; every surface renders them as the range 1.1.1–2.
var fixtureSyntaxCitations = []string{"1.1.1", "1.1.2"}

// fixtureSyntaxStudy is a short synthetic native_agdt sentence with a root
// (λέγει), an unprinted head (the object ἄνδρας hangs from an unprinted node
// under ὅτι), a punctuation head (καλούς depends on the comma) and an identified
// target (ὅτι).
func fixtureSyntaxStudy(book string, sentence, target int64, targetSurface string) domain.SentenceStudy {
	greek := func(ordinal, start, end int64, surface string, upos domain.UPOS, relation string, head int64) domain.SentenceStudyToken {
		return domain.SentenceStudyToken{
			Surface: surface, RawLemma: surface, EffectiveLemma: surface, Headword: surface,
			UPOS: upos, Dependency: relation, HeadOrdinal: head, Ordinal: ordinal, StartOffset: start, EndOffset: end,
		}
	}
	tokens := []domain.SentenceStudyToken{
		greek(0, 0, 5, "λέγει", "VERB", "PRED", 0),
		greek(1, 6, 9, "ὅτι", "SCONJ", "AuxC", 0),
		greek(2, 10, 16, "ἄνδρας", "NOUN", "SBJ", 2),
		greek(3, 16, 17, ",", "PUNCT", "AuxX", 2),
		greek(4, 18, 24, "καλούς", "ADJ", "ATR", 3),
		greek(5, 24, 25, ".", "PUNCT", "AuxK", 5),
	}
	tokens[2].HeadUnprintedNode = "e_1"
	return domain.SentenceStudy{
		AnalysisRunID: fixtureSyntaxRunID,
		BookID:        book, BookTitle: "Synthetic Greek syntax", ChapterTitle: "Synthetic 1.1",
		Citations:     fixtureSyntaxCitations,
		TargetSurface: targetSurface, SentenceText: fixtureSyntaxSentence, UnitText: fixtureSyntaxSentence,
		SentenceStartOffset: 0, SentenceEndOffset: int64(len([]rune(fixtureSyntaxSentence))),
		SentenceOrdinal: sentence, TargetOrdinal: target, SyntaxState: "native_agdt",
		Tokens:         tokens,
		UnprintedNodes: []domain.UnprintedSyntaxNode{{SourceID: "e_1", Dependency: "OBJ", HeadTokenOrdinal: 1, HasHeadToken: true}},
		Constructions:  fixtureSyntaxConstructions(),
	}
}

// fixtureSyntaxConstructions are three synthetic Construction occurrences over
// the sentence, so browser acceptance can read the Constructions region without
// PostgreSQL or NLP. They are listed out of order on purpose; the page orders
// them. They are not a claim about the Greek:
//   - an indirect statement (infinitive) over the whole sentence, anchored on
//     λέγει, which contains the identified target;
//   - a genitive absolute with a discontinuous extent, λέγει … ἄνδρας, καλούς,
//     whose gap holds the identified target and a comma;
//   - a purpose clause nested inside the first, anchored on the identified
//     target ὅτι.
func fixtureSyntaxConstructions() []domain.SentenceStudyConstruction {
	return []domain.SentenceStudyConstruction{
		{ConstructionID: "purpose", Anchor: 1, Extent: []int{1, 2, 3, 4}},
		{ConstructionID: "genitive_absolute", Anchor: 2, Extent: []int{0, 2, 4}},
		{ConstructionID: "indirect_statement", SubtypeID: "infinitive", Anchor: 0, Extent: []int{0, 1, 2, 3, 4, 5}},
	}
}

// fixtureSyntaxLongStudy is a synthetic native_agdt sentence of forty long
// words with three occurrences: one over the whole sentence, one discontinuous
// and one nested inside the first, anchored on the identified target.
func fixtureSyntaxLongStudy(book string, sentence, target int64, targetSurface string) domain.SentenceStudy {
	words := []string{"ἀνθρωπότητος", "φιλοσοφουμένων", "ἐπιστημονικωτάτου", "διαλεκτικώτερον", "παραδειγματικῶς"}
	var tokens []domain.SentenceStudyToken
	var text []rune
	for i := range 40 {
		if i > 0 {
			text = append(text, ' ')
		}
		surface := words[i%len(words)]
		start := int64(len(text))
		text = append(text, []rune(surface)...)
		tokens = append(tokens, domain.SentenceStudyToken{
			Surface: surface, RawLemma: surface, EffectiveLemma: surface, Headword: surface,
			UPOS: "NOUN", Dependency: "ATR", HeadOrdinal: 0, Ordinal: int64(i), StartOffset: start, EndOffset: int64(len(text)),
		})
	}
	every := func(from, to, step int) []int {
		var out []int
		for i := from; i < to; i += step {
			out = append(out, i)
		}
		return out
	}
	sentenceText := string(text)
	return domain.SentenceStudy{
		BookID: book, BookTitle: "Synthetic Greek syntax", ChapterTitle: "Synthetic 1.2",
		TargetSurface: targetSurface, SentenceText: sentenceText, UnitText: sentenceText,
		SentenceStartOffset: 0, SentenceEndOffset: int64(len(text)),
		SentenceOrdinal: sentence, TargetOrdinal: target, SyntaxState: "native_agdt", Tokens: tokens,
		Constructions: []domain.SentenceStudyConstruction{
			{ConstructionID: "purpose", Anchor: 5, Extent: every(5, 30, 1)},
			{ConstructionID: "genitive_absolute", Anchor: 9, Extent: every(0, 40, 3)},
			{ConstructionID: "indirect_statement", SubtypeID: "infinitive", Anchor: 0, Extent: every(0, 40, 1)},
		},
	}
}

// fixtureFormsConcordance serves a lemma found in three forms, two matches of
// it hidden in a table of contents, and one sentence long enough to be cut to a
// snippet, so the lemma card, the form filter and the compact layout have
// evidence to show.
func fixtureFormsConcordance(result domain.ConcordanceResult, query domain.ConcordanceLookup) domain.ConcordanceResult {
	result.Match, result.Term = domain.ConcordanceMatchLemma, "krieg"
	type row struct{ text, surface string }
	rows := []row{
		{"Zu Beginn schien der Krieg keine ernsthafte Kraftprobe zwischen England und Frankreich zu sein, und kaum jemand im ganzen Land rechnete damit, dass er ein Jahrhundert dauern würde, wie es die Chronisten später berichten sollten.", "Krieg"},
		{"Werden die Kriege jemals enden?", "Kriege"},
		{"Der Ursprung des Krieges lag nämlich laut Honoré Bonet im Streit um die Erbfolge.", "Krieges"},
		{"Die Männer waren im Krieg getötet worden.", "Krieg"},
		{"Als Kämpfer im Krieg.", "Krieg"},
		{"Das Ende des Krieges kam plötzlich.", "Krieges"},
	}
	counts := map[string]int64{}
	spelled := map[string]string{}
	var order []string
	var matches []domain.ConcordanceResultOccurrence
	for i, r := range rows {
		counts[strings.ToLower(r.surface)]++
		spelled[strings.ToLower(r.surface)] = r.surface
		if !slices.Contains(order, strings.ToLower(r.surface)) {
			order = append(order, strings.ToLower(r.surface))
		}
		if query.Form != "" && !strings.EqualFold(query.Form, r.surface) {
			continue
		}
		at, _, _ := strings.Cut(r.text, r.surface)
		start := int64(utf8.RuneCountInString(at))
		occurrence := fixtureConcordanceOccurrence("krieg", false, false)
		occurrence.Surface, occurrence.CanonicalLemma, occurrence.RawLemma = r.surface, "krieg", "krieg"
		occurrence.SentenceText = r.text
		occurrence.SentenceStartOffset = start
		occurrence.SentenceEndOffset = start + int64(utf8.RuneCountInString(r.surface))
		occurrence.UnitStartOffset, occurrence.UnitEndOffset = occurrence.SentenceStartOffset, occurrence.SentenceEndOffset
		occurrence.SentenceOrdinal, occurrence.TokenOrdinal = int64(i), int64(i)
		matches = append(matches, occurrence)
	}
	slices.SortStableFunc(order, func(a, b string) int { return int(counts[b] - counts[a]) })
	for _, form := range order {
		result.Forms = append(result.Forms, domain.ConcordanceForm{Surface: spelled[form], Count: counts[form], Applied: strings.EqualFold(query.Form, form)})
	}
	result.TocHidden = 2
	fixtureConcordancePage(&result, matches, max(query.Page, 1))
	return result
}

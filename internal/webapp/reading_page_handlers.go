package webapp

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysisinsights"
	"github.com/justin-hayes/mouseion/internal/domain"
)

type readingBookView struct {
	Book                    domain.SourceMaterialSummary
	BookID                  string
	ReadingUnit             *domain.BookReadingUnit
	ClassicalPreparation    *domain.ClassicalPreparationStatus
	Cover                   domain.BookCover
	ReadingSince            time.Time
	CurrentReading          bool
	CanMoveEarlier          bool
	CanMoveLater            bool
	CanChooseCurrentReading bool
	Coverage                *domain.AnalysisCoverage
	StatisticsUnavailable   bool
	CountsUpdating          bool
	// Position is the Book's Reading position, nil when it has none.
	Position *domain.ReadingPosition
	// LastRead is the Book's Last read for the hero and card time line, nil
	// when it has none.
	LastRead *time.Time
	// Now is the time a device position's age and a job's running time count
	// to.
	Now time.Time
	// LanguageMissing is true when the Book has no chosen Book language.
	LanguageMissing bool
	// CanBoost is true when the server would accept a Boost of this Book: Study
	// is available, the Book has a chosen language and its analysis and word
	// counts are ready.
	CanBoost bool
	// Boosts are the Book's active Boosts with their progress, most recent first.
	Boosts []domain.BoostProgress
}

func readingBookAnchorID(bookID string) string {
	if bookID == "" {
		return ""
	}
	return "journey-book-" + bookID
}

func readingBookID(item readingBookView) string {
	if item.BookID != "" {
		return item.BookID
	}
	return item.Book.Source.ID
}

func readingReanalyzeURL(bookID string) string {
	return "/reading/books/" + url.PathEscape(bookID) + "/reanalyze"
}

// readingBookURL is a Book's place in Reading in its study language. Reading
// is no longer a page, so every "open this Book" link lands on its row.
func readingBookURL(language, bookID string) string {
	return studyLanguagePath(pageKindReading, language) + "#" + url.PathEscape(myBookRowID(bookID))
}

func canonicalBookTitle(book domain.SourceMaterialSummary) string {
	if strings.TrimSpace(book.BookTitle) != "" {
		return book.BookTitle
	}
	if strings.TrimSpace(book.Source.Title) != "" {
		return book.Source.Title
	}
	if book.BookID != "" {
		return book.BookID
	}
	return book.Source.ID
}

func canonicalBookAuthor(book domain.SourceMaterialSummary) string {
	return strings.TrimSpace(book.BookAuthor)
}

func currentReadingSectionFocusID(bookID string) string {
	// On full-page renders no HTMX swap will run, so an empty focus target keeps
	// the section free of a stale data-focus-id that could redirect attention
	// during a later provisional-list swap. Only HTMX responses name a target.
	if bookID == "" {
		return ""
	}
	return readingBookAnchorID(bookID)
}

// classification classifies the Reading view's Book with its preparation
// evidence, so a failure applies only while no analysis is in effect.
func (item readingBookView) classification() domain.BookEvidenceClassification {
	return item.Book.EvidenceClassificationWithPreparation(
		domain.ClassicalPreparationSignalFor(item.ClassicalPreparation, item.ReadingUnit))
}

type readingPageView struct {
	Language       string
	LanguageLabel  string
	CurrentReading *readingBookView
	// AlsoReading are the Started Books Reading features beside the hero, most
	// recently read first.
	AlsoReading []readingBookView
	// ShowLanguageLabels reports that the Started Books span two or more
	// languages, so the hero, cards and rows name each Book's language
	// (ADR 0155 §5).
	ShowLanguageLabels bool
	// Remaining are the Started Books the summary row names and counts, most
	// recently read first. It is set only on the cross-language page.
	Remaining []domain.MyBook
	// AllBooks is every Book in Reading in every language, with its evidence.
	AllBooks []domain.MyBook
}

func (h *Handler) annotateMyBooksToRead(_ context.Context, _ string, books []domain.MyBook) error {
	for i := range books {
		if books[i].Acquired != nil {
			books[i].Acquired.IsToRead = books[i].WorkflowBucket() == domain.MyBookBucketToRead
		}
	}
	return nil
}

func (h *Handler) annotateBookToReadLanguage(_ context.Context, _, _ string, book *domain.MyBook) {
	if book.Acquired != nil {
		book.Acquired.IsToRead = book.WorkflowBucket() == domain.MyBookBucketToRead
	}
}

// readingCurrentReading is the page's Current reading: the language's own on a
// per-language page, and the one across all study languages on /reading.
func (h *Handler) readingCurrentReading(ctx context.Context, owner, language string) (domain.CurrentReading, error) {
	if language == "" {
		return h.services.Store.Reading.GetCurrentReadingAcrossLanguages(ctx, owner)
	}
	return h.services.Store.Reading.GetCurrentReading(ctx, owner, language)
}

func (h *Handler) buildReadingView(ctx context.Context, owner, language string) (readingPageView, error) {
	currentReading, err := h.readingCurrentReading(ctx, owner, language)
	if err != nil {
		return readingPageView{}, err
	}
	books, err := h.services.Store.Reading.ListSourceMaterials(ctx, owner)
	if err != nil {
		return readingPageView{}, err
	}
	bookByID := make(map[string]domain.SourceMaterialSummary, len(books))
	coverByBookID := make(map[string]domain.BookCover)
	readingUnitByID := make(map[string]*domain.BookReadingUnit, len(books))
	classicalPreparationByID := make(map[string]*domain.ClassicalPreparationStatus, len(books))
	languageMissingByID := make(map[string]bool, len(books))
	for _, book := range books {
		bookByID[book.Source.ID] = book
	}
	myBooks, readErr := h.services.Store.Reading.ListMyBooksWithEvidence(ctx, owner)
	if readErr != nil {
		return readingPageView{}, readErr
	}
	for _, myBook := range myBooks {
		coverByBookID[myBook.Book.ID] = myBook.Cover
		readingUnitByID[myBook.Book.ID] = myBook.ReadingUnit
		classicalPreparationByID[myBook.Book.ID] = myBook.ClassicalPreparation
		languageMissingByID[myBook.Book.ID] = myBook.Book.LanguageState != domain.LanguageChosen
		if myBook.Acquired != nil {
			book := *myBook.Acquired
			book.BookTitle = myBook.Book.Title
			book.BookAuthor = myBook.Book.Author
			bookByID[myBook.Book.ID] = book
			bookByID[book.Source.ID] = book
			coverByBookID[book.Source.ID] = myBook.Cover
		} else {
			bookByID[myBook.Book.ID] = domain.SourceMaterialSummary{
				Source:     domain.SourceMaterial{ID: myBook.Book.ID, OwnerID: myBook.Book.OwnerID, Title: myBook.Book.Title, Language: myBook.Book.LanguageTag},
				BookTitle:  myBook.Book.Title,
				BookAuthor: myBook.Book.Author,
				BookID:     myBook.Book.ID,
			}
		}
	}

	view := readingPageView{AllBooks: myBooks}
	features, featureErr := h.readingFeatures(ctx, owner, language, myBooks, currentReadingBookID(currentReading), bookByID)
	if featureErr != nil {
		return readingPageView{}, featureErr
	}
	view.AlsoReading = features.AlsoReading
	view.Remaining = features.Remaining
	view.ShowLanguageLabels = features.ShowLanguageLabels
	if currentReading.IsActive() {
		book, bookErr := h.readingBook(ctx, owner, currentReading.BookID, bookByID)
		if bookErr != nil {
			return readingPageView{}, bookErr
		}
		book.CurrentReading = true
		book.ReadingUnit = readingUnitByID[currentReading.BookID]
		book.ClassicalPreparation = classicalPreparationByID[currentReading.BookID]
		book.Cover = coverByBookID[currentReading.BookID]
		book.LanguageMissing = languageMissingByID[currentReading.BookID]
		book.ReadingSince = currentReading.CreatedAt
		book.LastRead = features.HeroLastRead
		if err := h.addCurrentReadingDetails(ctx, owner, &book); err != nil {
			return readingPageView{}, err
		}
		view.CurrentReading = &book
	}
	return view, nil
}

// readingFeatureView is what Reading features from the Started Books: the
// hero's Last read, whether Reading names each Book's language, and, on the
// cross-language page, the Also reading cards and the Started Books left for
// the summary row.
type readingFeatureView struct {
	HeroLastRead *time.Time
	AlsoReading  []readingBookView
	Remaining    []domain.MyBook
	// ShowLanguageLabels reports that the Started Books span two or more
	// languages, so the hero, cards and rows name each Book's language
	// (ADR 0155 §5).
	ShowLanguageLabels bool
}

// readingFeatures picks the hero's Last read and whether Reading names each
// Book's language, and on the cross-language page builds the Also reading
// cards and the summary row's Books. A per-language page keeps showing one
// language until the move to /reading is complete, so it features only its own
// Books and never labels them.
func (h *Handler) readingFeatures(ctx context.Context, owner, language string, books []domain.MyBook, currentBookID string, bookByID map[string]domain.SourceMaterialSummary) (readingFeatureView, error) {
	features := domain.FeatureReading(startedBooksInLanguage(startedMyBooks(books), language), currentBookID, h.now())
	view := readingFeatureView{ShowLanguageLabels: features.ShowLanguageLabels}
	if features.Hero != nil {
		view.HeroLastRead = features.Hero.LastRead
	}
	if language != "" {
		return view, nil
	}
	cards, err := h.alsoReadingCards(ctx, owner, features.AlsoReading, bookByID)
	if err != nil {
		return readingFeatureView{}, err
	}
	view.AlsoReading = cards
	view.Remaining = features.Remaining
	return view, nil
}

// startedBooksInLanguage keeps the Started Books of one language, or every
// Started Book when language is empty.
func startedBooksInLanguage(started []domain.MyBook, language string) []domain.MyBook {
	if language == "" {
		return started
	}
	kept := make([]domain.MyBook, 0, len(started))
	for i := range started {
		if myBookStudyLanguage(started[i]) == language {
			kept = append(kept, started[i])
		}
	}
	return kept
}

// startedMyBooks keeps the Started Books the featuring rules read.
func startedMyBooks(books []domain.MyBook) []domain.MyBook {
	started := make([]domain.MyBook, 0, len(books))
	for i := range books {
		if books[i].WorkflowBucket() == domain.MyBookBucketStarted {
			started = append(started, books[i])
		}
	}
	return started
}

func currentReadingBookID(currentReading domain.CurrentReading) string {
	if !currentReading.IsActive() {
		return ""
	}
	return currentReading.BookID
}

// alsoReadingCards builds the Also reading cards' views from the feature set,
// in the order the feature set chose them. A card reads its own coverage, so a
// card never shows another Book's figures.
func (h *Handler) alsoReadingCards(ctx context.Context, owner string, books []domain.MyBook, bookByID map[string]domain.SourceMaterialSummary) ([]readingBookView, error) {
	cards := make([]readingBookView, 0, len(books))
	for _, book := range books {
		card, err := h.readingBook(ctx, owner, book.Book.ID, bookByID)
		if err != nil {
			return nil, err
		}
		card.ReadingUnit = book.ReadingUnit
		card.ClassicalPreparation = book.ClassicalPreparation
		card.Cover = book.Cover
		card.LastRead = book.LastRead
		card.LanguageMissing = book.Book.LanguageState != domain.LanguageChosen
		card.Now = h.now()
		if err := h.addReadingEvidence(ctx, owner, &card); err != nil {
			return nil, err
		}
		h.addReadingBoostOffer(&card)
		cards = append(cards, card)
	}
	return cards, nil
}

// addCurrentReadingDetails loads what only the Current reading's hero shows:
// its Reading position, its coverage and its active Boosts.
func (h *Handler) addCurrentReadingDetails(ctx context.Context, owner string, book *readingBookView) error {
	if err := h.addReadingPosition(ctx, owner, book); err != nil {
		return err
	}
	if err := h.addReadingEvidence(ctx, owner, book); err != nil {
		return err
	}
	return h.addReadingBoosts(ctx, owner, book)
}

// addReadingPosition loads the Current reading's Reading position: one read for
// the one Book. The chapter read carries the Reading position's chapter, so the
// hero shows it and no list entry does.
func (h *Handler) addReadingPosition(ctx context.Context, owner string, book *readingBookView) error {
	detail, err := h.services.Store.MyBooks.GetBookDetailWithChapter(ctx, owner, readingBookID(*book))
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	book.Position = detail.ReadingPosition
	if book.Position != nil {
		// Only Book detail quotes the sentence; the Current reading shows the
		// chapter alone.
		book.Position.Sentence = nil
	}
	book.Now = h.now()
	return nil
}

func (h *Handler) readingBook(ctx context.Context, owner, bookID string, bookByID map[string]domain.SourceMaterialSummary) (readingBookView, error) {
	if book, ok := bookByID[bookID]; ok {
		return readingBookView{Book: book, BookID: bookID}, nil
	}
	// Current reading and To Read status are allowed to exist before acquisition. Keep
	// that identity visible instead of silently dropping it from the surface.
	book, err := h.services.Store.Reading.GetBook(ctx, owner, bookID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return readingBookView{Book: domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: bookID, Title: "Book details unavailable", OwnerID: owner}}, BookID: bookID}, nil
		}
		return readingBookView{}, err
	}
	return readingBookView{Book: domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: book.ID, OwnerID: owner, Title: book.Title, Language: book.LanguageTag}, BookTitle: book.Title, BookAuthor: book.Author}, BookID: book.ID}, nil
}

func (h *Handler) addReadingEvidence(ctx context.Context, owner string, book *readingBookView) error {
	state := book.Book.EvidenceState()
	if state == domain.BookStale {
		return nil
	}
	if state != domain.BookAnalyzed || book.Book.CorpusID == "" || h.services.AnalysisInsights == nil {
		book.StatisticsUnavailable = state == domain.BookAnalyzed
		return nil
	}
	coverage, err := h.services.AnalysisInsights.Coverage(ctx, owner, book.Book.CorpusID)
	if errors.Is(err, analysisinsights.ErrStatisticsUnavailable) {
		book.StatisticsUnavailable = true
		return nil
	}
	if errors.Is(err, analysisinsights.ErrCountsUpdating) {
		book.CountsUpdating = true
		return nil
	}
	if err != nil {
		return err
	}
	book.Coverage = &coverage
	return nil
}

// canBoostReading reports whether the server would accept a Boost of the
// Current reading (ADR 0141): the Book has a chosen language and its coverage
// loaded, which it does only for a ready analysis whose word counts are ready.
func canBoostReading(book readingBookView) bool {
	return !book.LanguageMissing && book.Book.EvidenceState() == domain.BookAnalyzed &&
		book.Coverage != nil && !book.CountsUpdating && !book.StatisticsUnavailable
}

// addReadingBoosts offers the Current reading's Boost where the server would
// accept it and loads the Boosts' progress for the hero.
func (h *Handler) addReadingBoosts(ctx context.Context, owner string, book *readingBookView) error {
	h.addReadingBoostOffer(book)
	if h.services.Store.Study == nil {
		return nil
	}
	boosts, err := h.services.Store.Study.ListStudyBoostsForBook(ctx, owner, readingBookID(*book), h.idiomsActive)
	if err != nil {
		return err
	}
	book.Boosts = boosts
	return nil
}

// addReadingBoostOffer offers Boost where the server would accept it. A card
// offers the control without the hero's progress list.
func (h *Handler) addReadingBoostOffer(book *readingBookView) {
	if h.services.Store.Study == nil {
		return
	}
	book.CanBoost = canBoostReading(*book)
}

package webapp

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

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

// readingBookURL is a Book's row on the one Reading page.
func readingBookURL(bookID string) string {
	return readingPath() + "#" + url.PathEscape(myBookRowID(bookID))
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

// readingBookIndex maps the Reading read model back to the evidence the hero
// and cards render.
type readingBookIndex struct {
	books                 map[string]domain.SourceMaterialSummary
	covers                map[string]domain.BookCover
	readingUnits          map[string]*domain.BookReadingUnit
	classicalPreparations map[string]*domain.ClassicalPreparationStatus
	languageMissing       map[string]bool
	myBooks               map[string]domain.MyBook
}

func newReadingBookIndex(books []domain.SourceMaterialSummary, myBooks []domain.MyBook) readingBookIndex {
	index := readingBookIndex{
		books:                 make(map[string]domain.SourceMaterialSummary, len(books)+len(myBooks)),
		covers:                make(map[string]domain.BookCover),
		readingUnits:          make(map[string]*domain.BookReadingUnit, len(myBooks)),
		classicalPreparations: make(map[string]*domain.ClassicalPreparationStatus, len(myBooks)),
		languageMissing:       make(map[string]bool, len(myBooks)),
		myBooks:               make(map[string]domain.MyBook, len(myBooks)),
	}
	for _, book := range books {
		index.books[book.Source.ID] = book
	}
	for _, myBook := range myBooks {
		index.myBooks[myBook.Book.ID] = myBook
		index.covers[myBook.Book.ID] = myBook.Cover
		index.readingUnits[myBook.Book.ID] = myBook.ReadingUnit
		index.classicalPreparations[myBook.Book.ID] = myBook.ClassicalPreparation
		index.languageMissing[myBook.Book.ID] = myBook.Book.LanguageState != domain.LanguageChosen
		if myBook.Acquired != nil {
			book := *myBook.Acquired
			book.BookTitle = myBook.Book.Title
			book.BookAuthor = myBook.Book.Author
			index.books[myBook.Book.ID] = book
			index.books[book.Source.ID] = book
			index.covers[book.Source.ID] = myBook.Cover
		} else {
			index.books[myBook.Book.ID] = domain.SourceMaterialSummary{
				Source:     domain.SourceMaterial{ID: myBook.Book.ID, OwnerID: myBook.Book.OwnerID, Title: myBook.Book.Title, Language: myBook.Book.LanguageTag},
				BookTitle:  myBook.Book.Title,
				BookAuthor: myBook.Book.Author,
				BookID:     myBook.Book.ID,
			}
		}
	}
	return index
}

func (h *Handler) buildReadingView(ctx context.Context, owner string, myBooks []domain.MyBook) (readingPageView, error) {
	currentReading, err := h.services.Store.Reading.GetCurrentReadingAcrossLanguages(ctx, owner)
	if err != nil {
		return readingPageView{}, err
	}
	books, err := h.services.Store.Reading.ListSourceMaterials(ctx, owner)
	if err != nil {
		return readingPageView{}, err
	}
	index := newReadingBookIndex(books, myBooks)

	view := readingPageView{AllBooks: myBooks}
	features, featureErr := h.readingFeatures(ctx, owner, myBooks, currentReadingBookID(currentReading), index.books)
	if featureErr != nil {
		return readingPageView{}, featureErr
	}
	view.AlsoReading = features.AlsoReading
	view.Remaining = features.Remaining
	view.ShowLanguageLabels = features.ShowLanguageLabels
	if currentReading.IsActive() {
		book, bookErr := h.readingBook(ctx, owner, currentReading.BookID, index.books)
		if bookErr != nil {
			return readingPageView{}, bookErr
		}
		book.CurrentReading = true
		book.ReadingUnit = index.readingUnits[currentReading.BookID]
		book.ClassicalPreparation = index.classicalPreparations[currentReading.BookID]
		book.Cover = index.covers[currentReading.BookID]
		book.LanguageMissing = index.languageMissing[currentReading.BookID]
		book.ReadingSince = currentReading.CreatedAt
		book.LastRead = features.HeroLastRead
		if myBook, ok := index.myBooks[currentReading.BookID]; ok {
			book.Coverage, book.CountsUpdating = readingCoverageFor(myBook)
		} else {
			book.CountsUpdating = book.Book.EvidenceState() == domain.BookAnalyzed
		}
		if err := h.addCurrentReadingDetails(ctx, owner, &book); err != nil {
			return readingPageView{}, err
		}
		view.CurrentReading = &book
	}
	return view, nil
}

// readingFeatureView is what Reading features from the Started Books: the
// hero's Last read, whether Reading names each Book's language, and the Also
// reading cards and the Started Books left for the summary row.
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
// Book's language, and builds the Also reading cards and the summary row's
// Books.
func (h *Handler) readingFeatures(ctx context.Context, owner string, books []domain.MyBook, currentBookID string, bookByID map[string]domain.SourceMaterialSummary) (readingFeatureView, error) {
	features := domain.FeatureReading(startedMyBooks(books), currentBookID, h.now())
	view := readingFeatureView{ShowLanguageLabels: features.ShowLanguageLabels}
	if features.Hero != nil {
		view.HeroLastRead = features.Hero.LastRead
	}
	cards, err := h.alsoReadingCards(ctx, owner, features.AlsoReading, bookByID)
	if err != nil {
		return readingFeatureView{}, err
	}
	view.AlsoReading = cards
	view.Remaining = features.Remaining
	return view, nil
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
		card.Coverage, card.CountsUpdating = readingCoverageFor(book)
		h.addReadingBoostOffer(&card)
		cards = append(cards, card)
	}
	return cards, nil
}

// addCurrentReadingDetails loads what only the Current reading's hero shows:
// its Reading position and its active Boosts. Coverage comes with the Books the
// page already read, in the same batch as the rows, never per Book.
func (h *Handler) addCurrentReadingDetails(ctx context.Context, owner string, book *readingBookView) error {
	if err := h.addReadingPosition(ctx, owner, book); err != nil {
		return err
	}
	return h.addReadingBoosts(ctx, owner, book)
}

// readingCoverageFor is the batch-read coverage counts as the hero and cards
// show them. A Book whose analysed counts are not ready has no coverage and
// reads as updating; an unanalysed Book has none to update.
func readingCoverageFor(book domain.MyBook) (*domain.AnalysisCoverage, bool) {
	if book.CoverageTotalTokens <= 0 {
		return nil, book.EvidenceState() == domain.BookAnalyzed
	}
	return &domain.AnalysisCoverage{
		AnalyzableTokenCount: book.CoverageTotalTokens,
		MatureTokenCount:     book.CoverageMatureTokens,
		InStudyTokenCount:    book.CoverageInStudyTokens,
	}, false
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

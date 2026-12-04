package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// The six Started Books the Reading-across-languages browser spec reads: one
// Italian hero, a German card, two Ancient Greek Books and two Latin Books.
// Their fixed ages put the Italian Book first and leave the last two for the
// summary row.
const (
	readingSixItalianBookID  = "fixture-reading-italian"
	readingSixGermanBookID   = "fixture-reading-german"
	readingSixOdysseyBookID  = "fixture-reading-odyssey"
	readingSixCaesarBookID   = "fixture-reading-caesar"
	readingSixAnabasisBookID = "fixture-reading-anabasis"
	readingSixOvidBookID     = "fixture-reading-ovid"
)

// readingSixBook is one Book of the six-Book shelf: its identity and the Page
// visit that gives it a Last read and, for the hero, a qualifying Reading day.
type readingSixBook struct {
	id, language, title, author string
	// lastRead is how long before the seed's now the Book was last read.
	lastRead time.Duration
	// page and totalPages place the Reading position; duration is the Page
	// visit's Reading time, five minutes or more for a qualifying Reading day.
	page, totalPages, duration int
}

// readingSixBooks is the shelf, most recently read first. Every Book qualifies
// its Reading day; the Italian Book's ten minutes beat the German Book's five
// on the same day, and the later days rank the rest.
var readingSixBooks = []readingSixBook{
	{id: readingSixItalianBookID, language: "it", title: "Nel mare ci sono i coccodrilli", author: "Fabio Geda", lastRead: 3 * time.Minute, page: 9, totalPages: 300, duration: 600},
	{id: readingSixGermanBookID, language: "de", title: "Der ferne Spiegel", author: "Barbara Tuchman", lastRead: 52 * time.Minute, page: 1, totalPages: 300, duration: 300},
	{id: readingSixOdysseyBookID, language: "grc", title: "Ὀδύσσεια", author: "Ὅμηρος", lastRead: 26 * time.Hour, page: 36, totalPages: 300, duration: 300},
	{id: readingSixCaesarBookID, language: "la", title: "Commentarii de bello Gallico", author: "C. Iulius Caesar", lastRead: 48 * time.Hour, page: 84, totalPages: 300, duration: 300},
	{id: readingSixAnabasisBookID, language: "grc", title: "Κύρου Ἀνάβασις", author: "Ξενοφῶν", lastRead: 5 * 24 * time.Hour, page: 15, totalPages: 300, duration: 300},
	{id: readingSixOvidBookID, language: "la", title: "Metamorphoses", author: "P. Ovidius Naso", lastRead: 21 * 24 * time.Hour, page: 27, totalPages: 300, duration: 300},
}

// readingSixCoverage is the coverage each six-Book shelf's hero, cards and rows
// show, as token counts. withInStudy includes the Mature tokens, as the
// Comprehension view expects. Every fixture Book uses the canned 37.0% Mature
// and 5.1% in study, so the hero, cards and rows agree.
var readingSixCoverage = map[string]struct{ mature, withInStudy, total int64 }{
	readingSixItalianBookID:  {mature: 45678, withInStudy: 52000, total: 123456},
	readingSixGermanBookID:   {mature: 45678, withInStudy: 52000, total: 123456},
	readingSixOdysseyBookID:  {mature: 45678, withInStudy: 52000, total: 123456},
	readingSixCaesarBookID:   {mature: 45678, withInStudy: 52000, total: 123456},
	readingSixAnabasisBookID: {mature: 45678, withInStudy: 52000, total: 123456},
	readingSixOvidBookID:     {mature: 45678, withInStudy: 52000, total: 123456},
	// The stand-in and reported heroes show coverage and Boost like any other
	// started Book.
	StandInBookID:     {mature: 45678, withInStudy: 52000, total: 123456},
	ReportedBookID:    {mature: 45678, withInStudy: 52000, total: 123456},
	ItalianGoalBookID: {mature: 45678, withInStudy: 52000, total: 123456},
}

// SeedReadingSixBooks replaces the default fixture shelf with six Started Books
// in four languages, so a browser spec sees the six-Book Reading page of
// doc/design/reading-all-languages/: one hero, three Also reading cards and the
// two-Book summary row. Each Book has a recent Page visit, so Last read and the
// qualifying Reading day exist, and an analysis, so its hero, cards and rows
// show coverage and Boost like any other Book.
func (s *Store) SeedReadingSixBooks(owner string) {
	// The default shelf has its own Started Books and many other states, which
	// would change the counts this six-Book page asserts.
	s.StartAsNewLearner()
	now := time.Now().UTC()
	for _, book := range readingSixBooks {
		digest := "fixture-reading-" + book.id
		end := now.Add(-book.lastRead)
		start := end.Add(-time.Duration(book.duration) * time.Second)
		s.mu.Lock()
		s.books = append(s.books, domain.SourceMaterialSummary{
			Source: domain.SourceMaterial{
				ID: book.id, OwnerID: owner, Language: book.language,
				Title: book.title, MediaType: "application/epub+zip",
				ContentRevisionID: digest + "-revision", ContentSnapshotID: digest + "-snapshot",
			},
			BookID: book.id, BookTitle: book.title, BookAuthor: book.author,
			Signals: analyzedSignals, AnalysisRunID: digest + "-run", CorpusID: digest + "-corpus",
		})
		s.mu.Unlock()
		// The run starts the day before the visit, so the visit lies in the
		// current run and its Reading day can qualify.
		s.SeedBookStatus(owner, book.id, digest, "fixture-reading-device",
			start.Add(-24*time.Hour).Format(time.DateOnly), domain.BookStatusReading, start)
		s.SeedBookPageVisits(owner, book.id, digest, "Fixture Boox", []domain.PageVisit{{
			Page: book.page, TotalPages: book.totalPages, Start: start, Duration: book.duration,
		}})
	}
}

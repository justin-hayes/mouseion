package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"errors"
	"slices"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureBookText is the analysed text of an owner's Book: the Document digest
// of the content revision its analysis was built from and that snapshot's units
// in reading order.
type fixtureBookText struct {
	owner, bookID, digest string
	units                 []domain.ExtractedUnit
}

// SeedBookText gives the owner's Book an analysed content revision carrying the
// Document digest, with the snapshot units in reading order, so a Device
// position pushed for the digest anchors to a chapter. The digest is also one
// the Book carries, so a push for it links to the Book. A second call replaces
// the text, as re-analysis does.
func (s *Store) SeedBookText(owner, bookID, digest string, units []domain.ExtractedUnit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seedBookTextLocked(owner, bookID, digest, units)
}

// seedBookTextLocked is SeedBookText for callers that hold s.mu.
func (s *Store) seedBookTextLocked(owner, bookID, digest string, units []domain.ExtractedUnit) {
	s.bookTexts = slices.DeleteFunc(s.bookTexts, func(text fixtureBookText) bool { return text.owner == owner && text.bookID == bookID })
	s.bookTexts = append(s.bookTexts, fixtureBookText{owner: owner, bookID: bookID, digest: digest, units: slices.Clone(units)})
	if !slices.Contains(s.booksCarryingDigestLocked(owner, digest), bookID) {
		s.bookDocumentDigests = append(s.bookDocumentDigests, fixtureBookDigest{owner: owner, bookID: bookID, digest: digest})
	}
}

// attachReadingChapterLocked derives the chapter of the Book's latest Device
// report, as the Postgres detail read does. Only the detail read calls it, so
// the lists carry no anchor. Callers hold s.mu.
func (s *Store) attachReadingChapterLocked(book *domain.MyBook) {
	position := book.ReadingPosition
	if position == nil || position.Source != domain.PositionSourceProgressSync {
		return
	}
	i := s.latestPositionReportLocked(book.Book.OwnerID, book.Book.ID, func(fixturePositionReport) bool { return true })
	latest := s.positionReports[i]
	report := domain.ChapterReport{Source: latest.source, Digest: latest.digest, Progress: latest.progress}
	var text *domain.ChapterText
	if book.Acquired != nil && book.Classification().AnalysisInEffect() {
		analysed := s.analysedTextLocked(book.Book.OwnerID, book.Book.ID, report.Digest)
		text = &analysed
	}
	chapter, err := domain.AnchorChapter(report, text)
	if err == nil {
		position.Chapter = &chapter
		return
	}
	if refusal, ok := errors.AsType[domain.ChapterRefusalError](err); ok {
		position.ChapterRefusal = refusal
	}
}

// analysedTextLocked is the Book's seeded text, carrying no units when the
// report's digest is not the analysed revision's. A Book with no seeded text
// has an analysed revision with no digest. Callers hold s.mu.
func (s *Store) analysedTextLocked(owner, bookID, reportDigest string) domain.ChapterText {
	for _, seeded := range s.bookTexts {
		if seeded.owner != owner || seeded.bookID != bookID {
			continue
		}
		text := domain.ChapterText{DocumentDigest: seeded.digest}
		if seeded.digest == reportDigest {
			text.Units = seeded.units
		}
		return text
	}
	return domain.ChapterText{}
}

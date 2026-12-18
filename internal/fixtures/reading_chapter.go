package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"slices"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureBookText is the analysed text of an owner's Book: the Document digest
// of the content revision its analysis was built from and that snapshot's units
// in reading order.
type fixtureBookText struct {
	owner, bookID, digest string
	// acceptedDigests are further digests the revision accepts, beside digest.
	acceptedDigests []string
	units           []domain.ExtractedUnit
	// unselected holds the spine indexes of units Study leaves out, such as
	// front matter. Only contract scenarios set it.
	unselected map[uint64]bool
	// content, contract and matched are the revision's bytes, the extraction
	// contract and the matched Markup convention of its snapshot, when seeded
	// with them; positions are located in the bytes.
	content  []byte
	contract int
	matched  domain.MatchedConvention
}

// digests is every Document digest the Book's revision accepts.
func (t fixtureBookText) digests() []string {
	return append([]string{t.digest}, t.acceptedDigests...)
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

// attachReadingChapterLocked derives the chapter of the Book's latest report,
// as the Postgres detail read does. Only GetBookDetailWithChapter calls it, so
// the lists and Study carry no anchor. Callers hold s.mu.
func (s *Store) attachReadingChapterLocked(book *domain.MyBook) error {
	position := book.ReadingPosition
	if position == nil {
		return nil
	}
	i := s.latestPositionReportLocked(book.Book.OwnerID, book.Book.ID, func(fixturePositionReport) bool { return true })
	latest := s.positionReports[i]
	report := domain.ChapterReport{Source: latest.source, Digest: latest.digest, Progress: latest.progress}
	if err := report.LocationRefusal(); err != nil {
		return domain.SetPositionChapter(position, domain.ChapterAnchor{}, err)
	}
	var text *domain.ChapterText
	if book.Acquired != nil && book.Acquired.Source.ContentRevisionID != "" {
		revisionText := s.chapterTextLocked(book.Book.OwnerID, book.Book.ID, report.Digest, book.Classification().AnalysisInEffect())
		text = &revisionText
	}
	chapter, err := domain.AnchorChapter(report, text)
	if err := domain.SetPositionChapter(position, chapter, err); err != nil || position.Chapter == nil {
		return err
	}
	position.Sentence = s.reportSentenceLocked(book.Book.OwnerID, book.Book.ID, latest)
	return nil
}

// chapterTextLocked is the Book's seeded text, carrying no units unless an
// analysis is in effect and the report's digest is the revision's. A Book with
// no seeded text has a revision with no digest. Callers hold s.mu.
func (s *Store) chapterTextLocked(owner, bookID, reportDigest string, analysed bool) domain.ChapterText {
	for _, seeded := range s.bookTexts {
		if seeded.owner != owner || seeded.bookID != bookID {
			continue
		}
		text := domain.ChapterText{Analysed: analysed, DocumentDigests: seeded.digests()}
		if analysed && slices.Contains(seeded.digests(), reportDigest) {
			text.Units = seeded.units
		}
		return text
	}
	return domain.ChapterText{Analysed: analysed}
}

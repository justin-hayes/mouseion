package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixturePageVisit is one stored Page visit, the Device that sent it and when
// the server received it.
type fixturePageVisit struct {
	owner, deviceID string
	visit           domain.PageVisit
	received        time.Time
}

// fixtureStatisticsDocument is what statistics know of a document, one per
// owner, digest, title and authors.
type fixtureStatisticsDocument struct {
	owner    string
	document domain.PageVisitDocument
	lastSeen time.Time
}

// RecordPageVisits stores the batch's Page visits as the Postgres store does:
// one visit per owner, digest, page and start, the rest duplicates. The
// batch's statistics are kept first, then its documents registered. A
// dismissed digest keeps no statistics document, and its visits are dropped and
// counted as accepted.
func (s *Store) RecordPageVisits(_ context.Context, owner, deviceID string, batch domain.PageVisitBatch, at time.Time) (domain.PageVisitReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range batch.Documents {
		if !s.kosyncProgress[kosyncKey{owner, d.Digest}].dismissed {
			s.recordStatisticsDocumentLocked(owner, d, at)
		}
	}
	for _, document := range batch.LookupDocuments() {
		s.registerKosyncDocumentLocked(owner, deviceID, document, at)
	}
	var receipt domain.PageVisitReceipt
	var touched []domain.PageVisit
	for _, v := range batch.Visits {
		if s.kosyncProgress[kosyncKey{owner, v.Digest}].dismissed {
			receipt.Accepted++
			continue
		}
		if s.hasPageVisitLocked(owner, v) {
			receipt.Duplicates++
			continue
		}
		s.pageVisits = append(s.pageVisits, fixturePageVisit{owner: owner, deviceID: deviceID, visit: v, received: at})
		receipt.Accepted++
		touched = append(touched, v)
	}
	s.replaceStatisticsPositionsLocked(owner, touched)
	return receipt, nil
}

// replaceStatisticsPositionsLocked rewrites the statistics Position report of
// each Reading day the stored visits touched, for each digest linked to a Book,
// computed over all the day's stored visits as the Postgres store does. The
// day's earlier report is deleted and the new one appended. Callers hold s.mu.
func (s *Store) replaceStatisticsPositionsLocked(owner string, touched []domain.PageVisit) {
	for _, key := range domain.TouchedReadingDays(touched) {
		bookID, linked := s.linkedBookLocked(owner, key.Digest)
		if !linked {
			continue
		}
		var visits []domain.PageVisit
		for _, stored := range s.pageVisits {
			if stored.owner == owner && stored.visit.Digest == key.Digest && domain.ReadingDay(stored.visit.Start) == key.Day {
				visit := stored.visit
				visit.DeviceID = stored.deviceID
				visits = append(visits, visit)
			}
		}
		s.positionReports = slices.DeleteFunc(s.positionReports, func(r fixturePositionReport) bool {
			return r.owner == owner && r.bookID == bookID && r.source == domain.PositionSourceStatistics && r.digest == key.Digest && r.readingDay == key.Day
		})
		for _, p := range domain.StatisticsPositions(visits) {
			s.positionReports = append(s.positionReports, fixturePositionReport{
				owner: owner, bookID: bookID, fraction: p.Fraction, recordedAt: p.RecordedAt,
				source: domain.PositionSourceStatistics, deviceRef: p.DeviceID, digest: key.Digest, readingDay: p.Day,
			})
		}
	}
}

func (s *Store) hasPageVisitLocked(owner string, v domain.PageVisit) bool {
	for _, stored := range s.pageVisits {
		if stored.owner == owner && stored.visit.Digest == v.Digest && stored.visit.Page == v.Page && stored.visit.Start.Equal(v.Start) {
			return true
		}
	}
	return false
}

func (s *Store) recordStatisticsDocumentLocked(owner string, d domain.PageVisitDocument, at time.Time) {
	for i, stored := range s.statisticsDocuments {
		if stored.owner == owner && stored.document.Digest == d.Digest && stored.document.Title == d.Title && stored.document.Authors == d.Authors {
			s.statisticsDocuments[i] = fixtureStatisticsDocument{owner: owner, document: d, lastSeen: at}
			return
		}
	}
	s.statisticsDocuments = append(s.statisticsDocuments, fixtureStatisticsDocument{owner: owner, document: d, lastSeen: at})
}

// documentTitleLocked is the title and authors a listing shows for the digest:
// what kosync and the plugin's Lookups sent, and for either of them that is
// empty, that of the statistics document seen most recently under the digest
// (ties go to the lesser title, then authors), as the Postgres store does.
// Callers hold s.mu.
func (s *Store) documentTitleLocked(owner, digest string, metadata domain.KosyncMetadata) (title, authors string) {
	title, authors = metadata.Title, metadata.Authors
	var latest *fixtureStatisticsDocument
	for i := range s.statisticsDocuments {
		d := &s.statisticsDocuments[i]
		if d.owner != owner || d.document.Digest != digest {
			continue
		}
		if latest == nil || statisticsDocumentSeenAfter(*d, *latest) {
			latest = d
		}
	}
	if latest == nil {
		return title, authors
	}
	if title == "" {
		title = latest.document.Title
	}
	if authors == "" {
		authors = latest.document.Authors
	}
	return title, authors
}

func statisticsDocumentSeenAfter(a, b fixtureStatisticsDocument) bool {
	if c := a.lastSeen.Compare(b.lastSeen); c != 0 {
		return c > 0
	}
	if c := strings.Compare(a.document.Title, b.document.Title); c != 0 {
		return c < 0
	}
	return a.document.Authors < b.document.Authors
}

// BookReadingTime is the owner's Book's Reading time over its linked digests.
func (s *Store) BookReadingTime(_ context.Context, owner, bookID string) (domain.BookReadingTime, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var visits []domain.PageVisit
	for _, stored := range s.pageVisits {
		if book, linked := s.linkedBookLocked(owner, stored.visit.Digest); stored.owner == owner && linked && book == bookID {
			visits = append(visits, stored.visit)
		}
	}
	return domain.BookReadingTime{Total: domain.ReadingTime(visits), Visits: len(visits)}, nil
}

// BookReadingDays is the owner's Book's Reading days over its linked digests,
// as the Postgres store reads them: limit days after skipping offset, newest
// first.
func (s *Store) BookReadingDays(_ context.Context, owner, bookID string, offset, limit int) (domain.BookReadingDays, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	totals := map[string]time.Duration{}
	for _, stored := range s.pageVisits {
		if book, linked := s.linkedBookLocked(owner, stored.visit.Digest); stored.owner == owner && linked && book == bookID {
			totals[domain.ReadingDay(stored.visit.Start)] += domain.ReadingTime([]domain.PageVisit{stored.visit})
		}
	}
	names := slices.Sorted(func(yield func(string) bool) {
		for day := range totals {
			if !yield(day) {
				return
			}
		}
	})
	slices.Reverse(names)
	days := domain.BookReadingDays{Count: len(names)}
	if len(names) > 0 {
		days.Last = names[0]
	}
	if offset < len(names) {
		page := names[offset:min(len(names), offset+limit)]
		days.More = offset+limit < len(names)
		for _, day := range page {
			days.Days = append(days.Days, domain.ReadingDayTime{Day: day, Total: totals[day]})
		}
	}
	return days, nil
}

// LanguageReadingDays is the owner's Reading time in the language per Reading
// day, oldest first, as the Postgres store reads it: the visits that started in
// [since, until), of every Book of the chosen language with a linked digest,
// removed Books included.
func (s *Store) LanguageReadingDays(_ context.Context, owner, language string, since, until time.Time) ([]domain.ReadingDayTime, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inLanguage := map[string]bool{}
	books := append(s.fixtureBooksFromSources(owner), s.fixtureBooksFromMetadata(owner)...)
	for _, book := range books {
		if book.Book.LanguageState == domain.LanguageChosen && normalizeFixtureLanguage(book.Book.LanguageTag) == normalizeFixtureLanguage(language) {
			inLanguage[book.Book.ID] = true
		}
	}
	totals := map[string]time.Duration{}
	for _, stored := range s.pageVisits {
		if stored.owner != owner || stored.visit.Start.Before(since) || !stored.visit.Start.Before(until) {
			continue
		}
		if book, linked := s.linkedBookLocked(owner, stored.visit.Digest); linked && inLanguage[book] {
			totals[domain.ReadingDay(stored.visit.Start)] += domain.ReadingTime([]domain.PageVisit{stored.visit})
		}
	}
	days := make([]domain.ReadingDayTime, 0, len(totals))
	for _, day := range slices.Sorted(maps.Keys(totals)) {
		days = append(days, domain.ReadingDayTime{Day: day, Total: totals[day]})
	}
	return days, nil
}

// SeedBookPageVisits links the Document digest to the Book and stores the Page
// visits as sent by a Device named deviceName, for browser scenarios. The
// visits give the Book its statistics Position reports.
func (s *Store) SeedBookPageVisits(owner, bookID, digest, deviceName string, visits []domain.PageVisit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deviceNames == nil {
		s.deviceNames = map[string]string{}
	}
	deviceID := "seeded-device-" + deviceName
	s.deviceNames[deviceID] = deviceName
	received := time.Now()
	s.linkDocumentLocked(owner, digest, bookID, domain.LinkAutomatic, received)
	var stored []domain.PageVisit
	for _, v := range visits {
		v.Digest = digest
		s.pageVisits = append(s.pageVisits, fixturePageVisit{owner: owner, deviceID: deviceID, visit: v, received: received})
		stored = append(stored, v)
	}
	s.replaceStatisticsPositionsLocked(owner, stored)
}

// statisticsTitlesLocked is the distinct titles of the owner's statistics
// documents under the digest, in byte order. Callers hold s.mu.
func (s *Store) statisticsTitlesLocked(owner, digest string) []string {
	var titles []string
	for _, d := range s.statisticsDocuments {
		if d.owner == owner && d.document.Digest == digest {
			titles = append(titles, d.document.Title)
		}
	}
	return domain.DistinctTitles(titles)
}

// titleAmbiguousLocked reports whether the owner's statistics report the digest
// under several titles, and which. Callers hold s.mu.
func (s *Store) titleAmbiguousLocked(owner, digest string) ([]string, bool) {
	titles := s.statisticsTitlesLocked(owner, digest)
	return titles, domain.TitlesAmbiguous(titles)
}

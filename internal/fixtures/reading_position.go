package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixturePositionReport is one recorded Position report. Reports are kept in
// insertion order, which breaks a tie between equal recorded times.
type fixturePositionReport struct {
	owner, bookID string
	fraction      float64
	recordedAt    time.Time
	// source is progress_sync when a Device pushed the report or statistics
	// when its Page visits made one; deviceRef is the Device that did.
	source    domain.PositionSource
	deviceRef string
	// digest and progress are the Document digest and KOReader progress string
	// of a device report.
	digest, progress string
	// readingDay is the Reading day (YYYY-MM-DD) of a statistics report, empty
	// for any other.
	readingDay string
	// anchor is where the report is anchored in the analysed text, nil until
	// anchoring ran. It lives and dies with the report, as the Postgres anchor
	// cascades from it.
	anchor *fixturePositionAnchor
}

// inReadingLocked reports whether the Book is in the owner's Reading. Callers
// hold s.mu.
func (s *Store) inReadingLocked(owner, bookID string) (bool, error) {
	books, err := s.myBooksForOwner(owner)
	if err != nil {
		return false, err
	}
	for _, book := range books {
		if book.Book.ID == bookID {
			return true, nil
		}
	}
	return false, nil
}

// latestPositionReportLocked is the index of the Book's latest report that
// keep accepts, by recorded time with the later insertion winning a tie, or -1.
// Callers hold s.mu.
func (s *Store) latestPositionReportLocked(owner, bookID string, keep func(fixturePositionReport) bool) int {
	latest := -1
	for i, report := range s.positionReports {
		if report.owner != owner || report.bookID != bookID || !keep(report) {
			continue
		}
		if latest < 0 || !report.recordedAt.Before(s.positionReports[latest].recordedAt) {
			latest = i
		}
	}
	return latest
}

// readingPositionLocked is the Book's latest report. Callers hold s.mu.
func (s *Store) readingPositionLocked(owner, bookID string) *domain.ReadingPosition {
	i := s.latestPositionReportLocked(owner, bookID, func(fixturePositionReport) bool { return true })
	if i < 0 {
		return nil
	}
	latest := s.positionReports[i]
	return &domain.ReadingPosition{Fraction: latest.fraction, Source: latest.source, DeviceName: s.deviceNames[latest.deviceRef], RecordedAt: latest.recordedAt}
}

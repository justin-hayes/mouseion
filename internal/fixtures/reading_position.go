package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixturePositionReport is one recorded Position report. Reports are kept in
// insertion order, which breaks a tie between equal recorded times.
type fixturePositionReport struct {
	owner, bookID string
	entry         domain.PositionEntry
	recordedAt    time.Time
	// source is manual unless a Device pushed the report; deviceRef is the
	// Device that did.
	source    domain.PositionSource
	deviceRef string
	// digest and progress are the Document digest and KOReader progress string
	// of a device report, empty for a manual one.
	digest, progress string
	// readingDay is the Reading day (YYYY-MM-DD) of a statistics report, empty
	// for any other.
	readingDay string
	// anchor is where the report is anchored in the analysed text, nil until
	// anchoring ran. It lives and dies with the report, as the Postgres anchor
	// cascades from it.
	anchor *fixturePositionAnchor
}

// RecordManualPosition records the learner's own Position report for a Book in
// their Reading, as the Postgres store does.
func (s *Store) RecordManualPosition(_ context.Context, owner, bookID string, entry domain.PositionEntry, recordedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.inReadingLocked(owner, bookID) {
		return domain.ErrNotFound
	}
	s.positionReports = append(s.positionReports, fixturePositionReport{owner: owner, bookID: bookID, entry: entry, recordedAt: recordedAt, source: domain.PositionSourceManual})
	return nil
}

// WithdrawManualPosition deletes the Book's latest report when it is manual. A
// report a Device pushed is domain.ErrLatestPositionNotManual.
func (s *Store) WithdrawManualPosition(_ context.Context, owner, bookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.inReadingLocked(owner, bookID) {
		return domain.ErrNotFound
	}
	latest := s.latestPositionReportLocked(owner, bookID, func(fixturePositionReport) bool { return true })
	if latest < 0 {
		return domain.ErrNothingToUndo
	}
	if s.positionReports[latest].source != domain.PositionSourceManual {
		return domain.ErrLatestPositionNotManual
	}
	s.positionReports = slices.Delete(s.positionReports, latest, latest+1)
	return nil
}

// inReadingLocked reports whether the Book is in the owner's Reading. Callers
// hold s.mu.
func (s *Store) inReadingLocked(owner, bookID string) bool {
	for _, book := range s.myBooksForOwner(owner) {
		if book.Book.ID == bookID {
			return true
		}
	}
	return false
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
	position := &domain.ReadingPosition{Fraction: latest.entry.Fraction, Source: latest.source, DeviceName: s.deviceNames[latest.deviceRef], RecordedAt: latest.recordedAt}
	if latest.entry.Place != nil {
		place := *latest.entry.Place
		position.Place = &place
	}
	return position
}

// rememberedPageCountLocked is the page count of the Book's latest report that
// has one, or zero. Callers hold s.mu.
func (s *Store) rememberedPageCountLocked(owner, bookID string) int {
	i := s.latestPositionReportLocked(owner, bookID, func(r fixturePositionReport) bool {
		return r.source == domain.PositionSourceManual && r.entry.Place != nil
	})
	if i < 0 {
		return 0
	}
	return s.positionReports[i].entry.Place.Count
}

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
}

// RecordManualPosition records the learner's own Position report for a Book in
// their Reading, as the Postgres store does.
func (s *Store) RecordManualPosition(_ context.Context, owner, bookID string, entry domain.PositionEntry, recordedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.inReadingLocked(owner, bookID) {
		return domain.ErrNotFound
	}
	s.positionReports = append(s.positionReports, fixturePositionReport{owner: owner, bookID: bookID, entry: entry, recordedAt: recordedAt})
	return nil
}

// WithdrawManualPosition deletes the Book's latest report when it is manual.
func (s *Store) WithdrawManualPosition(_ context.Context, owner, bookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.inReadingLocked(owner, bookID) {
		return domain.ErrNotFound
	}
	latest := -1
	for i := range s.positionReports {
		report := s.positionReports[i]
		if report.owner != owner || report.bookID != bookID {
			continue
		}
		if latest < 0 || !report.recordedAt.Before(s.positionReports[latest].recordedAt) {
			latest = i
		}
	}
	if latest < 0 {
		return domain.ErrNothingToUndo
	}
	// Every fixture report is manual today; a device source would refuse here.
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

// readingPositionLocked is the Book's latest report by recorded time, the later
// insertion winning a tie. Callers hold s.mu.
func (s *Store) readingPositionLocked(owner, bookID string) *domain.ReadingPosition {
	var latest *fixturePositionReport
	for i := range s.positionReports {
		report := &s.positionReports[i]
		if report.owner != owner || report.bookID != bookID {
			continue
		}
		if latest == nil || !report.recordedAt.Before(latest.recordedAt) {
			latest = report
		}
	}
	if latest == nil {
		return nil
	}
	position := &domain.ReadingPosition{Fraction: latest.entry.Fraction, Source: domain.PositionSourceManual, RecordedAt: latest.recordedAt}
	if latest.entry.Place != nil {
		place := *latest.entry.Place
		position.Place = &place
	}
	return position
}

// rememberedPageCountLocked is the page count of the Book's latest manual
// report that has one, or zero. Callers hold s.mu.
func (s *Store) rememberedPageCountLocked(owner, bookID string) int {
	var latest *fixturePositionReport
	for i := range s.positionReports {
		report := &s.positionReports[i]
		if report.owner != owner || report.bookID != bookID || report.entry.Place == nil {
			continue
		}
		if latest == nil || !report.recordedAt.Before(latest.recordedAt) {
			latest = report
		}
	}
	if latest == nil {
		return 0
	}
	return latest.entry.Place.Count
}

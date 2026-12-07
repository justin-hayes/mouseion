package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

import (
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ReadingTimeMinutes are the minutes SeedReadingTime records on the Current
// reading's Reading days, today's first: 12 today, 10 two days ago and 5 four
// days ago, so the panel reads "27 min on 3 days".
var ReadingTimeMinutes = [...]int{12, 0, 10, 0, 5}

// SeedReadingTime gives the Current reading's Book Page visits on three of the
// last six Reading days, dated relative to now so the panel's window always
// holds them, and a visit from before the window that it leaves out. Each visit
// starts an hour into its Reading day, so Reading days never shift with the
// clock. The statistics positions the visits derive are dropped, as for the default shelf, so the Book has no position the visits invented.
func (s *Store) SeedReadingTime(owner string, now time.Time) {
	today := domain.StudyDayStart(now)
	var visits []domain.PageVisit
	add := func(daysAgo, minutes int) {
		start := time.Date(today.Year(), today.Month(), today.Day()-daysAgo, domain.StudyDayStartHour+1, 0, 0, 0, domain.StudyLocation())
		visits = append(visits, domain.PageVisit{Page: len(visits) + 10, TotalPages: 300, Start: start, Duration: minutes * 60})
	}
	for daysAgo, minutes := range ReadingTimeMinutes {
		if minutes > 0 {
			add(daysAgo, minutes)
		}
	}
	add(len(ReadingTimeMinutes)+3, 40)
	s.SeedBookPageVisits(owner, BookID, "fixture-current-de", "Fixture Boox", visits)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.positionReports = slices.DeleteFunc(s.positionReports, func(report fixturePositionReport) bool {
		return report.owner == owner && report.bookID == BookID && report.source == domain.PositionSourceStatistics
	})
}

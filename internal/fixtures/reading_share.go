package fixtures

// Contract status: illustrative. Canned reading state for browser scenarios;
// not held to internal/storecontract parity (ADR 0088).

import (
	"context"
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureReadingShare is what one Book's reading covered. The fixture store has
// no analysed text to measure shares against, so a scenario seeds the units and
// total its Read spans stand for.
type fixtureReadingShare struct {
	owner, bookID string
	share         domain.BookReadingShare
}

// SeededReadingShareUnit is one selected unit's canned share of what was read.
// An empty LastRead means no counting Read span showed it.
type SeededReadingShareUnit struct {
	UnitID   string
	Title    string
	Share    int
	LastRead time.Time
}

// SeedBookReadingShare records what the Book's reading covered: its selected
// units in reading order with their shares and last read times, and the total
// share.
func (s *Store) SeedBookReadingShare(owner, bookID string, total int, seeded []SeededReadingShareUnit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	share := domain.BookReadingShare{Total: total}
	for _, unit := range seeded {
		share.Units = append(share.Units, domain.BookReadingShareUnit{
			UnitID: unit.UnitID, Title: unit.Title, Share: unit.Share, LastRead: unit.LastRead,
		})
	}
	s.readingShares = append(s.readingShares, fixtureReadingShare{owner: owner, bookID: bookID, share: share})
}

// BookReadingShare is what the learner read of the owner's Book, from the
// scenario's seeded units and total. It is empty for a Book with no seeded
// reading, as the Postgres store is empty when nothing is placed in the current
// analysis.
func (s *Store) BookReadingShare(_ context.Context, owner, bookID string) (domain.BookReadingShare, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, seeded := range s.readingShares {
		if seeded.owner == owner && seeded.bookID == bookID {
			return domain.BookReadingShare{Units: slices.Clone(seeded.share.Units), Total: seeded.share.Total}, nil
		}
	}
	return domain.BookReadingShare{}, nil
}

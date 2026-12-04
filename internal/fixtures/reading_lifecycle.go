package fixtures

// Contract status: contractual. Current reading lifecycle transitions must
// match internal/storecontract scenarios shared with PostgreSQL (ADR 0088). The
// fixtures harness in storecontract_test.go runs them.

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

func (s *Store) ImportPreviouslyRead(_ context.Context, owner, bookID string) (domain.ReadingCompletion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := fixtureBookKey(owner, bookID)
	if completion, ok := s.importedHistory[key]; ok {
		return completion, nil
	}
	if !s.markFixturePreviouslyReadLocked(owner, bookID) {
		return domain.ReadingCompletion{}, domain.ErrNotFound
	}
	return s.importedHistory[key], nil
}

// GetCurrentReadingAcrossLanguages is the fixture's one Current reading across
// every study language.
func (s *Store) GetCurrentReadingAcrossLanguages(_ context.Context, owner string) (domain.CurrentReading, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fixtureCurrentReading(owner, s.fixtureReadingProjectionLocked(owner)), nil
}

// fixtureCurrentReading projects the one Current reading as a CurrentReading.
func fixtureCurrentReading(owner string, projection domain.ReadingProjection) domain.CurrentReading {
	current := projection.CurrentAcrossLanguages
	if current == nil {
		return domain.CurrentReading{}
	}
	since, err := time.Parse(time.DateOnly, current.ReadingSince)
	if err != nil {
		since = time.Time{}
	}
	return domain.CurrentReading{
		OwnerID: owner, Language: current.Language, BookID: current.BookID,
		CreatedAt: since, UpdatedAt: since,
	}
}

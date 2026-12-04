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

func (s *Store) GetCurrentReading(_ context.Context, owner, language string) (domain.CurrentReading, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = normalizeFixtureLanguage(language)
	if language == "" {
		return domain.CurrentReading{}, nil
	}
	for _, current := range s.fixtureReadingProjectionLocked(owner).Current {
		if current.Language != language {
			continue
		}
		since, err := time.Parse(time.DateOnly, current.ReadingSince)
		if err != nil {
			since = time.Time{}
		}
		return domain.CurrentReading{
			OwnerID: owner, Language: language, BookID: current.BookID,
			CreatedAt: since, UpdatedAt: since,
		}, nil
	}
	return domain.CurrentReading{}, nil
}

// GetCurrentReadingAcrossLanguages is the fixture's cross-language Current
// reading, projected the same way as GetCurrentReading.
func (s *Store) GetCurrentReadingAcrossLanguages(_ context.Context, owner string) (domain.CurrentReading, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.fixtureReadingProjectionLocked(owner).CurrentAcrossLanguages
	if current == nil {
		return domain.CurrentReading{}, nil
	}
	since, err := time.Parse(time.DateOnly, current.ReadingSince)
	if err != nil {
		since = time.Time{}
	}
	return domain.CurrentReading{
		OwnerID: owner, Language: current.Language, BookID: current.BookID,
		CreatedAt: since, UpdatedAt: since,
	}, nil
}

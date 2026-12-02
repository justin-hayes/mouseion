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
	key := fixtureDispositionKey(owner, bookID)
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

// EndCurrentReading clears the language's current reading. It names no
// commitment; domain.ErrNotFound reports that none was current.
func (s *Store) EndCurrentReading(_ context.Context, owner, language string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := fixtureGoalKey(owner, normalizeFixtureLanguage(language))
	if _, ok := s.currentReadings[key]; !ok {
		return domain.ErrNotFound
	}
	delete(s.currentReadings, key)
	return nil
}

// FinishCurrentReading appends a Reading completion for the language's current
// reading, returns its Book to the Inbox, and clears the role. It has no
// vocabulary effect; domain.ErrNotFound reports that none was current.
func (s *Store) FinishCurrentReading(_ context.Context, owner, language string) (domain.CurrentReadingFinishResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = normalizeFixtureLanguage(language)
	key := fixtureGoalKey(owner, language)
	goal, ok := s.currentReadings[key]
	if !ok {
		return domain.CurrentReadingFinishResult{}, domain.ErrNotFound
	}
	now := time.Now()
	completion := domain.ReadingCompletion{
		OwnerID: owner, Language: language, BookID: goal.BookID, CompletedAt: now,
		Source: domain.ReadingCompletionCurrentReading,
	}
	s.readingHistory[s.nextReadingHistoryKeyLocked(owner, language)] = completion
	s.dispositions[fixtureDispositionKey(owner, goal.BookID)] = domain.BookDispositionInbox
	delete(s.currentReadings, key)
	return domain.CurrentReadingFinishResult{Completion: domain.CurrentReadingCompletion{
		OwnerID: owner, Language: language, BookID: goal.BookID, CompletedAt: now,
	}}, nil
}

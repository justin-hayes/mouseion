package fixtures

// Contract status: contractual. Study status reading and setting must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyLanguageStatuses is the Study status the learner chose for each study
// language; a language with none is absent and is Acquiring.
func (s *Store) StudyLanguageStatuses(_ context.Context, owner string) (map[string]domain.StudyStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.studyStatuses[owner]), nil
}

// SetStudyLanguageStatus records the language's Study status and nothing else.
func (s *Store) SetStudyLanguageStatus(_ context.Context, owner, language string, status domain.StudyStatus, _ time.Time) error {
	if _, ok := domain.ParseStudyStatus(string(status)); !ok {
		return fmt.Errorf("set Study status: unknown status %q", status)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.studyStatuses == nil {
		s.studyStatuses = map[string]map[string]domain.StudyStatus{}
	}
	if s.studyStatuses[owner] == nil {
		s.studyStatuses[owner] = map[string]domain.StudyStatus{}
	}
	s.studyStatuses[owner][language] = status
	return nil
}

// StudyLanguagePriorities is the position the learner gave each study language;
// a language not placed is absent.
func (s *Store) StudyLanguagePriorities(_ context.Context, owner string) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.studyPriorities[owner]), nil
}

// SetStudyLanguagePriorities records the positions together or not at all and
// leaves every Study status alone.
func (s *Store) SetStudyLanguagePriorities(_ context.Context, owner string, positions map[string]int, _ time.Time) error {
	for language, position := range positions {
		if position < 1 {
			return fmt.Errorf("set Study priorities: position %d of %q is not positive", position, language)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.studyPriorities == nil {
		s.studyPriorities = map[string]map[string]int{}
	}
	if s.studyPriorities[owner] == nil {
		s.studyPriorities[owner] = map[string]int{}
	}
	maps.Copy(s.studyPriorities[owner], positions)
	return nil
}

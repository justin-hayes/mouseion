package fixtures

// Contract status: contractual. Production choice transitions must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyProductionChoices returns the learner's Production choices in the
// study language, keyed by the word's vocabulary identity. The language is
// normalized, and an identity with no choice is absent.
func (s *Store) ListStudyProductionChoices(_ context.Context, owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	choices := map[domain.StudyItem]domain.StudyProductionChoice{}
	for _, item := range s.studyProductionChoices {
		if item.OwnerID == owner && item.Language == language {
			choices[item.StudyItem] = item.Choice
		}
	}
	return choices, nil
}

// SetStudyProductionChoice records the learner's choice for the word whose
// Study progress the card named. The latest choice wins; a same-value repeat
// is a no-op that moves no time. ErrNotFound means the word is not the
// learner's in the language; ErrInvalidStudyProductionChoice means the item is
// an Idiom or the choice is not include or exclude.
func (s *Store) SetStudyProductionChoice(_ context.Context, owner, language, progressID string, choice domain.StudyProductionChoice, chosenAt time.Time) (domain.StudyProductionChoiceChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	progress := s.progressByIDLocked(owner, progressID)
	if progress == nil || progress.Language != language {
		return domain.StudyProductionChoiceChange{}, errNotFound
	}
	if progress.IsIdiom() {
		return domain.StudyProductionChoiceChange{}, domain.ErrInvalidStudyProductionChoice
	}
	parsed, ok := domain.ParseStudyProductionChoice(string(choice))
	if !ok {
		return domain.StudyProductionChoiceChange{}, domain.ErrInvalidStudyProductionChoice
	}
	choice = parsed
	for i := range s.studyProductionChoices {
		item := &s.studyProductionChoices[i]
		if item.OwnerID != owner || item.StudyItem != progress.StudyItem {
			continue
		}
		change := domain.StudyProductionChoiceChange{
			PreviousChoice: item.Choice, PreviousChosenAt: item.ChosenAt,
		}
		if item.Choice == choice {
			change.Current = *item
			return change, nil
		}
		item.Choice = choice
		item.ChosenAt = chosenAt.UTC()
		updated := chosenAt.UTC()
		if !updated.After(item.UpdatedAt) {
			updated = item.UpdatedAt.Add(time.Microsecond)
		}
		item.UpdatedAt = updated
		change.Current, change.Changed = *item, true
		return change, nil
	}
	s.studyProductionChoiceSeq++
	item := domain.StudyProductionChoiceRecord{
		ID: fmt.Sprintf("fixture-study-production-choice-%d", s.studyProductionChoiceSeq), OwnerID: owner,
		StudyItem: progress.StudyItem, Choice: choice,
		ChosenAt: chosenAt.UTC(), CreatedAt: chosenAt.UTC(), UpdatedAt: chosenAt.UTC(),
	}
	s.studyProductionChoices = append(s.studyProductionChoices, item)
	return domain.StudyProductionChoiceChange{Current: item, Changed: true}, nil
}

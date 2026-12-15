package fixtures

// Contract status: contractual. Study status reading and setting must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyLanguageStatuses is the Study status the learner chose for each study
// language; a language with none is absent and is Acquiring.
func (s *Store) StudyLanguageStatuses(_ context.Context, owner string) (map[string]domain.StudyStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.studyStatuses[owner]), nil
}

// SetStudyLanguageStatus records the language's Study status. Pausing removes
// today's unshown Production plan entries with reason status; unpausing or
// changing the status restores eligible removed entries.
func (s *Store) SetStudyLanguageStatus(_ context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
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
	normalized := canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	if status == domain.StudyStatusPaused {
		for i := range s.studyDayPlans {
			plan := &s.studyDayPlans[i]
			if plan.OwnerID != owner || plan.Language != normalized || plan.StudyDay != studyDay {
				continue
			}
			for j := range plan.Items {
				item := &plan.Items[j]
				if !studyDayPlanItemIsProduction(*item) || !item.ShownAt.IsZero() || !item.CompletedAt.IsZero() || !item.RemovedAt.IsZero() {
					continue
				}
				item.RemovedAt = now.UTC()
				item.RemovedReason = domain.StudyDayPlanRemovedStatus
			}
		}
		return nil
	}
	s.restoreStatusProductionPlanItemsLocked(owner, normalized, studyDay)
	return nil
}

// restoreStatusProductionPlanItemsLocked restores eligible status-removed
// Production entries of the day's plan. The caller holds s.mu.
func (s *Store) restoreStatusProductionPlanItemsLocked(owner, language, studyDay string) {
	progress := s.listStudyProgressLocked(owner, language)
	byIdentity := make(map[domain.StudyItem]domain.StudyProgress, len(progress))
	for _, word := range progress {
		byIdentity[planItemIdentity(word.StudyItem)] = word
	}
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		for j := range plan.Items {
			item := &plan.Items[j]
			if !studyDayPlanItemIsProduction(*item) || item.RemovedReason != domain.StudyDayPlanRemovedStatus || !item.CompletedAt.IsZero() {
				continue
			}
			word, ok := byIdentity[planItemIdentity(item.Item)]
			if !ok {
				continue
			}
			choice := domain.StudyProductionChoice("")
			if record := s.studyProductionChoiceForItemLocked(owner, word.StudyItem); record != nil {
				choice = record.Choice
			}
			eligibility := domain.StudyProductionEligibility{Choice: choice}
			if choice == "" {
				table := s.StudyFrequencyTable(language)
				if table != nil {
					forms := s.studyFrequencyFormsLocked(owner, language, []domain.StudyItem{word.StudyItem})
					eligibility.FrequencyMass = domain.StudyFrequencyTotal(word.StudyItem, forms[word.StudyItem], table)
				}
			}
			if !domain.StudyProductionEligible(word, eligibility) {
				continue
			}
			item.RemovedAt = time.Time{}
			item.RemovedReason = ""
		}
	}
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

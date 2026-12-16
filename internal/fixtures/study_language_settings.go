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
	s.setStudyStatusLocked(owner, language, status)
	normalized := canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	if status == domain.StudyStatusPaused {
		s.pauseProductionPlanItemsLocked(owner, normalized, studyDay, now)
		return nil
	}
	s.restoreStatusProductionPlanItemsLocked(owner, normalized, studyDay)
	return nil
}

// setStudyStatusLocked records the learner's chosen status for one language.
// The caller holds s.mu.
func (s *Store) setStudyStatusLocked(owner, language string, status domain.StudyStatus) {
	if s.studyStatuses == nil {
		s.studyStatuses = map[string]map[string]domain.StudyStatus{}
	}
	if s.studyStatuses[owner] == nil {
		s.studyStatuses[owner] = map[string]domain.StudyStatus{}
	}
	s.studyStatuses[owner][language] = status
}

// pauseProductionPlanItemsLocked tombstones the day's unshown Production
// entries with reason status. The caller holds s.mu.
func (s *Store) pauseProductionPlanItemsLocked(owner, language, studyDay string, now time.Time) {
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		for j := range plan.Items {
			pauseProductionPlanItem(&plan.Items[j], now)
		}
	}
}

func pauseProductionPlanItem(item *domain.StudyDayPlanItem, now time.Time) {
	if !studyDayPlanItemIsProduction(*item) || !item.ShownAt.IsZero() || !item.CompletedAt.IsZero() || !item.RemovedAt.IsZero() {
		return
	}
	item.RemovedAt = now.UTC()
	item.RemovedReason = domain.StudyDayPlanRemovedStatus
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
			s.restoreStatusPlanItemLocked(&plan.Items[j], owner, language, byIdentity)
		}
	}
}

func (s *Store) restoreStatusPlanItemLocked(item *domain.StudyDayPlanItem, owner, language string, byIdentity map[domain.StudyItem]domain.StudyProgress) {
	if !studyDayPlanItemIsProduction(*item) || item.RemovedReason != domain.StudyDayPlanRemovedStatus || !item.CompletedAt.IsZero() {
		return
	}
	word, ok := byIdentity[planItemIdentity(item.Item)]
	if !ok || !domain.StudyProductionEligible(word, s.productionEligibilityForPlanLocked(owner, language, word.StudyItem)) {
		return
	}
	item.RemovedAt = time.Time{}
	item.RemovedReason = ""
}

func (s *Store) productionEligibilityForPlanLocked(owner, language string, identity domain.StudyItem) domain.StudyProductionEligibility {
	choice := domain.StudyProductionChoice("")
	if record := s.studyProductionChoiceForItemLocked(owner, identity); record != nil {
		choice = record.Choice
	}
	eligibility := domain.StudyProductionEligibility{Choice: choice}
	if choice != "" {
		return eligibility
	}
	table := s.StudyFrequencyTable(language)
	if table == nil {
		return eligibility
	}
	forms := s.studyFrequencyFormsLocked(owner, language, []domain.StudyItem{identity})
	eligibility.FrequencyMass = domain.StudyFrequencyTotal(identity, forms[identity], table)
	return eligibility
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

// StudyNewWordsPerDay returns the language's New words a day setting; a NULL
// setting and a language with no row both read as the default 10, while an
// explicit 0 is preserved (ADR 0193 §3, §9).
func (s *Store) StudyNewWordsPerDay(_ context.Context, owner, language string) (domain.StudyNewWordsPerDay, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if value, ok := s.studyNewWordsPerDay[owner][language]; ok {
		return value, nil
	}
	return domain.DefaultStudyNewWordsPerDay, nil
}

// SetStudyNewWordsPerDay records the language's New words a day setting. A
// language with no setting row gets one with the Acquiring status; an existing
// row keeps its status and priority. An existing plan for today is amended in
// the same operation: raising it adds ready candidates, lowering it removes
// unshown new-word entries from the end, and both re-spread the rest of the
// session.
func (s *Store) SetStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	if !value.Valid() {
		return fmt.Errorf("set Study new words per day: invalid value %d", value)
	}
	language = canonicalization.NormalizeLanguage(language)
	s.mu.Lock()
	if s.studyNewWordsPerDay == nil {
		s.studyNewWordsPerDay = map[string]map[string]domain.StudyNewWordsPerDay{}
	}
	if s.studyNewWordsPerDay[owner] == nil {
		s.studyNewWordsPerDay[owner] = map[string]domain.StudyNewWordsPerDay{}
	}
	if s.studyStatuses[owner] == nil {
		// A row written here carries the Acquiring status, as the Postgres
		// upsert's insert branch does.
		if s.studyStatuses == nil {
			s.studyStatuses = map[string]map[string]domain.StudyStatus{}
		}
		s.studyStatuses[owner] = map[string]domain.StudyStatus{}
	}
	if _, exists := s.studyStatuses[owner][language]; !exists {
		s.studyStatuses[owner][language] = domain.StudyStatusAcquiring
	}
	s.studyNewWordsPerDay[owner][language] = value
	s.mu.Unlock()
	return s.recomputeStudyDayPlanForSetting(ctx, owner, language, value, now)
}

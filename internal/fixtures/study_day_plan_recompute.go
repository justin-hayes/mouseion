package fixtures

// Contract status: contractual. Daily plan setting and Study status
// amendments, No new words today and tomorrow's forecast must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// readyNewWordCandidates returns the fixture store's ready, usable new-word
// candidates in stream order, without the setting's limit.
func (s *Store) readyNewWordCandidates(ctx context.Context, owner, language string, now time.Time) ([]domain.StudyItem, error) {
	progress, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	return s.readyNewWordCandidatesWithProgress(ctx, owner, language, progress, now)
}

// SetNoNewWordsToday records or clears the fixture learner's No new words today
// choice on today's plan, with the same recompute and re-spread as PostgreSQL.
//
//nolint:gocognit // the two-phase lock reads the plan, candidates and setting in one operation.
func (s *Store) SetNoNewWordsToday(ctx context.Context, owner, language string, disabled bool, now time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	var (
		needCandidates bool
		status         domain.StudyStatus
		setting        domain.StudyNewWordsPerDay
	)
	s.mu.Lock()
	plan := s.findStudyDayPlanOfDayLocked(owner, language, studyDay)
	if plan == nil {
		s.mu.Unlock()
		return nil
	}
	if disabled && plan.NoNewWordsToday || !disabled && !plan.NoNewWordsToday {
		s.mu.Unlock()
		return nil
	}
	if !disabled {
		status = domain.StudyStatusOf(s.studyStatuses[owner], language)
		setting = defaultStudyNewWordsPerDayFor(s, owner, language)
		needCandidates = status == domain.StudyStatusAcquiring
	}
	s.mu.Unlock()
	var candidates []domain.StudyItem
	if needCandidates {
		var err error
		candidates, err = s.readyNewWordCandidates(ctx, owner, language, now)
		if err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	plan = s.findStudyDayPlanOfDayLocked(owner, language, studyDay)
	if plan == nil {
		return nil
	}
	if disabled && plan.NoNewWordsToday || !disabled && !plan.NoNewWordsToday {
		return nil
	}
	if disabled {
		status = domain.StudyStatusAcquiring
	}
	updated, err := domain.SetStudyDayPlanNoNewWordsToday(*plan, disabled, setting, candidates, status, now)
	if err != nil {
		return err
	}
	*plan = updated
	s.assignStudyDayPlanItemIDsLocked(plan)
	return nil
}

func (s *Store) findStudyDayPlanOfDayLocked(owner, language, studyDay string) *domain.StudyDayPlan {
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID == owner && plan.Language == language && plan.StudyDay == studyDay {
			return plan
		}
	}
	return nil
}

func (s *Store) assignStudyDayPlanItemIDsLocked(plan *domain.StudyDayPlan) {
	for i := range plan.Items {
		if plan.Items[i].ID == "" {
			s.planItemSeq++
			plan.Items[i].ID = fmt.Sprintf("fixture-study-day-plan-item-%d", s.planItemSeq)
		}
		plan.Items[i].PlanID = plan.ID
		if plan.Items[i].Item.Language == "" {
			plan.Items[i].Item.Language = plan.Language
		}
	}
}

// SetStudyStatusAndReplan records the fixture learner's Study status and
// ensures and amends today's plan in one locked operation, matching PostgreSQL
// (ADR 0193 §3, §6, §9). A missing plan is made under the new status; an
// existing plan is re-planned for the transition and re-spread. Setting and
// priority are preserved.
func (s *Store) SetStudyStatusAndReplan(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
	if _, ok := domain.ParseStudyStatus(string(status)); !ok {
		return fmt.Errorf("set Study status: unknown status %q", status)
	}
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	var (
		previous        domain.StudyStatus
		planExists      bool
		noNewWords      bool
		setting         domain.StudyNewWordsPerDay
		needNewWords    bool
		needProduction  bool
		productionWords []domain.StudyProductionPlanWord
	)
	s.mu.Lock()
	previous = domain.StudyStatusOf(s.studyStatuses[owner], language)
	s.setStudyStatusLocked(owner, language, status)
	plan := s.findStudyDayPlanOfDayLocked(owner, language, studyDay)
	if plan != nil {
		planExists = true
		noNewWords = plan.NoNewWordsToday
		setting = defaultStudyNewWordsPerDayFor(s, owner, language)
		needNewWords, needProduction = statusReplanReads(previous, status)
		if needProduction {
			progress := s.listStudyProgressLocked(owner, language)
			productionWords = s.studyProductionPlanWordsLocked(owner, language, progress)
		}
	}
	s.mu.Unlock()
	if !planExists {
		_, err := s.EnsureStudyDayPlan(ctx, owner, language, now)
		return err
	}
	if previous == status {
		return nil
	}
	var candidates []domain.StudyItem
	if needNewWords && !noNewWords {
		var err error
		candidates, err = s.readyNewWordCandidates(ctx, owner, language, now)
		if err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	plan = s.findStudyDayPlanOfDayLocked(owner, language, studyDay)
	if plan == nil {
		return nil
	}
	updated, err := domain.RecomputeStudyDayPlanForStatus(*plan, previous, status, setting, candidates, productionWords, now)
	if err != nil {
		return err
	}
	*plan = updated
	s.assignStudyDayPlanItemIDsLocked(plan)
	return nil
}

// statusReplanReads reports which candidate reads a status transition needs.
func statusReplanReads(previous, status domain.StudyStatus) (newWords, production bool) {
	switch status {
	case domain.StudyStatusAcquiring:
		return previous == domain.StudyStatusMaintaining || previous == domain.StudyStatusPaused, previous == domain.StudyStatusPaused
	case domain.StudyStatusMaintaining:
		return false, previous == domain.StudyStatusPaused
	case domain.StudyStatusPaused:
		return false, false
	}
	return false, false
}

// recomputeStudyDayPlanForSetting amends the fixture learner's today plan for a
// new New words a day setting, if one exists.
func (s *Store) recomputeStudyDayPlanForSetting(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	studyDay := domain.StudyDay(now)
	var (
		needCandidates bool
		status         domain.StudyStatus
	)
	s.mu.Lock()
	plan := s.findStudyDayPlanOfDayLocked(owner, language, studyDay)
	if plan == nil {
		s.mu.Unlock()
		return nil
	}
	status = domain.StudyStatusOf(s.studyStatuses[owner], language)
	needCandidates = status == domain.StudyStatusAcquiring && !plan.NoNewWordsToday
	s.mu.Unlock()
	var candidates []domain.StudyItem
	if needCandidates {
		var err error
		candidates, err = s.readyNewWordCandidates(ctx, owner, language, now)
		if err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	plan = s.findStudyDayPlanOfDayLocked(owner, language, studyDay)
	if plan == nil {
		return nil
	}
	updated, err := domain.RecomputeStudyDayPlanForSetting(*plan, candidates, value, status, now)
	if err != nil {
		return err
	}
	*plan = updated
	s.assignStudyDayPlanItemIDsLocked(plan)
	return nil
}

// StudyReviewForecast counts tomorrow's recognition and Production reviews for
// the fixture learner's language, matching PostgreSQL.
func (s *Store) StudyReviewForecast(_ context.Context, owner, language string, now time.Time) (int, error) {
	language = canonicalization.NormalizeLanguage(language)
	s.mu.Lock()
	defer s.mu.Unlock()
	progress := s.listStudyProgressLocked(owner, language)
	production := s.listStudyProductionLocked(owner, language)
	choices := map[domain.StudyItem]domain.StudyProductionChoice{}
	for _, item := range s.studyProductionChoices {
		if item.OwnerID == owner && item.Language == language {
			choices[item.StudyItem] = item.Choice
		}
	}
	status := domain.StudyStatusOf(s.studyStatuses[owner], language)
	table := s.StudyFrequencyTable(language)
	forms := map[domain.StudyItem][]string{}
	if table != nil {
		identities := make([]domain.StudyItem, 0, len(progress))
		for _, word := range progress {
			if domain.StudyProductionEligible(word, domain.StudyProductionEligibility{Choice: domain.StudyProductionInclude}) {
				identities = append(identities, word.StudyItem)
			}
		}
		forms = s.studyFrequencyFormsLocked(owner, language, identities)
	}
	return domain.StudyTomorrowReviewForecast(progress, production, choices, forms, table, status, now), nil
}

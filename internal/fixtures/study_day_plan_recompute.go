package fixtures

// Contract status: contractual. Daily plan setting and Study status
// amendments and tomorrow's forecast must match internal/storecontract
// scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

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
// amends today's plan in one locked operation, discarding the previous status,
// matching PostgreSQL (ADR 0193 §3, §6, §9; the 2026-12-29 amendment A2).
func (s *Store) SetStudyStatusAndReplan(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
	_, err := s.ChangeStudyStatus(ctx, owner, language, status, now)
	return err
}

// recomputeStudyDayPlanForSettingLocked lowers the fixture learner's today plan
// for a New words a day change from previous to value, if one exists (ADR 0193
// A1, §9). The caller holds s.mu, so the setting write and plan amendment are
// atomic with first-plan creation.
func (s *Store) recomputeStudyDayPlanForSettingLocked(owner, language string, previous, value domain.StudyNewWordsPerDay, now time.Time) error {
	studyDay := domain.StudyDay(now)
	plan := s.findStudyDayPlanOfDayLocked(owner, language, studyDay)
	if plan == nil {
		return nil
	}
	status := domain.StudyStatusOf(s.studyStatuses[owner], language)
	updated, err := domain.RecomputeStudyDayPlanForSetting(*plan, previous, value, status, now)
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
	identities := domain.StudyForecastFormsNeeded(progress, production, choices, status, now)
	forms := map[domain.StudyItem][]string{}
	if table != nil && len(identities) > 0 {
		forms = s.studyFrequencyFormsLocked(owner, language, identities)
	}
	return domain.StudyTomorrowReviewForecast(progress, production, choices, forms, table, status, now), nil
}

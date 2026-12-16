package study

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// EnsureStudyDayPlan makes or returns the learner's daily plan for the language
// and Study day containing now (ADR 0193 §2, §11). It captures now and the
// Study day once, normalizes the language, returns an existing plan unchanged
// and is safe to call concurrently: the store's unique parent claim makes one
// plan. It queues no Review contexts or other work.
func (s *Service) EnsureStudyDayPlan(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	return s.dayPlan.EnsureStudyDayPlan(ctx, owner, language, now)
}

// PresentStudyDayPlanNewWord serves a planned new-word entry as Today's current
// card, marking the entry shown and its plan started in the same transaction.
// It creates or rebinds only an untouched progress row; a later presentation
// (an Again repeat or reveal) serves the bound progress and material.
func (s *Service) PresentStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyCard, error) {
	return s.dayPlan.PresentStudyDayPlanNewWord(ctx, owner, planID, itemID, now)
}

// TopUpStudyDayPlanNewWords tops today's plan up to New words a day from
// candidates whose material has since become ready, until the first card of
// the day has been shown (ADR 0193 §6).
func (s *Service) TopUpStudyDayPlanNewWords(ctx context.Context, owner, planID string, now time.Time) (domain.StudyDayPlan, error) {
	return s.dayPlan.TopUpStudyDayPlanNewWords(ctx, owner, planID, now)
}

// SwapStaleStudyDayPlanNewWord swaps an unshown stale planned new word at its
// turn for the next ready candidate, in place (ADR 0193 §6). It reports whether
// the entry was swapped; a stale entry with no ready candidate stays unchanged
// for a later turn to retry.
func (s *Service) SwapStaleStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyDayPlanItem, bool, error) {
	return s.dayPlan.SwapStaleStudyDayPlanNewWord(ctx, owner, planID, itemID, now)
}

// SetStudyNewWordsPerDay records the language's New words a day setting and
// amends today's plan in the same operation (ADR 0193 §6, §9).
func (s *Service) SetStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	return s.dayPlan.SetStudyNewWordsPerDay(ctx, owner, language, value, now)
}

// SetStudyStatus records the language's Study status and ensures and amends
// today's plan for the change in the same operation (ADR 0193 §3, §6, §9).
func (s *Service) SetStudyStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	return s.dayPlan.SetStudyStatusAndReplan(ctx, owner, language, status, now)
}

// SetNoNewWordsToday sets or undoes No new words today on today's plan
// (ADR 0193 §6, §9). It ensures today's plan exists first, then the store
// records the flag and recomputes the plan in one transaction.
func (s *Service) SetNoNewWordsToday(ctx context.Context, owner, language string, disabled bool, now time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	if _, err := s.dayPlan.EnsureStudyDayPlan(ctx, owner, language, now); err != nil {
		return err
	}
	return s.dayPlan.SetNoNewWordsToday(ctx, owner, language, disabled, now)
}

// StudyReviewForecast returns tomorrow's forecast count: recognition reviews
// and Production reviews due on the next Study day (ADR 0193 §9).
func (s *Service) StudyReviewForecast(ctx context.Context, owner, language string, now time.Time) (int, error) {
	language = canonicalization.NormalizeLanguage(language)
	return s.dayPlan.StudyReviewForecast(ctx, owner, language, now)
}

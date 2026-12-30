package study

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// EnsureStudyDayPlan makes or returns the learner's daily plan for the language
// and Study day containing now (ADR 0193 §2, §11; A4). It captures now and the
// Study day once, normalizes the language, fills a plan that has never held an
// entry once when the A4 condition holds, returns a plan that already holds an
// entry unchanged, and is safe to call concurrently: the store's unique parent
// claim makes one plan. It queues no Review contexts or other work.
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
	_, err := s.ChangeStudyNewWordsPerDay(ctx, owner, language, value, now)
	return err
}

// ChangeStudyNewWordsPerDay records the language's New words a day setting,
// amends today's plan for a strict decrease, and returns the effective
// previous value read in the same write transaction (ADR 0193 A1, §9).
func (s *Service) ChangeStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) (domain.StudyNewWordsPerDay, error) {
	language = canonicalization.NormalizeLanguage(language)
	return s.dayPlan.ChangeStudyNewWordsPerDay(ctx, owner, language, value, now)
}

// SetStudyStatus records the language's Study status and amends today's plan
// for the change in the same operation when the plan already holds an entry
// (ADR 0193 §3, §6, §9).
func (s *Service) SetStudyStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
	_, err := s.ChangeStudyStatus(ctx, owner, language, status, now)
	return err
}

// ChangeStudyStatus records the language's Study status, amends today's plan
// for the transition, and returns the previous status read in the same write
// transaction (ADR 0193 A2, §3, §6, §9).
func (s *Service) ChangeStudyStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) (domain.StudyStatus, error) {
	language = canonicalization.NormalizeLanguage(language)
	return s.dayPlan.ChangeStudyStatus(ctx, owner, language, status, now)
}

// StudyReviewForecast returns tomorrow's forecast count: recognition reviews
// and Production reviews due on the next Study day (ADR 0193 §9).
func (s *Service) StudyReviewForecast(ctx context.Context, owner, language string, now time.Time) (int, error) {
	language = canonicalization.NormalizeLanguage(language)
	return s.dayPlan.StudyReviewForecast(ctx, owner, language, now)
}

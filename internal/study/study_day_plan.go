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

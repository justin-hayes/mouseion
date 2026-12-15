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

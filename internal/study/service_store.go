package study

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/studyrules"
)

// serviceStore is the one value NewService receives. It composes the narrow
// seams the planner reads by responsibility: the stream and status reads,
// the material and reading evidence reads, the Review-context reads, the
// refresh reservation and deletion, the material enqueueing, the day-rollover
// targets and the trigger coalescing. The Postgres store satisfies it.
type serviceStore interface {
	studyrules.ReportStore
	idiomReviewStore
	plannerStreamStore
	plannerMaterialReadStore
	plannerReviewContextStore
	plannerRefreshStore
	plannerMaterialStore
	plannerTargetStore
	studyDayPlanStore
}

// studyDayPlanStore makes, amends and reads the learner's daily plan for one
// language and Study day, swaps its stale new words, serves a planned new word,
// and forecasts tomorrow's reviews (ADR 0193 §2, §6, §9, §11).
type studyDayPlanStore interface {
	EnsureStudyDayPlan(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error)
	SwapStaleStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyDayPlanItem, bool, error)
	PresentStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyCard, error)
	SetStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error
	ChangeStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) (domain.StudyNewWordsPerDay, error)
	SetStudyStatusAndReplan(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error
	ChangeStudyStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) (domain.StudyStatus, error)
	StudyReviewForecast(ctx context.Context, owner, language string, now time.Time) (int, error)
	WithStudyIdioms(active func(language string) bool, indexVersion string)
}

// plannerTriggerStore is the persistence that coalesces a Study trigger with a
// job that has not started: the learner-and-language advisory lock and the
// River job existence check, both on the caller's transaction (ADR 0010,
// ADR 0185 §1).
type plannerTriggerStore interface {
	LockStudyPlannerTriggerTx(ctx context.Context, tx pgx.Tx, kind, lockKey string) error
	WaitingStudyJobTx(ctx context.Context, tx pgx.Tx, kind string, waitingStates []string, owner, language string) (bool, error)
}

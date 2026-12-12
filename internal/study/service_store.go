package study

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// serviceStore is the one value NewService receives. It composes the narrow
// seams the planner reads by responsibility: the stream and status reads,
// the material and reading evidence reads, the Primer and Review-context
// reads, the refresh reservation and deletion, the material enqueueing, the
// day-rollover targets and the trigger coalescing. The Postgres store
// satisfies it.
type serviceStore interface {
	ReportStore
	idiomReviewStore
	plannerStreamStore
	plannerMaterialReadStore
	plannerPrimerStore
	plannerReviewContextStore
	plannerRefreshStore
	plannerMaterialStore
	plannerTargetStore
}

// plannerTriggerStore is the persistence that coalesces a Study trigger with a
// job that has not started: the learner-and-language advisory lock and the
// River job existence check, both on the caller's transaction (ADR 0010,
// ADR 0185 §1).
type plannerTriggerStore interface {
	LockStudyPlannerTriggerTx(ctx context.Context, tx pgx.Tx, kind, lockKey string) error
	WaitingStudyJobTx(ctx context.Context, tx pgx.Tx, kind string, waitingStates []string, owner, language string) (bool, error)
}

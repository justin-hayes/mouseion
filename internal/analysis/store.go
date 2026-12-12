package analysis

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// analysisStore is the persistence analysis reaches: one narrow interface per
// concern, composed here. *persistence.PostgresStore satisfies it. Analysis
// still owns its transactions and River enqueues; a method that must share one
// takes the transaction and carries the Tx suffix.
type analysisStore interface { //nolint:interfacebloat // composes the narrow per-concern seams, each declared as its own small interface
	idiomCountStore
	analysisUpdateStore
	snapshotRunStore
	classicalSubmissionStore
	analysisRunStore
	constructionRebuildStore
	decisionCarryOverStore
	sourceStructureStore
	publicationStore
	analysisAdmissionStore
	browseCountStore
	corpusWriteStore
	lookupResolutionStore
	highlightResolutionStore
	positionAnchorStore
	readSpanPlacementStore
	planningTriggerStore

	// Begin opens the transaction in which analysis writes run state and
	// enqueues its River jobs (ADR 0010).
	Begin(ctx context.Context) (pgx.Tx, error)
}

// planningTriggerStore is what a resolution job needs to coalesce the Study
// planning it queues with a plan that has not started: the learner-and-language
// lock and the River job existence check, on the job's transaction (ADR 0010).
type planningTriggerStore interface {
	LockStudyPlannerTriggerTx(ctx context.Context, tx pgx.Tx, kind, lockKey string) error
	WaitingStudyJobTx(ctx context.Context, tx pgx.Tx, kind string, waitingStates []string, owner, language string) (bool, error)
}

// WithStore supplies the Postgres store the service reads through. NewService
// defaults it to a store over the service's own pool; the composition root
// passes the store it already opened.
func (s *Service) WithStore(store analysisStore) *Service {
	if s != nil {
		s.store = store
	}
	return s
}

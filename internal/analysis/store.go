package analysis

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/persistence"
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

	// Begin opens the transaction in which analysis writes run state and
	// enqueues its River jobs (ADR 0010).
	Begin(ctx context.Context) (pgx.Tx, error)
}

// analysisPersistence returns the store the service reads through: the one the
// composition root supplied, or a store over the service's own pool when a test
// builds the service directly from a pool. It is nil when the service has
// neither, so a caller can refuse instead of panicking.
func (s *Service) analysisPersistence() analysisStore {
	if s.store != nil {
		return s.store
	}
	if s.pool == nil {
		return nil
	}
	return persistence.NewStore(s.pool)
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

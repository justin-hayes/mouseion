package persistence

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// SetStudyWithdrawalReviewEnqueuer makes a write that withdraws a word in study
// queue the check of the learner's withdrawn words in the language, in its own
// transaction, so a crash never leaves the word withdrawn with no check queued.
// study.EnqueueWithdrawnReviewTx is the production one; nil queues nothing.
func (s *PostgresStore) SetStudyWithdrawalReviewEnqueuer(enqueue StudyPlanningEnqueuer) {
	s.enqueueStudyWithdrawalReview = enqueue
}

// queueStudyWithdrawalReviewTx queues, in the caller's transaction, the check
// of the learner's withdrawn words in the language.
func (s *PostgresStore) queueStudyWithdrawalReviewTx(ctx context.Context, tx pgx.Tx, owner, language string) error {
	if s.enqueueStudyWithdrawalReview == nil {
		return nil
	}
	return s.enqueueStudyWithdrawalReview(ctx, tx, owner, language)
}

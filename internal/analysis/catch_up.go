package analysis

import (
	"context"
	"errors"
	"fmt"

	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
)

// catchUpJob is one Book's job queued by a startup catch-up.
type catchUpJob struct {
	bookID string
	args   river.JobArgs
}

// enqueueCatchUp queues every job in one transaction. work names the jobs in
// errors, such as "Highlight resolution".
func (s *Service) enqueueCatchUp(ctx context.Context, work string, jobs []catchUpJob) (err error) {
	if len(jobs) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin %s scheduling: %w", work, err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	for _, job := range jobs {
		if _, err := s.client.InsertTx(ctx, tx, job.args, nil); err != nil {
			return fmt.Errorf("enqueue %s for Book %s: %w", work, job.bookID, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit %s scheduling: %w", work, err)
	}
	return nil
}

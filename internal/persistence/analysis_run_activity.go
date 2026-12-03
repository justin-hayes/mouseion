package persistence

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// populateAnalysisRunActivity attaches when each Book's latest analysis run was
// queued or started running, and whether its River work is gone. The latest
// run is the one the evidence view reads: the source's newest analysis job. A
// queued run counts from its newest attempt's creation, so a requeued run
// starts counting again; a running run counts from when that attempt started.
// The work is gone when no River job for the run is in a live state, the rule
// the analysis service's reconcile and retry use (liveJobIDTx). The query reads
// River's own table, which sqlc's schema does not include, so it is written
// here like the other River-backed status reads.
func (s *PostgresStore) populateAnalysisRunActivity(ctx context.Context, owner string, books []*domain.MyBook) error {
	ids := make([]string, 0, len(books))
	bySource := make(map[string]*domain.MyBook, len(books))
	for _, book := range books {
		if book.Acquired == nil || book.Acquired.Source.ID == "" {
			continue
		}
		book.Acquired.Signals.RunSince = time.Time{}
		book.Acquired.Signals.RunWorkGone = false
		switch book.Acquired.Signals.LatestRun {
		case domain.RunQueued, domain.RunRunning:
		case domain.RunNone, domain.RunPublicationPending, domain.RunPublicationFailed,
			domain.RunFailed, domain.RunCancelled, domain.RunCompleted:
			continue
		}
		ids = append(ids, book.Acquired.Source.ID)
		bySource[book.Acquired.Source.ID] = book
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT s.id::text,
		       CASE WHEN run.state = 'running'
		            THEN COALESCE(attempt.started_at, run.started_at)
		            ELSE COALESCE(attempt.created_at, run.updated_at)
		       END,
		       NOT EXISTS (
		           SELECT 1 FROM river_job job
		           WHERE job.kind = 'analyze_corpus'
		             AND job.args->>'owner_id' = run.owner_id::text
		             AND job.args->>'run_id' = run.id::text
		             AND job.state IN ('available', 'pending', 'running', 'retryable', 'scheduled')
		       )
		FROM source_materials s
		JOIN LATERAL (
		    SELECT aj.analysis_run_id
		    FROM analysis_jobs aj
		    WHERE aj.owner_id = s.owner_id AND aj.source_material_id = s.id
		    ORDER BY aj.created_at DESC, aj.river_job_id DESC
		    LIMIT 1
		) latest ON true
		JOIN analysis_runs run ON run.owner_id = s.owner_id AND run.id = latest.analysis_run_id
		LEFT JOIN LATERAL (
		    SELECT a.created_at, a.started_at
		    FROM analysis_run_attempts a
		    WHERE a.run_id = run.id
		    ORDER BY a.attempt_number DESC
		    LIMIT 1
		) attempt ON true
		WHERE s.owner_id = $1 AND s.id = ANY($2::uuid[])
		  AND run.state IN ('queued', 'running')`, owner, ids)
	if err != nil {
		return fmt.Errorf("read analysis run activity: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var sourceID string
		var since *time.Time
		var gone bool
		if err := rows.Scan(&sourceID, &since, &gone); err != nil {
			return fmt.Errorf("scan analysis run activity: %w", err)
		}
		book := bySource[sourceID]
		if book == nil {
			continue
		}
		book.Acquired.Signals.RunSince = timeOrZero(since)
		book.Acquired.Signals.RunWorkGone = gone
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read analysis run activity: %w", err)
	}
	return nil
}

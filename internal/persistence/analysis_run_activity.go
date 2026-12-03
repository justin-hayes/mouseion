package persistence

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// populateAnalysisRunActivity attaches when each Book's latest analysis run was
// queued or started running, and whether its River work is gone; for a
// completed run awaiting publication, only the latter. A Book whose published
// analysis matches its content reads as completed in the evidence view even
// when its latest run is a newer one that completed but was never published;
// that run is read here as awaiting publication. The latest
// run is the one the evidence view reads: the source's newest analysis job. A
// queued run counts from its newest attempt's creation, so a requeued run
// starts counting again; a running run counts from when that attempt started.
// The work is gone when no River job for the run is in a live state, the rule
// the analysis service's reconcile and retry use (liveJobIDTx). A completed run
// counts as gone only while it is the current revision's run, which is when
// the analysis service would still publish it (analysisNeedsPublication).
// Resubmission (ensureAttemptTx) also requires an open attempt; a live River
// job whose attempt already settled is rare and reads here as not orphaned. The query reads
// River's own table, which sqlc's schema does not include, so it is written
// here like the other River-backed status reads.
func (s *PostgresStore) populateAnalysisRunActivity(ctx context.Context, owner string, books []*domain.MyBook) error {
	ids, bySource := analysisRunActivitySources(books)
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT s.id::text,
		       run.id::text,
		       CASE WHEN run.state = 'running'
		            THEN COALESCE(attempt.started_at, run.started_at)
		            ELSE COALESCE(attempt.created_at, run.updated_at)
		       END,
		       -- A completed run can only await publication while it
		       -- analysed the source's current revision and snapshot; an older
		       -- completed run is the stale analysis's own, settled run.
		       run.state <> 'completed'
		        OR (run.content_revision_id = s.current_content_revision_id
		            AND run.snapshot_id = s.current_snapshot_id),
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
		  AND run.state IN ('queued', 'running', 'completed')`, owner, ids)
	if err != nil {
		return fmt.Errorf("read analysis run activity: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var sourceID, runID string
		var since *time.Time
		var publishable, noLiveWork bool
		if err := rows.Scan(&sourceID, &runID, &since, &publishable, &noLiveWork); err != nil {
			return fmt.Errorf("scan analysis run activity: %w", err)
		}
		if book := bySource[sourceID]; book != nil {
			applyAnalysisRunActivity(book.Acquired, runID, since, publishable, noLiveWork)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read analysis run activity: %w", err)
	}
	return nil
}

// analysisRunActivitySources clears each acquired Book's run activity and
// returns, keyed by source, the Books whose latest run is queued, running, or
// awaiting publication, and the Books with a published analysis whose latest
// run may be a newer, unpublished one: the only runs whose activity is read.
func analysisRunActivitySources(books []*domain.MyBook) ([]string, map[string]*domain.MyBook) {
	ids := make([]string, 0, len(books))
	bySource := make(map[string]*domain.MyBook, len(books))
	for _, book := range books {
		if book.Acquired == nil || book.Acquired.Source.ID == "" {
			continue
		}
		book.Acquired.Signals.RunSince = time.Time{}
		book.Acquired.Signals.RunWorkGone = false
		switch book.Acquired.Signals.LatestRun {
		case domain.RunQueued, domain.RunRunning, domain.RunPublicationPending:
			ids = append(ids, book.Acquired.Source.ID)
			bySource[book.Acquired.Source.ID] = book
		case domain.RunCompleted:
			if book.Acquired.AnalysisRunID != "" {
				ids = append(ids, book.Acquired.Source.ID)
				bySource[book.Acquired.Source.ID] = book
			}
		case domain.RunNone, domain.RunPublicationFailed,
			domain.RunFailed, domain.RunCancelled:
		}
	}
	return ids, bySource
}

// applyAnalysisRunActivity records whether the run's River work is gone and,
// for a queued or running run, when it entered that state. A completed run can
// await publication only while it is the current revision's run (publishable);
// its work is gone once no River job for it is live. A completed latest run of
// the current revision other than the published one is a newer run awaiting
// publication beside the published analysis.
func applyAnalysisRunActivity(acquired *domain.SourceMaterialSummary, runID string, since *time.Time, publishable, noLiveWork bool) {
	signals := &acquired.Signals
	if signals.LatestRun == domain.RunCompleted {
		if runID == acquired.AnalysisRunID || !publishable {
			return
		}
		signals.LatestRun = domain.RunPublicationPending
	}
	signals.RunWorkGone = publishable && noLiveWork
	if signals.LatestRun != domain.RunPublicationPending {
		signals.RunSince = timeOrZero(since)
	}
}

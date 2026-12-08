package persistence

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// bookPreparationJobsLimit is the one window the merged /jobs Book preparations
// table shows. Every source query reads at least this many rows (the River
// preparation queries below and sqlc's ListAnalysisJobs both cap at 100), so
// merging the sources and truncating once leaves one consistent window.
const bookPreparationJobsLimit = 100

// ListBookPreparationJobs returns the owner's Book preparation rows: the one
// shape /jobs shows Classical preparation, EPUB acquisition and analysis jobs
// in, newest first. An EPUB preparation contributes its acquisition row and
// its analysis row; every row names and links to its Book, and reports whether
// that Book is still a My Books member, so the row's link resolves exactly
// when My Books would open the Book.
func (s *PostgresStore) ListBookPreparationJobs(ctx context.Context, owner string) ([]domain.BookPreparationJob, error) {
	analysisJobs, err := s.ListAnalysisJobs(ctx, owner)
	if err != nil {
		return nil, err
	}
	classicalJobs, err := s.listClassicalPreparationJobs(ctx, owner)
	if err != nil {
		return nil, err
	}
	acquisitionJobs, err := s.listEPUBAcquisitionJobs(ctx, owner)
	if err != nil {
		return nil, err
	}
	generationJobs, err := s.listClassicalGenerationJobs(ctx, owner)
	if err != nil {
		return nil, err
	}
	jobs := make([]domain.BookPreparationJob, 0, len(analysisJobs)+len(classicalJobs)+len(acquisitionJobs)+len(generationJobs))
	jobs = append(jobs, classicalJobs...)
	jobs = append(jobs, acquisitionJobs...)
	jobs = append(jobs, generationJobs...)
	for _, job := range analysisJobs {
		progress := job.Progress
		jobs = append(jobs, domain.BookPreparationJob{
			Kind:          domain.BookPreparationKindAnalysis,
			JobID:         job.ID,
			DisplayNumber: job.DisplayNumber,
			BookID:        job.BookID,
			BookTitle:     job.BookTitle,
			Lifecycle:     job.Lifecycle,
			Stage:         job.Stage,
			Code:          job.FailureCode,
			Progress:      &progress,
			CreatedAt:     job.CreatedAt,
			FinishedAt:    job.FinishedAt,
			Attempt:       job.Attempt,
		})
	}
	if err := s.markMyBooksMembership(ctx, owner, jobs); err != nil {
		return nil, err
	}
	if err := s.attachDecisionCarryOvers(ctx, owner, jobs); err != nil {
		return nil, err
	}
	if err := s.attachPushedFromLibrary(ctx, owner, jobs); err != nil {
		return nil, err
	}
	sort.SliceStable(jobs, func(i, j int) bool { return bookPreparationJobBefore(jobs[i], jobs[j]) })
	if len(jobs) > bookPreparationJobsLimit {
		jobs = jobs[:bookPreparationJobsLimit]
	}
	return jobs, nil
}

// BooksInPreparation is the ids of the owner's Books with a queued or running
// Classical preparation, EPUB acquisition or analysis job, in id order: the
// header's background activity count, read in one query on every page load,
// and the set its poll compares to notice a Book that finished. An analysis
// job is active by its run: the run is queued or running, or it completed with
// a finalization attempt still open, and a River job for the run is live. That
// is the orphan rule the Book's evidence uses (populateAnalysisRunActivity), so
// a run whose River work is gone is Maybe stuck, never in preparation. A
// legacy analysis job with no run is active while its River job is. A River
// job is active in the states domain.JobLifecycleForRiverState reads as queued
// or running.
func (s *PostgresStore) BooksInPreparation(ctx context.Context, owner string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT book.id::text
		FROM (
			SELECT job.args->>'book_id' AS book_id
			FROM river_job job
			WHERE job.kind IN ('classical_preparation', 'epub_acquisition')
			  AND job.args->>'owner_id' = $1::text
			  AND job.state::text IN ('available', 'pending', 'retryable', 'scheduled', 'running')
			UNION ALL
			SELECT source.book_id::text
			FROM analysis_jobs aj
			JOIN source_materials source ON source.owner_id = aj.owner_id AND source.id = aj.source_material_id
			LEFT JOIN analysis_runs run ON run.owner_id = aj.owner_id AND run.id = aj.analysis_run_id
			LEFT JOIN LATERAL (
			    SELECT state
			    FROM analysis_run_attempts
			    WHERE run_id = run.id
			    ORDER BY attempt_number DESC
			    LIMIT 1
			) attempt ON true
			LEFT JOIN river_job legacy_job ON aj.analysis_run_id IS NULL AND legacy_job.id = aj.river_job_id
			WHERE aj.owner_id = $1::uuid
			  AND source.book_id IS NOT NULL
			  AND (((run.state IN ('queued', 'running')
			         OR (run.state = 'completed' AND attempt.state IN ('queued', 'running')))
			        AND EXISTS (
			            SELECT 1 FROM river_job live
			            WHERE live.kind = 'analyze_corpus'
			              AND live.args->>'owner_id' = run.owner_id::text
			              AND live.args->>'run_id' = run.id::text
			              AND live.state IN ('available', 'pending', 'running', 'retryable', 'scheduled')))
			       OR (aj.analysis_run_id IS NULL AND legacy_job.state::text IN ('available', 'pending', 'retryable', 'scheduled', 'running')))
		) active
		JOIN books book ON book.owner_id = $1::uuid AND book.id::text = active.book_id
		ORDER BY 1`, owner)
	if err != nil {
		return nil, fmt.Errorf("list Books in preparation: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read Books in preparation: %w", err)
	}
	return ids, nil
}

// bookPreparationJobBefore orders two Book preparation rows: newest first,
// then Kind, then the higher job id, so identical timestamps still produce one
// deterministic order.
func bookPreparationJobBefore(a, b domain.BookPreparationJob) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.After(b.CreatedAt)
	}
	if a.Kind != b.Kind {
		return a.Kind < b.Kind
	}
	return a.JobID > b.JobID
}

// markMyBooksMembership populates BookInMyBooks on every row kind. The
// predicate is the one GetBookDetail resolves a Book through — active My Books
// membership — which is the same evidence /catalogs/books/{id}/in-my-books
// trusts before it opens a Book, so a row's flag is true exactly when that
// route would not report the Book missing.
func (s *PostgresStore) markMyBooksMembership(ctx context.Context, owner string, jobs []domain.BookPreparationJob) error {
	ids := make([]string, 0, len(jobs))
	seen := make(map[string]bool, len(jobs))
	for _, job := range jobs {
		if job.BookID == "" || seen[job.BookID] {
			continue
		}
		seen[job.BookID] = true
		ids = append(ids, job.BookID)
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT b.id::text
		FROM books b
		JOIN book_membership m ON m.owner_id = b.owner_id AND m.book_id = b.id AND m.state = 'active'
		WHERE b.owner_id = $1::uuid AND b.id::text = ANY($2::text[])`, owner, ids)
	if err != nil {
		return fmt.Errorf("read My Books membership: %w", err)
	}
	defer rows.Close()
	member := make(map[string]bool, len(ids))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("scan My Books membership: %w", err)
		}
		member[id] = true
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read My Books membership: %w", err)
	}
	for i := range jobs {
		jobs[i].BookInMyBooks = member[jobs[i].BookID]
	}
	return nil
}

// attachPushedFromLibrary names, on every row, the Calibre library that last
// pushed the row's Book: the Book's push provenance, the evidence the Book page
// reads. It is one query for every Book on the page, keyed by Book id, so a Book
// with no row in the join (never pushed) keeps an empty origin. The library row
// survives revocation, so a revoked library still names its origin.
func (s *PostgresStore) attachPushedFromLibrary(ctx context.Context, owner string, jobs []domain.BookPreparationJob) error {
	ids := make([]string, 0, len(jobs))
	seen := make(map[string]bool, len(jobs))
	for _, job := range jobs {
		if job.BookID == "" || seen[job.BookID] {
			continue
		}
		seen[job.BookID] = true
		ids = append(ids, job.BookID)
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.book_id::text, l.name
		FROM book_push_provenance p
		JOIN calibre_libraries l ON l.id = p.calibre_library_id AND l.owner_id = p.owner_id
		WHERE p.owner_id = $1::uuid AND p.book_id::text = ANY($2::text[])`, owner, ids)
	if err != nil {
		return fmt.Errorf("read Book push provenance: %w", err)
	}
	defer rows.Close()
	origin := make(map[string]string, len(ids))
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return fmt.Errorf("scan Book push provenance: %w", err)
		}
		origin[id] = name
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read Book push provenance: %w", err)
	}
	for i := range jobs {
		jobs[i].PushedFromLibrary = origin[jobs[i].BookID]
	}
	return nil
}

// attachDecisionCarryOvers reports, on the row of the job that published an
// Analysis update's run, how many decisions carried over (ADR 0126). An analysis
// row is found through its run. A Classical preparation job does not name its
// run, so the carry-over row records the River job that published it, inside the
// publishing transaction. The link holds whatever the job's final state: the run
// is published before the job's last write, so a job that failed afterwards and
// was retried or discarded still published it. A run with no decisions on the replaced run has nothing
// to report and is left alone.
func (s *PostgresStore) attachDecisionCarryOvers(ctx context.Context, owner string, jobs []domain.BookPreparationJob) error {
	rows, err := s.pool.Query(ctx, `
		SELECT 'analysis', aj.river_job_id, co.carried, co.total
		FROM analysis_decision_carry_overs co
		JOIN analysis_jobs aj ON aj.owner_id = co.owner_id AND aj.analysis_run_id = co.analysis_run_id
		WHERE co.owner_id = $1 AND co.total > 0
		UNION ALL
		SELECT 'classical', co.river_job_id, co.carried, co.total
		FROM analysis_decision_carry_overs co
		WHERE co.owner_id = $1 AND co.total > 0 AND co.river_job_id IS NOT NULL`, owner)
	if err != nil {
		return fmt.Errorf("list carried-over decisions: %w", err)
	}
	defer rows.Close()
	type key struct {
		kind domain.BookPreparationKind
		id   int64
	}
	carried := map[key][2]int{}
	for rows.Next() {
		var kind string
		var id int64
		var done, total int
		if err := rows.Scan(&kind, &id, &done, &total); err != nil {
			return fmt.Errorf("scan carried-over decisions: %w", err)
		}
		row := domain.BookPreparationKindAnalysis
		if kind == "classical" {
			row = domain.BookPreparationKindClassical
		}
		carried[key{row, id}] = [2]int{done, total}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read carried-over decisions: %w", err)
	}
	for i := range jobs {
		if counts, ok := carried[key{jobs[i].Kind, jobs[i].JobID}]; ok {
			jobs[i].DecisionsCarried, jobs[i].DecisionsTotal = counts[0], counts[1]
		}
	}
	return nil
}

// preparationJobRow is one River-sourced preparation row before the domain
// lifecycle mapping. Stage and Code are empty unless the job settled with a
// recorded Book preparation failure.
type preparationJobRow struct {
	ID        int64
	BookID    string
	BookTitle string
	State     string
	Stage     string
	Code      string
	CreatedAt time.Time
	// FinishedAt is River's finalized_at, or the failure time of a failure
	// record with no job.
	FinishedAt *time.Time
	Attempt    int
}

// preparationJobFromRow maps one River-sourced row onto the shared shape. The
// stage and code are the recorded failure's own values, so a failed row states
// the same evidence My Books explains for that Book.
func preparationJobFromRow(row preparationJobRow, kind domain.BookPreparationKind) domain.BookPreparationJob {
	job := domain.BookPreparationJob{
		Kind:      kind,
		JobID:     row.ID,
		BookID:    row.BookID,
		BookTitle: row.BookTitle,
		Lifecycle: domain.JobLifecycleForRiverState(row.State),
		Stage:     domain.BookPreparationStage(row.Stage),
		Code:      domain.BookPreparationCode(row.Code),
		CreatedAt: row.CreatedAt,
		Attempt:   row.Attempt,
	}
	if !job.Lifecycle.Active() {
		job.FinishedAt = row.FinishedAt
	}
	return job
}

// queryPreparationJobs runs one River-sourced preparation query, newest first,
// and maps its rows onto the shared Book preparation shape.
func (s *PostgresStore) queryPreparationJobs(ctx context.Context, kind domain.BookPreparationKind, label, query string, args ...any) ([]domain.BookPreparationJob, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", label, err)
	}
	defer rows.Close()
	jobs := make([]domain.BookPreparationJob, 0)
	for rows.Next() {
		var row preparationJobRow
		if err := rows.Scan(&row.ID, &row.BookID, &row.BookTitle, &row.State, &row.Stage, &row.Code, &row.CreatedAt, &row.FinishedAt, &row.Attempt); err != nil {
			return nil, fmt.Errorf("scan %s: %w", label, err)
		}
		jobs = append(jobs, preparationJobFromRow(row, kind))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list %s: %w", label, err)
	}
	return jobs, nil
}

// listClassicalPreparationJobs returns the owner's classical preparation rows,
// newest first, with the failure evidence read the way My Books reads it:
// within one definition revision the Book's latest job carries the recorded
// stage and code when it settled discarded or cancelled; when that latest job
// completed, or the revision has no job at all, the record stays visible as
// its own synthetic failed row; while the latest job for the revision is
// queued or running the failure is hidden, exactly as
// populateClassicalPreparationPointers reads it. Older jobs for the revision
// never repeat the failure. Book ids and revisions are compared as text, so
// malformed job args can never abort the page. The query is parameterized by
// the owner's uuid ($1).
func (s *PostgresStore) listClassicalPreparationJobs(ctx context.Context, owner string) ([]domain.BookPreparationJob, error) {
	return s.queryPreparationJobs(ctx, domain.BookPreparationKindClassical, "classical preparation jobs", `
		WITH history AS (
			SELECT job.id, book.id::text AS book_id, book.title, job.state::text AS state,
			       CASE WHEN job.state IN ('discarded', 'cancelled') AND job.id = latest.id
			            THEN COALESCE(failure.stage, '') ELSE '' END AS stage,
			       CASE WHEN job.state IN ('discarded', 'cancelled') AND job.id = latest.id
			            THEN COALESCE(failure.code, '') ELSE '' END AS code,
			       job.created_at, job.finalized_at, job.attempt
			FROM river_job job
			JOIN books book ON book.owner_id = $1::uuid AND book.id::text = job.args->>'book_id'
			LEFT JOIN LATERAL (
			    SELECT j.id
			    FROM river_job j
			    WHERE j.kind = 'classical_preparation'
			      AND j.args->>'owner_id' = book.owner_id::text
			      AND j.args->>'book_id' = book.id::text
			      AND COALESCE(j.args->>'definition_revision', '0') = COALESCE(job.args->>'definition_revision', '0')
			    ORDER BY j.id DESC
			    LIMIT 1
			) latest ON true
			LEFT JOIN book_preparation_failures failure
			       ON failure.owner_id = book.owner_id AND failure.book_id = book.id
			      AND failure.reading_unit_key IS NOT NULL
			      AND COALESCE(job.args->>'definition_revision', '0') = failure.definition_revision::text
			WHERE job.kind = 'classical_preparation' AND job.args->>'owner_id' = $1::text
		)
		SELECT id, book_id, title, state, stage, code, created_at, finalized_at, attempt
		FROM history
		UNION ALL
		SELECT 0, book.id::text, book.title, 'failed', failure.stage, failure.code, failure.failed_at, failure.failed_at, 0
		FROM book_preparation_failures failure
		JOIN books book ON book.owner_id = failure.owner_id AND book.id = failure.book_id
		LEFT JOIN LATERAL (
		    SELECT j.state
		    FROM river_job j
		    WHERE j.kind = 'classical_preparation'
		      AND j.args->>'owner_id' = book.owner_id::text
		      AND j.args->>'book_id' = book.id::text
		      AND COALESCE(j.args->>'definition_revision', '0') = failure.definition_revision::text
		    ORDER BY j.id DESC
		    LIMIT 1
		) latest ON true
		WHERE failure.owner_id = $1
		  AND failure.reading_unit_key IS NOT NULL
		  AND (latest.state IS NULL OR latest.state = 'completed')
		ORDER BY created_at DESC, id DESC
		LIMIT 100`, owner)
}

// listEPUBAcquisitionJobs returns the owner's EPUB acquisition rows, newest
// first, with the failure evidence read exactly the way My Books reads it: a
// Book's failure record is visible exactly once, and only while no live job
// supersedes it. The Book's latest acquisition job (the highest job id)
// carries the recorded stage and code when it settled discarded or cancelled;
// when that latest job completed, or the Book has no job at all, the record
// stays visible as its own synthetic failed row; while the latest job is
// queued or running the failure is hidden, exactly as
// populateEPUBAcquisitionStatuses reads it. Older jobs never repeat the
// failure. A completed preparation whose file joined the Book's published
// content revision reports the unchanged text as its result. Book ids are
// compared as text, so malformed job args can never abort the page. The query
// is parameterized by the owner's uuid ($1).
func (s *PostgresStore) listEPUBAcquisitionJobs(ctx context.Context, owner string) ([]domain.BookPreparationJob, error) {
	jobs, err := s.queryPreparationJobs(ctx, domain.BookPreparationKindEPUBAcquisition, "EPUB acquisition jobs", `
		WITH history AS (
			SELECT job.id, book.id::text AS book_id, book.title, job.state::text AS state,
			       CASE WHEN job.state IN ('discarded', 'cancelled') AND job.id = latest.id
			            THEN COALESCE(failure.stage, '') ELSE '' END AS stage,
			       CASE WHEN job.state IN ('discarded', 'cancelled') AND job.id = latest.id
			            THEN COALESCE(failure.code, '') ELSE '' END AS code,
			       job.created_at, job.finalized_at, job.attempt
			FROM river_job job
			JOIN books book ON book.owner_id = $1::uuid AND book.id::text = job.args->>'book_id'
			LEFT JOIN LATERAL (
			    SELECT j.id
			    FROM river_job j
			    WHERE j.kind = 'epub_acquisition'
			      AND j.args->>'owner_id' = book.owner_id::text
			      AND j.args->>'book_id' = book.id::text
			    ORDER BY j.id DESC
			    LIMIT 1
			) latest ON true
			LEFT JOIN book_preparation_failures failure
			       ON failure.owner_id = book.owner_id AND failure.book_id = book.id
			      AND failure.reading_unit_key IS NULL
			WHERE job.kind = 'epub_acquisition' AND job.args->>'owner_id' = $1::text
		)
		SELECT id, book_id, title, state, stage, code, created_at, finalized_at, attempt
		FROM history
		UNION ALL
		SELECT 0, book.id::text, book.title, 'failed', failure.stage, failure.code, failure.failed_at, failure.failed_at, 0
		FROM book_preparation_failures failure
		JOIN books book ON book.owner_id = failure.owner_id AND book.id = failure.book_id
		LEFT JOIN LATERAL (
		    SELECT j.state
		    FROM river_job j
		    WHERE j.kind = 'epub_acquisition'
		      AND j.args->>'owner_id' = book.owner_id::text
		      AND j.args->>'book_id' = book.id::text
		    ORDER BY j.id DESC
		    LIMIT 1
		) latest ON true
		WHERE failure.owner_id = $1
		  AND failure.reading_unit_key IS NULL
		  AND (latest.state IS NULL OR latest.state = 'completed')
		ORDER BY created_at DESC, id DESC
		LIMIT 100`, owner)
	if err != nil {
		return nil, err
	}
	if err := s.attachTextUnchanged(ctx, owner, jobs); err != nil {
		return nil, err
	}
	return jobs, nil
}

// listClassicalGenerationJobs returns the owner's device-file generation rows,
// newest first. Generation records no stage; its stable failure code lives on
// its own River job metadata because the ticket forbids adding a stage to
// book_preparation_failures. A job that has not settled discarded reports no
// code. Book ids are compared as text, so malformed job args can never abort
// the page. The query is parameterized by the owner's uuid ($1).
func (s *PostgresStore) listClassicalGenerationJobs(ctx context.Context, owner string) ([]domain.BookPreparationJob, error) {
	return s.queryPreparationJobs(ctx, domain.BookPreparationKindClassicalGeneration, "classical generation jobs", `
		SELECT job.id, book.id::text, book.title, job.state::text, '',
		       CASE WHEN job.state = 'discarded'
		            THEN COALESCE(NULLIF(job.metadata->'output'->>'code', ''), 'classical_generation_failed')
		            ELSE '' END,
		       job.created_at, job.finalized_at, job.attempt
		FROM river_job job
		JOIN books book ON book.owner_id = $1::uuid AND book.id::text = job.args->>'book_id'
		WHERE job.kind = 'generate_classical_library_file' AND job.args->>'owner_id' = $1::text
		ORDER BY job.created_at DESC, job.id DESC
		LIMIT 100`, owner)
}

// RecordEPUBAcquisitionOutput writes an acquisition job's result to its River
// job metadata, the key river.RecordOutput uses. Writing it eagerly, from the
// join's own job, is what lets /jobs attribute the result to that job rather
// than infer it from when a file became current (ADR 0149).
func (s *PostgresStore) RecordEPUBAcquisitionOutput(ctx context.Context, jobID int64, output domain.EPUBAcquisitionOutput) error {
	encoded, err := json.Marshal(output)
	if err != nil {
		return fmt.Errorf("encode EPUB acquisition output: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE river_job SET metadata = jsonb_set(metadata, '{output}', $2::jsonb) WHERE id = $1 AND kind = 'epub_acquisition'`, jobID, encoded); err != nil {
		return fmt.Errorf("record EPUB acquisition output: %w", err)
	}
	return nil
}

// attachTextUnchanged reports, on an acquisition row that completed, that its
// file joined the Book's published revision and the analysis stayed (ADR 0149).
// The acquisition records that result as the River job's output, so the line
// belongs to the job that performed the join, not to whichever later job
// happened to leave the same file current. The flag is evidence read at page
// time, not stored on the job.
func (s *PostgresStore) attachTextUnchanged(ctx context.Context, owner string, jobs []domain.BookPreparationJob) error {
	rows, err := s.pool.Query(ctx, `
		SELECT job.id
		FROM river_job job
		WHERE job.kind = 'epub_acquisition' AND job.args->>'owner_id' = $1::text
		  AND job.state = 'completed'
		  AND job.metadata->'output'->>'text_unchanged' = 'true'`, owner)
	if err != nil {
		return fmt.Errorf("list unchanged Library files: %w", err)
	}
	defer rows.Close()
	unchanged := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("scan unchanged Library file: %w", err)
		}
		unchanged[id] = true
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read unchanged Library files: %w", err)
	}
	for i := range jobs {
		jobs[i].TextUnchanged = unchanged[jobs[i].JobID]
	}
	return nil
}

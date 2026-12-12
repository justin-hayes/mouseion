package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
)

// LockAnalysisOwnerTx serializes the writes of every analysis operation for an
// owner with a transaction-scoped advisory lock on the caller's transaction, so
// a concurrent submission, publication, cancellation or update cannot
// interleave with the state they read (ADR 0010).
func (s *PostgresStore) LockAnalysisOwnerTx(ctx context.Context, tx pgx.Tx, owner string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 191))`, owner); err != nil {
		return fmt.Errorf("lock analysis for owner: %w", err)
	}
	return nil
}

// AnalysisNeedsPublicationTx reports whether a completed analysis is still the
// publication a retry must queue: its source revision and snapshot are current,
// its corpus is complete, the Book has no current analysis for it, and no newer
// run supersedes it.
func (s *PostgresStore) AnalysisNeedsPublicationTx(ctx context.Context, tx pgx.Tx, owner, run string) (bool, error) {
	needed, err := sqlcgen.New(tx).AnalysisNeedsPublication(ctx, sqlcgen.AnalysisNeedsPublicationParams{
		OwnerID: owner, RunID: run,
	})
	if err != nil {
		return false, fmt.Errorf("check completed analysis publication: %w", err)
	}
	return needed, nil
}

// LockAnalysisRunForPublicationTx locks the run publication is about and
// reports its state, so the state cannot change before the publication commits.
func (s *PostgresStore) LockAnalysisRunForPublicationTx(ctx context.Context, tx pgx.Tx, owner, run string) (string, error) {
	state, err := sqlcgen.New(tx).LockAnalysisRunForPublication(ctx, sqlcgen.LockAnalysisRunForPublicationParams{
		OwnerID: owner, RunID: run,
	})
	if err != nil {
		return "", fmt.Errorf("lock completed analysis for publication: %w", err)
	}
	return state, nil
}

// LockAnalysisAttemptForPublicationTx locks the attempt publication records and
// reports its state. A missing attempt reports found=false.
func (s *PostgresStore) LockAnalysisAttemptForPublicationTx(ctx context.Context, tx pgx.Tx, run string, riverJobID int64) (string, bool, error) {
	state, err := sqlcgen.New(tx).LockAnalysisAttemptForPublication(ctx, sqlcgen.LockAnalysisAttemptForPublicationParams{
		RunID: run, RiverJobID: riverJobID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("lock analysis publication attempt: %w", err)
	}
	return state, true, nil
}

// LockBookForAnalysisPublicationTx locks the Book that owns the publication's
// source, serializing replacement of its current analysis. A source that is not
// linked to a Book reports found=false.
func (s *PostgresStore) LockBookForAnalysisPublicationTx(ctx context.Context, tx pgx.Tx, owner, source string) (string, bool, error) {
	book, err := sqlcgen.New(tx).LockBookForAnalysisPublication(ctx, sqlcgen.LockBookForAnalysisPublicationParams{
		OwnerID: owner, SourceMaterialID: source,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("lock Book for analysis publication: %w", err)
	}
	return book, true, nil
}

// AnalysisRunIsPublicationEligibleTx reports whether the completed run may
// become the Book's current analysis: its source revision and snapshot are
// current and no newer run superseded it.
func (s *PostgresStore) AnalysisRunIsPublicationEligibleTx(ctx context.Context, tx pgx.Tx, owner, run, book string) (bool, error) {
	eligible, err := sqlcgen.New(tx).AnalysisRunIsPublicationEligible(ctx, sqlcgen.AnalysisRunIsPublicationEligibleParams{
		OwnerID: owner, RunID: run, BookID: book,
	})
	if err != nil {
		return false, fmt.Errorf("check completed analysis eligibility: %w", err)
	}
	return eligible, nil
}

// AnalysisPublicationCorpusIDTx reads the corpus a completed run publishes, for
// its Browse projection.
func (s *PostgresStore) AnalysisPublicationCorpusIDTx(ctx context.Context, tx pgx.Tx, owner, run string) (string, error) {
	corpus, err := sqlcgen.New(tx).AnalysisPublicationCorpusID(ctx, sqlcgen.AnalysisPublicationCorpusIDParams{
		OwnerID: owner, RunID: run,
	})
	if err != nil {
		return "", fmt.Errorf("load completed corpus for Browse projection: %w", err)
	}
	return corpus, nil
}

// PromoteBookCurrentAnalysisTx promotes the run to the Book's current analysis,
// changing nothing when it is already current.
func (s *PostgresStore) PromoteBookCurrentAnalysisTx(ctx context.Context, tx pgx.Tx, owner, book, source, run string) error {
	if err := sqlcgen.New(tx).PromoteBookCurrentAnalysis(ctx, sqlcgen.PromoteBookCurrentAnalysisParams{
		OwnerID: owner, BookID: book, SourceMaterialID: source, AnalysisRunID: run,
	}); err != nil {
		return fmt.Errorf("publish completed analysis: %w", err)
	}
	return nil
}

// CompleteAnalysisPublicationAttemptTx completes the attempt that published the
// run.
func (s *PostgresStore) CompleteAnalysisPublicationAttemptTx(ctx context.Context, tx pgx.Tx, run string, riverJobID int64) error {
	if err := sqlcgen.New(tx).CompleteAnalysisPublicationAttempt(ctx, sqlcgen.CompleteAnalysisPublicationAttemptParams{
		RunID: run, RiverJobID: riverJobID,
	}); err != nil {
		return fmt.Errorf("complete analysis publication attempt: %w", err)
	}
	return nil
}

// CompleteAnalysisPublicationProgressTx reports the publication's completion on
// the analysis job.
func (s *PostgresStore) CompleteAnalysisPublicationProgressTx(ctx context.Context, tx pgx.Tx, owner, run string) error {
	if err := sqlcgen.New(tx).CompleteAnalysisPublicationProgress(ctx, sqlcgen.CompleteAnalysisPublicationProgressParams{
		OwnerID: owner, RunID: run,
	}); err != nil {
		return fmt.Errorf("complete analysis publication status: %w", err)
	}
	return nil
}

// LockBookForAnalysisAdmissionTx locks the Book an analysis submission or update
// names, so the check and job insertion linearize with a concurrent
// current-reading transition. A Book that does not exist reports found=false.
func (s *PostgresStore) LockBookForAnalysisAdmissionTx(ctx context.Context, tx pgx.Tx, owner, book string) (bool, error) {
	_, err := sqlcgen.New(tx).LockBookForAnalysisAdmission(ctx, sqlcgen.LockBookForAnalysisAdmissionParams{
		OwnerID: owner, BookID: book,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock Book in Reading for analysis: %w", err)
	}
	return true, nil
}

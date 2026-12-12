package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
)

// CarryDecisionsOntoIdenticalTokensTx copies the Book's Lemma corrections and
// Occurrence exclusions from the run being replaced onto the new run, wherever
// the new run holds an identical token (ADR 0126). It runs in the publishing
// transaction, after the eligibility check and before the Browse projection, so
// the projection already reflects the copied decisions.
//
// Nothing is copied unless the Book has a previous current run that differs
// from the new run and shares its content revision and its extracted-unit
// snapshot. A Source structure update (ADR 0103) adopts a new snapshot under
// the same content revision, and a changed source has a new revision; both
// carry nothing. The previous run's decisions are never changed.
//
// The outcome is recorded in analysis_decision_carry_overs, including 0 of 0,
// with the River job that published the run (zero when none did).
func (s *PostgresStore) CarryDecisionsOntoIdenticalTokensTx(ctx context.Context, tx pgx.Tx, owner, book, newRun, corpus string, riverJobID int64) error {
	q := sqlcgen.New(tx)
	previousRun, err := q.DecisionCarryOverPreviousRun(ctx, sqlcgen.DecisionCarryOverPreviousRunParams{
		OwnerID: owner, BookID: book, NewAnalysisRunID: newRun,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find analysis run whose decisions carry over: %w", err)
	}
	counts, err := q.DecisionCarryOverIdenticalTokens(ctx, sqlcgen.DecisionCarryOverIdenticalTokensParams{
		OwnerID: owner, BookID: book, PreviousAnalysisRunID: previousRun, NewAnalysisRunID: newRun, CorpusID: corpus,
	})
	if err != nil {
		return fmt.Errorf("carry decisions onto identical tokens: %w", err)
	}
	if err := q.DecisionCarryOverRecord(ctx, sqlcgen.DecisionCarryOverRecordParams{
		OwnerID: owner, BookID: book, AnalysisRunID: newRun, PreviousAnalysisRunID: previousRun,
		RiverJobID: riverJobID, Carried: int(counts.Copied + counts.Absorbed), Total: int(counts.Total),
	}); err != nil {
		return fmt.Errorf("record carried-over decisions: %w", err)
	}
	return nil
}

package analysis

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// decisionCarryOverStore is the persistence decision carry-over needs: it runs
// inside the publishing transaction, which it cannot open itself.
type decisionCarryOverStore interface {
	CarryDecisionsOntoIdenticalTokensTx(ctx context.Context, tx pgx.Tx, owner, book, newRun, corpus string, riverJobID int64) error
}

// carryDecisionsOntoIdenticalTokens copies the Book's Lemma corrections and
// Occurrence exclusions from the run being replaced onto the new run, wherever
// the new run holds an identical token (ADR 0126). It runs in the publishing
// transaction, after the eligibility check and before the Browse projection, so
// the projection already reflects the copied decisions.
//
// Nothing is copied unless the Book has a previous current run that differs from
// the new run and shares its content revision and its extracted-unit snapshot.
// A Source structure update (ADR 0103) adopts a new snapshot under the same
// content revision, and a changed source has a new revision; both carry nothing.
// The previous run's decisions are never changed.
//
// A decision addresses its span's first word in each run (ADR 0150: the words
// of a Multiword token share its span). A token is identical when its source
// document, offset span, surface and source (raw) lemma all match; UPOS and
// morphology are deliberately not compared. A correction whose lemma the new
// token already has is not copied but counts as carried over ("absorbed"). The
// outcome is recorded in analysis_decision_carry_overs, including 0 of 0, with
// the River job that published the run (zero when none did).
func carryDecisionsOntoIdenticalTokens(ctx context.Context, store decisionCarryOverStore, tx pgx.Tx, owner, book, newRun, corpus string, riverJobID int64) error {
	return store.CarryDecisionsOntoIdenticalTokensTx(ctx, tx, owner, book, newRun, corpus, riverJobID)
}

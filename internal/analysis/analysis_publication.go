package analysis

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
)

// publicationStore is the persistence that publishes a completed analysis: the
// owner fence, the run, attempt and Book locks, the eligibility checks, the
// promotion and the Book admission a submission or update shares. All run in
// the caller's transaction, so the run state and its River jobs commit together
// (ADR 0010).
type publicationStore interface {
	LockAnalysisOwnerTx(ctx context.Context, tx pgx.Tx, owner string) error
	AnalysisNeedsPublicationTx(ctx context.Context, tx pgx.Tx, owner, run string) (bool, error)
	LockAnalysisRunForPublicationTx(ctx context.Context, tx pgx.Tx, owner, run string) (string, error)
	LockAnalysisAttemptForPublicationTx(ctx context.Context, tx pgx.Tx, run string, riverJobID int64) (string, bool, error)
	LockBookForAnalysisPublicationTx(ctx context.Context, tx pgx.Tx, owner, source string) (string, bool, error)
	AnalysisRunIsPublicationEligibleTx(ctx context.Context, tx pgx.Tx, owner, run, book string) (bool, error)
	AnalysisPublicationCorpusIDTx(ctx context.Context, tx pgx.Tx, owner, run string) (string, error)
	PromoteBookCurrentAnalysisTx(ctx context.Context, tx pgx.Tx, owner, book, source, run string) error
	CompleteAnalysisPublicationAttemptTx(ctx context.Context, tx pgx.Tx, run string, riverJobID int64) error
	CompleteAnalysisPublicationProgressTx(ctx context.Context, tx pgx.Tx, owner, run string) error
}

// publicationCarryOverStore is publication's persistence plus the decision
// carry-over that runs in the publishing transaction before the promotion.
type publicationCarryOverStore interface {
	publicationStore
	decisionCarryOverStore
}

// analysisAdmissionStore is the persistence that admits the Book a submission
// or update names: the row lock it shares with current-reading transitions.
type analysisAdmissionStore interface {
	LockBookForAnalysisAdmissionTx(ctx context.Context, tx pgx.Tx, owner, book string) (bool, error)
}

// analysisStore returns the store the worker publishes through: the one the
// composition root supplied, or a store over Pool when a test constructs the
// worker directly.
func (w *Worker) analysisStore() analysisStore {
	if w.store != nil {
		return w.store
	}
	return persistence.NewStore(w.Pool)
}

func analysisNeedsPublication(ctx context.Context, store publicationStore, tx pgx.Tx, ownerID, runID string) (bool, error) {
	return store.AnalysisNeedsPublicationTx(ctx, tx, ownerID, runID)
}

func completePublicationAttempt(ctx context.Context, store publicationStore, tx pgx.Tx, runID string, riverJobID int64) error {
	return store.CompleteAnalysisPublicationAttemptTx(ctx, tx, runID, riverJobID)
}

// admitToReadBookAnalysis locks the optional Book and rejects the submission
// when the Book does not exist. The Book row lock is shared with current-reading
// transitions, so the check and job insertion linearize with a concurrent
// start.
func admitToReadBookAnalysis(ctx context.Context, store analysisAdmissionStore, tx pgx.Tx, owner, bookID string) error {
	if bookID == "" {
		return nil
	}
	found, err := store.LockBookForAnalysisAdmissionTx(ctx, tx, owner, bookID)
	if err != nil {
		return err
	}
	if !found {
		return domain.ErrAnalysisJobNotFound
	}
	return nil
}

// lockPublicationRun takes the run and attempt row locks publication needs and
// reports their states. A missing attempt leaves its state empty.
func lockPublicationRun(ctx context.Context, store publicationStore, tx pgx.Tx, a JobArgs, riverJobID int64) (runState, attemptState string, err error) {
	runState, err = store.LockAnalysisRunForPublicationTx(ctx, tx, a.OwnerID, a.RunID)
	if err != nil {
		return "", "", err
	}
	attemptState, found, err := store.LockAnalysisAttemptForPublicationTx(ctx, tx, a.RunID, riverJobID)
	if err != nil {
		return "", "", err
	}
	if !found {
		attemptState = ""
	}
	return runState, attemptState, nil
}

// lockPublicationBook locks the Book that owns the publication's source and
// reports found=false when the source is not linked to a Book.
func lockPublicationBook(ctx context.Context, store publicationStore, tx pgx.Tx, a JobArgs) (string, bool, error) {
	return store.LockBookForAnalysisPublicationTx(ctx, tx, a.OwnerID, a.SourceMaterialID)
}

// publishEligibleAnalysis promotes the completed run to the Book's current
// analysis, with its Browse projection, when no newer run superseded it.
func publishEligibleAnalysis(ctx context.Context, store publicationCarryOverStore, generationStore classicalGenerationEligibilityStore, tx pgx.Tx, a JobArgs, bookID string, riverJobID int64) error {
	eligible, err := store.AnalysisRunIsPublicationEligibleTx(ctx, tx, a.OwnerID, a.RunID, bookID)
	if err != nil {
		return err
	}
	if !eligible {
		return nil
	}
	corpusID, err := store.AnalysisPublicationCorpusIDTx(ctx, tx, a.OwnerID, a.RunID)
	if err != nil {
		return err
	}
	if err := carryDecisionsOntoIdenticalTokens(ctx, store, tx, a.OwnerID, bookID, a.RunID, corpusID, riverJobID); err != nil {
		return err
	}
	if err := persistence.BuildVocabularyBrowseCountsTx(ctx, tx, a.OwnerID, bookID, a.SourceMaterialID, a.RunID, corpusID, a.Language); err != nil {
		return fmt.Errorf("build Browse projection for analysis publication: %w", err)
	}
	if err := store.PromoteBookCurrentAnalysisTx(ctx, tx, a.OwnerID, bookID, a.SourceMaterialID, a.RunID); err != nil {
		return err
	}
	// The Book's Idiom candidate counts are derived by their own durable job,
	// queued with the publication so it is never lost.
	if err := EnqueueIdiomCountsTx(ctx, tx, a.OwnerID, bookID, a.RunID); err != nil {
		return err
	}
	// Lookups that arrived before this analysis, or that a previous one resolved,
	// are resolved against it by their own durable job.
	if err := EnqueueLookupResolutionTx(ctx, tx, a.OwnerID, bookID); err != nil {
		return err
	}
	// Highlights that arrived before this analysis, or that a previous one
	// resolved, are resolved against it by their own durable job.
	if err := EnqueueHighlightResolutionTx(ctx, tx, a.OwnerID, bookID); err != nil {
		return err
	}
	// Position reports that arrived before this analysis, or that an earlier one
	// anchored, are anchored to its sentences by their own durable job. The job
	// re-plans Study after anchoring, since the new analysis moves positions.
	if err := EnqueuePositionAnchorsTx(ctx, tx, a.OwnerID, bookID, true); err != nil {
		return err
	}
	// Read spans that arrived before this analysis, or that an earlier one
	// placed, are placed in it by their own durable job.
	if err := EnqueueReadSpanPlacementsTx(ctx, tx, a.OwnerID, bookID); err != nil {
		return err
	}
	// A classical Book in Reading gets its device file from the cut that
	// published this analysis. The job is durable exactly when the analysis is.
	if err := EnqueueClassicalGenerationTx(ctx, generationStore, tx, a.OwnerID, bookID, a.RunID); err != nil {
		return err
	}
	// The learner's withdrawn words are checked against the new analysis by
	// their own durable job: one whose evidence reappeared returns.
	if err := study.EnqueueWithdrawnReviewTx(ctx, tx, a.OwnerID, a.Language); err != nil {
		return err
	}
	// Study material is prepared as soon as the analysis is published, so the
	// first open of Study finds the first words ready.
	return study.EnqueuePlanningTx(ctx, tx, a.OwnerID, a.Language)
}

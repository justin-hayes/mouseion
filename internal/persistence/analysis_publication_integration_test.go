//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// Publication promotes a completed run to the Book's current analysis under
// the owner, run and Book locks, and stops needing publication once it does.
func TestAnalysisPublicationPromotesTheCompletedRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "analysis-publication")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Publication", "publication", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, false, nil)
	var run, corpus string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT id::text, corpus_id::text FROM analysis_runs WHERE owner_id=$1 AND source_material_id=$2`,
		owner.ID, source.ID).Scan(&run, &corpus))

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	require.NoError(t, store.LockAnalysisOwnerTx(ctx, tx, owner.ID))

	state, err := store.LockAnalysisRunForPublicationTx(ctx, tx, owner.ID, run)
	require.NoError(t, err)
	require.Equal(t, "completed", state)

	needed, err := store.AnalysisNeedsPublicationTx(ctx, tx, owner.ID, run)
	require.NoError(t, err)
	require.True(t, needed, "a completed run the Book has not promoted needs publication")

	eligible, err := store.AnalysisRunIsPublicationEligibleTx(ctx, tx, owner.ID, run, book.ID)
	require.NoError(t, err)
	require.True(t, eligible)

	publishedCorpus, err := store.AnalysisPublicationCorpusIDTx(ctx, tx, owner.ID, run)
	require.NoError(t, err)
	require.Equal(t, corpus, publishedCorpus)

	lockedBook, found, err := store.LockBookForAnalysisPublicationTx(ctx, tx, owner.ID, source.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, book.ID, lockedBook)

	require.NoError(t, store.PromoteBookCurrentAnalysisTx(ctx, tx, owner.ID, book.ID, source.ID, run))
	require.NoError(t, store.PromoteBookCurrentAnalysisTx(ctx, tx, owner.ID, book.ID, source.ID, run), "promoting the current run again changes nothing")

	needed, err = store.AnalysisNeedsPublicationTx(ctx, tx, owner.ID, run)
	require.NoError(t, err)
	require.False(t, needed, "the promoted run is the Book's current analysis")
	require.NoError(t, tx.Commit(ctx))

	var current string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`,
		owner.ID, book.ID).Scan(&current))
	require.Equal(t, run, current)
}

// Publication locks the attempt it completes and reports completion on the
// analysis job. A missing attempt reports found=false rather than an error.
func TestAnalysisPublicationCompletesTheAttemptAndProgress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "analysis-publication-attempt")
	require.NoError(t, err)
	_, source := createConcordanceBook(t, ctx, store, owner.ID, "Attempt", "publication-attempt", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Der Hund läuft.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, false, nil)
	var run string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT id::text FROM analysis_runs WHERE owner_id=$1 AND source_material_id=$2`,
		owner.ID, source.ID).Scan(&run))
	riverJobID := int64(424242)
	_, err = store.Pool().Exec(ctx,
		`INSERT INTO analysis_run_attempts(run_id,owner_id,source_material_id,attempt_number,river_job_id,state)
		 VALUES($1,$2,$3,1,$4,'running')`, run, owner.ID, source.ID, riverJobID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx,
		`INSERT INTO analysis_jobs(river_job_id,owner_id,source_material_id,content_hash,display_number,analysis_run_id)
		 VALUES($1,$2,$3,$4,1,$5)`, riverJobID, owner.ID, source.ID, source.ContentHash, run)
	require.NoError(t, err)

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	state, found, err := store.LockAnalysisAttemptForPublicationTx(ctx, tx, run, riverJobID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "running", state)
	_, found, err = store.LockAnalysisAttemptForPublicationTx(ctx, tx, run, riverJobID+1)
	require.NoError(t, err)
	require.False(t, found, "an attempt that does not exist has no state")

	require.NoError(t, store.CompleteAnalysisPublicationAttemptTx(ctx, tx, run, riverJobID))
	require.NoError(t, store.CompleteAnalysisPublicationProgressTx(ctx, tx, owner.ID, run))
	require.NoError(t, tx.Commit(ctx))

	var attemptState string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT state FROM analysis_run_attempts WHERE run_id=$1 AND river_job_id=$2`,
		run, riverJobID).Scan(&attemptState))
	require.Equal(t, "completed", attemptState)
	var progress int
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT progress FROM analysis_jobs WHERE river_job_id=$1`, riverJobID).Scan(&progress))
	require.Equal(t, 100, progress)
}

// A publication whose source has no Book, and a Book admission that names a
// missing Book, report absence instead of a zero row.
func TestAnalysisPublicationReportsMissingRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "analysis-publication-missing")
	require.NoError(t, err)
	book, _ := createConcordanceBook(t, ctx, store, owner.ID, "Missing", "publication-missing", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	_, found, err := store.LockBookForAnalysisPublicationTx(ctx, tx, owner.ID, uuid.NewString())
	require.NoError(t, err)
	require.False(t, found, "a source that is not linked to a Book locks no Book")

	found, err = store.LockBookForAnalysisAdmissionTx(ctx, tx, owner.ID, book.ID)
	require.NoError(t, err)
	require.True(t, found)
	found, err = store.LockBookForAnalysisAdmissionTx(ctx, tx, owner.ID, uuid.NewString())
	require.NoError(t, err)
	require.False(t, found, "a Book that does not exist is not admitted")

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = store.AnalysisNeedsPublicationTx(cancelled, tx, owner.ID, uuid.NewString())
	require.Error(t, err)
	_, _, err = store.LockBookForAnalysisPublicationTx(cancelled, tx, owner.ID, uuid.NewString())
	require.Error(t, err)
	_, err = store.LockBookForAnalysisAdmissionTx(cancelled, tx, owner.ID, book.ID)
	require.Error(t, err)
	_, err = store.LockAnalysisRunForPublicationTx(cancelled, tx, owner.ID, uuid.NewString())
	require.Error(t, err)
	_, _, err = store.LockAnalysisAttemptForPublicationTx(cancelled, tx, uuid.NewString(), 1)
	require.Error(t, err)
	_, err = store.AnalysisRunIsPublicationEligibleTx(cancelled, tx, owner.ID, uuid.NewString(), book.ID)
	require.Error(t, err)
	_, err = store.AnalysisPublicationCorpusIDTx(cancelled, tx, owner.ID, uuid.NewString())
	require.Error(t, err)
	require.Error(t, store.PromoteBookCurrentAnalysisTx(cancelled, tx, owner.ID, book.ID, uuid.NewString(), uuid.NewString()))
	require.Error(t, store.CompleteAnalysisPublicationAttemptTx(cancelled, tx, uuid.NewString(), 1))
	require.Error(t, store.CompleteAnalysisPublicationProgressTx(cancelled, tx, owner.ID, uuid.NewString()))
	require.NoError(t, tx.Rollback(ctx))
}

//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A published EPUB analysis is read with the identity its artifact recorded and
// the learner decisions made on it, so an update offer compares both (ADR 0107).
func TestListPublishedAnalysisUpdatesReadsThePublishedIdentityAndDecisions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "analysis-update-list")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Update", "analysis-update-list", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, nil)
	runID, corpusID := currentRunAndCorpus(t, ctx, store, owner.ID, book.ID)
	insertLemmaDecisions(t, ctx, store, owner.ID, book.ID, corpusID, runID, 2, 1)

	published, err := store.ListPublishedAnalysisUpdates(ctx, owner.ID, []string{source.ID})
	require.NoError(t, err)
	require.Len(t, published, 1)
	row := published[0]
	assert.Equal(t, source.ID, row.SourceID)
	assert.Equal(t, "de", row.Language)
	assert.Equal(t, runID, row.RunID)
	assert.Equal(t, "test", row.Identity.AnalyzerName)
	assert.Equal(t, "1", row.Identity.AnalyzerVersion)
	assert.Equal(t, source.ID, row.Identity.ConfigIdentity)
	assert.Equal(t, "de", row.Identity.NormalizationProfile)
	assert.Equal(t, "1", row.Identity.NormalizationVersion)
	assert.Equal(t, 2, row.Corrections)
	assert.Equal(t, 1, row.Exclusions)

	other, err := store.ListPublishedAnalysisUpdates(ctx, owner.ID, []string{uuid.NewString()})
	require.NoError(t, err)
	assert.Empty(t, other, "a source without a published analysis is not offered")
}

// The confirmation reloads one Book's published analysis inside its transaction,
// and reports no row when the published analysis is no longer current.
func TestGetPublishedAnalysisUpdateTxReadsTheBookOrReportsNoRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "analysis-update-get")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Update", "analysis-update-get", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, nil)
	runID, _ := currentRunAndCorpus(t, ctx, store, owner.ID, book.ID)

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	published, err := store.GetPublishedAnalysisUpdateTx(ctx, tx, owner.ID, book.ID, source.ID)
	require.NoError(t, err)
	assert.Equal(t, runID, published.RunID)
	assert.Equal(t, source.ID, published.SourceID)

	_, err = store.GetPublishedAnalysisUpdateTx(ctx, tx, owner.ID, uuid.NewString(), source.ID)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = store.GetPublishedAnalysisUpdateTx(cancelled, tx, owner.ID, book.ID, source.ID)
	require.Error(t, err)
	require.NoError(t, tx.Rollback(ctx))
}

// A completed run matches the target only while its artifact records the target
// normalization identity (ADR 0107).
func TestCompletedAnalysisRunMatchesTxComparesTheArtifactIdentity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "analysis-update-completed")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Update", "analysis-update-completed", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, nil)
	runID, _ := currentRunAndCorpus(t, ctx, store, owner.ID, book.ID)

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	target := domain.AnalysisPipelineIdentity{NormalizationProfile: "de", NormalizationVersion: "1"}
	matches, err := store.CompletedAnalysisRunMatchesTx(ctx, tx, owner.ID, runID, target)
	require.NoError(t, err)
	assert.True(t, matches)

	target.NormalizationVersion = "2"
	matches, err = store.CompletedAnalysisRunMatchesTx(ctx, tx, owner.ID, runID, target)
	require.NoError(t, err)
	assert.False(t, matches)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = store.CompletedAnalysisRunMatchesTx(cancelled, tx, owner.ID, runID, target)
	require.Error(t, err)
	require.NoError(t, tx.Rollback(ctx))
}

// The analysis update lock is taken on the caller's transaction and released
// with it, on the owner key Analysis submissions and updates share (ADR 0010).
func TestLockOwnerAnalysisHoldsTheOwnerKeyUntilTheTransactionEnds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "analysis-update-lock")
	require.NoError(t, err)

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, store.LockOwnerAnalysisTx(ctx, tx, owner.ID))

	contender, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	var locked bool
	require.NoError(t, contender.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1::text, 191))`, owner.ID).Scan(&locked))
	assert.False(t, locked, "the update transaction holds the owner key until it ends")
	require.NoError(t, contender.Rollback(ctx))

	require.NoError(t, tx.Rollback(ctx))

	after, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, after.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1::text, 191))`, owner.ID).Scan(&locked))
	assert.True(t, locked, "the lock releases with the transaction that took it")
	require.NoError(t, after.Rollback(ctx))
}

// A database failure taking the lock is reported, never mistaken for a lock
// taken.
func TestLockOwnerAnalysisReportsADatabaseError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.Error(t, store.LockOwnerAnalysisTx(cancelled, tx, uuid.NewString()))
	require.NoError(t, tx.Rollback(ctx))
}

// A database failure reading the classical update identities is reported, never
// mistaken for no offers.
func TestListClassicalAnalysisUpdatesReportsADatabaseError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := store.ListClassicalAnalysisUpdates(cancelled, uuid.NewString(), []string{uuid.NewString()}, domain.ImportedSourceMediaType)
	require.Error(t, err)
}

func currentRunAndCorpus(t *testing.T, ctx context.Context, store *PostgresStore, owner, book string) (string, string) {
	t.Helper()
	var runID, corpusID string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT analysis_run_id::text, corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`,
		owner, book).Scan(&runID, &corpusID))
	return runID, corpusID
}

func insertLemmaDecisions(t *testing.T, ctx context.Context, store *PostgresStore, owner, book, corpus, run string, corrections, exclusions int) {
	t.Helper()
	for i := range corrections {
		_, err := store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(
			owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,
			canonical_lemma,normalization_profile,normalization_version,excluded)
			VALUES($1,$2,$3,$4,'unit',$5,$6,'wort','de','1',false)`,
			owner, book, corpus, run, i*10, i*10+1)
		require.NoError(t, err)
	}
	for i := range exclusions {
		_, err := store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(
			owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,
			canonical_lemma,normalization_profile,normalization_version,excluded)
			VALUES($1,$2,$3,$4,'unit',$5,$6,NULL,NULL,NULL,true)`,
			owner, book, corpus, run, 100+i*10, 100+i*10+1)
		require.NoError(t, err)
	}
}

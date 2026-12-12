//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// The identity fence names the current analysis only while the stored readiness
// still matches it, so a rebuild that raced a new analysis rolls back (ADR
// 0137).
func TestIdiomCountIdentityIsCurrentFollowsTheCurrentAnalysis(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "idiom-count-identity")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Identity", "idiom-identity", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{
		{UnitID: domain.EPUBUnitID(0, "chapter"), Ordinal: 0, Start: 0, End: 15, Text: "Das Haus steht."},
	})
	otherBook, otherSource := createConcordanceBook(t, ctx, store, owner.ID, "Other", "idiom-identity-other", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Der Hund läuft.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, otherSource, true, nil)
	var run, corpus string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT analysis_run_id::text, corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`,
		owner.ID, book.ID).Scan(&run, &corpus))
	otherRun, otherCorpus := currentAnalysisOf(t, ctx, store, owner.ID, otherBook.ID)

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	current, err := store.IdiomCountIdentityIsCurrentTx(ctx, tx, owner.ID, book.ID)
	require.NoError(t, err)
	require.False(t, current, "a Book with no stored readiness is not current")

	_, err = tx.Exec(ctx, `INSERT INTO idiom_candidate_count_readiness
		(owner_id, book_id, language, analysis_run_id, corpus_id, builder_version, index_version)
		VALUES ($1, $2, 'de', $3, $4, 1, 'v1')`, owner.ID, book.ID, run, corpus)
	require.NoError(t, err)
	current, err = store.IdiomCountIdentityIsCurrentTx(ctx, tx, owner.ID, book.ID)
	require.NoError(t, err)
	require.True(t, current, "readiness that names the current analysis is current")

	_, err = tx.Exec(ctx, `UPDATE idiom_candidate_count_readiness SET analysis_run_id=$3, corpus_id=$4 WHERE owner_id=$1 AND book_id=$2`,
		owner.ID, book.ID, otherRun, otherCorpus)
	require.NoError(t, err)
	current, err = store.IdiomCountIdentityIsCurrentTx(ctx, tx, owner.ID, book.ID)
	require.NoError(t, err)
	require.False(t, current, "readiness that names another analysis is not current")
	require.NoError(t, tx.Rollback(ctx))
}

// Reconciliation lists exactly the Books whose counts are stale for the builder
// and index versions, so each gets one rebuild (ADR 0137).
func TestListIdiomCountRebuildTargetsListsStaleBooks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "idiom-count-targets")
	require.NoError(t, err)
	readyBook, readySource := createConcordanceBook(t, ctx, store, owner.ID, "Ready", "idiom-ready", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	staleBook, staleSource := createConcordanceBook(t, ctx, store, owner.ID, "Stale", "idiom-stale", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Der Hund läuft.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, readySource, true, nil)
	insertConcordanceAnalysis(t, ctx, store, staleSource, true, nil)
	readyRun, readyCorpus := currentAnalysisOf(t, ctx, store, owner.ID, readyBook.ID)
	var staleRun string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`,
		owner.ID, staleBook.ID).Scan(&staleRun))
	_, err = store.Pool().Exec(ctx, `INSERT INTO idiom_candidate_count_readiness
		(owner_id, book_id, language, analysis_run_id, corpus_id, builder_version, index_version)
		VALUES ($1, $2, 'de', $3, $4, 1, 'v1')`, owner.ID, readyBook.ID, readyRun, readyCorpus)
	require.NoError(t, err)

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	targets, err := store.ListIdiomCountRebuildTargetsTx(ctx, tx, 1, "v1")
	require.NoError(t, err)
	require.Equal(t, []IdiomCountRebuildTarget{{OwnerID: owner.ID, BookID: staleBook.ID, AnalysisRunID: staleRun}}, targets)

	// A newer index version makes the ready Book stale too.
	targets, err = store.ListIdiomCountRebuildTargetsTx(ctx, tx, 1, "v2")
	require.NoError(t, err)
	require.Len(t, targets, 2)
	require.ElementsMatch(t, []string{readyBook.ID, staleBook.ID}, []string{targets[0].BookID, targets[1].BookID})
	require.NoError(t, tx.Rollback(ctx))
}

func currentAnalysisOf(t *testing.T, ctx context.Context, store *PostgresStore, owner, book string) (string, string) {
	t.Helper()
	var run, corpus string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT analysis_run_id::text, corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`,
		owner, book).Scan(&run, &corpus))
	return run, corpus
}

// Both statements report a database failure instead of returning a zero value.
func TestAnalysisIdiomCountStoreReportsADatabaseError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = store.IdiomCountIdentityIsCurrentTx(cancelled, tx, uuid.NewString(), uuid.NewString())
	require.Error(t, err)
	_, err = store.ListIdiomCountRebuildTargetsTx(cancelled, tx, 1, "v1")
	require.Error(t, err)
	require.NoError(t, tx.Rollback(ctx))
}

//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

type browseCountFixture struct {
	store  *PostgresStore
	owner  string
	book   domain.Book
	source domain.SourceMaterial
	run    string
	corpus string
}

// newBrowseCountFixture prepares one current Book analysis whose Source has one
// sentence, with no ready Browse or Idiom counts.
func newBrowseCountFixture(t *testing.T, ctx context.Context) browseCountFixture {
	t.Helper()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "browse-count-store")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Browse counts", "browse-count-store", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{
		{UnitID: domain.EPUBUnitID(0, "chapter"), Ordinal: 0, Start: 0, End: 15, Text: "Das Haus steht."},
	})
	run, corpus := currentAnalysisOf(t, ctx, store, owner.ID, book.ID)
	return browseCountFixture{store: store, owner: owner.ID, book: book, source: source, run: run, corpus: corpus}
}

// A queued rebuild loads only the analysis that is still current; a superseded
// run has no identity to build from (ADR 0087).
func TestLoadBrowseCountAnalysisReadsTheCurrentAnalysis(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBrowseCountFixture(t, ctx)
	tx, err := f.store.Pool().Begin(ctx)
	require.NoError(t, err)
	analysis, err := f.store.LoadBrowseCountAnalysisTx(ctx, tx, f.owner, f.book.ID, f.run)
	require.NoError(t, err)
	require.Equal(t, BrowseCountAnalysis{
		SourceMaterialID: f.source.ID, AnalysisRunID: f.run, CorpusID: f.corpus, Language: "de",
	}, analysis)
	_, err = f.store.LoadBrowseCountAnalysisTx(ctx, tx, f.owner, f.book.ID, uuid.NewString())
	require.ErrorIs(t, err, pgx.ErrNoRows, "a run that is no longer current has no identity")
	require.NoError(t, tx.Rollback(ctx))
}

// The identity fence accepts only the exact current analysis, so a rebuild that
// raced a newer run or Corpus rolls back (ADR 0087).
func TestBrowseCountIdentityIsCurrentOnlyForTheCurrentAnalysis(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBrowseCountFixture(t, ctx)
	tx, err := f.store.Pool().Begin(ctx)
	require.NoError(t, err)
	current, err := f.store.BrowseCountIdentityIsCurrentTx(ctx, tx, f.owner, f.book.ID, f.run, f.corpus)
	require.NoError(t, err)
	require.True(t, current)
	current, err = f.store.BrowseCountIdentityIsCurrentTx(ctx, tx, f.owner, f.book.ID, f.run, uuid.NewString())
	require.NoError(t, err)
	require.False(t, current, "another Corpus is not the current analysis")
	current, err = f.store.BrowseCountIdentityIsCurrentTx(ctx, tx, f.owner, f.book.ID, uuid.NewString(), f.corpus)
	require.NoError(t, err)
	require.False(t, current, "another run is not the current analysis")
	require.NoError(t, tx.Rollback(ctx))
}

// Reconciliation lists exactly the Books whose Browse counts are not ready at
// the builder version.
func TestListBrowseCountRebuildTargetsListsBooksWithoutReadyCounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBrowseCountFixture(t, ctx)
	otherBook, otherSource := createConcordanceBook(t, ctx, f.store, f.owner, "Other Browse counts", "browse-count-store-other", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Der Hund läuft.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, f.store, otherSource, true, nil)
	otherRun, _ := currentAnalysisOf(t, ctx, f.store, f.owner, otherBook.ID)

	tx, err := f.store.Pool().Begin(ctx)
	require.NoError(t, err)
	targets, err := f.store.ListBrowseCountRebuildTargetsTx(ctx, tx)
	require.NoError(t, err)
	require.ElementsMatch(t, []BrowseCountRebuildTarget{
		{OwnerID: f.owner, BookID: f.book.ID, AnalysisRunID: f.run},
		{OwnerID: f.owner, BookID: otherBook.ID, AnalysisRunID: otherRun},
	}, targets)

	_, err = tx.Exec(ctx, `INSERT INTO vocabulary_browse_count_readiness
		(owner_id, book_id, language, analysis_run_id, corpus_id, builder_version)
		VALUES ($1, $2, 'de', $3, $4, $5)`,
		f.owner, f.book.ID, f.run, f.corpus, vocabularyBrowseCountBuilderVersion)
	require.NoError(t, err)
	targets, err = f.store.ListBrowseCountRebuildTargetsTx(ctx, tx)
	require.NoError(t, err)
	require.Equal(t, []BrowseCountRebuildTarget{{OwnerID: f.owner, BookID: otherBook.ID, AnalysisRunID: otherRun}}, targets)

	// A projection built against another builder version is stale.
	_, err = tx.Exec(ctx, `UPDATE vocabulary_browse_count_readiness SET builder_version=$3 WHERE owner_id=$1 AND book_id=$2`,
		f.owner, f.book.ID, vocabularyBrowseCountBuilderVersion-1)
	require.NoError(t, err)
	targets, err = f.store.ListBrowseCountRebuildTargetsTx(ctx, tx)
	require.NoError(t, err)
	require.Len(t, targets, 2, "a stale builder version needs a rebuild")
	require.NoError(t, tx.Rollback(ctx))
}

// A Book without a current analysis has no run to rebuild.
func TestBrowseCountCurrentRunReadsTheCurrentAnalysis(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBrowseCountFixture(t, ctx)
	tx, err := f.store.Pool().Begin(ctx)
	require.NoError(t, err)
	run, err := f.store.BrowseCountCurrentRunTx(ctx, tx, f.owner, f.book.ID)
	require.NoError(t, err)
	require.Equal(t, f.run, run)
	_, err = f.store.BrowseCountCurrentRunTx(ctx, tx, f.owner, uuid.NewString())
	require.ErrorIs(t, err, pgx.ErrNoRows, "a Book without a current analysis has no run")
	require.NoError(t, tx.Rollback(ctx))
}

// Readiness names the exact current analysis at the builder version.
func TestBrowseCountsAreReadyFollowsStoredReadiness(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBrowseCountFixture(t, ctx)
	tx, err := f.store.Pool().Begin(ctx)
	require.NoError(t, err)
	ready, err := f.store.BrowseCountsAreReadyTx(ctx, tx, f.owner, f.book.ID)
	require.NoError(t, err)
	require.False(t, ready, "a Book with no stored readiness is not ready")

	_, err = tx.Exec(ctx, `INSERT INTO vocabulary_browse_count_readiness
		(owner_id, book_id, language, analysis_run_id, corpus_id, builder_version)
		VALUES ($1, $2, 'de', $3, $4, $5)`,
		f.owner, f.book.ID, f.run, f.corpus, vocabularyBrowseCountBuilderVersion)
	require.NoError(t, err)
	ready, err = f.store.BrowseCountsAreReadyTx(ctx, tx, f.owner, f.book.ID)
	require.NoError(t, err)
	require.True(t, ready, "readiness that names the current analysis is ready")

	_, err = tx.Exec(ctx, `UPDATE vocabulary_browse_count_readiness SET builder_version=$3 WHERE owner_id=$1 AND book_id=$2`,
		f.owner, f.book.ID, vocabularyBrowseCountBuilderVersion-1)
	require.NoError(t, err)
	ready, err = f.store.BrowseCountsAreReadyTx(ctx, tx, f.owner, f.book.ID)
	require.NoError(t, err)
	require.False(t, ready, "readiness at another builder version is stale")
	require.NoError(t, tx.Rollback(ctx))
}

// The Idiom rebuild is queued whenever its counts do not name the current
// analysis at the Idiom builder version.
func TestBrowseCountIdiomCountsAreReadyFollowsStoredReadiness(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBrowseCountFixture(t, ctx)
	tx, err := f.store.Pool().Begin(ctx)
	require.NoError(t, err)
	ready, err := f.store.BrowseCountIdiomCountsAreReadyTx(ctx, tx, f.owner, f.book.ID)
	require.NoError(t, err)
	require.False(t, ready, "a Book with no stored Idiom readiness is not ready")

	_, err = tx.Exec(ctx, `INSERT INTO idiom_candidate_count_readiness
		(owner_id, book_id, language, analysis_run_id, corpus_id, builder_version, index_version)
		VALUES ($1, $2, 'de', $3, $4, $5, 'v1')`,
		f.owner, f.book.ID, f.run, f.corpus, IdiomCountBuilderVersion)
	require.NoError(t, err)
	ready, err = f.store.BrowseCountIdiomCountsAreReadyTx(ctx, tx, f.owner, f.book.ID)
	require.NoError(t, err)
	require.True(t, ready, "Idiom readiness that names the current analysis is ready")

	_, err = tx.Exec(ctx, `UPDATE idiom_candidate_count_readiness SET builder_version=$3 WHERE owner_id=$1 AND book_id=$2`,
		f.owner, f.book.ID, IdiomCountBuilderVersion+1)
	require.NoError(t, err)
	ready, err = f.store.BrowseCountIdiomCountsAreReadyTx(ctx, tx, f.owner, f.book.ID)
	require.NoError(t, err)
	require.False(t, ready, "Idiom readiness at another builder version is stale")
	require.NoError(t, tx.Rollback(ctx))
}

// Every statement reports a database failure instead of returning a zero value.
func TestAnalysisBrowseCountStoreReportsADatabaseError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBrowseCountFixture(t, ctx)
	tx, err := f.store.Pool().Begin(ctx)
	require.NoError(t, err)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = f.store.LoadBrowseCountAnalysisTx(cancelled, tx, f.owner, f.book.ID, f.run)
	require.Error(t, err)
	_, err = f.store.BrowseCountIdentityIsCurrentTx(cancelled, tx, f.owner, f.book.ID, f.run, f.corpus)
	require.Error(t, err)
	_, err = f.store.ListBrowseCountRebuildTargetsTx(cancelled, tx)
	require.Error(t, err)
	_, err = f.store.BrowseCountCurrentRunTx(cancelled, tx, f.owner, f.book.ID)
	require.Error(t, err)
	_, err = f.store.BrowseCountsAreReadyTx(cancelled, tx, f.owner, f.book.ID)
	require.Error(t, err)
	_, err = f.store.BrowseCountIdiomCountsAreReadyTx(cancelled, tx, f.owner, f.book.ID)
	require.Error(t, err)
	require.NoError(t, tx.Rollback(ctx))
}

//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// currentSourceEvidence reads a source's current revision and snapshot
// identity, which a structure check is recorded against.
func currentSourceEvidence(t *testing.T, ctx context.Context, store *PostgresStore, owner, sourceID string) (string, string) {
	t.Helper()
	var revision, snapshot string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT current_content_revision_id::text, current_snapshot_id::text FROM source_materials WHERE owner_id=$1 AND id=$2`,
		owner, sourceID).Scan(&revision, &snapshot))
	return revision, snapshot
}

// Only an update-available check for the requested target, still naming the
// source's current revision and snapshot, is offered (ADR 0103).
func TestSourceStructureUpdateOffersListsOnlyCurrentUpdateAvailableChecks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "structure-offers")
	require.NoError(t, err)
	_, source := createConcordanceBook(t, ctx, store, owner.ID, "Offered", "structure-offers", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	_, unchanged := createConcordanceBook(t, ctx, store, owner.ID, "Unchanged", "structure-unchanged", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Der Hund läuft.", 0, 15),
	})
	revision, snapshot := currentSourceEvidence(t, ctx, store, owner.ID, source.ID)
	unchangedRevision, unchangedSnapshot := currentSourceEvidence(t, ctx, store, owner.ID, unchanged.ID)
	require.NoError(t, store.RecordSourceStructureCheck(ctx, domain.SourceStructureCheck{
		OwnerID: owner.ID, SourceMaterialID: source.ID, ContentRevisionID: revision, SnapshotID: snapshot,
		TargetContractVersion: domain.ExtractedUnitsSchemaVersionV2, ConventionSet: domain.StructureConventionSet,
		Outcome: domain.SourceStructureUpdateAvailable, ResultIdentity: "sha256:offered",
	}))
	require.NoError(t, store.RecordSourceStructureCheck(ctx, domain.SourceStructureCheck{
		OwnerID: owner.ID, SourceMaterialID: unchanged.ID, ContentRevisionID: unchangedRevision, SnapshotID: unchangedSnapshot,
		TargetContractVersion: domain.ExtractedUnitsSchemaVersionV2, ConventionSet: domain.StructureConventionSet,
		Outcome: domain.SourceStructureUnchanged, ResultIdentity: "sha256:unchanged",
	}))

	offers, err := store.SourceStructureUpdateOffers(ctx, owner.ID, []string{source.ID, unchanged.ID}, domain.ExtractedUnitsSchemaVersionV2, domain.StructureConventionSet)
	require.NoError(t, err)
	require.Equal(t, []SourceStructureUpdateOffer{{
		SourceMaterialID: source.ID, ContentRevisionID: revision, SnapshotID: snapshot,
		TargetContractVersion: domain.ExtractedUnitsSchemaVersionV2,
		ConventionSet:         domain.StructureConventionSet, ResultIdentity: "sha256:offered",
	}}, offers)

	offers, err = store.SourceStructureUpdateOffers(ctx, owner.ID, []string{source.ID}, domain.ExtractedUnitsSchemaVersionV2, "other-conventions")
	require.NoError(t, err)
	assert.Empty(t, offers, "a check for another convention set is not an offer")

	offers, err = store.SourceStructureUpdateOffers(ctx, owner.ID, []string{source.ID}, domain.ExtractedUnitsSchemaVersionV2+1, domain.StructureConventionSet)
	require.NoError(t, err)
	assert.Empty(t, offers, "a check for another target contract is not an offer")

	offers, err = store.SourceStructureUpdateOffers(ctx, uuid.NewString(), []string{source.ID}, domain.ExtractedUnitsSchemaVersionV2, domain.StructureConventionSet)
	require.NoError(t, err)
	assert.Empty(t, offers, "another learner's check is not this learner's offer")
}

// The counts disclose only the confirmed decisions on the Book's published
// analysis, split into corrections and exclusions (ADR 0103).
func TestSourceStructureDecisionCountsReportsCorrectionsAndExclusions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "structure-decision-counts")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Counts", "structure-counts", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	_, other := createConcordanceBook(t, ctx, store, owner.ID, "Other", "structure-counts-other", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Der Hund läuft.", 0, 15),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, nil)
	insertConcordanceAnalysis(t, ctx, store, other, true, nil)
	run, corpus := currentAnalysisOf(t, ctx, store, owner.ID, book.ID)
	for offset, excluded := range []bool{false, false, true} {
		var lemma, profile, version any = "Haus", "casefold", "1"
		if excluded {
			lemma, profile, version = nil, nil, nil
		}
		_, err := store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections
			(owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset,
			 canonical_lemma, normalization_profile, normalization_version, excluded)
			VALUES ($1, $2, $3, $4, 'chapter', $5, $6, $7, $8, $9, $10)`,
			owner.ID, book.ID, corpus, run, offset, offset+1, lemma, profile, version, excluded)
		require.NoError(t, err)
	}

	counts, err := store.SourceStructureDecisionCounts(ctx, owner.ID, []string{source.ID, other.ID})
	require.NoError(t, err)
	require.ElementsMatch(t, []SourceStructureDecisionCount{
		{SourceMaterialID: source.ID, LemmaCorrections: 2, OccurrenceExclusions: 1},
		{SourceMaterialID: other.ID, LemmaCorrections: 0, OccurrenceExclusions: 0},
	}, counts)
}

// The confirmation reads the current revision's retained bytes, falls back to
// the source's own bytes, and reports a missing source as ErrNotFound (ADR
// 0103).
func TestSourceStructureAdoptionSourceLoadsTheCurrentRevision(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "structure-adoption-source")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Adopted", "structure-adoption-source", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
	revision, snapshot := currentSourceEvidence(t, ctx, store, owner.ID, source.ID)

	loaded, err := store.SourceStructureAdoptionSource(ctx, owner.ID, source.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.SourceMaterial{
		ID: source.ID, OwnerID: owner.ID, Language: "de", SourceIdentifier: source.SourceIdentifier,
		Title: "Adopted", MediaType: "application/epub+zip",
	}, loaded.Source)
	assert.Equal(t, book.ID, loaded.BookID)
	assert.Equal(t, revision, loaded.ContentRevisionID)
	assert.Equal(t, snapshot, loaded.SnapshotID)
	assert.Equal(t, source.Content, loaded.RetainedData)

	unlinked, err := store.PutSourceMaterial(ctx, domain.SourceMaterial{
		OwnerID: owner.ID, Language: "de", SourceIdentifier: "structure-adoption-unlinked",
		Title: "Unlinked", MediaType: "application/epub+zip", ContentHash: "hash-unlinked",
		Content: []byte("raw-bytes"), FullText: "raw-bytes",
	})
	require.NoError(t, err)
	loaded, err = store.SourceStructureAdoptionSource(ctx, owner.ID, unlinked.ID)
	require.NoError(t, err)
	assert.Empty(t, loaded.BookID)
	assert.Empty(t, loaded.ContentRevisionID)
	assert.Empty(t, loaded.SnapshotID)
	assert.Equal(t, []byte("raw-bytes"), loaded.RetainedData, "a source without a revision keeps its own bytes")

	_, err = store.SourceStructureAdoptionSource(ctx, owner.ID, uuid.NewString())
	require.ErrorIs(t, err, ErrNotFound)
}

// The owner analysis lock serializes every analysis workflow of one learner on
// the caller's transaction and releases with it (ADR 0010, ADR 0103).
func TestLockOwnerAnalysisTxHoldsTheOwnerUntilTheTransactionEnds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "owner-analysis-lock")
	require.NoError(t, err)

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	require.NoError(t, store.LockOwnerAnalysisTx(ctx, tx, owner.ID))

	contender, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, contender)
	var locked bool
	require.NoError(t, contender.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1, 191))`, owner.ID).Scan(&locked))
	assert.False(t, locked, "the adopting transaction holds the owner's key until it ends")
	require.NoError(t, contender.Rollback(ctx))

	require.NoError(t, tx.Rollback(ctx))

	after, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, after)
	require.NoError(t, after.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1, 191))`, owner.ID).Scan(&locked))
	assert.True(t, locked, "the lock releases with the transaction that took it")
	require.NoError(t, after.Rollback(ctx))
}

// Every source structure read and the owner lock report a database failure
// instead of returning a zero value.
func TestAnalysisSourceStructureStoreReportsADatabaseError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "structure-store-errors")
	require.NoError(t, err)
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = store.SourceStructureUpdateOffers(cancelled, owner.ID, []string{uuid.NewString()}, domain.ExtractedUnitsSchemaVersionV2, domain.StructureConventionSet)
	require.Error(t, err)
	_, err = store.SourceStructureDecisionCounts(cancelled, owner.ID, []string{uuid.NewString()})
	require.Error(t, err)
	_, err = store.SourceStructureAdoptionSource(cancelled, owner.ID, uuid.NewString())
	require.Error(t, err)
	require.Error(t, store.LockOwnerAnalysisTx(cancelled, tx, owner.ID))
	require.NoError(t, tx.Rollback(ctx))
}

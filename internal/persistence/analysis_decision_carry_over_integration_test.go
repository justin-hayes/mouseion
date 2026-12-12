//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

type decisionCarryOverRun struct {
	RunID, CorpusID string
}

// decisionCarryOverSentences is one sentence whose tokens can be matched
// identically across two runs.
func decisionCarryOverSentences() []concordanceSentence {
	return []concordanceSentence{
		{UnitID: "epub-unit-v1:0:chapter", Ordinal: 0, Text: "Das Haus steht.", Start: 0, End: 15, Tokens: []concordanceToken{
			{Surface: "Das", Lemma: "das", Upos: "DET", Dependency: "ATR", Head: 1, Start: 0, End: 3},
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "SBJ", Head: 1, Start: 4, End: 8},
			{Surface: "steht", Lemma: "stehen", Upos: "VERB", Dependency: "PRED", Head: 2, Start: 9, End: 14},
		}},
	}
}

// insertDecisionCarryOverRun writes one completed analysis run with its own
// corpus and sentences, so the previous run's decisions stay attached to it.
func insertDecisionCarryOverRun(t *testing.T, ctx context.Context, store *PostgresStore, source domain.SourceMaterial, current bool, sentences []concordanceSentence) decisionCarryOverRun {
	t.Helper()
	var revisionID, snapshotID string
	err := store.Pool().QueryRow(ctx,
		`SELECT current_content_revision_id::text,current_snapshot_id::text FROM source_materials WHERE owner_id=$1 AND id=$2`,
		source.OwnerID, source.ID).Scan(&revisionID, &snapshotID)
	require.NoError(t, err)
	require.NoError(t, store.PutArtifact(ctx, domain.NormalizedArtifact{
		ContentHash: source.ContentHash, Language: "de", SchemaVersion: "1", NormalizationProfile: "de",
		NormalizationVersion: "1", AnalyzerName: "test", AnalyzerVersion: "1",
	}, nil))
	var runID string
	err = store.Pool().QueryRow(ctx, `
		INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,
			analyzer_name,analyzer_version,config_identity,state,completed_at)
		VALUES($1,$2,$3,$4,'test','1',$5,'completed',now()) RETURNING id::text`,
		source.OwnerID, source.ID, revisionID, snapshotID, source.ID).Scan(&runID)
	require.NoError(t, err)
	var corpusID string
	err = store.Pool().QueryRow(ctx, `
		INSERT INTO corpora(owner_id,source_material_id,artifact_hash,status,analysis_run_id)
		VALUES($1,$2,$3,'complete',$4) RETURNING id::text`,
		source.OwnerID, source.ID, source.ContentHash, runID).Scan(&corpusID)
	require.NoError(t, err)
	if current {
		_, err = store.Pool().Exec(ctx, `
			INSERT INTO book_current_analyses(owner_id,book_id,source_material_id,analysis_run_id)
			VALUES($1,(SELECT book_id FROM source_materials WHERE owner_id=$1 AND id=$2),$2,$3)`,
			source.OwnerID, source.ID, runID)
		require.NoError(t, err)
	}
	insertConcordanceSentences(t, ctx, store, source.OwnerID, runID, corpusID, sentences)
	return decisionCarryOverRun{RunID: runID, CorpusID: corpusID}
}

func decisionCarryOverCorrection(t *testing.T, ctx context.Context, store *PostgresStore, source domain.SourceMaterial, run decisionCarryOverRun, lemma string) {
	t.Helper()
	_, err := store.Pool().Exec(ctx, `
		INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version)
		VALUES($1,(SELECT book_id FROM source_materials WHERE owner_id=$1 AND id=$2),$3,$4,'epub-unit-v1:0:chapter',4,8,$5,'de','1')`,
		source.OwnerID, source.ID, run.CorpusID, run.RunID, lemma)
	require.NoError(t, err)
}

func decisionCarryOverFixture(t *testing.T, ctx context.Context, store *PostgresStore, suffix string) (domain.Book, domain.SourceMaterial) {
	t.Helper()
	owner, err := store.CreateUser(ctx, "decision-carry-"+suffix)
	require.NoError(t, err)
	return createConcordanceBook(t, ctx, store, owner.ID, "Carry Over", "decision-carry-"+suffix, []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15),
	})
}

func TestCarryDecisionsOntoIdenticalTokensCopiesTheCorrection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	book, source := decisionCarryOverFixture(t, ctx, store, "copy")
	previous := insertDecisionCarryOverRun(t, ctx, store, source, true, decisionCarryOverSentences())
	decisionCarryOverCorrection(t, ctx, store, source, previous, "Haus")
	next := insertDecisionCarryOverRun(t, ctx, store, source, false, decisionCarryOverSentences())

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	require.NoError(t, store.CarryDecisionsOntoIdenticalTokensTx(ctx, tx, source.OwnerID, book.ID, next.RunID, next.CorpusID, 0))
	require.NoError(t, tx.Commit(ctx))

	var previousRun string
	var riverJobID *int64
	var carried, total int
	require.NoError(t, store.Pool().QueryRow(ctx, `
		SELECT previous_analysis_run_id::text,river_job_id,carried,total
		FROM analysis_decision_carry_overs WHERE owner_id=$1 AND analysis_run_id=$2`,
		source.OwnerID, next.RunID).Scan(&previousRun, &riverJobID, &carried, &total))
	require.Equal(t, previous.RunID, previousRun)
	require.Nil(t, riverJobID, "zero means the run was published without a River job")
	require.Equal(t, 1, carried)
	require.Equal(t, 1, total)

	var copiedLemma string
	require.NoError(t, store.Pool().QueryRow(ctx, `
		SELECT canonical_lemma FROM occurrence_lemma_corrections
		WHERE owner_id=$1 AND analysis_run_id=$2 AND source_document_id='epub-unit-v1:0:chapter' AND start_offset=4 AND end_offset=8`,
		source.OwnerID, next.RunID).Scan(&copiedLemma))
	require.Equal(t, "Haus", copiedLemma, "the decision moves onto the identical token of the new run")
}

func TestCarryDecisionsOntoIdenticalTokensCountsAnAbsorbedCorrection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	book, source := decisionCarryOverFixture(t, ctx, store, "absorbed")
	previous := insertDecisionCarryOverRun(t, ctx, store, source, true, decisionCarryOverSentences())
	decisionCarryOverCorrection(t, ctx, store, source, previous, "haus")
	next := insertDecisionCarryOverRun(t, ctx, store, source, false, decisionCarryOverSentences())

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	require.NoError(t, store.CarryDecisionsOntoIdenticalTokensTx(ctx, tx, source.OwnerID, book.ID, next.RunID, next.CorpusID, 0))
	require.NoError(t, tx.Commit(ctx))

	var carried, total int
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT carried,total FROM analysis_decision_carry_overs WHERE owner_id=$1 AND analysis_run_id=$2`,
		source.OwnerID, next.RunID).Scan(&carried, &total))
	require.Equal(t, 1, carried, "a correction the new token already has is counted as carried over")
	require.Equal(t, 1, total)
	var count int
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT count(*) FROM occurrence_lemma_corrections WHERE owner_id=$1 AND analysis_run_id=$2`,
		source.OwnerID, next.RunID).Scan(&count))
	require.Zero(t, count, "an absorbed correction is not inserted again")
}

func TestCarryDecisionsOntoIdenticalTokensRecordsZeroOfZero(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	book, source := decisionCarryOverFixture(t, ctx, store, "zero")
	insertDecisionCarryOverRun(t, ctx, store, source, true, decisionCarryOverSentences())
	next := insertDecisionCarryOverRun(t, ctx, store, source, false, decisionCarryOverSentences())

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	require.NoError(t, store.CarryDecisionsOntoIdenticalTokensTx(ctx, tx, source.OwnerID, book.ID, next.RunID, next.CorpusID, 0))
	require.NoError(t, tx.Commit(ctx))

	var carried, total int
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT carried,total FROM analysis_decision_carry_overs WHERE owner_id=$1 AND analysis_run_id=$2`,
		source.OwnerID, next.RunID).Scan(&carried, &total))
	require.Zero(t, carried)
	require.Zero(t, total, "a previous run with no decisions still records 0 of 0")
}

func TestCarryDecisionsOntoIdenticalTokensDoesNothingWithoutAPreviousRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	book, source := decisionCarryOverFixture(t, ctx, store, "no-previous")
	next := insertDecisionCarryOverRun(t, ctx, store, source, false, decisionCarryOverSentences())

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	require.NoError(t, store.CarryDecisionsOntoIdenticalTokensTx(ctx, tx, source.OwnerID, book.ID, next.RunID, next.CorpusID, 7))
	require.NoError(t, tx.Commit(ctx))

	var count int
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT count(*) FROM analysis_decision_carry_overs WHERE owner_id=$1 AND analysis_run_id=$2`,
		source.OwnerID, next.RunID).Scan(&count))
	require.Zero(t, count, "a Book with no previous current run carries nothing")
}

func TestCarryDecisionsOntoIdenticalTokensRecordsThePublishingJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	book, source := decisionCarryOverFixture(t, ctx, store, "river")
	previous := insertDecisionCarryOverRun(t, ctx, store, source, true, decisionCarryOverSentences())
	decisionCarryOverCorrection(t, ctx, store, source, previous, "Haus")
	next := insertDecisionCarryOverRun(t, ctx, store, source, false, decisionCarryOverSentences())

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	require.NoError(t, store.CarryDecisionsOntoIdenticalTokensTx(ctx, tx, source.OwnerID, book.ID, next.RunID, next.CorpusID, 42))
	require.NoError(t, tx.Commit(ctx))

	var riverJobID int64
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT river_job_id FROM analysis_decision_carry_overs WHERE owner_id=$1 AND analysis_run_id=$2`,
		source.OwnerID, next.RunID).Scan(&riverJobID))
	require.EqualValues(t, 42, riverJobID)
}

// A cancelled context makes the first statement fail instead of recording
// nothing.
func TestCarryDecisionsOntoIdenticalTokensReportsADatabaseError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	err = store.CarryDecisionsOntoIdenticalTokensTx(cancelled, tx, uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), 0)
	require.Error(t, err)
	require.NoError(t, tx.Rollback(ctx))
}

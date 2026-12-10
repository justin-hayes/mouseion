//go:build integration

package persistence

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// importedAnalysisFixture is an owner's registered Reading-unit Book with its
// imported source material stored.
type importedAnalysisFixture struct {
	store   *PostgresStore
	pool    *pgxpool.Pool
	ownerID string
	bookID  string
	write   ImportedAnalysisWrite
}

func newImportedAnalysisFixture(t *testing.T, ctx context.Context) (fx importedAnalysisFixture, count func(string) int) {
	t.Helper()
	databaseURL, pool := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "imported-analysis-owner")
	require.NoError(t, err)
	definition := classicalDefinition()
	registration, err := store.RegisterReadingUnitBook(ctx, owner.ID, definition)
	require.NoError(t, err)

	const text = "ἄρχεται ὁ λόγος."
	stored, err := store.PutImportedSourceMaterial(ctx, domain.SourceMaterial{
		OwnerID: owner.ID, Language: definition.Language, SourceIdentifier: definition.Key,
		Title: definition.WorkTitle, MediaType: "text/plain", Content: []byte(text), FullText: text,
	}, domain.ExtractedUnits{
		SchemaVersion: domain.ExtractedUnitsSchemaVersionV1,
		Units: []domain.ExtractedUnit{{
			ID: domain.ClassicalUnitID(definition.Key), Title: "Anabasis", TitleSource: domain.UnitTitleManifestID, Text: text,
			EndOffset: uint64(len([]rune(text))), PackagePath: "example.conllu", ManifestID: definition.Key,
			SourceHref: "example.conllu", ResolvedHref: "example.conllu", MediaType: "text/plain", Linear: true,
			Properties: []string{}, NavigationLabels: []string{}, LandmarkTypes: []string{},
		}},
	}, registration.BookID)
	require.NoError(t, err)

	count = func(query string) int {
		var n int
		require.NoError(t, pool.QueryRow(ctx, query).Scan(&n))
		return n
	}
	return importedAnalysisFixture{
		pool: pool, store: store, ownerID: owner.ID, bookID: registration.BookID,
		write: ImportedAnalysisWrite{
			OwnerID: owner.ID, BookID: registration.BookID, SourceMaterialID: stored.ID, ContentRevisionID: stored.ContentRevisionID,
			ReadingUnitKey: definition.Key, AnalyzerName: "oga", AnalyzerVersion: "1",
			ConfigIdentity: "cfg", SyntaxState: "ud",
		},
	}, count
}

// minimalSteps writes the smallest corpus the run can attach and records the
// calls it saw.
func minimalSteps(published *int) ImportedAnalysisSteps {
	return ImportedAnalysisSteps{
		WriteCorpus: func(ctx context.Context, tx pgx.Tx, run ImportedRun) (string, error) {
			if _, err := tx.Exec(ctx, `INSERT INTO normalized_corpus_artifacts(content_hash,language,schema_version,normalization_profile,normalization_version,analyzer_name,analyzer_version) VALUES('sha256:test','grc',1,'p','1','oga','1') ON CONFLICT DO NOTHING`); err != nil {
				return "", err
			}
			var corpusID string
			err := tx.QueryRow(ctx, `INSERT INTO corpora(owner_id,source_material_id,artifact_hash,analysis_run_id,status,analyzable_token_count,distinct_lemma_count,sentence_count,normalized_token_count,empty_sentence_count,median_sentence_token_count,p90_sentence_token_count,long_sentence_count)
				SELECT owner_id,$2,'sha256:test',$3::uuid,'complete',0,0,0,0,0,0,0,0 FROM books WHERE id=$1 RETURNING id::text`,
				run.BookID, run.SourceMaterialID, run.RunID).Scan(&corpusID)
			return corpusID, err
		},
		Publish: func(context.Context, pgx.Tx, ImportedRun) error {
			*published++
			return nil
		},
	}
}

func TestWriteImportedAnalysisFirstImportCreatesCompletedRun(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	fx, count := newImportedAnalysisFixture(t, ctx)
	var published int

	result, err := fx.store.WriteImportedAnalysis(ctx, fx.write, minimalSteps(&published))
	require.NoError(t, err)
	require.NotEmpty(t, result.RunID)
	require.False(t, result.Reimported)
	require.Equal(t, 1, published)
	require.Equal(t, 1, count(`SELECT count(*) FROM analysis_runs WHERE state='completed' AND corpus_id IS NOT NULL AND completed_at IS NOT NULL`))
	require.Equal(t, 1, count(`SELECT count(*) FROM processing_history WHERE operation='analysis' AND status='complete'`))
}

func TestWriteImportedAnalysisRepeatReusesTheRun(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	fx, count := newImportedAnalysisFixture(t, ctx)
	var published int
	first, err := fx.store.WriteImportedAnalysis(ctx, fx.write, minimalSteps(&published))
	require.NoError(t, err)

	repeat, err := fx.store.WriteImportedAnalysis(ctx, fx.write, minimalSteps(&published))
	require.NoError(t, err)
	require.True(t, repeat.Reimported)
	require.Equal(t, first.RunID, repeat.RunID)
	require.Equal(t, 1, published, "a repeat publishes nothing")
	require.Equal(t, 1, count(`SELECT count(*) FROM analysis_runs`))
	require.Equal(t, 1, count(`SELECT count(*) FROM processing_history`))
}

func TestWriteImportedAnalysisRefusesAMissingOrForeignBook(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	fx, count := newImportedAnalysisFixture(t, ctx)
	var published int

	missing := fx.write
	missing.BookID = "00000000-0000-0000-0000-000000000001"
	_, err := fx.store.WriteImportedAnalysis(ctx, missing, minimalSteps(&published))
	require.ErrorIs(t, err, ErrImportedBookNotFound)

	other, err := fx.store.CreateUser(ctx, "other-owner")
	require.NoError(t, err)
	foreign := fx.write
	foreign.OwnerID = other.ID
	_, err = fx.store.WriteImportedAnalysis(ctx, foreign, minimalSteps(&published))
	require.ErrorIs(t, err, ErrImportedBookNotFound)

	wrongUnit := fx.write
	wrongUnit.ReadingUnitKey = "another-unit"
	_, err = fx.store.WriteImportedAnalysis(ctx, wrongUnit, minimalSteps(&published))
	require.ErrorIs(t, err, ErrImportedBookMismatch)

	require.Zero(t, published)
	require.Zero(t, count(`SELECT count(*) FROM analysis_runs`))
}

func TestWriteImportedAnalysisRollsBackWhenAStepFails(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	fx, count := newImportedAnalysisFixture(t, ctx)
	boom := errors.New("publish failed")
	steps := minimalSteps(new(int))
	steps.Publish = func(context.Context, pgx.Tx, ImportedRun) error { return boom }

	_, err := fx.store.WriteImportedAnalysis(ctx, fx.write, steps)
	require.ErrorIs(t, err, boom)
	require.Zero(t, count(`SELECT count(*) FROM analysis_runs`))
	require.Zero(t, count(`SELECT count(*) FROM processing_history`))

	failCorpus := minimalSteps(new(int))
	failCorpus.WriteCorpus = func(context.Context, pgx.Tx, ImportedRun) (string, error) { return "", boom }
	_, err = fx.store.WriteImportedAnalysis(ctx, fx.write, failCorpus)
	require.ErrorIs(t, err, boom)
	require.Zero(t, count(`SELECT count(*) FROM analysis_runs`))
}

// TestWriteImportedAnalysisReportsEachFailingStatement breaks one table or
// statement at a time and expects the import to fail and leave no run behind.
func TestWriteImportedAnalysisReportsEachFailingStatement(t *testing.T) {
	t.Parallel()
	for name, breakSQL := range map[string]string{
		"the Book lock":          `ALTER TABLE books RENAME TO books_gone`,
		"the Reading unit check": `ALTER TABLE book_reading_units RENAME TO book_reading_units_gone`,
		"the source snapshot":    `ALTER TABLE source_materials RENAME TO source_materials_gone`,
		"the existing run check": `ALTER TABLE analysis_runs RENAME COLUMN config_identity TO config_identity_gone`,
		"the run insert":         `ALTER TABLE analysis_runs ADD CONSTRAINT never_insert CHECK (false) NOT VALID`,
		"the processing history": `ALTER TABLE processing_history RENAME TO processing_history_gone`,
		"the run completion": `CREATE FUNCTION refuse_update() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no update'; END $$;
			CREATE TRIGGER refuse_update BEFORE UPDATE ON analysis_runs FOR EACH ROW EXECUTE FUNCTION refuse_update()`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			fx, _ := newImportedAnalysisFixture(t, ctx)
			_, err := fx.pool.Exec(ctx, breakSQL)
			require.NoError(t, err)

			_, err = fx.store.WriteImportedAnalysis(ctx, fx.write, minimalSteps(new(int)))
			require.Error(t, err)
		})
	}
}

func TestWriteImportedAnalysisRefusesAnUnfinishedRun(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	fx, _ := newImportedAnalysisFixture(t, ctx)
	var published int
	first, err := fx.store.WriteImportedAnalysis(ctx, fx.write, minimalSteps(&published))
	require.NoError(t, err)
	_, err = fx.pool.Exec(ctx, `UPDATE analysis_runs SET state='running' WHERE id=$1`, first.RunID)
	require.NoError(t, err)

	_, err = fx.store.WriteImportedAnalysis(ctx, fx.write, minimalSteps(&published))
	require.ErrorContains(t, err, "existing imported run is running")
}

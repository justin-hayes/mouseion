//go:build integration

package analysis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/jobqueue"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// preUpgradeAnabasis is the seeded state conversion must preserve.
type preUpgradeAnabasis struct {
	ownerID, bookID, sourceID, runID, corpusID string
	oldRevisionID, oldSnapshotID               string
	definition                                 classical.Definition
	brownsonPin                                string
}

// preUpgradeDefinition builds the pre-manifest definition with the
// interpretation version the old operator registration recorded.
func preUpgradeDefinition(t *testing.T, data []byte, interpretationVersion string) classical.Definition {
	t.Helper()
	sum := sha256.Sum256(data)
	return classical.Definition{
		Key: "xenophon-anabasis-1", WorkKey: "xenophon-anabasis",
		WorkTitle: "Anabasis", WorkAuthor: "Xenophon", OriginalTitle: "Ἀνάβασις",
		EditionKey: "xenophon-anabasis-marchant-1904", EditionLabel: "Marchant 1904",
		Language: classical.Language, ConstituentBooks: 1,
		CitationStart: "1.1.1", CitationEnd: "1.10.19", WordCount: 7, Opening: "ἄρχεται ὁ λόγος.",
		Source: classical.SourcePin{
			Layer: "oga-src-v0.2.0-text", FileName: "tlg0032.tlg006.perseus-grc2_oga020_src.conllu",
			Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), Format: classical.SourceFormatOGACoNLLU,
		},
		InterpretationVersion: interpretationVersion, Revision: 1,
	}
}

// seedPreUpgradeAnabasis writes the old operator registration shape: a Book
// linked to the Reading unit, a whole-file source, a published unit analysis,
// and the learner state that must survive conversion.
func seedPreUpgradeAnabasis(t *testing.T, ctx context.Context, store *persistence.PostgresStore, pool *pgxpool.Pool, interpretationVersion string) preUpgradeAnabasis {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	definition := preUpgradeDefinition(t, data, interpretationVersion)
	owner, err := store.CreateUser(ctx, "conversion-owner")
	require.NoError(t, err)
	registration, err := store.RegisterReadingUnitBook(ctx, owner.ID, domain.ReadingUnitDefinition{
		Key:                   definition.Key,
		Language:              definition.Language,
		WorkTitle:             definition.WorkTitle,
		WorkAuthor:            definition.WorkAuthor,
		EditionLabel:          definition.EditionLabel,
		CitationStart:         definition.CitationStart,
		CitationEnd:           definition.CitationEnd,
		SourceFileName:        definition.Source.FileName,
		SourceFileSize:        definition.Source.Size,
		SourceFileSHA256:      definition.Source.SHA256,
		InterpretationVersion: definition.InterpretationVersion,
	})
	require.NoError(t, err)

	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(domain.ReadingUnitDefinition{
		Key: definition.Key, Language: definition.Language, WorkTitle: definition.WorkTitle,
		WorkAuthor: definition.WorkAuthor, EditionLabel: definition.EditionLabel,
		CitationStart: definition.CitationStart, CitationEnd: definition.CitationEnd,
		SourceFileName: definition.Source.FileName, SourceFileSize: definition.Source.Size,
		SourceFileSHA256: definition.Source.SHA256, InterpretationVersion: definition.InterpretationVersion,
	})
	require.NoError(t, err)
	written, err := NewGreekImportWriter(store, fixedTriggerClock).WriteImportedAnalysis(ctx, ancientgreek.ImportWriteRequest{
		OwnerID: owner.ID, BookID: registration.BookID, Definition: domain.ReadingUnitDefinition{
			Key: definition.Key, Language: definition.Language, WorkTitle: definition.WorkTitle,
			WorkAuthor: definition.WorkAuthor, EditionLabel: definition.EditionLabel,
			CitationStart: definition.CitationStart, CitationEnd: definition.CitationEnd,
			SourceFileName: definition.Source.FileName, SourceFileSize: definition.Source.Size,
			SourceFileSHA256: definition.Source.SHA256, InterpretationVersion: definition.InterpretationVersion,
		},
		SourceBytes: data, FullText: unit.FullText, UnitID: unit.UnitID, UnitTitle: definition.WorkTitle,
		Result: unit.Result, SyntaxState: unit.SyntaxState, NativeTagScheme: unit.NativeTagScheme,
		AnalyzerName:    unit.AnalyzerName,
		AnalyzerVersion: unit.AnalyzerVersion, ConfigIdentity: unit.ConfigIdentity,
	})
	require.NoError(t, err)

	seed := preUpgradeAnabasis{
		ownerID: owner.ID, bookID: registration.BookID, runID: written.RunID,
		definition: definition,
	}
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT sm.id::text, c.id::text, sm.current_content_revision_id::text, sm.current_snapshot_id::text
		FROM source_materials sm
		JOIN book_current_analyses p ON p.owner_id=sm.owner_id AND p.source_material_id=sm.id
		JOIN analysis_runs r ON r.owner_id=p.owner_id AND r.id=p.analysis_run_id
		JOIN corpora c ON c.owner_id=r.owner_id AND c.id=r.corpus_id
		WHERE sm.owner_id=$1 AND sm.book_id=$2`, owner.ID, registration.BookID).
		Scan(&seed.sourceID, &seed.corpusID, &seed.oldRevisionID, &seed.oldSnapshotID))
	// Rewrite the source identity to the pre-upgrade whole-file shape.
	_, err = pool.Exec(ctx, `UPDATE source_materials SET source_identifier=$3 WHERE owner_id=$1 AND id=$2`,
		owner.ID, seed.sourceID, definition.Source.FileName)
	require.NoError(t, err)

	// A confirmed Lemma correction and one Occurrence exclusion on the run.
	var firstStart, firstEnd, secondStart, secondEnd int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT start_offset, end_offset FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_ordinal=0 AND token_ordinal=0`,
		owner.ID, written.RunID).Scan(&firstStart, &firstEnd))
	require.NoError(t, pool.QueryRow(ctx, `SELECT start_offset, end_offset FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_ordinal=0 AND token_ordinal=1`,
		owner.ID, written.RunID).Scan(&secondStart, &secondEnd))
	_, err = pool.Exec(ctx, `INSERT INTO occurrence_lemma_corrections(
		owner_id, book_id, corpus_id, analysis_run_id, source_document_id,
		start_offset, end_offset, canonical_lemma, normalization_profile, normalization_version, excluded)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'λέγω','ancient-greek','1',false),
		       ($1,$2,$3,$4,$5,$8,$9,NULL,NULL,NULL,true)`,
		owner.ID, registration.BookID, seed.corpusID, written.RunID, unit.UnitID,
		firstStart, firstEnd, secondStart, secondEnd)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `INSERT INTO reading_history(owner_id, language, book_id, completed_at)
		VALUES($1,$2,$3,now())`, owner.ID, classical.Language, registration.BookID)
	require.NoError(t, err)

	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, classical.Language))

	// One installation-wide translation row the conversion never touches.
	seed.brownsonPin = "f4c88203196a4f2ed315d47642d10f9515c568374139ba1e25e7934312586ea7"
	_, err = pool.Exec(ctx, `INSERT INTO reference_translations(translation_pin_sha256, language, citation, translation)
		VALUES($1,'en','1.1.1','Cyrus speaks.')`, seed.brownsonPin)
	require.NoError(t, err)

	return seed
}

func TestConvertLegacyAnabasisBookPreservesEveryPieceOfState(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	seed := seedPreUpgradeAnabasis(t, ctx, store, pool, "oga-agdt-upos/5")

	// Startup order: reconcile the manifest first, then convert the Book.
	require.NoError(t, store.ReconcileClassicalManifest(ctx, []classical.Definition{seed.definition}))
	report, err := ConvertLegacyClassicalBooks(ctx, store)
	require.NoError(t, err)
	assert.Equal(t, 1, report.Converted)
	assert.Zero(t, report.EvidenceDiffers)

	// The source is now keyed by the Reading unit and its current content is
	// only Book 1.
	source, err := store.GetSourceMaterial(ctx, seed.ownerID, seed.sourceID)
	require.NoError(t, err)
	assert.Equal(t, seed.definition.Key, source.SourceIdentifier, "the source identifier is the Reading-unit key")
	assert.NotEqual(t, seed.oldRevisionID, source.ContentRevisionID)
	assert.Equal(t, source.FullText, string(source.Content))
	assert.Contains(t, source.FullText, "λέγει")
	assert.NotContains(t, source.FullText, "Ἀρταξέρξης")
	convertedAgain, err := store.ConvertLegacyClassicalSource(ctx, domain.ClassicalSourceConversion{
		OwnerID: seed.ownerID, BookID: seed.bookID, SourceMaterialID: seed.sourceID,
		ReadingUnitKey: seed.definition.Key, UnitID: "classical-unit-v1:" + seed.definition.Key,
		UnitText: source.FullText, SourceFileName: seed.definition.Source.FileName,
		DefinitionRevision: seed.definition.Revision, SourceFileSHA256: seed.definition.Source.SHA256,
		InterpretationVersion: seed.definition.InterpretationVersion, AnalysisRunID: seed.runID,
		ExpectedContentRevisionID: seed.oldRevisionID, ExpectedSnapshotID: seed.oldSnapshotID,
	})
	require.NoError(t, err)
	assert.False(t, convertedAgain, "a converted source is a no-op")

	// The completed run is re-pointed at the unit revision and snapshot, and
	// its corpus and evidence are the same rows.
	var runRevision, runSnapshot, corpusID, preparedRun string
	require.NoError(t, pool.QueryRow(ctx, `SELECT content_revision_id::text, snapshot_id::text, corpus_id::text
		FROM analysis_runs WHERE owner_id=$1 AND id=$2`, seed.ownerID, seed.runID).Scan(&runRevision, &runSnapshot, &corpusID))
	assert.Equal(t, source.ContentRevisionID, runRevision)
	assert.NotEqual(t, seed.oldRevisionID, runRevision)
	assert.NotEqual(t, seed.oldSnapshotID, runSnapshot)
	assert.Equal(t, seed.corpusID, corpusID, "the corpus is unchanged")

	// The prepared-definition record is current, and no second run exists.
	var revision, preparedCount int
	require.NoError(t, pool.QueryRow(ctx, `SELECT definition_revision, analysis_run_id::text
		FROM classical_prepared_definitions WHERE owner_id=$1 AND book_id=$2`,
		seed.ownerID, seed.bookID).Scan(&revision, &preparedRun))
	assert.Equal(t, seed.definition.Revision, revision)
	assert.Equal(t, seed.runID, preparedRun)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM analysis_runs WHERE owner_id=$1`, seed.ownerID).Scan(&preparedCount))
	assert.Equal(t, 1, preparedCount, "conversion adds no analysis run")

	// Learner decisions and completion survive.
	var corrections, exclusions, completed int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE NOT excluded), count(*) FILTER (WHERE excluded)
		FROM occurrence_lemma_corrections WHERE owner_id=$1 AND book_id=$2`, seed.ownerID, seed.bookID).Scan(&corrections, &exclusions))
	assert.Equal(t, 1, corrections)
	assert.Equal(t, 1, exclusions)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE owner_id=$1 AND book_id=$2`, seed.ownerID, seed.bookID).Scan(&completed))
	assert.Equal(t, 1, completed)
	// The installation-wide translation row is exactly what it was before conversion.
	var translation string
	require.NoError(t, pool.QueryRow(ctx, `SELECT translation FROM reference_translations WHERE translation_pin_sha256=$1 AND citation='1.1.1'`, seed.brownsonPin).Scan(&translation))
	assert.Equal(t, "Cyrus speaks.", translation)

	// A second startup changes nothing.
	var beforeRevisions, beforeSnapshots, beforeRuns, beforePrepared int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM source_content_revisions WHERE owner_id=$1 AND source_material_id=$2`, seed.ownerID, seed.sourceID).Scan(&beforeRevisions))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM source_material_unit_snapshots WHERE owner_id=$1 AND source_material_id=$2`, seed.ownerID, seed.sourceID).Scan(&beforeSnapshots))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM analysis_runs WHERE owner_id=$1`, seed.ownerID).Scan(&beforeRuns))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM classical_prepared_definitions WHERE owner_id=$1`, seed.ownerID).Scan(&beforePrepared))
	again, err := ConvertLegacyClassicalBooks(ctx, store)
	require.NoError(t, err)
	assert.Zero(t, again.Converted)
	var afterRevisions, afterSnapshots, afterRuns, afterPrepared int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM source_content_revisions WHERE owner_id=$1 AND source_material_id=$2`, seed.ownerID, seed.sourceID).Scan(&afterRevisions))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM source_material_unit_snapshots WHERE owner_id=$1 AND source_material_id=$2`, seed.ownerID, seed.sourceID).Scan(&afterSnapshots))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM analysis_runs WHERE owner_id=$1`, seed.ownerID).Scan(&afterRuns))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM classical_prepared_definitions WHERE owner_id=$1`, seed.ownerID).Scan(&afterPrepared))
	assert.Equal(t, beforeRevisions, afterRevisions)
	assert.Equal(t, beforeSnapshots, afterSnapshots)
	assert.Equal(t, beforeRuns, afterRuns)
	assert.Equal(t, beforePrepared, afterPrepared)
	legacy, err := store.ListLegacyLanguageRows(ctx, classical.Language)
	require.NoError(t, err)
	assert.Empty(t, legacy, "a converted Book no longer blocks the catalog")
}

// TestConvertLegacyV4BookRecordsItsPublishedInterpretationAndOffersAnUpdate
// covers an installation that ran the Anabasis pilot before the manifest
// existed. Its unreconciled Reading unit is v4, the manifest pins v5, and the
// published run recorded v4 on its analyzer version. The first reconciliation
// must adopt v5 instead of refusing startup, while conversion must record the
// v4 the analysis actually ran under so the Book is offered an update.
func TestConvertLegacyV4BookRecordsItsPublishedInterpretationAndOffersAnUpdate(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	// The fixture has none of the tokens v5 changed (no native "x" and no
	// sentence crossing a citation boundary), so its evidence is also what a
	// real v4 run stored; only the recorded analyzer version differs.
	seed := seedPreUpgradeAnabasis(t, ctx, store, pool, "oga-agdt-upos/4")

	var runVersion string
	require.NoError(t, pool.QueryRow(ctx, `SELECT analyzer_version FROM analysis_runs WHERE owner_id=$1 AND id=$2`,
		seed.ownerID, seed.runID).Scan(&runVersion))
	require.True(t, strings.HasPrefix(runVersion, "oga-agdt-upos/4+"), "the published run records its real v4 interpretation")

	// The current manifest pins v5 at revision 1. Only the interpretation
	// version differs from the unreconciled row, so startup adopts it.
	manifest := seed.definition
	manifest.InterpretationVersion = "oga-agdt-upos/5"
	manifestJSONL, err := classical.RenderDefinitions([]classical.Definition{manifest})
	require.NoError(t, err)
	require.NoError(t, classical.Reconcile(ctx, store, manifestJSONL), "startup reconciles a never-reconciled v4 row")

	var readingUnitVersion string
	require.NoError(t, pool.QueryRow(ctx, `SELECT interpretation_version FROM reading_units WHERE definition_key=$1`,
		seed.definition.Key).Scan(&readingUnitVersion))
	assert.Equal(t, "oga-agdt-upos/5", readingUnitVersion, "the first reconciliation adopts the manifest's interpretation version")

	report, err := ConvertLegacyClassicalBooks(ctx, store)
	require.NoError(t, err)
	assert.Equal(t, 1, report.Converted)

	// The prepared-definition record names the version the published analysis
	// actually ran under, not the Reading unit's updated value.
	var preparedVersion, preparedRun string
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT interpretation_version, analysis_run_id::text
		FROM classical_prepared_definitions WHERE owner_id=$1 AND book_id=$2`,
		seed.ownerID, seed.bookID).Scan(&preparedVersion, &preparedRun))
	assert.Equal(t, "oga-agdt-upos/4", preparedVersion)
	assert.Equal(t, seed.runID, preparedRun, "the published analysis stays the prepared evidence")

	// That mismatch is exactly the classical Analysis update offer, and the v4
	// analysis stays published until the learner confirms (ADR 0107, ADR 0116).
	service := NewService(store.Pool(), nil)
	candidates, err := service.AnalysisUpdateCandidates(ctx, seed.ownerID, []string{seed.sourceID})
	require.NoError(t, err)
	candidate, ok := candidates[seed.sourceID]
	require.True(t, ok, "a converted v4 Book is offered an Analysis update")
	assert.Equal(t, seed.runID, candidate.PublishedRunID)
	assert.Equal(t, "oga-agdt-upos/5", candidate.Target.AnalyzerVersion, "the offer targets the current definition")
	var publishedRunID string
	require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, seed.ownerID, seed.bookID).Scan(&publishedRunID))
	assert.Equal(t, seed.runID, publishedRunID, "the v4 analysis stays in effect until confirmation")
}

// survivingDefinition is a valid current manifest entry that keeps the
// withdrawal test's installation open after the legacy unit is tombstoned.
func survivingDefinition(t *testing.T) classical.Definition {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	return classical.Definition{
		Key: "surviving-anabasis-1", WorkKey: "surviving-anabasis",
		WorkTitle: "Surviving Work", WorkAuthor: "Test Author", OriginalTitle: "Σῳζόμενον",
		EditionKey: "surviving-anabasis-edition", EditionLabel: "Test Edition",
		Language: classical.Language, ConstituentBooks: 1,
		CitationStart: "1.1.1", CitationEnd: "1.10.19", WordCount: 7, Opening: "ἄρχεται ὁ λόγος.",
		Source: classical.SourcePin{
			Layer: "test-layer", FileName: "surviving.conllu",
			Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]),
			Format: classical.SourceFormatOGACoNLLU,
		},
		InterpretationVersion: "oga-agdt-upos/5", Revision: 1,
	}
}

// seedUnpublishedPreUpgradeAnabasis writes the interrupted import shape: the
// source row and Book exist, but no analysis transaction committed. It is the
// state the old writer left behind when an operator import failed or stopped.
func seedUnpublishedPreUpgradeAnabasis(t *testing.T, ctx context.Context, store *persistence.PostgresStore, pool *pgxpool.Pool) preUpgradeAnabasis {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	definition := preUpgradeDefinition(t, data, "oga-agdt-upos/5")
	readingUnit := domain.ReadingUnitDefinition{
		Key: definition.Key, Language: definition.Language, WorkTitle: definition.WorkTitle,
		WorkAuthor: definition.WorkAuthor, EditionLabel: definition.EditionLabel,
		CitationStart: definition.CitationStart, CitationEnd: definition.CitationEnd,
		SourceFileName: definition.Source.FileName, SourceFileSize: definition.Source.Size,
		SourceFileSHA256: definition.Source.SHA256, InterpretationVersion: definition.InterpretationVersion,
	}
	owner, err := store.CreateUser(ctx, "unpublished-conversion-owner")
	require.NoError(t, err)
	registration, err := store.RegisterReadingUnitBook(ctx, owner.ID, readingUnit)
	require.NoError(t, err)

	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(readingUnit)
	require.NoError(t, err)
	// The old writer persisted the whole work file before its analysis
	// transaction committed. Store exactly that source row, then leave no run.
	request := ancientgreek.ImportWriteRequest{
		OwnerID: owner.ID, BookID: registration.BookID, Definition: readingUnit,
		SourceBytes: data, FullText: unit.FullText,
		UnitID: unit.UnitID, UnitTitle: definition.WorkTitle,
	}
	stored, err := store.PutImportedSourceMaterial(ctx, importedSourceMaterial(request), importedUnits(request), registration.BookID)
	require.NoError(t, err)

	seed := preUpgradeAnabasis{
		ownerID: owner.ID, bookID: registration.BookID, sourceID: stored.ID,
		definition: definition,
	}
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT current_content_revision_id::text, current_snapshot_id::text
		FROM source_materials WHERE owner_id=$1 AND id=$2`, owner.ID, stored.ID).
		Scan(&seed.oldRevisionID, &seed.oldSnapshotID))
	// Rewrite the source identity to the pre-upgrade whole-file shape.
	_, err = pool.Exec(ctx, `UPDATE source_materials SET source_identifier=$3 WHERE owner_id=$1 AND id=$2`,
		owner.ID, stored.ID, definition.Source.FileName)
	require.NoError(t, err)
	return seed
}

// TestConvertLegacyUnpublishedBookLetsOrdinaryPreparationPublish covers a Book
// whose operator import stopped after the source row was written. The shared
// legacy definition counts it, startup conversion rewrites it to unit-only
// content without re-pointing a run, and ordinary classical preparation then
// publishes its analysis.
func TestConvertLegacyUnpublishedBookLetsOrdinaryPreparationPublish(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	seed := seedUnpublishedPreUpgradeAnabasis(t, ctx, store, pool)

	// The check and conversion see the same row before conversion.
	legacy, err := store.ListLegacyLanguageRows(ctx, classical.Language)
	require.NoError(t, err)
	require.Len(t, legacy, 1)
	require.Equal(t, "source_materials", legacy[0].Surface)
	candidates, err := store.ListLegacyClassicalSourceMaterials(ctx, classical.Language)
	require.NoError(t, err)
	require.Len(t, candidates, 1, "the shared definition exposes every counted legacy Book")
	require.Equal(t, seed.sourceID, candidates[0].SourceMaterialID)

	require.NoError(t, store.ReconcileClassicalManifest(ctx, []classical.Definition{seed.definition}))
	report, err := ConvertLegacyClassicalBooks(ctx, store)
	require.NoError(t, err)
	assert.Equal(t, 1, report.Converted)
	assert.Equal(t, 1, report.Unpublished, "an unpublished legacy row is a source-only conversion")
	assert.Zero(t, report.Withdrawn)
	assert.Zero(t, report.EvidenceDiffers)

	source, err := store.GetSourceMaterial(ctx, seed.ownerID, seed.sourceID)
	require.NoError(t, err)
	assert.Equal(t, seed.definition.Key, source.SourceIdentifier)
	assert.NotEqual(t, seed.oldRevisionID, source.ContentRevisionID)
	assert.Equal(t, source.FullText, string(source.Content))
	assert.Contains(t, source.FullText, "λέγει")
	assert.NotContains(t, source.FullText, "Ἀρταξέρξης")
	var runs, prepared int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM analysis_runs WHERE owner_id=$1`, seed.ownerID).Scan(&runs))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM classical_prepared_definitions WHERE owner_id=$1`, seed.ownerID).Scan(&prepared))
	assert.Zero(t, runs, "no analysis run was published before conversion")
	assert.Zero(t, prepared, "source-only conversion records no prepared definition")

	detail, err := store.GetBookDetail(ctx, seed.ownerID, seed.bookID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketToRead, detail.WorkflowBucket(), "the Book and its disposition survive")
	legacy, err = store.ListLegacyLanguageRows(ctx, classical.Language)
	require.NoError(t, err)
	assert.Empty(t, legacy, "the catalog is no longer blocked")

	// Ordinary preparation publishes the analysis through product code, with
	// no conversion-only SQL.
	sourceData, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	require.NoError(t, store.PutClassicalSource(ctx, domain.ClassicalSource{
		SHA256: seed.definition.Source.SHA256, Layer: seed.definition.Source.Layer,
		FileName: seed.definition.Source.FileName, Size: seed.definition.Source.Size,
		Content: sourceData,
	}))
	target, err := store.LoadClassicalPreparationTarget(ctx, seed.ownerID, seed.bookID)
	require.NoError(t, err)
	require.False(t, target.Withdrawn)
	worker := &ClassicalPreparationWorker{Store: store, Writer: NewGreekImportWriter(store, fixedTriggerClock)}
	require.NoError(t, worker.Work(ctx, preparationJob(target)))
	complete, err := store.ClassicalPreparationComplete(ctx, target)
	require.NoError(t, err)
	assert.True(t, complete)
	legacy, err = store.ListLegacyLanguageRows(ctx, classical.Language)
	require.NoError(t, err)
	assert.Empty(t, legacy)
}

// TestConvertLegacyWithdrawnUnitStopsBlockingTheCatalog covers a Book linked
// before its Reading unit was withdrawn. The check counts it but conversion
// used to skip it; now the source identity converts and the Book behaves like
// any other Book with a withdrawn definition.
func TestConvertLegacyWithdrawnUnitStopsBlockingTheCatalog(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	seed := seedPreUpgradeAnabasis(t, ctx, store, pool, "oga-agdt-upos/5")
	surviving := survivingDefinition(t)

	// The release no longer carries the old Reading unit, so reconciliation
	// tombstones it. The legacy row remains counted until conversion runs.
	require.NoError(t, store.ReconcileClassicalManifest(ctx, []classical.Definition{surviving}))
	legacy, err := store.ListLegacyLanguageRows(ctx, classical.Language)
	require.NoError(t, err)
	require.Len(t, legacy, 1)
	candidates, err := store.ListLegacyClassicalSourceMaterials(ctx, classical.Language)
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	require.True(t, candidates[0].Withdrawn)

	report, err := ConvertLegacyClassicalBooks(ctx, store)
	require.NoError(t, err)
	assert.Equal(t, 1, report.Converted)
	assert.Equal(t, 1, report.Withdrawn, "a legacy row on a withdrawn unit converts as a withdrawn outcome")
	assert.Zero(t, report.Unpublished)
	assert.Zero(t, report.EvidenceDiffers)

	source, err := store.GetSourceMaterial(ctx, seed.ownerID, seed.sourceID)
	require.NoError(t, err)
	assert.Equal(t, seed.definition.Key, source.SourceIdentifier)
	assert.Equal(t, source.FullText, string(source.Content))
	assert.Contains(t, source.FullText, "λέγει")
	assert.NotContains(t, source.FullText, "Ἀρταξέρξης")
	var prepared int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM classical_prepared_definitions WHERE owner_id=$1 AND book_id=$2`,
		seed.ownerID, seed.bookID).Scan(&prepared))
	assert.Zero(t, prepared, "a withdrawn unit records no prepared definition")
	legacy, err = store.ListLegacyLanguageRows(ctx, classical.Language)
	require.NoError(t, err)
	assert.Empty(t, legacy, "the withdrawn legacy Book no longer blocks the installation")

	detail, err := store.GetBookDetail(ctx, seed.ownerID, seed.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.ReadingUnit)
	assert.True(t, detail.ReadingUnit.Withdrawn)
	target, err := store.LoadClassicalPreparationTarget(ctx, seed.ownerID, seed.bookID)
	require.NoError(t, err)
	assert.True(t, target.Withdrawn, "the Book keeps the ordinary withdrawn-definition outcome")

	// Another learner can use the catalog, while the withdrawn unit is still
	// not addable.
	other, err := store.CreateUser(ctx, "withdrawn-conversion-other")
	require.NoError(t, err)
	added, err := store.AddClassicalReadingUnits(ctx, other.ID, []string{surviving.Key})
	require.NoError(t, err)
	assert.Equal(t, 1, added.CreatedBooks())
	_, err = store.AddClassicalReadingUnits(ctx, other.ID, []string{seed.definition.Key})
	require.Error(t, err, "a withdrawn unit is not addable")
}

func TestConversionEvidenceDiffersLeavesAPublishedAnalysisAndAnUpdateOffer(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	seed := seedPreUpgradeAnabasis(t, ctx, store, pool, "oga-agdt-upos/5")

	// The release moved to a newer interpretation, and the published evidence
	// no longer matches what it reproduces.
	updated := seed.definition
	updated.InterpretationVersion = "oga-agdt-upos/6"
	updated.Revision = 2
	require.NoError(t, store.ReconcileClassicalManifest(ctx, []classical.Definition{updated}))
	_, err = pool.Exec(ctx, `UPDATE corpus_sentences SET sentence_text='different' WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_ordinal=0`,
		seed.ownerID, seed.runID)
	require.NoError(t, err)
	var publishedRunID string
	require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, seed.ownerID, seed.bookID).Scan(&publishedRunID))
	assert.Equal(t, seed.runID, publishedRunID)

	// The persistence conversion refuses evidence the comparison did not name.
	conversion := domain.ClassicalSourceConversion{
		OwnerID: seed.ownerID, BookID: seed.bookID, SourceMaterialID: seed.sourceID,
		ReadingUnitKey: updated.Key, UnitID: "classical-unit-v1:" + updated.Key,
		UnitText: "text", SourceFileName: updated.Source.FileName,
		DefinitionRevision: updated.Revision, SourceFileSHA256: updated.Source.SHA256,
		InterpretationVersion: updated.InterpretationVersion, AnalysisRunID: seed.runID,
		ExpectedContentRevisionID: "different", ExpectedSnapshotID: seed.oldSnapshotID,
	}
	t.Run("persistence refuses unnamed evidence", func(t *testing.T) {
		_, err := store.ConvertLegacyClassicalSource(ctx, conversion)
		require.ErrorIs(t, err, persistence.ErrClassicalConversionChanged)
		staleBook := conversion
		staleBook.BookID = "00000000-0000-0000-0000-000000000000"
		_, err = store.ConvertLegacyClassicalSource(ctx, staleBook)
		require.ErrorIs(t, err, persistence.ErrClassicalConversionChanged)
	})

	// Startup treats a concurrent evidence change and a failed write the same
	// way: nothing is reported as converted and the next start retries.
	t.Run("failed writes are retried on the next start", func(t *testing.T) {
		require.Equal(t, conversionSkipped,
			writeLegacyClassicalConversion(ctx, store, conversion, conversionEvidenceDiffers),
			"changed evidence is not a conversion")
		require.Equal(t, conversionSkipped,
			writeLegacyClassicalConversion(ctx, store, domain.ClassicalSourceConversion{}, conversionConverted),
			"an invalid conversion writes nothing")
	})

	// The legacy-row block still applies to a genuinely un-converted Book.
	t.Run("an un-converted source still blocks the catalog", func(t *testing.T) {
		legacy, err := store.ListLegacyLanguageRows(ctx, classical.Language)
		require.NoError(t, err)
		require.NotEmpty(t, legacy)
		_, err = store.AddClassicalReadingUnits(ctx, seed.ownerID, []string{updated.Key})
		require.ErrorIs(t, err, classical.ErrLegacyRows)
	})

	report, err := ConvertLegacyClassicalBooks(ctx, store)
	require.NoError(t, err)
	assert.Zero(t, report.Converted)
	assert.Equal(t, 1, report.EvidenceDiffers)

	t.Run("source identity converts", func(t *testing.T) {
		source, err := store.GetSourceMaterial(ctx, seed.ownerID, seed.sourceID)
		require.NoError(t, err)
		require.Equal(t, updated.Key, source.SourceIdentifier)
		require.NotEqual(t, seed.oldRevisionID, source.ContentRevisionID)
		require.Equal(t, source.FullText, string(source.Content))
		require.Contains(t, source.FullText, "λέγει")
		require.NotContains(t, source.FullText, "Ἀρταξέρξης")

		var runRevision, runSnapshot, sourceSnapshot string
		require.NoError(t, pool.QueryRow(ctx, `SELECT content_revision_id::text, snapshot_id::text
			FROM analysis_runs WHERE owner_id=$1 AND id=$2`, seed.ownerID, seed.runID).Scan(&runRevision, &runSnapshot))
		require.NoError(t, pool.QueryRow(ctx, `SELECT current_snapshot_id::text FROM source_materials
			WHERE owner_id=$1 AND id=$2`, seed.ownerID, seed.sourceID).Scan(&sourceSnapshot))
		require.Equal(t, source.ContentRevisionID, runRevision)
		require.Equal(t, sourceSnapshot, runSnapshot)
	})

	t.Run("published evidence stays", func(t *testing.T) {
		var preparedDefinitions int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM classical_prepared_definitions
			WHERE owner_id=$1 AND book_id=$2`, seed.ownerID, seed.bookID).Scan(&preparedDefinitions))
		require.Zero(t, preparedDefinitions, "a differing conversion keeps the Analysis update outstanding")
		var publishedSentence string
		require.NoError(t, pool.QueryRow(ctx, `SELECT sentence_text FROM corpus_sentences
			WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_ordinal=0`, seed.ownerID, seed.runID).Scan(&publishedSentence))
		require.Equal(t, "different", publishedSentence)
	})

	t.Run("an already-converted source is a no-op", func(t *testing.T) {
		conversion.EvidenceDiffers = true
		convertedAgain, err := store.ConvertLegacyClassicalSource(ctx, conversion)
		require.NoError(t, err)
		require.False(t, convertedAgain)
		require.Equal(t, conversionSkipped,
			writeLegacyClassicalConversion(ctx, store, conversion, conversionEvidenceDiffers))
	})

	// The Book keeps the ordinary Analysis update offer through its missing
	// prepared definition.
	service := NewService(store.Pool(), nil)
	candidates, err := service.AnalysisUpdateCandidates(ctx, seed.ownerID, []string{seed.sourceID})
	require.NoError(t, err)
	candidate, ok := candidates[seed.sourceID]
	require.True(t, ok, "a differing conversion offers an Analysis update")
	require.Equal(t, seed.runID, candidate.PublishedRunID)
	require.NotEmpty(t, candidate.Target.Key())

	t.Run("the catalog opens for another learner", func(t *testing.T) {
		legacy, err := store.ListLegacyLanguageRows(ctx, classical.Language)
		require.NoError(t, err)
		require.Empty(t, legacy)
		other, err := store.CreateUser(ctx, "conversion-other-owner")
		require.NoError(t, err)
		added, err := store.AddClassicalReadingUnits(ctx, other.ID, []string{updated.Key})
		require.NoError(t, err)
		require.Equal(t, 1, added.CreatedBooks())
	})

	t.Run("a second startup finds nothing to convert", func(t *testing.T) {
		again, err := ConvertLegacyClassicalBooks(ctx, store)
		require.NoError(t, err)
		require.Zero(t, again.Converted)
		require.Zero(t, again.EvidenceDiffers)
	})

	// Confirming the offer revalidates it and queues the dedicated preparation
	// job for the Current reading too. The worker publishes a fresh analysis
	// with no test-only SQL.
	sourceBytes, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	require.NoError(t, store.PutClassicalSource(ctx, domain.ClassicalSource{
		SHA256: updated.Source.SHA256, Layer: updated.Source.Layer, FileName: updated.Source.FileName,
		Size: updated.Source.Size, Content: sourceBytes,
	}))
	workers := river.NewWorkers()
	preparationWorker := AddClassicalPreparationWorker(workers, store, ClassicalPreparationConfig{}, time.Now)
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:  map[string]river.QueueConfig{jobqueue.ClassicalPreparationQueue: {MaxWorkers: 1}},
		Workers: workers,
	})
	require.NoError(t, err)
	testutil.StopOnCleanup(t, "classical update client", client.Stop)
	preparationWorker.Client = client
	updates := NewService(store.Pool(), client).WithClassicalPreparationStore(store)
	handle, err := updates.SubmitAnalysisUpdate(ctx, seed.ownerID, seed.bookID, seed.sourceID, candidate.PublishedRunID, candidate.Target.Key())
	require.NoError(t, err, "the Current reading may update its analysis")
	require.NotZero(t, handle.JobID, "a confirmed classical update queues preparation")

	_, err = updates.SubmitAnalysisUpdate(ctx, seed.ownerID, seed.bookID, seed.sourceID, candidate.PublishedRunID, "stale-target")
	require.ErrorIs(t, err, domain.ErrAnalysisUpdateChanged)

	_, err = updates.SubmitAnalysisUpdate(ctx, seed.ownerID, seed.bookID, seed.sourceID, candidate.PublishedRunID, candidate.Target.Key())
	require.NoError(t, err, "a replay of the confirmed update is idempotent")

	require.NoError(t, client.Start(ctx))

	t.Run("the confirmed update publishes a fresh analysis", func(t *testing.T) {
		testutil.Eventually(t, 30*time.Second, "the confirmed update publishes", func() (bool, string) {
			var preparedRun string
			if err := pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM classical_prepared_definitions
				WHERE owner_id=$1 AND book_id=$2`, seed.ownerID, seed.bookID).Scan(&preparedRun); err != nil {
				return false, err.Error()
			}
			return preparedRun != seed.runID, "the prepared definition still names the old run"
		})
		var preparedRun, currentRun string
		require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM classical_prepared_definitions
			WHERE owner_id=$1 AND book_id=$2`, seed.ownerID, seed.bookID).Scan(&preparedRun))
		require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses
			WHERE owner_id=$1 AND book_id=$2`, seed.ownerID, seed.bookID).Scan(&currentRun))
		require.Equal(t, preparedRun, currentRun)
		require.NotEqual(t, seed.runID, currentRun, "the update publishes a new analysis")
		var reproduced, publishedSentence string
		require.NoError(t, pool.QueryRow(ctx, `SELECT sentence_text FROM corpus_sentences
			WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_ordinal=0`, seed.ownerID, currentRun).Scan(&reproduced))
		require.NotEqual(t, "different", reproduced, "the published run carries the current interpretation")
		require.NoError(t, pool.QueryRow(ctx, `SELECT sentence_text FROM corpus_sentences
			WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_ordinal=0`, seed.ownerID, seed.runID).Scan(&publishedSentence))
		require.Equal(t, "different", publishedSentence, "the earlier analysis keeps its frozen evidence")
	})

	t.Run("learner state and frozen evidence survive", func(t *testing.T) {
		var corrections, exclusions, completed int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE NOT excluded), count(*) FILTER (WHERE excluded)
			FROM occurrence_lemma_corrections WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3`, seed.ownerID, seed.bookID, seed.runID).Scan(&corrections, &exclusions))
		require.Equal(t, 1, corrections, "the earlier analysis keeps its own decisions")
		require.Equal(t, 1, exclusions)
		var newRun string
		require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, seed.ownerID, seed.bookID).Scan(&newRun))
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE NOT excluded), count(*) FILTER (WHERE excluded)
			FROM occurrence_lemma_corrections WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3`, seed.ownerID, seed.bookID, newRun).Scan(&corrections, &exclusions))
		require.Zero(t, corrections, "the new token already has the corrected lemma, so the correction is absorbed, not copied")
		require.Equal(t, 1, exclusions, "the identical token carries the exclusion")
		var carried, total int
		require.NoError(t, pool.QueryRow(ctx, `SELECT carried, total FROM analysis_decision_carry_overs WHERE owner_id=$1 AND analysis_run_id=$2`, seed.ownerID, newRun).Scan(&carried, &total))
		require.Equal(t, 2, carried)
		require.Equal(t, 2, total)
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE owner_id=$1 AND book_id=$2`, seed.ownerID, seed.bookID).Scan(&completed))
		require.Equal(t, 1, completed)
	})

	t.Run("a candidate-load failure keeps the catalog fail-closed", func(t *testing.T) {
		_, err := pool.Exec(ctx, `DROP TABLE source_materials CASCADE`)
		require.NoError(t, err)
		_, err = ConvertLegacyClassicalBooks(ctx, store)
		require.Error(t, err)
		_, err = updates.AnalysisUpdateCandidates(ctx, seed.ownerID, []string{seed.sourceID})
		require.Error(t, err)
	})
}

func TestPublishedClassicalEvidenceReadsKeepOrderAndRows(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	seed := seedPreUpgradeAnabasis(t, ctx, store, pool, "oga-agdt-upos/5")

	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(domain.ReadingUnitDefinition{
		Key: seed.definition.Key, Language: seed.definition.Language, WorkTitle: seed.definition.WorkTitle,
		WorkAuthor: seed.definition.WorkAuthor, EditionLabel: seed.definition.EditionLabel,
		CitationStart: seed.definition.CitationStart, CitationEnd: seed.definition.CitationEnd,
		SourceFileName: seed.definition.Source.FileName, SourceFileSize: seed.definition.Source.Size,
		SourceFileSHA256: seed.definition.Source.SHA256, InterpretationVersion: seed.definition.InterpretationVersion,
	})
	require.NoError(t, err)

	sentences, err := store.ListPublishedClassicalSentences(ctx, seed.ownerID, seed.runID, seed.corpusID)
	require.NoError(t, err)
	tokens, err := store.ListPublishedClassicalTokens(ctx, seed.ownerID, seed.runID, seed.corpusID)
	require.NoError(t, err)

	wantSentences := []domain.ClassicalPublishedSentence{}
	wantTokens := []domain.ClassicalPublishedToken{}
	for si, sentence := range unit.Result.Sentences {
		wantSentences = append(wantSentences, domain.ClassicalPublishedSentence{Text: sentence.Text, Citations: sentence.Citations})
		for ti, token := range sentence.Tokens {
			wantTokens = append(wantTokens, domain.ClassicalPublishedToken{
				SentenceOrdinal: int64(si), Ordinal: int64(ti), Surface: token.Surface, RawLemma: token.RawLemma,
				CanonicalLemma: token.CanonicalLemma, UPOS: token.UPOS, Headword: token.Headword,
				LexicalDiscriminator: token.LexicalDiscriminator,
			})
		}
	}
	require.NotEmpty(t, wantSentences)
	assert.Equal(t, wantSentences, sentences, "sentences come back in sentence order")
	assert.Equal(t, wantTokens, tokens, "tokens come back in sentence then token order")

	none, err := store.ListPublishedClassicalSentences(ctx, seed.ownerID, seed.runID, "00000000-0000-0000-0000-000000000000")
	require.NoError(t, err)
	assert.Empty(t, none)
	noTokens, err := store.ListPublishedClassicalTokens(ctx, seed.ownerID, seed.runID, "00000000-0000-0000-0000-000000000000")
	require.NoError(t, err)
	assert.Empty(t, noTokens)

	cancelled, stop := context.WithCancel(ctx)
	stop()
	_, err = store.ListPublishedClassicalSentences(cancelled, seed.ownerID, seed.runID, seed.corpusID)
	require.Error(t, err)
	_, err = store.ListPublishedClassicalTokens(cancelled, seed.ownerID, seed.runID, seed.corpusID)
	require.Error(t, err)
}

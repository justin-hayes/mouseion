//go:build integration

package readingintent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCatchUpQueuesPreparationOnceForUnpreparedBooksInReading pins the
// switchover catch-up: every Book in Reading without a current analysis gets
// its preparation, and a second run queues nothing.
func TestCatchUpQueuesPreparationOnceForUnpreparedBooksInReading(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "reading intent store", store.Close)
	owner, err := store.CreateUser(ctx, "catch-up-"+time.Now().Format("150405.000000000"))
	require.NoError(t, err)

	// An EPUB with its source but no current analysis queues analysis.
	epubBook := createCatchUpBook(t, ctx, store, owner.ID, "EPUB unprepared")
	epubSource := putCatchUpSource(t, ctx, store, owner.ID, "epub-unprepared", epubBook.Title)
	require.NoError(t, store.LinkSourceToBook(ctx, owner.ID, epubBook.ID, epubSource.ID))

	// A metadata-only Book with no source queues acquisition.
	metadataBook := createCatchUpBook(t, ctx, store, owner.ID, "Metadata only")

	// A classical Book linked to a Reading unit queues Classical preparation.
	require.NoError(t, store.ReconcileClassicalManifest(ctx, storecontract.ClassicalDefinitions()))
	report, err := store.AddClassicalReadingUnits(ctx, owner.ID, []string{storecontract.ClassicalUnitBook1Key})
	require.NoError(t, err)
	classicalBook := report.Books[0].BookID

	// A Book with a current analysis queues nothing.
	analysedBook := createCatchUpBook(t, ctx, store, owner.ID, "Analysed")
	analysedSource := putCatchUpSource(t, ctx, store, owner.ID, "analysed", analysedBook.Title)
	require.NoError(t, store.LinkSourceToBook(ctx, owner.ID, analysedBook.ID, analysedSource.ID))
	publishCatchUpAnalysis(t, ctx, store, owner.ID, analysedBook.ID, analysedSource.ID)

	// A removed Book is not in Reading and queues nothing.
	removedBook := createCatchUpBook(t, ctx, store, owner.ID, "Removed")
	require.NoError(t, store.RemoveBookFromMyBooks(ctx, owner.ID, removedBook.ID))

	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	require.NoError(t, err)
	testutil.StopOnCleanup(t, "reading intent client", client.Stop)
	service := analysis.NewService(pool, client).WithClassicalPreparationStore(store).WithClassicalGenerationStore(store)
	preparation, err := NewPreparation(PreparationConfig{Classical: service, Analysis: service, EPUBAcquisition: service})
	require.NoError(t, err)
	catchUp := NewCatchUp(store, preparation, service)

	require.NoError(t, catchUp.Run(ctx))

	assert.Equal(t, 1, countCatchUpJobs(t, pool, analysis.EPUBAcquisitionQueue), "only the metadata-only Book queues acquisition")
	assert.Equal(t, 1, countCatchUpJobs(t, pool, analysis.ClassicalPreparationQueue), "the classical Book queues preparation")
	assert.Equal(t, 1, countCatchUpJobs(t, pool, (analysis.JobArgs{}).Kind()), "the EPUB Book queues analysis")

	// A second run converges on the live jobs and queues nothing.
	require.NoError(t, catchUp.Run(ctx))
	assert.Equal(t, 1, countCatchUpJobs(t, pool, analysis.EPUBAcquisitionQueue))
	assert.Equal(t, 1, countCatchUpJobs(t, pool, analysis.ClassicalPreparationQueue))
	assert.Equal(t, 1, countCatchUpJobs(t, pool, (analysis.JobArgs{}).Kind()))

	detail := mustDetail(t, ctx, store, owner.ID, classicalBook)
	assert.Equal(t, domain.MyBookBucketToRead, detail.WorkflowBucket(), "the classical Book is in Reading, prepared by the catch-up")
	assert.NotNil(t, detail.ReadingUnit)
	assert.Equal(t, domain.MyBookBucketToRead, mustDetail(t, ctx, store, owner.ID, metadataBook.ID).WorkflowBucket())
	assert.Equal(t, domain.MyBookBucketToRead, mustDetail(t, ctx, store, owner.ID, epubBook.ID).WorkflowBucket())
}

// TestCatchUpEnqueueScheduling pins both sweeps: the preparation switchover is
// one durable job and a settled one is never inserted again, while the
// Device-file sweep is unique only while live and runs at every startup.
func TestCatchUpEnqueueScheduling(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "catch-up enqueue store", store.Close)
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	require.NoError(t, err)
	testutil.StopOnCleanup(t, "catch-up enqueue client", client.Stop)

	t.Run("preparation switchover is never enqueued again", func(t *testing.T) {
		kind := (CatchUpArgs{}).Kind()
		require.NoError(t, EnqueueCatchUp(ctx, client))
		require.NoError(t, EnqueueCatchUp(ctx, client))
		assert.Equal(t, 1, countCatchUpJobs(t, pool, kind), "a live catch-up is not duplicated")

		_, err = pool.Exec(ctx, `UPDATE river_job SET state='completed', finalized_at=now() WHERE kind=$1`, kind)
		require.NoError(t, err)
		require.NoError(t, EnqueueCatchUp(ctx, client))
		assert.Equal(t, 1, countCatchUpJobs(t, pool, kind), "a settled catch-up is never enqueued again")
	})

	t.Run("device-file sweep runs every startup", func(t *testing.T) {
		kind := (GenerationCatchUpArgs{}).Kind()
		require.NoError(t, EnqueueGenerationCatchUp(ctx, client))
		require.NoError(t, EnqueueGenerationCatchUp(ctx, client))
		assert.Equal(t, 1, countCatchUpJobs(t, pool, kind), "a live generation sweep is not duplicated")

		_, err = pool.Exec(ctx, `UPDATE river_job SET state='completed', finalized_at=now() WHERE kind=$1`, kind)
		require.NoError(t, err)
		require.NoError(t, EnqueueGenerationCatchUp(ctx, client))
		assert.Equal(t, 2, countCatchUpJobs(t, pool, kind), "each startup after a settled sweep inserts a new one")
	})
}

// TestCatchUpQueuesGenerationOnceForPreparedClassicalBooks pins the backfill
// and crash recovery: a prepared classical Book in Reading with no generated
// file gets one generation job, and a live or existing file queues nothing.
func TestCatchUpQueuesGenerationOnceForPreparedClassicalBooks(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "generation catch-up store", store.Close)
	owner, err := store.CreateUser(ctx, "generation-catch-up")
	require.NoError(t, err)
	kind := (analysis.ClassicalGenerationArgs{}).Kind()

	// A Book prepared before this feature shipped: its publication ran with no
	// generation job to enqueue.
	backfill := seedCatchUpClassicalBook(t, ctx, store, pool, owner.ID, "catch-up-backfill")
	clearCatchUpGenerationJobs(t, pool, owner.ID, backfill.bookID)

	// A Book whose preparation published but whose generation job never ran:
	// River pruned the failed row, so the next start must queue it again.
	neverRan := seedCatchUpClassicalBook(t, ctx, store, pool, owner.ID, "catch-up-never-ran")
	clearCatchUpGenerationJobs(t, pool, owner.ID, neverRan.bookID)

	// A Book whose generation job is already queued is not enqueued twice.
	queued := seedCatchUpClassicalBook(t, ctx, store, pool, owner.ID, "catch-up-queued")

	// A withdrawn definition keeps the file it has and gets no new one.
	withdrawn := seedCatchUpClassicalBook(t, ctx, store, pool, owner.ID, "catch-up-withdrawn")
	clearCatchUpGenerationJobs(t, pool, owner.ID, withdrawn.bookID)
	_, err = pool.Exec(ctx, `UPDATE reading_units SET withdrawn = true WHERE definition_key = $1`, "catch-up-withdrawn")
	require.NoError(t, err)

	// A Book whose current revision already has a generated file queues nothing.
	generated := seedCatchUpClassicalBook(t, ctx, store, pool, owner.ID, "catch-up-generated")
	clearCatchUpGenerationJobs(t, pool, owner.ID, generated.bookID)
	storeCatchUpGeneratedFile(t, ctx, store, owner.ID, generated.bookID)

	// A Book not in Reading is never enqueued.
	removed := seedCatchUpClassicalBook(t, ctx, store, pool, owner.ID, "catch-up-removed")
	clearCatchUpGenerationJobs(t, pool, owner.ID, removed.bookID)
	require.NoError(t, store.RemoveBookFromMyBooks(ctx, owner.ID, removed.bookID))

	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	require.NoError(t, err)
	testutil.StopOnCleanup(t, "generation catch-up client", client.Stop)
	service := analysis.NewService(pool, client).WithClassicalPreparationStore(store).WithClassicalGenerationStore(store)
	preparation, err := NewPreparation(PreparationConfig{Classical: service, Analysis: service, EPUBAcquisition: service})
	require.NoError(t, err)
	catchUp := NewCatchUp(store, preparation, service)

	require.NoError(t, catchUp.RunGeneration(ctx))

	assert.Equal(t, 1, countCatchUpJobsForBook(t, pool, kind, owner.ID, backfill.bookID), "a prepared Book backfills a device file")
	assert.Equal(t, 1, countCatchUpJobsForBook(t, pool, kind, owner.ID, neverRan.bookID), "a lost generation job is recovered")
	assert.Equal(t, 1, countCatchUpJobsForBook(t, pool, kind, owner.ID, queued.bookID), "a queued generation job is reused")
	for name, bookID := range map[string]string{
		"withdrawn": withdrawn.bookID, "generated": generated.bookID, "removed": removed.bookID,
	} {
		assert.Zero(t, countCatchUpJobsForBook(t, pool, kind, owner.ID, bookID), "%s queues no generation", name)
	}

	// A second run converges on the live jobs and queues nothing.
	require.NoError(t, catchUp.RunGeneration(ctx))
	assert.Equal(t, 1, countCatchUpJobsForBook(t, pool, kind, owner.ID, backfill.bookID))
	assert.Equal(t, 1, countCatchUpJobsForBook(t, pool, kind, owner.ID, neverRan.bookID))
}

// TestReAddingAPreparedClassicalBookQueuesItsDeviceFile proves a Book removed
// while preparation finished and added back asks for the missing file then: its
// preparation is already current, so the ordinary reading-intent route must
// submit generation without waiting for a restart.
func TestReAddingAPreparedClassicalBookQueuesItsDeviceFile(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "generation re-add store", store.Close)
	owner, err := store.CreateUser(ctx, "generation-readd")
	require.NoError(t, err)
	kind := (analysis.ClassicalGenerationArgs{}).Kind()

	// The Book's preparation published and finished, but its generation job
	// never ran, as when it was removed during preparation.
	seed := seedCatchUpClassicalBook(t, ctx, store, pool, owner.ID, "catch-up-readd")
	clearCatchUpGenerationJobs(t, pool, owner.ID, seed.bookID)
	require.NoError(t, store.RemoveBookFromMyBooks(ctx, owner.ID, seed.bookID))

	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	require.NoError(t, err)
	testutil.StopOnCleanup(t, "generation re-add client", client.Stop)
	service := analysis.NewService(pool, client).WithClassicalPreparationStore(store).WithClassicalGenerationStore(store)
	preparation, err := NewPreparation(PreparationConfig{Classical: service, Analysis: service, EPUBAcquisition: service})
	require.NoError(t, err)
	module, err := New(Config{Books: store, Preparation: preparation, Generation: service})
	require.NoError(t, err)

	report, err := store.AddClassicalReadingUnits(ctx, owner.ID, []string{seed.key})
	require.NoError(t, err)
	require.Len(t, report.Books, 1)
	require.Equal(t, seed.bookID, report.Books[0].BookID)

	outcome, err := module.Retry(ctx, owner.ID, seed.bookID)
	require.NoError(t, err)
	assert.Equal(t, OutcomeAlreadyCurrent, outcome.Kind, "the re-added Book's preparation is already current")
	assert.Equal(t, 1, countCatchUpJobsForBook(t, pool, kind, owner.ID, seed.bookID), "re-adding submits the missing device file")
}

// TestCatchUpBackfillJoinsTheReadingFeedAtTheTop proves the generation job sets
// became_current_at to the generation time, so a backfilled Book is the newest
// feed entry and KOReader syncs it unprompted.
func TestCatchUpBackfillJoinsTheReadingFeedAtTheTop(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "backfill feed store", store.Close)
	owner, err := store.CreateUser(ctx, "generation-backfill-feed")
	require.NoError(t, err)

	// A companion Book already in the feed keeps the ordering meaningful.
	companion := seedCatchUpClassicalBook(t, ctx, store, pool, owner.ID, "catch-up-companion")
	clearCatchUpGenerationJobs(t, pool, owner.ID, companion.bookID)
	storeCatchUpGeneratedFile(t, ctx, store, owner.ID, companion.bookID)
	_, err = pool.Exec(ctx, `UPDATE book_membership SET activated_at = now() - interval '2 hours', created_at = now() - interval '2 hours'
		WHERE owner_id = $1 AND book_id = $2`, owner.ID, companion.bookID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE library_files SET became_current_at = now() - interval '1 hour'
		WHERE owner_id = $1 AND book_id = $2`, owner.ID, companion.bookID)
	require.NoError(t, err)

	backfill := seedCatchUpClassicalBook(t, ctx, store, pool, owner.ID, "catch-up-feed-backfill")
	clearCatchUpGenerationJobs(t, pool, owner.ID, backfill.bookID)

	files := libraryfile.NewDir(t.TempDir())
	workers := river.NewWorkers()
	analysis.AddClassicalGenerationWorker(workers, store, catchUpGenerationConfig(), files)
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:  map[string]river.QueueConfig{analysis.ClassicalPreparationQueue: {MaxWorkers: 1}},
		Workers: workers,
	})
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "backfill generation client", client.Stop)
	service := analysis.NewService(pool, client).WithClassicalPreparationStore(store).WithClassicalGenerationStore(store)
	preparation, err := NewPreparation(PreparationConfig{Classical: service, Analysis: service, EPUBAcquisition: service})
	require.NoError(t, err)
	catchUp := NewCatchUp(store, preparation, service)

	require.NoError(t, catchUp.RunGeneration(ctx))
	testutil.Eventually(t, 30*time.Second, "the backfilled device file", func() (bool, string) {
		var count int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM library_files
			WHERE owner_id = $1 AND book_id = $2 AND state = 'current' AND provenance = 'generated'`,
			owner.ID, backfill.bookID).Scan(&count)
		if err != nil {
			return false, err.Error()
		}
		return count == 1, "no generated file yet"
	})

	feed, err := store.ListReadingFeedBooks(ctx, owner.ID, 0, 10)
	require.NoError(t, err)
	require.NotEmpty(t, feed)
	assert.Equal(t, backfill.bookID, feed[0].ID, "the backfilled Book joins the feed at the top")
	assert.Equal(t, "Anabasis", feed[0].Title)
}

// catchUpClassicalSeed is one prepared classical Book the generation catch-up
// can backfill.
type catchUpClassicalSeed struct {
	bookID, runID, key string
}

// catchUpGenerationConfig supplies the source layer the seed pins, so the
// generator can render its imprint credit.
func catchUpGenerationConfig() analysis.ClassicalPreparationConfig {
	return analysis.ClassicalPreparationConfig{Layers: classical.Layers{Layers: []classical.Layer{{
		Key: "oga-src-v0.2.0-text", Release: "v0.2.0", BaseURL: "https://example.test/data/",
		Record:       "10.5281/zenodo.15199546",
		LicenceClass: classical.LicenceClassSourceContent, Restriction: classical.RestrictionShareAlike,
		DeployerRegisterRow: "Fixture OGA text layer.",
		Credit: &classical.Credit{
			ReleaseName: "Opera Graeca Adnotata", Abbreviation: "OGA",
			RepositoryURL: "https://github.com/mgbilby/oga_src",
			Licence:       "CC BY-SA 4.0", LicenceURL: "https://creativecommons.org/licenses/by-sa/4.0/",
		},
	}}}}
}

// seedCatchUpClassicalBook registers a classical Book in Reading, publishes the
// analysis of the fixture cut, and records that preparation is complete. The
// publication enqueues a generation job as #3404 leaves it; callers clear it to
// model a backfill or keep it to model a queued job.
func seedCatchUpClassicalBook(t *testing.T, ctx context.Context, store *persistence.PostgresStore, pool *pgxpool.Pool, owner, key string) catchUpClassicalSeed {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	definition := domain.ReadingUnitDefinition{
		Key: key, Language: classical.Language, WorkTitle: "Anabasis", WorkAuthor: "Xenophon",
		EditionLabel: "Marchant 1904", CitationStart: "1.1.1", CitationEnd: "2.1.1",
		SourceFileName: "tlg0032.tlg006.perseus-grc2_oga020_src.conllu", SourceFileSize: int64(len(data)),
		SourceFileSHA256: hex.EncodeToString(sum[:]), InterpretationVersion: "oga/1",
	}
	registration, err := store.RegisterReadingUnitBook(ctx, owner, definition)
	require.NoError(t, err)
	// Startup reconciliation normally supplies these reviewed catalog facts.
	_, err = pool.Exec(ctx, `UPDATE reading_units SET constituent_books = 2, source_format = 'oga-conllu',
		source_layer = 'oga-src-v0.2.0-text'
		WHERE definition_key = $1`, key)
	require.NoError(t, err)
	require.NoError(t, store.PutClassicalSource(ctx, domain.ClassicalSource{
		SHA256: definition.SourceFileSHA256, Layer: "oga", FileName: definition.SourceFileName,
		Size: int64(len(data)), Content: data,
	}))
	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)
	written, err := analysis.NewGreekImportWriter(store).WriteImportedAnalysis(ctx, ancientgreek.ImportWriteRequest{
		OwnerID: owner, BookID: registration.BookID, Definition: definition,
		SourceBytes: data, FullText: unit.FullText, UnitID: unit.UnitID, UnitTitle: definition.WorkTitle,
		Result: unit.Result, SyntaxState: unit.SyntaxState, NativeTagScheme: unit.NativeTagScheme,
		AnalyzerName: unit.AnalyzerName, AnalyzerVersion: unit.AnalyzerVersion, ConfigIdentity: unit.ConfigIdentity,
	})
	require.NoError(t, err)
	target, err := store.LoadClassicalPreparationTarget(ctx, owner, registration.BookID)
	require.NoError(t, err)
	require.NoError(t, store.PutClassicalPreparedDefinition(ctx, domain.ClassicalPreparedDefinition{
		OwnerID: target.OwnerID, BookID: target.BookID, ReadingUnitKey: target.ReadingUnitKey,
		DefinitionRevision: target.DefinitionRevision, SourceFileSHA256: target.SourceFileSHA256,
		InterpretationVersion: target.InterpretationVersion, AnalysisRunID: written.RunID,
	}))
	return catchUpClassicalSeed{bookID: registration.BookID, runID: written.RunID, key: key}
}

// clearCatchUpGenerationJobs removes a Book's queued generation work, modelling
// a Book prepared before generation existed or a job River pruned.
func clearCatchUpGenerationJobs(t *testing.T, pool *pgxpool.Pool, owner, bookID string) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `DELETE FROM river_job
		WHERE kind = $1 AND args->>'owner_id' = $2 AND args->>'book_id' = $3`,
		(analysis.ClassicalGenerationArgs{}).Kind(), owner, bookID)
	require.NoError(t, err)
}

// storeCatchUpGeneratedFile gives a Book a current generated file for its
// current content revision, as a finished generation job leaves it.
func storeCatchUpGeneratedFile(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, bookID string) {
	t.Helper()
	current, err := store.LoadClassicalGenerationTarget(ctx, owner, bookID)
	require.NoError(t, err)
	content := []byte("a generated device file")
	sum := sha256.Sum256(content)
	_, err = store.StoreGeneratedLibraryFile(ctx, domain.GeneratedLibraryFile{
		OwnerID: owner, BookID: bookID, SHA256: hex.EncodeToString(sum[:]),
		DocumentDigest: download.PartialMD5Of(content), Size: int64(len(content)),
		ContentRevisionID: current.ContentRevisionID, GeneratorVersion: "test-generator",
	})
	require.NoError(t, err)
}

// countCatchUpJobsForBook counts the River jobs of one kind for one Book.
func countCatchUpJobsForBook(t *testing.T, pool *pgxpool.Pool, kind, owner, bookID string) int {
	t.Helper()
	var count int
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT count(*) FROM river_job
		WHERE kind = $1 AND args->>'owner_id' = $2 AND args->>'book_id' = $3`, kind, owner, bookID).Scan(&count))
	return count
}

func createCatchUpBook(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, title string) domain.Book {
	t.Helper()
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: "de",
	})
	require.NoError(t, err)
	return book
}

// putCatchUpSource stores one EPUB source with a usable snapshot and links it to
// the Book as ingest leaves it.
func putCatchUpSource(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, identifier, title string) domain.SourceMaterial {
	t.Helper()
	text := "Guten Tag."
	source, err := store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: owner, Language: "de", SourceIdentifier: identifier, Title: title,
		MediaType: "application/epub+zip", ContentHash: "sha256:" + identifier, Content: []byte(text), FullText: text,
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: domain.EPUBUnitID(0, identifier), Order: 0, SpineIndex: 0, ManifestID: identifier,
		SourceHref: identifier, ResolvedHref: identifier, Text: text,
		EndOffset: uint64(len([]rune(text))), MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	return source
}

// publishCatchUpAnalysis records a completed analysis run with a complete corpus
// and promotes it as the Book's published analysis, exactly as a finished
// publication leaves it.
func publishCatchUpAnalysis(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, bookID, sourceID string) {
	t.Helper()
	var revisionID, snapshotID, contentHash, language string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT current_content_revision_id::text, current_snapshot_id::text, content_hash, language
		   FROM source_materials WHERE owner_id=$1 AND id=$2`, owner, sourceID).
		Scan(&revisionID, &snapshotID, &contentHash, &language))
	require.NoError(t, store.PutArtifact(ctx, domain.NormalizedArtifact{
		ContentHash: contentHash, Language: language, SchemaVersion: "1",
		NormalizationProfile: language, NormalizationVersion: "1", AnalyzerName: "test", AnalyzerVersion: "1",
	}, nil))
	var runID string
	require.NoError(t, store.Pool().QueryRow(ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at) VALUES($1,$2,$3,$4,'test','1',$5,'completed',now()) RETURNING id::text`, owner, sourceID, revisionID, snapshotID, sourceID).Scan(&runID))
	corpus, err := store.PutCorpus(ctx, owner, sourceID, contentHash)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `UPDATE corpora SET analysis_run_id=$1,status='complete' WHERE owner_id=$2 AND id=$3`, runID, owner, corpus.ID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `UPDATE analysis_runs SET corpus_id=$1 WHERE owner_id=$2 AND id=$3`, corpus.ID, owner, runID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `INSERT INTO book_current_analyses(owner_id,book_id,source_material_id,analysis_run_id) VALUES($1,$2,$3,$4)`, owner, bookID, sourceID, runID)
	require.NoError(t, err)
}

func mustDetail(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, bookID string) domain.MyBook {
	t.Helper()
	detail, err := store.GetBookDetail(ctx, owner, bookID)
	require.NoError(t, err)
	return detail
}

func countCatchUpJobs(t *testing.T, pool *pgxpool.Pool, kind string) int {
	t.Helper()
	var count int
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT count(*) FROM river_job WHERE kind=$1`, kind).Scan(&count))
	return count
}

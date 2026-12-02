//go:build integration

package readingintent

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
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
	owner, err := store.CreateUser(ctx, "catch-up-"+time.Now().Format("150405.000000000"), false)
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
	service := analysis.NewService(pool, client).WithClassicalPreparationStore(store)
	preparation, err := NewPreparation(PreparationConfig{Classical: service, Analysis: service, EPUBAcquisition: service})
	require.NoError(t, err)
	catchUp := NewCatchUp(store, preparation)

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

// TestEnqueueCatchUpIsDurableAndOneTime pins the switchover scheduling: the
// catch-up is one job, and once it settles a restart inserts nothing.
func TestEnqueueCatchUpIsDurableAndOneTime(t *testing.T) {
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
	kind := (CatchUpArgs{}).Kind()

	require.NoError(t, EnqueueCatchUp(ctx, client))
	require.NoError(t, EnqueueCatchUp(ctx, client))
	assert.Equal(t, 1, countCatchUpJobs(t, pool, kind), "a live catch-up is not duplicated")

	_, err = pool.Exec(ctx, `UPDATE river_job SET state='completed', finalized_at=now() WHERE kind=$1`, kind)
	require.NoError(t, err)
	require.NoError(t, EnqueueCatchUp(ctx, client))
	assert.Equal(t, 1, countCatchUpJobs(t, pool, kind), "a settled catch-up is never enqueued again")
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

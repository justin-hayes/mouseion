//go:build integration

package analysis

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/require"
)

// lookupFixture is the Book of an idiom count fixture with one Lookup of a
// digest linked to it, the plugin's Device having sent it.
func newLookupFixture(t *testing.T) *idiomCountFixture {
	t.Helper()
	f := newIdiomCountFixture(t)
	device, err := f.store.CreateDevice(f.ctx, f.owner, "Palma", "palma-lookups", "hash")
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO document_links(owner_id,document_digest,book_id,how) VALUES($1,'abc123',$2,'automatic')`, f.owner, f.book)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO lookups(owner_id,document_digest,device_id,word,selection,context_before,context_after,looked_up_at) VALUES($1,'abc123',$2,'Haus','Haus','das','am See',$3)`, f.owner, device.ID, time.Unix(1790000000, 0))
	require.NoError(t, err)
	return f
}

func (f *idiomCountFixture) lookupJobs(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM river_job WHERE kind=$1 AND state IN ('available','pending','scheduled','retryable') AND args->>'book_id'=$2`, (LookupResolutionArgs{}).Kind(), f.book).Scan(&n))
	return n
}

func (f *idiomCountFixture) resolutions(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM lookup_resolutions`).Scan(&n))
	return n
}

func TestLookupResolutionIsQueuedOncePerBookInItsOwnQueue(t *testing.T) {
	f := newLookupFixture(t)

	require.NoError(t, f.service.EnqueueLookupResolution(f.ctx, f.owner, []string{"abc123"}))
	require.NoError(t, f.service.EnqueueLookupResolution(f.ctx, f.owner, []string{"abc123"}))

	require.Equal(t, 1, f.lookupJobs(t), "a waiting resolution absorbs the next one")
	var queue string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT queue FROM river_job WHERE kind=$1`, (LookupResolutionArgs{}).Kind()).Scan(&queue))
	require.Equal(t, LookupResolutionQueue, queue)
	require.NotEqual(t, Queue, queue, "it never holds up analysis")
}

func TestLookupResolutionIsNotQueuedForADigestWithNoBookOrNothingToResolve(t *testing.T) {
	f := newLookupFixture(t)

	require.NoError(t, f.service.EnqueueLookupResolution(f.ctx, f.owner, []string{"nobook"}))
	require.NoError(t, f.service.EnqueueLookupResolution(f.ctx, "00000000-0000-0000-0000-000000000000", []string{"abc123"}))
	require.Zero(t, f.lookupJobs(t), "a digest linked to no Book queues nothing, nor does another learner's")

	require.NoError(t, (&LookupResolutionWorker{Pool: f.pool}).Work(f.ctx, &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	require.NoError(t, f.service.EnqueueLookupResolution(f.ctx, f.owner, []string{"abc123"}))
	require.Zero(t, f.lookupJobs(t), "a push for a document whose Lookups are resolved queues nothing")
}

func TestLookupResolutionJobResolvesTheBooksLookupsAndRepeatsHarmlessly(t *testing.T) {
	f := newLookupFixture(t)
	worker := &LookupResolutionWorker{Pool: f.pool}
	job := &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: f.book}}
	require.Zero(t, f.resolutions(t))

	require.NoError(t, worker.Work(f.ctx, job))
	require.NoError(t, worker.Work(f.ctx, job), "a retry changes nothing")

	require.Equal(t, 1, f.resolutions(t))
}

func TestMissingLookupResolutionsAreQueuedAtStartup(t *testing.T) {
	f := newLookupFixture(t)

	require.NoError(t, f.service.EnqueueMissingLookupResolutions(f.ctx))
	require.NoError(t, f.service.EnqueueMissingLookupResolutions(f.ctx))

	require.Equal(t, 1, f.lookupJobs(t), "a Book with an untried Lookup is queued once")
	require.NoError(t, (&LookupResolutionWorker{Pool: f.pool}).Work(f.ctx, &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	_, err := f.pool.Exec(f.ctx, `UPDATE river_job SET state='completed',finalized_at=now() WHERE kind=$1`, (LookupResolutionArgs{}).Kind())
	require.NoError(t, err)
	require.NoError(t, f.service.EnqueueMissingLookupResolutions(f.ctx))
	require.Zero(t, f.lookupJobs(t), "nothing is missing once they are resolved")
}

// publish republishes the fixture's run through the real publication path.
func (f *idiomCountFixture) publish(t *testing.T) {
	t.Helper()
	var source string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT source_material_id::text FROM analysis_runs WHERE owner_id=$1 AND id=$2`, f.owner, f.run).Scan(&source))
	require.NoError(t, (&Worker{Pool: f.pool}).publishCompletedRun(f.ctx, JobArgs{OwnerID: f.owner, SourceMaterialID: source, RunID: f.run, Language: "de"}, 0))
}

func TestPublishingAnAnalysisQueuesTheResolutionOfLookupsThatArrivedFirst(t *testing.T) {
	f := newLookupFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)
	require.Zero(t, f.lookupJobs(t))

	f.publish(t)

	require.Equal(t, 1, f.lookupJobs(t), "the Lookup that arrived before the analysis is queued by its publication")
	var queue string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT queue FROM river_job WHERE kind=$1`, (LookupResolutionArgs{}).Kind()).Scan(&queue))
	require.Equal(t, LookupResolutionQueue, queue)
	require.NoError(t, (&LookupResolutionWorker{Pool: f.pool}).Work(f.ctx, &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	var run string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT analysis_run_id::text FROM lookup_resolutions`).Scan(&run))
	require.Equal(t, f.run, run, "it resolves against the published analysis")
}

func TestPublishingAnAnalysisQueuesNothingForABookWithoutLookups(t *testing.T) {
	f := newIdiomCountFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)

	f.publish(t)

	require.Zero(t, f.lookupJobs(t))
}

func TestReanalysisMakesResolutionsStaleAndPublishingItResolvesThemAgain(t *testing.T) {
	f := newLookupFixture(t)
	worker := &LookupResolutionWorker{Pool: f.pool}
	job := &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: f.book}}
	require.NoError(t, worker.Work(f.ctx, job))
	// The Lookup was resolved to an occurrence of the first analysis.
	_, err := f.pool.Exec(f.ctx, `UPDATE lookup_resolutions SET reason=NULL,unit_id='unit',span_start=0,span_end=4,sentence_ordinal=0,token_ordinal=0`)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `UPDATE river_job SET state='completed',finalized_at=now() WHERE kind=$1`, (LookupResolutionArgs{}).Kind())
	require.NoError(t, err)
	require.Zero(t, f.lookupJobs(t))

	// The Book is analysed again, and the new run is published.
	var newRun string
	require.NoError(t, f.pool.QueryRow(f.ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at)
		SELECT owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,'2','second','completed',now() FROM analysis_runs WHERE owner_id=$1 AND id=$2 RETURNING id::text`, f.owner, f.run).Scan(&newRun))
	_, err = f.pool.Exec(f.ctx, `WITH c AS (INSERT INTO corpora(owner_id,source_material_id,artifact_hash,status,analysis_run_id)
		SELECT owner_id,source_material_id,artifact_hash,'complete',$2::uuid FROM corpora WHERE owner_id=$1 AND id=$3 RETURNING id)
		UPDATE analysis_runs SET corpus_id=(SELECT id FROM c) WHERE owner_id=$1 AND id=$2`, f.owner, newRun, f.corpus)
	require.NoError(t, err)
	var source string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT source_material_id::text FROM analysis_runs WHERE id=$1`, newRun).Scan(&source))
	require.NoError(t, (&Worker{Pool: f.pool}).publishCompletedRun(f.ctx, JobArgs{OwnerID: f.owner, SourceMaterialID: source, RunID: newRun, Language: "de"}, 0))
	require.Equal(t, 1, f.lookupJobs(t), "publishing the new analysis queues the Lookup the previous one resolved")

	require.NoError(t, worker.Work(f.ctx, job))

	var run, reason string
	var unit *string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT analysis_run_id::text, coalesce(reason,''), unit_id FROM lookup_resolutions`).Scan(&run, &reason, &unit))
	require.Equal(t, newRun, run, "the resolution is made again against the new analysis")
	require.Equal(t, "not_found", reason, "the context is not in the new analysis, so the old occurrence is not kept")
	require.Nil(t, unit)
}

func TestAnAnalysisPublishedWhileTheLookupsAreBeingResolvedQueuesItsOwnResolution(t *testing.T) {
	f := newLookupFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)
	require.NoError(t, f.service.EnqueueLookupResolution(f.ctx, f.owner, []string{"abc123"}))
	_, err = f.pool.Exec(f.ctx, `UPDATE river_job SET state='running',attempted_at=now() WHERE kind=$1`, (LookupResolutionArgs{}).Kind())
	require.NoError(t, err)

	f.publish(t)

	require.Equal(t, 1, f.lookupJobs(t), "the running job, which stores nothing once the analysis changes, does not absorb the new analysis's resolution")
}

func TestUnlinkingClearsLookupResolutionsAndRelinkingToAnotherBookResolvesThemThere(t *testing.T) {
	f := newLookupFixture(t)
	_, err := f.pool.Exec(f.ctx, `UPDATE document_links SET how='confirmed' WHERE owner_id=$1 AND document_digest='abc123'`, f.owner)
	require.NoError(t, err)
	resolve := func(book string) {
		require.NoError(t, (&LookupResolutionWorker{Pool: f.pool}).Work(f.ctx, &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: book}}))
	}
	resolve(f.book)
	var reason *string
	var run *string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT reason, analysis_run_id::text FROM lookup_resolutions`).Scan(&reason, &run))
	require.NotNil(t, run, "the Lookup was tried against the Book's analysis")

	require.NoError(t, f.store.UnlinkDocument(f.ctx, f.owner, f.book, "abc123"))

	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT reason, analysis_run_id::text FROM lookup_resolutions`).Scan(&reason, &run))
	require.NotNil(t, reason)
	require.Equal(t, "no_link", *reason, "unlinking leaves the Lookup unresolved for want of a link")
	require.Nil(t, run)
	var lookups int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM lookups`).Scan(&lookups))
	require.Equal(t, 1, lookups, "the Lookup itself is kept")

	other := f.secondAnalysedBook(t)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO document_links(owner_id,document_digest,book_id,how) VALUES($1,'abc123',$2,'confirmed')`, f.owner, other)
	require.NoError(t, err)
	require.NoError(t, f.service.EnqueueLookupResolution(f.ctx, f.owner, []string{"abc123"}))
	var queued int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM river_job WHERE kind=$1 AND args->>'book_id'=$2`, (LookupResolutionArgs{}).Kind(), other).Scan(&queued))
	require.Equal(t, 1, queued, "linking the digest to another Book queues that Book's resolution")
	require.Zero(t, f.lookupJobs(t), "and not the first Book's")

	resolve(other)

	var current string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, f.owner, other).Scan(&current))
	require.NotEqual(t, f.run, current)
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT analysis_run_id::text FROM lookup_resolutions`).Scan(&run))
	require.NotNil(t, run)
	require.Equal(t, current, *run, "it resolves against the other Book's analysis")
}

// secondAnalysedBook makes another Book of the owner with a current completed
// analysis and returns its ID.
func (f *idiomCountFixture) secondAnalysedBook(t *testing.T) string {
	t.Helper()
	book, err := f.store.CreateBook(f.ctx, domain.Book{OwnerID: f.owner, Title: "Second", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	source, err := putAnalysisSource(f.ctx, f.store, f.owner, "second-book", book.Title, "Guten Abend.", "sha256:second-book")
	require.NoError(t, err)
	require.NoError(t, f.store.LinkSourceToBook(f.ctx, f.owner, book.ID, source.ID))
	require.NoError(t, f.store.PutArtifact(f.ctx, domain.NormalizedArtifact{
		ContentHash: source.ContentHash, Language: source.Language, SchemaVersion: "1",
		NormalizationProfile: source.Language, NormalizationVersion: "1", AnalyzerName: "test", AnalyzerVersion: "1",
	}, nil))
	var snapshotID, runID string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT current_snapshot_id::text FROM source_materials WHERE owner_id=$1 AND id=$2`, f.owner, source.ID).Scan(&snapshotID))
	require.NoError(t, f.pool.QueryRow(f.ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at) VALUES($1,$2,$3,$4,'test','1',$5,'completed',now()) RETURNING id::text`, f.owner, source.ID, source.ContentRevisionID, snapshotID, source.ID).Scan(&runID))
	corpus, err := f.store.PutCorpus(f.ctx, f.owner, source.ID, source.ContentHash)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `UPDATE corpora SET analysis_run_id=$1,status='complete' WHERE owner_id=$2 AND id=$3`, runID, f.owner, corpus.ID)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `UPDATE analysis_runs SET corpus_id=$1 WHERE owner_id=$2 AND id=$3`, corpus.ID, f.owner, runID)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO book_current_analyses(owner_id,book_id,source_material_id,analysis_run_id) VALUES($1,$2,$3,$4)`, f.owner, book.ID, source.ID, runID)
	require.NoError(t, err)
	return book.ID
}

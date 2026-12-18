//go:build integration

package analysis

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// readSpanProbeDigest is KOReader's partial digest of the probe EPUB, which
	// the fixture's revision carries.
	readSpanProbeDigest = "0123456789abcdef0123456789abcdef"
	// readSpanOtherDigest is linked to the Book but not accepted by its
	// revision, so its span is another file in every analysis.
	readSpanOtherDigest = "ffffffffffffffffffffffffffffffff"
	// readSpanProbeStart is the start of the placed span in the probe EPUB's
	// second spine item (DocFragment[2] is spine index 1).
	readSpanProbeStart = "/body/DocFragment[2]/body/p[1]/text()[1].0"
	// readSpanProbeEnd is the same span's end.
	readSpanProbeEnd = "/body/DocFragment[2]/body/p[1]/text()[1].4"
	// readSpanOtherStart and readSpanOtherEnd are the span of the digest the
	// revision does not accept; where it points changes no reason.
	readSpanOtherStart = "/body/DocFragment[2]/body/p[2]/text()[1].0"
	readSpanOtherEnd   = "/body/DocFragment[2]/body/p[2]/text()[1].4"
)

// readSpanFixture is an analysed probe Book whose revision carries
// readSpanProbeDigest, with Read spans waiting for their placement.
type readSpanFixture struct {
	ctx     context.Context
	pool    *pgxpool.Pool
	store   *persistence.PostgresStore
	service *Service
	owner   string
	book    string
	run     string
	corpus  string
	at      time.Time
}

func newReadSpanFixture(t *testing.T) *readSpanFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	url, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, url, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "analysis store", store.Close)
	owner, err := store.CreateUser(ctx, "read-span-replacement")
	require.NoError(t, err)

	// The probe EPUB is the analysed text under the v2 contract, so each end
	// places to a character and a second analysis places the span again.
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "koreader-probe"))
	extraction, err := epub.ExtractV2(data)
	require.NoError(t, err)
	source, err := store.PutSourceMaterialWithExtractedSnapshot(ctx, domain.SourceMaterial{
		OwnerID: owner.ID, Language: "de", SourceIdentifier: "read-span-probe", Title: extraction.Book.Title,
		MediaType: "application/epub+zip", Content: data, FullText: extraction.Book.FullText,
		DocumentDigest: readSpanProbeDigest, DocumentDigestOrigin: domain.DocumentDigestOriginCatalogFile,
	}, extraction.Book.ExtractedUnits, extraction.Structure)
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: source.Title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
	require.NoError(t, err)
	require.NoError(t, store.LinkSourceToBook(ctx, owner.ID, book.ID, source.ID))
	publishCurrentAnalysis(t, ctx, store, owner.ID, book.ID, source.ID)

	f := &readSpanFixture{ctx: ctx, pool: pool, store: store, owner: owner.ID, book: book.ID, at: time.Now().UTC().Add(-time.Hour)}
	require.NoError(t, pool.QueryRow(ctx, `
SELECT cai.analysis_run_id::text, cai.corpus_id::text
  FROM current_analysis_identity cai
 WHERE cai.owner_id=$1 AND cai.book_id=$2`, f.owner, f.book).Scan(&f.run, &f.corpus))
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	require.NoError(t, err)
	f.service = NewService(pool, client)
	f.store.SetReadSpanPlacementEnqueuer(EnqueueReadSpanPlacementsTx)
	device, err := store.CreateDevice(ctx, f.owner, "Palma", "palma-read-spans", "hash")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO document_links(owner_id,document_digest,book_id,how) VALUES($1,$2,$3,'automatic'),($1,$4,$3,'automatic')`,
		f.owner, readSpanProbeDigest, f.book, readSpanOtherDigest)
	require.NoError(t, err)
	_, err = store.RecordReadSpans(ctx, f.owner, device.ID, domain.ReadSpanBatch{
		Documents: []domain.ReadSpanDocument{{Digest: readSpanProbeDigest, Title: "Probe", Authors: "Goethe"}, {Digest: readSpanOtherDigest, Title: "Other", Authors: "Goethe"}},
		Spans: []domain.ReadSpan{
			{Digest: readSpanProbeDigest, StartXPointer: readSpanProbeStart, EndXPointer: readSpanProbeEnd, Start: f.at, Duration: 30},
			{Digest: readSpanOtherDigest, StartXPointer: readSpanOtherStart, EndXPointer: readSpanOtherEnd, Start: f.at.Add(time.Minute), Duration: 30},
		},
	}, f.at)
	require.NoError(t, err)
	return f
}

// placementJobs is how many placements of the fixture's Book are queued.
func (f *readSpanFixture) placementJobs(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM river_job WHERE kind=$1 AND state IN ('available','pending','scheduled','retryable') AND args->>'book_id'=$2`, (ReadSpanPlacementArgs{}).Kind(), f.book).Scan(&n))
	return n
}

// work runs the Book's placement job as its worker would.
func (f *readSpanFixture) work(t *testing.T) {
	t.Helper()
	job := &river.Job[ReadSpanPlacementArgs]{Args: ReadSpanPlacementArgs{OwnerID: f.owner, BookID: f.book}}
	require.NoError(t, NewReadSpanPlacementWorker(f.store, libraryfile.NewStore(objectstoretest.NewFake(time.Now)), fixedTriggerClock).Work(f.ctx, job))
}

// forgetJobs drops the Book's queued placements, as a worker finishing them
// would, so the next test step counts only what it queues itself.
func (f *readSpanFixture) forgetJobs(t *testing.T) {
	t.Helper()
	_, err := f.pool.Exec(f.ctx, `DELETE FROM river_job WHERE kind=$1 AND args->>'book_id'=$2`, (ReadSpanPlacementArgs{}).Kind(), f.book)
	require.NoError(t, err)
}

// pending is how many Read spans the pending view lists for the Book.
func (f *readSpanFixture) pending(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM read_spans_to_place WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book).Scan(&n))
	return n
}

// placement is the run and reason of the span starting at startXPointer.
func (f *readSpanFixture) placement(t *testing.T, startXPointer string) (run, reason string) {
	t.Helper()
	require.NoError(t, f.pool.QueryRow(f.ctx, `
SELECT coalesce(p.analysis_run_id::text,''), coalesce(p.reason,'')
  FROM read_span_placements p
  JOIN read_spans s ON s.id = p.read_span_id
 WHERE s.owner_id=$1 AND s.start_xpointer=$2`, f.owner, startXPointer).Scan(&run, &reason))
	return run, reason
}

func (f *readSpanFixture) unplaced(t *testing.T) []domain.ReadSpanUnplacedCount {
	t.Helper()
	spans, err := f.store.BookReadSpans(f.ctx, f.owner, f.book)
	require.NoError(t, err)
	return spans.Unplaced
}

// publishReanalysis completes a second run over the fixture's content and
// publishes it through the real publication path, returning its id.
func (f *readSpanFixture) publishReanalysis(t *testing.T) string {
	t.Helper()
	var newRun, newCorpus string
	require.NoError(t, f.pool.QueryRow(f.ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at)
		SELECT owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,'2','second','completed',now() FROM analysis_runs WHERE owner_id=$1 AND id=$2 RETURNING id::text`, f.owner, f.run).Scan(&newRun))
	require.NoError(t, f.pool.QueryRow(f.ctx, `INSERT INTO corpora(owner_id,source_material_id,artifact_hash,status,analysis_run_id)
		SELECT owner_id,source_material_id,artifact_hash,'complete',$2::uuid FROM corpora WHERE owner_id=$1 AND id=$3 RETURNING id::text`, f.owner, newRun, f.corpus).Scan(&newCorpus))
	_, err := f.pool.Exec(f.ctx, `UPDATE analysis_runs SET corpus_id=$3 WHERE owner_id=$1 AND id=$2`, f.owner, newRun, newCorpus)
	require.NoError(t, err)
	var source string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT source_material_id::text FROM analysis_runs WHERE owner_id=$1 AND id=$2`, f.owner, newRun).Scan(&source))
	require.NoError(t, newWorker(f.store, fixedTriggerClock).publishCompletedRun(f.ctx, JobArgs{OwnerID: f.owner, SourceMaterialID: source, RunID: newRun, Language: "de"}, 0))
	return newRun
}

func TestPublishingAReanalysisQueuesThePlacementOfStaleReadSpans(t *testing.T) {
	t.Parallel()
	f := newReadSpanFixture(t)
	f.work(t)
	run, reason := f.placement(t, readSpanProbeStart)
	require.Equal(t, f.run, run)
	require.Empty(t, reason, "the span placed in the first analysis")
	require.Equal(t, []domain.ReadSpanUnplacedCount{{Reason: domain.ReadSpanAnotherFile, Count: 1}}, f.unplaced(t))
	f.forgetJobs(t)

	newRun := f.publishReanalysis(t)

	require.Equal(t, 1, f.placementJobs(t), "publishing the new analysis queues the spans the earlier one placed")
	var queue string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT queue FROM river_job WHERE kind=$1`, (ReadSpanPlacementArgs{}).Kind()).Scan(&queue))
	require.Equal(t, ReadSpanPlacementQueue, queue, "it never holds up analysis")
	require.Equal(t, 2, f.pending(t), "a span with placements only from an earlier run counts as pending")
	assert.Empty(t, f.unplaced(t), "and the earlier run's reasons are not read as current")

	f.work(t)

	run, reason = f.placement(t, readSpanProbeStart)
	require.Equal(t, newRun, run, "the span is placed against the new analysis")
	require.Empty(t, reason)
	run, reason = f.placement(t, readSpanOtherStart)
	require.Equal(t, newRun, run)
	require.Equal(t, string(domain.ReadSpanAnotherFile), reason, "the other file is explained in the new analysis too")
	require.Equal(t, []domain.ReadSpanUnplacedCount{{Reason: domain.ReadSpanAnotherFile, Count: 1}}, f.unplaced(t))
	require.Zero(t, f.pending(t), "nothing is pending once both spans are placed in the current analysis")
}

func TestStartupCatchUpQueuesAReadSpanPlacedInAnEarlierAnalysis(t *testing.T) {
	t.Parallel()
	f := newReadSpanFixture(t)
	f.work(t)
	f.forgetJobs(t)
	f.publishReanalysis(t)
	require.Equal(t, 1, f.placementJobs(t))
	f.forgetJobs(t) // the publication's enqueue lost to a crash

	require.NoError(t, f.service.EnqueueMissingReadSpanPlacements(f.ctx))
	require.NoError(t, f.service.EnqueueMissingReadSpanPlacements(f.ctx))

	require.Equal(t, 1, f.placementJobs(t), "a Book whose only placements belong to an earlier run is queued once")

	f.work(t)
	f.forgetJobs(t)
	require.NoError(t, f.service.EnqueueMissingReadSpanPlacements(f.ctx))
	require.Zero(t, f.placementJobs(t), "nothing is missing once the spans are placed in the current analysis")
}

func TestPublishingAReanalysisQueuesNoPlacementForABookWithoutReadSpans(t *testing.T) {
	t.Parallel()
	f := newReadSpanFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM read_spans WHERE owner_id=$1 AND document_digest IN ($2,$3)`, f.owner, readSpanProbeDigest, readSpanOtherDigest)
	require.NoError(t, err)
	f.forgetJobs(t)

	f.publishReanalysis(t)

	require.Zero(t, f.placementJobs(t), "a Book with no Read spans queues nothing")
}

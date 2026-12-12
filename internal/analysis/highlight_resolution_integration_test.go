//go:build integration

package analysis

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/require"
)

// newHighlightFixture is the Book of an idiom count fixture with one Highlight
// of a digest linked to it, the plugin's Device having sent it.
func newHighlightFixture(t *testing.T) *idiomCountFixture {
	t.Helper()
	f := newIdiomCountFixture(t)
	device, err := f.store.CreateDevice(f.ctx, f.owner, "Palma", "palma-highlights", "hash")
	require.NoError(t, err)
	f.device = device.ID
	f.store.SetHighlightResolutionEnqueuer(EnqueueHighlightResolutionTx)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO document_links(owner_id,document_digest,book_id,how) VALUES($1,'abc123',$2,'automatic')`, f.owner, f.book)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO highlights(owner_id,document_digest,key,device_id,created_at,updated_at,pos0,pos1,text) VALUES($1,'abc123','k',$2,now(),now(),'/body/DocFragment[1]/p/text().0','/body/DocFragment[1]/p/text().4','Haus')`, f.owner, device.ID)
	require.NoError(t, err)
	return f
}

// highlightsSentAgain is the plugin sending the fixture's Highlight again: the
// write queues the digest's Book's pending resolution in its own transaction.
func (f *idiomCountFixture) highlightsSentAgain(t *testing.T, digest string) {
	t.Helper()
	now := time.Unix(1790000000, 0)
	batch := domain.HighlightBatch{Upserts: []domain.Highlight{{
		Digest: digest, Key: "k", CreatedAt: now, UpdatedAt: now, Pos0: "/body/DocFragment[1]/p/text().0", Pos1: "/body/DocFragment[1]/p/text().4", Text: "Haus",
	}}}
	_, err := f.store.RecordHighlights(f.ctx, f.owner, f.device, batch, now.Add(time.Minute))
	require.NoError(t, err)
}

func (f *idiomCountFixture) highlightJobs(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM river_job WHERE kind=$1 AND state IN ('available','pending','scheduled','retryable') AND args->>'book_id'=$2`, (HighlightResolutionArgs{}).Kind(), f.book).Scan(&n))
	return n
}

func (f *idiomCountFixture) highlightResolutions(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM highlight_resolutions`).Scan(&n))
	return n
}

func TestHighlightResolutionIsQueuedOncePerBookInItsOwnQueue(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)

	f.highlightsSentAgain(t, "abc123")
	f.highlightsSentAgain(t, "abc123")

	require.Equal(t, 1, f.highlightJobs(t), "a waiting resolution absorbs the next one")
	var queue string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT queue FROM river_job WHERE kind=$1`, (HighlightResolutionArgs{}).Kind()).Scan(&queue))
	require.Equal(t, HighlightResolutionQueue, queue)
	require.NotEqual(t, Queue, queue, "it never holds up analysis")
}

func TestHighlightResolutionIsNotQueuedForADigestWithNoBook(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)

	f.highlightsSentAgain(t, "def456")

	require.Zero(t, f.highlightJobs(t), "a digest linked to no Book queues nothing")
}

func TestAnEditedHighlightIsQueuedAgainAfterItWasResolved(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)
	require.NoError(t, (&HighlightResolutionWorker{Store: f.store}).Work(f.ctx, &river.Job[HighlightResolutionArgs]{Args: HighlightResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	_, err := f.pool.Exec(f.ctx, `UPDATE river_job SET state='completed',finalized_at=now() WHERE kind=$1`, (HighlightResolutionArgs{}).Kind())
	require.NoError(t, err)
	require.Zero(t, f.highlightJobs(t))

	f.highlightsSentAgain(t, "abc123")

	require.Zero(t, f.highlightResolutions(t), "the upsert cleared the resolution")
	require.Equal(t, 1, f.highlightJobs(t), "and queued the Book again")
}

func TestHighlightsAreStoredAndTheirResolutionQueuedInOneTransaction(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)
	now := time.Unix(1790000000, 0)
	batch := domain.HighlightBatch{Upserts: []domain.Highlight{{
		Digest: "abc123", Key: "second", CreatedAt: now, UpdatedAt: now, Pos0: "/body/DocFragment[1]/p/text().0", Pos1: "/body/DocFragment[1]/p/text().4", Text: "Baum",
	}}}
	failing := func(context.Context, pgx.Tx, string, string) error { return errors.New("queue down") }
	f.store.SetHighlightResolutionEnqueuer(failing)

	_, err := f.store.RecordHighlights(f.ctx, f.owner, f.device, batch, now)

	require.Error(t, err, "a Highlight whose resolution cannot be queued is not stored")
	var stored int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM highlights`).Scan(&stored))
	require.Equal(t, 1, stored, "only the fixture's Highlight is stored")

	f.store.SetHighlightResolutionEnqueuer(EnqueueHighlightResolutionTx)
	_, err = f.store.RecordHighlights(f.ctx, f.owner, f.device, batch, now)
	require.NoError(t, err)
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM highlights`).Scan(&stored))
	require.Equal(t, 2, stored)
	require.Equal(t, 1, f.highlightJobs(t), "the write queued the Book's resolution")
}

func TestPushingALinkedDigestQueuesTheResolutionOfItsHighlights(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM river_job WHERE kind=$1`, (HighlightResolutionArgs{}).Kind())
	require.NoError(t, err)
	failing := func(context.Context, pgx.Tx, string, string) error { return errors.New("queue down") }
	push := domain.KosyncPush{Document: "abc123", Progress: "10", Percentage: 0.1, Device: "Palma", DeviceID: "palma"}

	f.store.SetHighlightResolutionEnqueuer(failing)
	require.Error(t, f.store.RecordKosyncPush(f.ctx, f.owner, f.device, push, time.Unix(1790001000, 0)), "the push and its queueing are one transaction")

	f.store.SetHighlightResolutionEnqueuer(EnqueueHighlightResolutionTx)
	require.NoError(t, f.store.RecordKosyncPush(f.ctx, f.owner, f.device, push, time.Unix(1790001000, 0)))
	require.Equal(t, 1, f.highlightJobs(t))
}

func TestHighlightResolutionJobResolvesTheBooksHighlightsAndRepeatsHarmlessly(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)
	worker := &HighlightResolutionWorker{Store: f.store}
	job := &river.Job[HighlightResolutionArgs]{Args: HighlightResolutionArgs{OwnerID: f.owner, BookID: f.book}}
	require.Zero(t, f.highlightResolutions(t))

	require.NoError(t, worker.Work(f.ctx, job))
	require.NoError(t, worker.Work(f.ctx, job), "a retry changes nothing")

	require.Equal(t, 1, f.highlightResolutions(t))
}

func TestMissingHighlightResolutionsAreQueuedAtStartup(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM river_job WHERE kind=$1`, (HighlightResolutionArgs{}).Kind()) // an enqueue lost to a crash
	require.NoError(t, err)

	require.NoError(t, f.service.EnqueueMissingHighlightResolutions(f.ctx))
	require.NoError(t, f.service.EnqueueMissingHighlightResolutions(f.ctx))

	require.Equal(t, 1, f.highlightJobs(t), "a Book with an untried Highlight is queued once")
}

func TestNothingIsQueuedAtStartupOnceTheHighlightsAreResolved(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)
	require.NoError(t, (&HighlightResolutionWorker{Store: f.store}).Work(f.ctx, &river.Job[HighlightResolutionArgs]{Args: HighlightResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	_, err := f.pool.Exec(f.ctx, `DELETE FROM river_job WHERE kind=$1`, (HighlightResolutionArgs{}).Kind())
	require.NoError(t, err)

	require.NoError(t, f.service.EnqueueMissingHighlightResolutions(f.ctx))

	require.Zero(t, f.highlightJobs(t), "nothing is missing once they are resolved")
}

// highlightState is the fixture Highlight's resolution: its run, reason, and the
// sentence ordinals it covers.
func (f *idiomCountFixture) highlightState(t *testing.T) (run, reason string, sentences int) {
	t.Helper()
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT coalesce(analysis_run_id::text,''), coalesce(reason,'') FROM highlight_resolutions`).Scan(&run, &reason))
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM highlight_sentences`).Scan(&sentences))
	return run, reason, sentences
}

// analyseText gives the fixture's unit the text and one analysed sentence over it.
func (f *idiomCountFixture) analyseText(t *testing.T, run, corpus, text string) {
	t.Helper()
	// The seeded unit holds placeholder text: replace it, as the immutable guard allows for a test.
	tx, err := f.pool.Begin(f.ctx)
	require.NoError(t, err)
	_, err = tx.Exec(f.ctx, `ALTER TABLE source_material_units DISABLE TRIGGER source_material_units_immutable`)
	require.NoError(t, err)
	_, err = tx.Exec(f.ctx, `UPDATE source_material_units SET text=$3, selected=true WHERE owner_id=$1 AND unit_id=$2`, f.owner, f.unit, text)
	require.NoError(t, err)
	_, err = tx.Exec(f.ctx, `ALTER TABLE source_material_units ENABLE TRIGGER source_material_units_immutable`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(f.ctx))
	_, err = f.pool.Exec(f.ctx, `INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset)
		VALUES($1,$2,$3,$4,0,$5,0,$6)`, f.owner, run, corpus, f.unit, text, len([]rune(text)))
	require.NoError(t, err)
}

// reanalyse adds a completed run of the same material with its own corpus and
// publishes it through the real publication path.
func (f *idiomCountFixture) reanalyse(t *testing.T, text string) string {
	t.Helper()
	var newRun, newCorpus string
	require.NoError(t, f.pool.QueryRow(f.ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at)
		SELECT owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,'2','second','completed',now() FROM analysis_runs WHERE owner_id=$1 AND id=$2 RETURNING id::text`, f.owner, f.run).Scan(&newRun))
	require.NoError(t, f.pool.QueryRow(f.ctx, `INSERT INTO corpora(owner_id,source_material_id,artifact_hash,status,analysis_run_id)
		SELECT owner_id,source_material_id,artifact_hash,'complete',$2::uuid FROM corpora WHERE owner_id=$1 AND id=$3 RETURNING id::text`, f.owner, newRun, f.corpus).Scan(&newCorpus))
	_, err := f.pool.Exec(f.ctx, `UPDATE analysis_runs SET corpus_id=$3 WHERE owner_id=$1 AND id=$2`, f.owner, newRun, newCorpus)
	require.NoError(t, err)
	f.analyseText(t, newRun, newCorpus, text)
	var source string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT source_material_id::text FROM analysis_runs WHERE id=$1`, newRun).Scan(&source))
	require.NoError(t, (&Worker{Clock: fixedTriggerClock, store: f.store}).publishCompletedRun(f.ctx, JobArgs{OwnerID: f.owner, SourceMaterialID: source, RunID: newRun, Language: "de"}, 0))
	return newRun
}

func TestPublishingAnAnalysisQueuesTheResolutionOfHighlightsThatArrivedFirst(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)
	// The job runs before any analysis exists and records that.
	require.NoError(t, (&HighlightResolutionWorker{Store: f.store}).Work(f.ctx, &river.Job[HighlightResolutionArgs]{Args: HighlightResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	_, reason, _ := f.highlightState(t)
	require.Equal(t, "no_analysis", reason)
	_, err = f.pool.Exec(f.ctx, `DELETE FROM river_job WHERE kind=$1`, (HighlightResolutionArgs{}).Kind())
	require.NoError(t, err)
	f.analyseText(t, f.run, f.corpus, "Das Haus am See.")

	f.publish(t)

	require.Equal(t, 1, f.highlightJobs(t), "the Highlight that arrived before the analysis is queued by its publication")
	var queue string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT queue FROM river_job WHERE kind=$1`, (HighlightResolutionArgs{}).Kind()).Scan(&queue))
	require.Equal(t, HighlightResolutionQueue, queue)
	require.NoError(t, (&HighlightResolutionWorker{Store: f.store}).Work(f.ctx, &river.Job[HighlightResolutionArgs]{Args: HighlightResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	run, reason, sentences := f.highlightState(t)
	require.Equal(t, f.run, run, "it resolves against the published analysis")
	require.Empty(t, reason)
	require.Equal(t, 1, sentences)
}

func TestPublishingAnAnalysisQueuesNothingForABookWithoutHighlights(t *testing.T) {
	t.Parallel()
	f := newIdiomCountFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)

	f.publish(t)

	require.Zero(t, f.highlightJobs(t))
}

func TestReanalysisMakesHighlightResolutionsStaleAndPublishingItResolvesThemAgain(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)
	f.analyseText(t, f.run, f.corpus, "Das Haus am See.")
	worker := &HighlightResolutionWorker{Store: f.store}
	job := &river.Job[HighlightResolutionArgs]{Args: HighlightResolutionArgs{OwnerID: f.owner, BookID: f.book}}
	require.NoError(t, worker.Work(f.ctx, job))
	run, reason, _ := f.highlightState(t)
	require.Equal(t, f.run, run)
	require.Empty(t, reason, "the Highlight resolved against the first analysis")
	_, err := f.pool.Exec(f.ctx, `DELETE FROM river_job WHERE kind=$1`, (HighlightResolutionArgs{}).Kind())
	require.NoError(t, err)

	newRun := f.reanalyse(t, "Ein Haus im Wald.")

	require.Equal(t, 1, f.highlightJobs(t), "publishing the new analysis queues the Highlight the previous one resolved")
	require.NoError(t, worker.Work(f.ctx, job))
	run, reason, sentences := f.highlightState(t)
	require.Equal(t, newRun, run, "the resolution is made again against the new analysis")
	require.Empty(t, reason)
	require.Equal(t, 1, sentences, "only the new analysis's sentence is covered")
	var old int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM highlight_sentences WHERE analysis_run_id=$1`, f.run).Scan(&old))
	require.Zero(t, old)
}

func TestReanalysisInWhichTheHighlightTextIsGoneLeavesItNotFound(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)
	f.analyseText(t, f.run, f.corpus, "Das Haus am See.")
	worker := &HighlightResolutionWorker{Store: f.store}
	job := &river.Job[HighlightResolutionArgs]{Args: HighlightResolutionArgs{OwnerID: f.owner, BookID: f.book}}
	require.NoError(t, worker.Work(f.ctx, job))

	newRun := f.reanalyse(t, "Ein Baum im Wald.")
	require.NoError(t, worker.Work(f.ctx, job))

	run, reason, sentences := f.highlightState(t)
	require.Equal(t, newRun, run)
	require.Equal(t, "not_found", reason)
	require.Zero(t, sentences, "an old analysis's sentences are not kept")
}

func TestAnAnalysisPublishedWhileTheHighlightsAreBeingResolvedQueuesItsOwnResolution(t *testing.T) {
	t.Parallel()
	f := newHighlightFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)
	f.highlightsSentAgain(t, "abc123")
	_, err = f.pool.Exec(f.ctx, `UPDATE river_job SET state='running',attempted_at=now() WHERE kind=$1`, (HighlightResolutionArgs{}).Kind())
	require.NoError(t, err)

	f.publish(t)

	require.Equal(t, 1, f.highlightJobs(t), "the running job, which stores nothing once the analysis changes, does not absorb the new analysis's resolution")
}

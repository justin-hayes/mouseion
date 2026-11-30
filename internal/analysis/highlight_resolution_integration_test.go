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
	f := newHighlightFixture(t)

	f.highlightsSentAgain(t, "def456")

	require.Zero(t, f.highlightJobs(t), "a digest linked to no Book queues nothing")
}

func TestAnEditedHighlightIsQueuedAgainAfterItWasResolved(t *testing.T) {
	f := newHighlightFixture(t)
	require.NoError(t, (&HighlightResolutionWorker{Pool: f.pool}).Work(f.ctx, &river.Job[HighlightResolutionArgs]{Args: HighlightResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	_, err := f.pool.Exec(f.ctx, `UPDATE river_job SET state='completed',finalized_at=now() WHERE kind=$1`, (HighlightResolutionArgs{}).Kind())
	require.NoError(t, err)
	require.Zero(t, f.highlightJobs(t))

	f.highlightsSentAgain(t, "abc123")

	require.Zero(t, f.highlightResolutions(t), "the upsert cleared the resolution")
	require.Equal(t, 1, f.highlightJobs(t), "and queued the Book again")
}

func TestHighlightsAreStoredAndTheirResolutionQueuedInOneTransaction(t *testing.T) {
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
	f := newHighlightFixture(t)
	worker := &HighlightResolutionWorker{Pool: f.pool}
	job := &river.Job[HighlightResolutionArgs]{Args: HighlightResolutionArgs{OwnerID: f.owner, BookID: f.book}}
	require.Zero(t, f.highlightResolutions(t))

	require.NoError(t, worker.Work(f.ctx, job))
	require.NoError(t, worker.Work(f.ctx, job), "a retry changes nothing")

	require.Equal(t, 1, f.highlightResolutions(t))
}

func TestMissingHighlightResolutionsAreQueuedAtStartup(t *testing.T) {
	f := newHighlightFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM river_job WHERE kind=$1`, (HighlightResolutionArgs{}).Kind()) // an enqueue lost to a crash
	require.NoError(t, err)

	require.NoError(t, f.service.EnqueueMissingHighlightResolutions(f.ctx))
	require.NoError(t, f.service.EnqueueMissingHighlightResolutions(f.ctx))

	require.Equal(t, 1, f.highlightJobs(t), "a Book with an untried Highlight is queued once")
}

func TestNothingIsQueuedAtStartupOnceTheHighlightsAreResolved(t *testing.T) {
	f := newHighlightFixture(t)
	require.NoError(t, (&HighlightResolutionWorker{Pool: f.pool}).Work(f.ctx, &river.Job[HighlightResolutionArgs]{Args: HighlightResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	_, err := f.pool.Exec(f.ctx, `DELETE FROM river_job WHERE kind=$1`, (HighlightResolutionArgs{}).Kind())
	require.NoError(t, err)

	require.NoError(t, f.service.EnqueueMissingHighlightResolutions(f.ctx))

	require.Zero(t, f.highlightJobs(t), "nothing is missing once they are resolved")
}

//go:build integration

package analysis

import (
	"testing"
	"time"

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

func TestUnlinkingClearsLookupResolutionsAndRelinkingResolvesThemAgain(t *testing.T) {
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

	_, err = f.pool.Exec(f.ctx, `INSERT INTO document_links(owner_id,document_digest,book_id,how) VALUES($1,'abc123',$2,'confirmed')`, f.owner, f.book)
	require.NoError(t, err)
	require.NoError(t, f.service.EnqueueLookupResolution(f.ctx, f.owner, []string{"abc123"}))
	require.Equal(t, 1, f.lookupJobs(t), "linking the digest again queues the Book's resolution")

	resolve(f.book)

	var current string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book).Scan(&current))
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT analysis_run_id::text FROM lookup_resolutions`).Scan(&run))
	require.NotNil(t, run)
	require.Equal(t, current, *run, "it resolves against the Book's analysis again")
}

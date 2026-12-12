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

// lookupFixture is the Book of an idiom count fixture with one Lookup of a
// digest linked to it, the plugin's Device having sent it.
func newLookupFixture(t *testing.T) *idiomCountFixture {
	t.Helper()
	f := newIdiomCountFixture(t)
	device, err := f.store.CreateDevice(f.ctx, f.owner, "Palma", "palma-lookups", "hash")
	require.NoError(t, err)
	f.device = device.ID
	f.store.SetLookupResolutionEnqueuer(EnqueueLookupResolutionTx)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO document_links(owner_id,document_digest,book_id,how) VALUES($1,'abc123',$2,'automatic')`, f.owner, f.book)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO lookups(owner_id,document_digest,device_id,word,selection,context_before,context_after,looked_up_at) VALUES($1,'abc123',$2,'Haus','Haus','das','am See',$3)`, f.owner, device.ID, time.Unix(1790000000, 0))
	require.NoError(t, err)
	return f
}

// lookupSentAgain is the plugin sending the fixture's Lookup of the digest again:
// a duplicate stores nothing, but the write queues the digest's Book's pending
// resolution in its own transaction.
func (f *idiomCountFixture) lookupSentAgain(t *testing.T, digest string) {
	t.Helper()
	batch := domain.LookupBatch{Lookups: []domain.Lookup{{Digest: digest, Word: "Haus", Selection: "Haus", ContextBefore: "das", ContextAfter: "am See", LookedUpAt: time.Unix(1790000000, 0)}}}
	_, err := f.store.RecordLookups(f.ctx, f.owner, f.device, batch, time.Unix(1790000100, 0))
	require.NoError(t, err)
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
	t.Parallel()
	f := newLookupFixture(t)

	f.lookupSentAgain(t, "abc123")
	f.lookupSentAgain(t, "abc123")

	require.Equal(t, 1, f.lookupJobs(t), "a waiting resolution absorbs the next one")
	var queue string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT queue FROM river_job WHERE kind=$1`, (LookupResolutionArgs{}).Kind()).Scan(&queue))
	require.Equal(t, LookupResolutionQueue, queue)
	require.NotEqual(t, Queue, queue, "it never holds up analysis")
}

func TestLookupResolutionIsNotQueuedForADigestWithNoBookOrNothingToResolve(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)

	f.lookupSentAgain(t, "def456")
	require.Zero(t, f.lookupJobs(t), "a digest linked to no Book queues nothing")

	require.NoError(t, (&LookupResolutionWorker{Clock: fixedTriggerClock, Store: f.store}).Work(f.ctx, &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	f.lookupSentAgain(t, "abc123")
	require.Zero(t, f.lookupJobs(t), "a Lookup whose document is resolved queues nothing")
}

func TestLookupsAreStoredAndTheirResolutionQueuedInOneTransaction(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)
	batch := domain.LookupBatch{Lookups: []domain.Lookup{{Digest: "abc123", Word: "Baum", ContextBefore: "ein", LookedUpAt: time.Unix(1790000500, 0)}}}
	failing := func(context.Context, pgx.Tx, string, string) error { return errors.New("queue down") }
	f.store.SetLookupResolutionEnqueuer(failing)

	_, err := f.store.RecordLookups(f.ctx, f.owner, f.device, batch, time.Unix(1790000600, 0))

	require.Error(t, err, "a Lookup whose resolution cannot be queued is not stored")
	var stored int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM lookups`).Scan(&stored))
	require.Equal(t, 1, stored, "only the fixture's Lookup is stored")

	f.store.SetLookupResolutionEnqueuer(EnqueueLookupResolutionTx)
	_, err = f.store.RecordLookups(f.ctx, f.owner, f.device, batch, time.Unix(1790000600, 0))
	require.NoError(t, err)
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM lookups`).Scan(&stored))
	require.Equal(t, 2, stored)
	require.Equal(t, 1, f.lookupJobs(t), "the write queued the Book's resolution")
}

func TestPushingALinkedDigestQueuesTheResolutionOfItsLookups(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM river_job WHERE kind=$1`, (LookupResolutionArgs{}).Kind())
	require.NoError(t, err)
	failing := func(context.Context, pgx.Tx, string, string) error { return errors.New("queue down") }
	push := domain.KosyncPush{Document: "abc123", Progress: "10", Percentage: 0.1, Device: "Palma", DeviceID: "palma"}

	f.store.SetLookupResolutionEnqueuer(failing)
	require.Error(t, f.store.RecordKosyncPush(f.ctx, f.owner, f.device, push, time.Unix(1790001000, 0)), "the push and its queueing are one transaction")
	_, err = f.store.KosyncProgress(f.ctx, f.owner, "abc123")
	require.ErrorIs(t, err, domain.ErrNotFound)

	f.store.SetLookupResolutionEnqueuer(EnqueueLookupResolutionTx)
	require.NoError(t, f.store.RecordKosyncPush(f.ctx, f.owner, f.device, push, time.Unix(1790001000, 0)))
	require.Equal(t, 1, f.lookupJobs(t))
}

func TestLookupResolutionJobResolvesTheBooksLookupsAndRepeatsHarmlessly(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)
	worker := &LookupResolutionWorker{Clock: fixedTriggerClock, Store: f.store}
	job := &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: f.book}}
	require.Zero(t, f.resolutions(t))

	require.NoError(t, worker.Work(f.ctx, job))
	require.NoError(t, worker.Work(f.ctx, job), "a retry changes nothing")

	require.Equal(t, 1, f.resolutions(t))
}

func TestMissingLookupResolutionsAreQueuedAtStartup(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM river_job WHERE kind=$1`, (LookupResolutionArgs{}).Kind()) // an enqueue lost to a crash
	require.NoError(t, err)

	require.NoError(t, f.service.EnqueueMissingLookupResolutions(f.ctx))
	require.NoError(t, f.service.EnqueueMissingLookupResolutions(f.ctx))

	require.Equal(t, 1, f.lookupJobs(t), "a Book with an untried Lookup is queued once")
	require.NoError(t, (&LookupResolutionWorker{Clock: fixedTriggerClock, Store: f.store}).Work(f.ctx, &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	_, err = f.pool.Exec(f.ctx, `UPDATE river_job SET state='completed',finalized_at=now() WHERE kind=$1`, (LookupResolutionArgs{}).Kind())
	require.NoError(t, err)
	require.NoError(t, f.service.EnqueueMissingLookupResolutions(f.ctx))
	require.Zero(t, f.lookupJobs(t), "nothing is missing once they are resolved")
}

// publish republishes the fixture's run through the real publication path.
func (f *idiomCountFixture) publish(t *testing.T) {
	t.Helper()
	var source string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT source_material_id::text FROM analysis_runs WHERE owner_id=$1 AND id=$2`, f.owner, f.run).Scan(&source))
	require.NoError(t, (&Worker{Clock: fixedTriggerClock, store: f.store}).publishCompletedRun(f.ctx, JobArgs{OwnerID: f.owner, SourceMaterialID: source, RunID: f.run, Language: "de"}, 0))
}

func TestPublishingAnAnalysisQueuesTheResolutionOfLookupsThatArrivedFirst(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)
	require.Zero(t, f.lookupJobs(t))

	f.publish(t)

	require.Equal(t, 1, f.lookupJobs(t), "the Lookup that arrived before the analysis is queued by its publication")
	var queue string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT queue FROM river_job WHERE kind=$1`, (LookupResolutionArgs{}).Kind()).Scan(&queue))
	require.Equal(t, LookupResolutionQueue, queue)
	require.NoError(t, (&LookupResolutionWorker{Clock: fixedTriggerClock, Store: f.store}).Work(f.ctx, &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	var run string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT analysis_run_id::text FROM lookup_resolutions`).Scan(&run))
	require.Equal(t, f.run, run, "it resolves against the published analysis")
}

func TestPublishingAnAnalysisQueuesNothingForABookWithoutLookups(t *testing.T) {
	t.Parallel()
	f := newIdiomCountFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)

	f.publish(t)

	require.Zero(t, f.lookupJobs(t))
}

func TestReanalysisMakesResolutionsStaleAndPublishingItResolvesThemAgain(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)
	worker := &LookupResolutionWorker{Clock: fixedTriggerClock, Store: f.store}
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
	require.NoError(t, (&Worker{Clock: fixedTriggerClock, store: f.store}).publishCompletedRun(f.ctx, JobArgs{OwnerID: f.owner, SourceMaterialID: source, RunID: newRun, Language: "de"}, 0))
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
	t.Parallel()
	f := newLookupFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)
	f.lookupSentAgain(t, "abc123")
	_, err = f.pool.Exec(f.ctx, `UPDATE river_job SET state='running',attempted_at=now() WHERE kind=$1`, (LookupResolutionArgs{}).Kind())
	require.NoError(t, err)

	f.publish(t)

	require.Equal(t, 1, f.lookupJobs(t), "the running job, which stores nothing once the analysis changes, does not absorb the new analysis's resolution")
}

func TestUnlinkingClearsLookupResolutionsAndRelinkingToAnotherBookResolvesThemThere(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)
	_, err := f.pool.Exec(f.ctx, `UPDATE document_links SET how='confirmed' WHERE owner_id=$1 AND document_digest='abc123'`, f.owner)
	require.NoError(t, err)
	resolve := func(book string) {
		require.NoError(t, (&LookupResolutionWorker{Clock: fixedTriggerClock, Store: f.store}).Work(f.ctx, &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: book}}))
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
	f.relink(t, other)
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

func TestRelinkingAnUnlinkedDigestToABookWithoutAnalysisQueuesItAndSaysWhyItIsNotResolved(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)
	_, err := f.pool.Exec(f.ctx, `UPDATE document_links SET how='confirmed' WHERE owner_id=$1 AND document_digest='abc123'`, f.owner)
	require.NoError(t, err)
	worker := &LookupResolutionWorker{Clock: fixedTriggerClock, Store: f.store}
	require.NoError(t, worker.Work(f.ctx, &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: f.book}}))
	require.NoError(t, f.store.UnlinkDocument(f.ctx, f.owner, f.book, "abc123"))
	other := f.unanalysedBook(t)

	f.relink(t, other)

	var queued int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM river_job WHERE kind=$1 AND args->>'book_id'=$2`, (LookupResolutionArgs{}).Kind(), other).Scan(&queued))
	require.Equal(t, 1, queued, "the unlinked Lookup has no run, as the Book has none, and is still queued")
	require.NoError(t, worker.Work(f.ctx, &river.Job[LookupResolutionArgs]{Args: LookupResolutionArgs{OwnerID: f.owner, BookID: other}}))
	page, err := f.store.BookLookups(f.ctx, f.owner, other, 0, 10)
	require.NoError(t, err)
	require.Len(t, page.Lookups, 1)
	require.Equal(t, domain.LookupResolution{Tried: true, Reason: domain.LookupNoAnalysis}, page.Lookups[0].Resolution)
}

func TestALookupUnresolvedForWantOfTextIsNotSaidToNeedTheTextOnceTheBookHasIt(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)
	_, err := f.pool.Exec(f.ctx, `UPDATE document_links SET how='confirmed' WHERE owner_id=$1 AND document_digest='abc123'`, f.owner)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO lookup_resolutions(lookup_id, reason) SELECT id, 'no_text' FROM lookups`)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)

	page, err := f.store.BookLookups(f.ctx, f.owner, f.book, 0, 10)

	require.NoError(t, err)
	require.Len(t, page.Lookups, 1)
	require.Equal(t, domain.LookupResolution{Tried: true, Reason: domain.LookupNoAnalysis}, page.Lookups[0].Resolution, "the Book has its text now")
}

// relink links the unlinked digest to the Book as the learner does, from the
// Unlinked documents list.
func (f *idiomCountFixture) relink(t *testing.T, book string) {
	t.Helper()
	push := domain.KosyncPush{Document: "abc123", Progress: "10", Percentage: 0.1, Device: "Palma", DeviceID: "palma"}
	require.NoError(t, f.store.RecordKosyncPush(f.ctx, f.owner, f.device, push, time.Unix(1790002000, 0)))
	require.NoError(t, f.store.LinkUnlinkedDocument(f.ctx, f.owner, "abc123", book))
}

// unanalysedBook makes another Book of the owner with text and no analysis.
func (f *idiomCountFixture) unanalysedBook(t *testing.T) string {
	t.Helper()
	book, err := f.store.CreateBook(f.ctx, domain.Book{OwnerID: f.owner, Title: "Third", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
	require.NoError(t, err)
	source, err := putAnalysisSource(f.ctx, f.store, f.owner, "third-book", book.Title, "Guten Morgen.", "sha256:third-book")
	require.NoError(t, err)
	require.NoError(t, f.store.LinkSourceToBook(f.ctx, f.owner, book.ID, source.ID))
	return book.ID
}

// A Lookup of a word inside a person entity has no word to open until a Lemma
// correction restores it (ADR 0148 decision 5).
func TestALookupInAPersonEntityHasNoWordUntilALemmaCorrection(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)
	f.sentence(t, "das", "Haus", "am", "See")
	_, err := f.pool.Exec(f.ctx, `INSERT INTO lookup_resolutions(lookup_id,analysis_run_id,unit_id,span_start,span_end,sentence_ordinal,token_ordinal)
		SELECT id,$2,$3,10,15,0,1 FROM lookups WHERE owner_id=$1`, f.owner, f.run, f.unit)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO corpus_named_entities(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,type)
		VALUES($1,$2,$3,0,1,1,'person')`, f.owner, f.run, f.corpus)
	require.NoError(t, err)

	page, err := f.store.BookLookups(f.ctx, f.owner, f.book, 0, 10)
	require.NoError(t, err)
	require.Empty(t, page.Lookups, "a resolved person name is not listed until it is a word")

	_, err = f.pool.Exec(f.ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,10,15,'rose','german','1',false)`, f.owner, f.book, f.corpus, f.run, f.unit)
	require.NoError(t, err)
	page, err = f.store.BookLookups(f.ctx, f.owner, f.book, 0, 10)
	require.NoError(t, err)
	require.Len(t, page.Lookups, 1, "a Lemma correction restores the word")
	require.NotNil(t, page.Lookups[0].Resolution.Identity)
	require.Equal(t, "rose", page.Lookups[0].Resolution.Identity.CanonicalLemma)
}

// A Multiword Lookup is listed while one of its words is a word, and is left
// out when none is.
func TestAMultiwordLookupIsListedOnlyWhileOneOfItsWordsIsAWord(t *testing.T) {
	t.Parallel()
	f := newLookupFixture(t)
	f.sentence(t, "das", "Haus", "am", "See")
	// "Haus am" is one Multiword token over the two words, as a contraction's
	// expansion is.
	_, err := f.pool.Exec(f.ctx, `INSERT INTO corpus_multiword_tokens(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,written_form,start_offset,end_offset)
		VALUES($1,$2,$3,0,1,2,'Haus am',10,25)`, f.owner, f.run, f.corpus)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO lookup_resolutions(lookup_id,analysis_run_id,unit_id,span_start,span_end,sentence_ordinal,token_ordinal)
		SELECT id,$2,$3,10,15,0,1 FROM lookups WHERE owner_id=$1`, f.owner, f.run, f.unit)
	require.NoError(t, err)
	exclude := func(start, end int64) {
		t.Helper()
		_, err := f.pool.Exec(f.ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
			VALUES($1,$2,$3,$4,$5,$6,$7,NULL,NULL,NULL,true)`, f.owner, f.book, f.corpus, f.run, f.unit, start, end)
		require.NoError(t, err)
	}

	page, err := f.store.BookLookups(f.ctx, f.owner, f.book, 0, 10)
	require.NoError(t, err)
	require.Len(t, page.Lookups, 1)
	require.Len(t, page.Lookups[0].Resolution.Words, 2, "the card names both words")
	require.NotNil(t, page.Lookups[0].Resolution.Words[0].Identity)
	require.NotNil(t, page.Lookups[0].Resolution.Words[1].Identity)

	exclude(20, 25) // "am"
	page, err = f.store.BookLookups(f.ctx, f.owner, f.book, 0, 10)
	require.NoError(t, err)
	require.Len(t, page.Lookups, 1, "one word kept is enough to list it")
	require.NotNil(t, page.Lookups[0].Resolution.Words[0].Identity)
	require.Nil(t, page.Lookups[0].Resolution.Words[1].Identity, "the excluded word is no word")

	exclude(10, 15) // "Haus"
	page, err = f.store.BookLookups(f.ctx, f.owner, f.book, 0, 10)
	require.NoError(t, err)
	require.Empty(t, page.Lookups, "a Multiword with no word kept is left out")
}

// secondAnalysedBook makes another Book of the owner with a current completed
// analysis and returns its ID.
func (f *idiomCountFixture) secondAnalysedBook(t *testing.T) string {
	t.Helper()
	book, err := f.store.CreateBook(f.ctx, domain.Book{OwnerID: f.owner, Title: "Second", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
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

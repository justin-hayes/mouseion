//go:build integration

package persistence_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// anchorDigest is the Document digest the probe Book's revision carries.
const anchorDigest = "0123456789abcdef0123456789abcdef"

// anchorStop is the xpointer the device saved at the end of the KOReader capture.
const anchorStop = "/body/DocFragment[2]/body/p[3]/text()[1].15"

// anchorNow is the fixed time the anchoring worker's clock reports, so a test
// can assert the stored resolved_at instead of racing the wall clock.
var anchorNow = time.Date(2026, time.March, 4, 5, 6, 7, 0, time.UTC)

type anchorFixture struct {
	h      *postgresHarness
	owner  string
	device string
	book   string
	at     time.Time
	// clock is the worker clock every job in the fixture runs at; a test advances
	// it so a rewritten anchor's resolved_at differs from the first run's.
	clock *testutil.ManualClock
}

func newAnchorFixture(t *testing.T) *anchorFixture {
	t.Helper()
	h, ok := newPostgresHarness(t).(*postgresHarness)
	require.True(t, ok)
	h.store.SetPositionAnchorEnqueuer(analysis.EnqueuePositionAnchorsTx)
	book := h.SeedBook(t, h.owner, storecontract.BookSeed{Text: &storecontract.BookTextSeed{DocumentDigest: anchorDigest, EPUB: testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe")}})
	return &anchorFixture{h: h, owner: h.owner, device: h.SeedDevice(t, h.owner, "Palma"), book: book, at: time.Now().UTC().Add(-time.Hour), clock: testutil.NewManualClock(anchorNow)}
}

func (f *anchorFixture) push(t *testing.T, progress string, at time.Time) {
	t.Helper()
	require.NoError(t, f.h.store.RecordKosyncPush(f.h.ctx, f.owner, f.device, domain.KosyncPush{Document: anchorDigest, Progress: progress, Percentage: 0.4, Device: "Palma", DeviceID: "palma-1"}, at))
}

func (f *anchorFixture) jobs(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT count(*) FROM river_job WHERE kind=$1 AND state IN ('available','pending','scheduled','retryable','running') AND args->>'book_id'=$2`, (analysis.PositionAnchorArgs{}).Kind(), f.book).Scan(&n))
	return n
}

func (f *anchorFixture) work(t *testing.T, owner, book string) {
	t.Helper()
	job := &river.Job[analysis.PositionAnchorArgs]{Args: analysis.PositionAnchorArgs{OwnerID: owner, BookID: book}}
	require.NoError(t, analysis.NewPositionAnchorWorker(f.h.store, libraryfile.NewStore(objectstoretest.NewFake(time.Now)), f.clock.Func()).Work(f.h.ctx, job))
}

func (f *anchorFixture) anchors(t *testing.T, owner, book string) int {
	t.Helper()
	count, err := f.h.PositionAnchorCount(owner, book)
	require.NoError(t, err)
	return count
}

func (f *anchorFixture) sentence(t *testing.T) *domain.PositionSentence {
	t.Helper()
	detail, err := f.h.store.GetBookDetailWithChapter(f.h.ctx, f.owner, f.book)
	require.NoError(t, err)
	require.NotNil(t, detail.ReadingPosition)
	return detail.ReadingPosition.Sentence
}

func TestAPushQueuesTheAnchoringAndTheJobThenQuotesTheSentenceOnBookDetail(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)

	f.push(t, anchorStop, f.at)

	t.Run("the push queues the Book's anchoring on its queue", func(t *testing.T) {
		require.Equal(t, 1, f.jobs(t))
		var queue string
		require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT queue FROM river_job WHERE kind=$1`, (analysis.PositionAnchorArgs{}).Kind()).Scan(&queue))
		require.Equal(t, analysis.PositionAnchorQueue, queue)
	})
	t.Run("the push returns before anything is located", func(t *testing.T) {
		require.Zero(t, f.anchors(t, f.owner, f.book))
		require.Nil(t, f.sentence(t), "until the job has run, Book detail shows only the chapter")
	})

	f.work(t, f.owner, f.book)

	sentence := f.sentence(t)
	require.NotNil(t, sentence)
	t.Run("the job quotes the sentence the position is in", func(t *testing.T) {
		require.Contains(t, sentence.Text, "[P7] Meine Töchter sollen dich war")
	})
	t.Run("at exact precision", func(t *testing.T) {
		require.Equal(t, domain.PositionPrecisionExact, sentence.Precision)
	})
}

// pushedBeforeLinked is a fixture whose digest was pushed while no Book carried
// it, so it is Unlinked; the probe Book is seeded afterwards.
func pushedBeforeLinked(t *testing.T) *anchorFixture {
	t.Helper()
	h, ok := newPostgresHarness(t).(*postgresHarness)
	require.True(t, ok)
	h.store.SetPositionAnchorEnqueuer(analysis.EnqueuePositionAnchorsTx)
	f := &anchorFixture{h: h, owner: h.owner, device: h.SeedDevice(t, h.owner, "Palma"), at: time.Now().UTC().Add(-time.Hour), clock: testutil.NewManualClock(anchorNow)}
	f.push(t, anchorStop, f.at)
	f.book = h.SeedBook(t, h.owner, storecontract.BookSeed{Text: &storecontract.BookTextSeed{DocumentDigest: anchorDigest, EPUB: testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe")}})
	return f
}

func TestAConfirmedLinkQueuesTheAnchoringAndTheLinkTimeReportGetsItsSentence(t *testing.T) {
	t.Parallel()
	f := pushedBeforeLinked(t)
	require.Zero(t, f.jobs(t), "an Unlinked push has no Book to anchor")

	require.NoError(t, f.h.store.LinkUnlinkedDocument(f.h.ctx, f.owner, anchorDigest, f.book))

	assert.Equal(t, 1, f.jobs(t))
	f.work(t, f.owner, f.book)
	sentence := f.sentence(t)
	require.NotNil(t, sentence)
	assert.Contains(t, sentence.Text, "[P7] Meine Töchter sollen dich war")
}

func TestResolvingAnAmbiguousDigestQueuesTheAnchoringOfTheChosenBook(t *testing.T) {
	t.Parallel()
	f := pushedBeforeLinked(t)
	other := f.h.SeedBook(t, f.owner, storecontract.BookSeed{Text: &storecontract.BookTextSeed{DocumentDigest: anchorDigest, EPUB: testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe")}})

	require.NoError(t, f.h.store.ResolveAmbiguousDocument(f.h.ctx, f.owner, anchorDigest, f.book))

	assert.Equal(t, 1, f.jobs(t), "the chosen Book's anchoring is queued")
	var elsewhere int
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT count(*) FROM river_job WHERE kind=$1 AND args->>'book_id'=$2`, (analysis.PositionAnchorArgs{}).Kind(), other).Scan(&elsewhere))
	assert.Zero(t, elsewhere)
	f.work(t, f.owner, f.book)
	require.NotNil(t, f.sentence(t))
}

func TestALinkToADifferentFileGetsNoSentence(t *testing.T) {
	t.Parallel()
	f := pushedBeforeLinked(t)
	different := f.h.SeedBook(t, f.owner, storecontract.BookSeed{Text: &storecontract.BookTextSeed{DocumentDigest: "ffffffffffffffffffffffffffffffff", EPUB: testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe")}})
	require.NoError(t, f.h.store.LinkUnlinkedDocument(f.h.ctx, f.owner, anchorDigest, different))

	var queued int
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT count(*) FROM river_job WHERE kind=$1 AND args->>'book_id'=$2`, (analysis.PositionAnchorArgs{}).Kind(), different).Scan(&queued))
	require.Zero(t, queued, "the report is for another file, so nothing waits to be anchored")
	f.work(t, f.owner, different)

	assert.Zero(t, f.anchors(t, f.owner, different))
	detail, err := f.h.store.GetBookDetailWithChapter(f.h.ctx, f.owner, different)
	require.NoError(t, err)
	require.NotNil(t, detail.ReadingPosition)
	assert.Nil(t, detail.ReadingPosition.Sentence)
}

func TestPluginRegistrationThatLinksAPushedDigestQueuesTheAnchoring(t *testing.T) {
	t.Parallel()
	for name, register := range map[string]func(f *anchorFixture) error{
		"lookups": func(f *anchorFixture) error {
			_, err := f.h.store.RecordLookups(f.h.ctx, f.owner, f.device, domain.LookupBatch{Documents: []domain.PluginDocument{{Digest: anchorDigest}}}, f.at)
			return err
		},
		"highlights": func(f *anchorFixture) error {
			_, err := f.h.store.RecordHighlights(f.h.ctx, f.owner, f.device, domain.HighlightBatch{Documents: []domain.PluginDocument{{Digest: anchorDigest}}}, f.at)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := pushedBeforeLinked(t)

			require.NoError(t, register(f))

			assert.Equal(t, 1, f.jobs(t))
			f.work(t, f.owner, f.book)
			require.NotNil(t, f.sentence(t))
		})
	}
}

func TestPluginRegistrationOfADigestNeverPushedQueuesNothing(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)

	_, err := f.h.store.RecordLookups(f.h.ctx, f.owner, f.device, domain.LookupBatch{Documents: []domain.PluginDocument{{Digest: anchorDigest}}}, f.at)

	require.NoError(t, err)
	assert.Zero(t, f.jobs(t), "no push, so no report to anchor")
}

func TestAConfirmedLinkThatFailsToQueueTheAnchoringIsNotStored(t *testing.T) {
	t.Parallel()
	f := pushedBeforeLinked(t)
	f.h.store.SetPositionAnchorEnqueuer(func(context.Context, pgx.Tx, string, string, bool) error { return errors.New("queue down") })

	require.Error(t, f.h.store.LinkUnlinkedDocument(f.h.ctx, f.owner, anchorDigest, f.book))

	assert.Zero(t, f.h.PositionReportCount(t, f.owner, f.book), "the link and its job are one transaction")
}

func TestAFallbackPositionQuotesTheSentenceWithItsPrecision(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.push(t, "/body/DocFragment[2]/body/p[3]/blink/text().0", f.at)

	f.work(t, f.owner, f.book)

	sentence := f.sentence(t)
	require.NotNil(t, sentence, "an element anchor names a sentence too")
	t.Run("the sentence is at the start of the element's text", func(t *testing.T) {
		require.Contains(t, sentence.Text, "[P7] Meine Töchter sollen dich war")
	})
	t.Run("at element precision", func(t *testing.T) {
		require.Equal(t, domain.PositionPrecisionElement, sentence.Precision)
	})
}

func TestAnchoringIsIdempotentAndRetrySafe(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.push(t, anchorStop, f.at)

	f.work(t, f.owner, f.book)
	first := f.sentence(t)
	f.work(t, f.owner, f.book)
	f.work(t, f.owner, f.book)

	t.Run("anchoring again adds nothing and keeps the sentence", func(t *testing.T) {
		require.Equal(t, 1, f.anchors(t, f.owner, f.book))
		require.Equal(t, first, f.sentence(t))
	})
	f.push(t, anchorStop, f.at.Add(time.Hour))
	t.Run("a report that arrives later queues its own job, since the waiting one may have listed its reports already", func(t *testing.T) {
		require.Equal(t, 2, f.jobs(t))
	})
	f.work(t, f.owner, f.book)
	t.Run("and anchors without touching the first report's anchor", func(t *testing.T) {
		require.Equal(t, 2, f.anchors(t, f.owner, f.book))
	})
}

func TestAPushThatFailsToQueueTheAnchoringIsNotStored(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.h.store.SetPositionAnchorEnqueuer(func(context.Context, pgx.Tx, string, string, bool) error { return errors.New("queue down") })

	require.Error(t, f.h.store.RecordKosyncPush(f.h.ctx, f.owner, f.device, domain.KosyncPush{Document: anchorDigest, Progress: anchorStop, Percentage: 0.4, Device: "Palma", DeviceID: "palma-1"}, f.at))

	assert.Zero(t, f.h.PositionReportCount(t, f.owner, f.book), "the report and its job are one transaction")
}

func TestUnlinkingTheDigestDeletesTheAnchorsOfItsReports(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.push(t, anchorStop, f.at)
	f.work(t, f.owner, f.book)
	require.Equal(t, 1, f.anchors(t, f.owner, f.book))
	_, err := f.h.store.Pool().Exec(f.h.ctx, `UPDATE document_links SET how='confirmed' WHERE owner_id=$1 AND document_digest=$2`, f.owner, anchorDigest)
	require.NoError(t, err)

	require.NoError(t, f.h.store.UnlinkDocument(f.h.ctx, f.owner, f.book, anchorDigest))

	assert.Zero(t, f.anchors(t, f.owner, f.book))
}

func TestThinningAReportDeletesItsAnchor(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.push(t, "/body/DocFragment[1]/body/p[2]/text().0", f.at)
	f.work(t, f.owner, f.book)
	require.Equal(t, 1, f.anchors(t, f.owner, f.book))

	f.push(t, anchorStop, f.at.Add(time.Minute)) // within five minutes: replaces the report

	t.Run("the replacement is the only report", func(t *testing.T) {
		require.Equal(t, 1, f.h.PositionReportCount(t, f.owner, f.book))
	})
	t.Run("the thinned report took its anchor with it", func(t *testing.T) {
		require.Zero(t, f.anchors(t, f.owner, f.book))
	})
}

func TestAnchoringNeverReachesAnotherOwnersBook(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	h := f.h
	otherBook := h.SeedBook(t, h.other, storecontract.BookSeed{Text: &storecontract.BookTextSeed{DocumentDigest: anchorDigest, EPUB: testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe")}})
	otherDevice := h.SeedDevice(t, h.other, "Kindle")
	f.push(t, anchorStop, f.at)
	require.NoError(t, h.store.RecordKosyncPush(h.ctx, h.other, otherDevice, domain.KosyncPush{Document: anchorDigest, Progress: "/body/DocFragment[1]/body/h1/text().0", Percentage: 0.1, Device: "Kindle", DeviceID: "k"}, f.at))

	f.work(t, h.other, f.book)    // the other owner naming this owner's Book
	f.work(t, f.owner, otherBook) // and the reverse
	assert.Zero(t, f.anchors(t, f.owner, f.book))
	assert.Zero(t, f.anchors(t, h.other, otherBook))

	f.work(t, f.owner, f.book)
	assert.Equal(t, 1, f.anchors(t, f.owner, f.book))
	assert.Zero(t, f.anchors(t, h.other, otherBook), "the other owner's report is theirs to anchor")
	detail, err := h.store.GetBookDetailWithChapter(h.ctx, h.other, otherBook)
	require.NoError(t, err)
	assert.Nil(t, detail.ReadingPosition.Sentence)
}

func TestMissingPositionAnchorsAreQueuedAtStartup(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.h.store.SetPositionAnchorEnqueuer(nil)
	f.push(t, anchorStop, f.at)
	require.Zero(t, f.jobs(t))
	service := analysis.NewService(f.h.store.Pool(), mustAnalysisClient(t, f.h))

	require.NoError(t, service.EnqueueMissingPositionAnchors(f.h.ctx))
	require.NoError(t, service.EnqueueMissingPositionAnchors(f.h.ctx))

	assert.Equal(t, 1, f.jobs(t), "a Book with an unanchored report is queued once")
}

// mustAnalysisClient builds the analysis client the startup catch-up tests
// queue through. Position anchoring and Read span placement need the Library
// file volume for a generated classical file, so they are registered on the
// worker set rather than by NewClient.
func mustAnalysisClient(t *testing.T, h *postgresHarness) *river.Client[pgx.Tx] {
	t.Helper()
	workers := river.NewWorkers()
	files := libraryfile.NewStore(objectstoretest.NewFake(time.Now))
	analysis.AddPositionAnchorWorker(workers, h.store, files, time.Now)
	analysis.AddReadSpanPlacementWorker(workers, h.store, files, time.Now)
	client, err := analysis.NewClient(h.store.Pool(), h.store, &analyzertest.Fake{}, analyzertest.ReadyDepparseCapabilityProvider(), time.Now, workers)
	require.NoError(t, err)
	return client
}

func (f *anchorFixture) anchorRun(t *testing.T) string {
	t.Helper()
	var run string
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT a.analysis_run_id::text FROM reading_position_anchors a JOIN reading_position_reports r ON r.id=a.report_id WHERE r.book_id=$1`, f.book).Scan(&run))
	return run
}

func (f *anchorFixture) currentRun(t *testing.T) string {
	t.Helper()
	var run string
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE book_id=$1`, f.book).Scan(&run))
	return run
}

func TestReanalysisMakesAnAnchorStaleAndTheJobResolvesItAgainstTheNewAnalysis(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.push(t, anchorStop, f.at)
	f.work(t, f.owner, f.book)
	first := f.anchorRun(t)
	require.NotNil(t, f.sentence(t))

	f.h.SeedBookAnalysis(t, f.owner, f.book)

	require.NotEqual(t, first, f.currentRun(t))
	assert.Nil(t, f.sentence(t), "the anchor is for the earlier analysis, so only the chapter is shown")
	f.work(t, f.owner, f.book)
	assert.Equal(t, f.currentRun(t), f.anchorRun(t), "the anchor was resolved again, not added")
	assert.Equal(t, 1, f.anchors(t, f.owner, f.book))
	sentence := f.sentence(t)
	require.NotNil(t, sentence)
	assert.Contains(t, sentence.Text, "[P7] Meine Töchter sollen dich war")
	assert.Equal(t, domain.PositionPrecisionExact, sentence.Precision)
}

func TestResolvingAStaleAnchorAgainIsIdempotent(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.push(t, anchorStop, f.at)
	f.work(t, f.owner, f.book)
	f.h.SeedBookAnalysis(t, f.owner, f.book)

	f.work(t, f.owner, f.book)
	var resolved time.Time
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT resolved_at FROM reading_position_anchors`).Scan(&resolved))
	assert.Equal(t, anchorNow, resolved.UTC(), "the anchor is stamped at the worker's clock")
	f.clock.Advance(time.Hour)
	f.work(t, f.owner, f.book)
	f.work(t, f.owner, f.book)

	var again time.Time
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT resolved_at FROM reading_position_anchors`).Scan(&again))
	assert.Equal(t, resolved, again, "a retry leaves the current anchor alone")
	assert.Equal(t, 1, f.anchors(t, f.owner, f.book))
	assert.NotNil(t, f.sentence(t))
}

func TestReanalysisOfAnotherContentRevisionGivesNoSentence(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.push(t, anchorStop, f.at)
	f.work(t, f.owner, f.book)
	first := f.anchorRun(t)
	f.replaceRevision(t)

	f.work(t, f.owner, f.book)

	assert.Nil(t, f.sentence(t))
	assert.Equal(t, first, f.anchorRun(t), "no unit for the new revision, so the old anchor is left stale")
}

func TestMissingPositionAnchorsAtStartupIncludeStaleOnes(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.h.store.SetPositionAnchorEnqueuer(nil)
	f.push(t, anchorStop, f.at)
	f.work(t, f.owner, f.book)
	service := analysis.NewService(f.h.store.Pool(), mustAnalysisClient(t, f.h))
	require.NoError(t, service.EnqueueMissingPositionAnchors(f.h.ctx))
	require.Zero(t, f.jobs(t), "an anchored report queues nothing")

	f.h.SeedBookAnalysis(t, f.owner, f.book)
	require.NoError(t, service.EnqueueMissingPositionAnchors(f.h.ctx))

	assert.Equal(t, 1, f.jobs(t), "the report whose anchor is stale is queued")
}

// replaceRevision analyses the Book again over another content revision, one
// that no longer carries the Document digest the device reported.
func (f *anchorFixture) replaceRevision(t *testing.T) {
	t.Helper()
	pool, ctx := f.h.store.Pool(), f.h.ctx
	var source, run, revision string
	require.NoError(t, pool.QueryRow(ctx, `SELECT source_material_id::text, analysis_run_id::text FROM book_current_analyses WHERE book_id=$1`, f.book).Scan(&source, &run))
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO source_content_revisions(owner_id,source_material_id,digest_version,content_digest,content,content_object_key,full_text,document_digest)
		SELECT owner_id,source_material_id,0,'legacy:replaced',content,content_object_key,full_text,'fedcba9876543210fedcba9876543210' FROM source_content_revisions
		WHERE owner_id=$1 AND revision_id=(SELECT content_revision_id FROM analysis_runs WHERE id=$2) RETURNING revision_id::text`, f.owner, run).Scan(&revision))
	f.h.exec(t, `UPDATE source_materials SET current_content_revision_id=$3 WHERE owner_id=$1 AND id=$2`, f.owner, source, revision)
	f.h.exec(t, `UPDATE analysis_runs SET content_revision_id=$3 WHERE owner_id=$1 AND id=$2`, f.owner, run, revision)
	f.h.SeedBookAnalysis(t, f.owner, f.book)
}

func TestAnchoringDeletesTheStaleAnchorOfAReportThatNamesNoUnitAnymore(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.push(t, anchorStop, f.at)
	f.work(t, f.owner, f.book)
	require.Equal(t, 1, f.anchors(t, f.owner, f.book))
	f.h.SeedBookAnalysis(t, f.owner, f.book)
	_, err := f.h.store.Pool().Exec(f.h.ctx, `UPDATE reading_position_reports SET progress = '/body/DocFragment[3]/body/p[1]/text().0' WHERE owner_id = $1 AND book_id = $2`, f.owner, f.book) // the non-linear item has no unit
	require.NoError(t, err)

	f.work(t, f.owner, f.book)

	t.Run("no unit, no anchor", func(t *testing.T) {
		require.Zero(t, f.anchors(t, f.owner, f.book))
	})
	t.Run("only the chapter's refusal shows", func(t *testing.T) {
		require.Nil(t, f.sentence(t))
	})
}

func TestTheAnchorTableRejectsAPlacementWithoutItsOffsetAndOrdinal(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	f.push(t, anchorStop, f.at)
	f.work(t, f.owner, f.book)
	var report int64
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT report_id FROM reading_position_anchors`).Scan(&report))

	for name, set := range map[string]string{
		"an element anchor with no offset":       `UPDATE reading_position_anchors SET precision='element', unit_offset=NULL WHERE report_id=$1`,
		"an exact anchor with no ordinal":        `UPDATE reading_position_anchors SET precision='exact', sentence_ordinal=NULL WHERE report_id=$1`,
		"a unit anchor that still has an offset": `UPDATE reading_position_anchors SET precision='unit' WHERE report_id=$1`,
		"an exact anchor with no offset":         `UPDATE reading_position_anchors SET unit_offset=NULL WHERE report_id=$1`,
	} {
		t.Run(name+" is rejected", func(t *testing.T) {
			_, err := f.h.store.Pool().Exec(f.h.ctx, set, report)
			require.Error(t, err)
		})
	}
}

// TestAReportForASecondAcceptedDigestAnchorsAndAnUnacceptedOneDoesNot pins ADR
// 0149: the revision accepts every digest in its set, so a Library file's
// digest anchors beside the Catalog file's, and a digest outside the set still
// does not.
func TestAReportForASecondAcceptedDigestAnchorsAndAnUnacceptedOneDoesNot(t *testing.T) {
	t.Parallel()
	const catalogDigest, unaccepted = "ffffffffffffffffffffffffffffffff", "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	h, ok := newPostgresHarness(t).(*postgresHarness)
	require.True(t, ok)
	h.store.SetPositionAnchorEnqueuer(analysis.EnqueuePositionAnchorsTx)
	f := &anchorFixture{h: h, owner: h.owner, device: h.SeedDevice(t, h.owner, "Palma"), at: time.Now().UTC().Add(-time.Hour), clock: testutil.NewManualClock(anchorNow)}
	f.book = h.SeedBook(t, h.owner, storecontract.BookSeed{Text: &storecontract.BookTextSeed{
		DocumentDigest: catalogDigest, AcceptedDigests: []string{anchorDigest}, EPUB: testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe"),
	}})
	pushFor := func(digest, progress string, at time.Time) {
		require.NoError(t, h.store.RecordKosyncPush(h.ctx, f.owner, f.device, domain.KosyncPush{Document: digest, Progress: progress, Percentage: 0.4, Device: "Palma", DeviceID: "palma-1"}, at))
	}
	// The unaccepted report comes first, then the first accepted digest, and the
	// second accepted digest is the latest, so Book detail quotes its sentence.
	pushFor(unaccepted, anchorStop, f.at)
	pushFor(catalogDigest, "/body/DocFragment[1]/body/p[2]/text().0", f.at.Add(10*time.Minute))
	pushFor(anchorDigest, anchorStop, f.at.Add(20*time.Minute))
	detail, err := h.store.GetBookDetail(h.ctx, f.owner, f.book)
	require.NoError(t, err)
	linked := map[string]bool{}
	for _, link := range detail.DocumentLinks {
		linked[link.Digest] = true
	}
	for _, digest := range []string{catalogDigest, anchorDigest, unaccepted} {
		if !linked[digest] { // a push links a digest the revision's set holds by itself
			require.NoError(t, h.store.LinkUnlinkedDocument(h.ctx, f.owner, digest, f.book))
		}
	}

	pending, err := sqlcgen.New(h.store.Pool()).CountBookReportsToAnchor(h.ctx, sqlcgen.CountBookReportsToAnchorParams{Owner: f.owner, Book: f.book})
	require.NoError(t, err)
	assert.EqualValues(t, 2, pending.Pending, "the reports for both accepted digests await an anchor, the unaccepted one does not")

	f.work(t, f.owner, f.book)

	sentence := f.sentence(t)
	require.NotNil(t, sentence)
	t.Run("anchors the reports for both accepted digests", func(t *testing.T) {
		require.Equal(t, 2, f.anchors(t, f.owner, f.book))
	})
	t.Run("anchors to the sentence of the report", func(t *testing.T) {
		require.Contains(t, sentence.Text, "[P7] Meine Töchter sollen dich war")
	})
	t.Run("anchors with exact precision", func(t *testing.T) {
		require.Equal(t, domain.PositionPrecisionExact, sentence.Precision)
	})
}

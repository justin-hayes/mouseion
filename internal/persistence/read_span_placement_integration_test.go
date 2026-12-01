//go:build integration

package persistence_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// readSpanDigest is the Document digest the probe Book's revision carries.
	readSpanDigest = "0123456789abcdef0123456789abcdef"
	// readSpanOtherDigest is linked to the Book but not accepted by its
	// current revision, so its span is another file.
	readSpanOtherDigest = "ffffffffffffffffffffffffffffffff"
)

type readSpanFixture struct {
	h      *postgresHarness
	owner  string
	device string
	book   string
	at     time.Time
}

func newReadSpanFixture(t *testing.T) *readSpanFixture {
	t.Helper()
	h, ok := newPostgresHarness(t).(*postgresHarness)
	require.True(t, ok)
	h.store.SetReadSpanPlacementEnqueuer(analysis.EnqueueReadSpanPlacementsTx)
	book := h.SeedBook(t, h.owner, storecontract.BookSeed{Text: &storecontract.BookTextSeed{DocumentDigest: readSpanDigest, EPUB: testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe")}})
	return &readSpanFixture{h: h, owner: h.owner, device: h.SeedDevice(t, h.owner, "Palma"), book: book, at: time.Now().UTC().Add(-time.Hour)}
}

// store records a Read span batch as the plugin sends it. Each span's digest is
// named as one of the batch's documents.
func (f *readSpanFixture) store(t *testing.T, spans ...domain.ReadSpan) {
	t.Helper()
	documents := make([]domain.ReadSpanDocument, 0, len(spans))
	seen := map[string]bool{}
	for _, span := range spans {
		if !seen[span.Digest] {
			seen[span.Digest] = true
			documents = append(documents, domain.ReadSpanDocument{Digest: span.Digest, Title: "Probe", Authors: "Goethe"})
		}
	}
	_, err := f.h.store.RecordReadSpans(f.h.ctx, f.owner, f.device, domain.ReadSpanBatch{Documents: documents, Spans: spans}, f.at)
	require.NoError(t, err)
}

func (f *readSpanFixture) span(digest, start, end string, minute int) domain.ReadSpan {
	return domain.ReadSpan{Digest: digest, StartXPointer: start, EndXPointer: end, Start: f.at.Add(time.Duration(minute) * time.Minute), Duration: 30}
}

func (f *readSpanFixture) jobs(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT count(*) FROM river_job WHERE kind=$1 AND state IN ('available','pending','scheduled','retryable','running') AND args->>'book_id'=$2`, (analysis.ReadSpanPlacementArgs{}).Kind(), f.book).Scan(&n))
	return n
}

func (f *readSpanFixture) work(t *testing.T, owner, book string) {
	t.Helper()
	job := &river.Job[analysis.ReadSpanPlacementArgs]{Args: analysis.ReadSpanPlacementArgs{OwnerID: owner, BookID: book}}
	require.NoError(t, (&analysis.ReadSpanPlacementWorker{Pool: f.h.store.Pool()}).Work(f.h.ctx, job))
}

type readSpanPlacementRow struct {
	Reason         string
	Unit           string
	Start, End     int64
	StartPrecision string
	EndPrecision   string
	AnalysisRun    string
}

func (f *readSpanFixture) placement(t *testing.T, startXPointer string) readSpanPlacementRow {
	t.Helper()
	var row readSpanPlacementRow
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT coalesce(p.reason,''), coalesce(p.unit_id,''), coalesce(p.span_start,0), coalesce(p.span_end,0),
       coalesce(p.start_precision,''), coalesce(p.end_precision,''), coalesce(p.analysis_run_id::text,'')
  FROM read_span_placements p
  JOIN read_spans s ON s.id = p.read_span_id
 WHERE s.owner_id=$1 AND s.start_xpointer=$2`, f.owner, startXPointer).Scan(
		&row.Reason, &row.Unit, &row.Start, &row.End, &row.StartPrecision, &row.EndPrecision, &row.AnalysisRun))
	return row
}

func (f *readSpanFixture) placementCount(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT count(*) FROM read_span_placements p JOIN read_spans s ON s.id = p.read_span_id WHERE s.owner_id=$1`, f.owner).Scan(&n))
	return n
}

func (f *readSpanFixture) unplaced(t *testing.T) []domain.ReadSpanUnplacedCount {
	t.Helper()
	spans, err := f.h.store.BookReadSpans(f.h.ctx, f.owner, f.book)
	require.NoError(t, err)
	return spans.Unplaced
}

func TestStoringReadSpansQueuesThePlacementAndTheJobPlacesEachPrecision(t *testing.T) {
	f := newReadSpanFixture(t)
	f.store(t,
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0),
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[3]/autoBoxing/text()[1].0", "/body/DocFragment[2]/body/p[3]/autoBoxing/text()[1].4", 1),
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[3]", "/body/DocFragment[2]/body/p[3]/text()[1].4", 2),
	)
	require.Positive(t, f.jobs(t), "storing the batch queues the Book's placement")

	f.work(t, f.owner, f.book)

	exact := f.placement(t, "/body/DocFragment[2]/body/p[1]/text()[1].0")
	assert.Empty(t, exact.Reason)
	assert.EqualValues(t, 13, exact.Start)
	assert.EqualValues(t, 17, exact.End)
	assert.Equal(t, string(domain.PositionPrecisionExact), exact.StartPrecision)
	assert.Equal(t, string(domain.PositionPrecisionExact), exact.EndPrecision)

	unwrapped := f.placement(t, "/body/DocFragment[2]/body/p[3]/autoBoxing/text()[1].0")
	assert.Empty(t, unwrapped.Reason)
	assert.EqualValues(t, 731, unwrapped.Start)
	assert.EqualValues(t, 735, unwrapped.End)
	assert.Equal(t, string(domain.PositionPrecisionUnwrapped), unwrapped.StartPrecision)
	assert.Equal(t, string(domain.PositionPrecisionUnwrapped), unwrapped.EndPrecision)

	element := f.placement(t, "/body/DocFragment[2]/body/p[3]")
	assert.Empty(t, element.Reason)
	assert.EqualValues(t, 731, element.Start)
	assert.EqualValues(t, 735, element.End)
	assert.Equal(t, string(domain.PositionPrecisionElement), element.StartPrecision)
	assert.Equal(t, string(domain.PositionPrecisionExact), element.EndPrecision)

	assert.Empty(t, f.unplaced(t), "every span is placed")
}

func TestReadSpanTooCoarseAndEndsOutOfOrderAreExplained(t *testing.T) {
	f := newReadSpanFixture(t)
	f.store(t,
		f.span(readSpanDigest, "/body/DocFragment[2]/svg/text().0", "/body/DocFragment[2]/body/p[3]/text()[1].4", 0),
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[3]/text()[1].4", "/body/DocFragment[2]/body/p[3]/text()[1].0", 1),
	)

	f.work(t, f.owner, f.book)

	tooCoarse := f.placement(t, "/body/DocFragment[2]/svg/text().0")
	assert.Equal(t, string(domain.ReadSpanTooCoarse), tooCoarse.Reason)

	outOfOrder := f.placement(t, "/body/DocFragment[2]/body/p[3]/text()[1].4")
	assert.Equal(t, string(domain.ReadSpanEndsOutOfOrder), outOfOrder.Reason)

	assert.Equal(t, []domain.ReadSpanUnplacedCount{
		{Reason: domain.ReadSpanEndsOutOfOrder, Count: 1},
		{Reason: domain.ReadSpanTooCoarse, Count: 1},
	}, f.unplaced(t))
}

func TestReadSpanForAnotherFileIsExplainedAndTheAcceptedFileIsPlaced(t *testing.T) {
	f := newReadSpanFixture(t)
	// The other digest is linked to the Book but the current revision does not
	// accept it: a push makes it linkable, then the link is confirmed.
	require.NoError(t, f.h.store.RecordKosyncPush(f.h.ctx, f.owner, f.device, domain.KosyncPush{
		Document: readSpanOtherDigest, Progress: "/body/DocFragment[2]/body/p[1]/text().0", Percentage: 0.1, Device: "Palma", DeviceID: "palma-1",
	}, f.at))
	require.NoError(t, f.h.store.LinkUnlinkedDocument(f.h.ctx, f.owner, readSpanOtherDigest, f.book))
	f.store(t,
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0),
		f.span(readSpanOtherDigest, "/body/DocFragment[2]/body/p[2]/text()[1].0", "/body/DocFragment[2]/body/p[2]/text()[1].4", 1),
	)

	f.work(t, f.owner, f.book)

	another := f.placement(t, "/body/DocFragment[2]/body/p[2]/text()[1].0")
	assert.Equal(t, string(domain.ReadSpanAnotherFile), another.Reason)
	assert.Empty(t, another.Unit)
	assert.NotEmpty(t, another.AnalysisRun, "another file is a reason of the current run")

	accepted := f.placement(t, "/body/DocFragment[2]/body/p[1]/text()[1].0")
	assert.Empty(t, accepted.Reason, "the accepted digest is placed")
}

func TestAReadSpanBeforeTheAnalysisIsPlacedOnceTheBookHasOne(t *testing.T) {
	h, ok := newPostgresHarness(t).(*postgresHarness)
	require.True(t, ok)
	h.store.SetReadSpanPlacementEnqueuer(analysis.EnqueueReadSpanPlacementsTx)
	book := h.SeedBook(t, h.owner, storecontract.BookSeed{Unanalysed: true, Text: &storecontract.BookTextSeed{DocumentDigest: readSpanDigest, EPUB: testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe")}})
	f := &readSpanFixture{h: h, owner: h.owner, device: h.SeedDevice(t, h.owner, "Palma"), book: book, at: time.Now().UTC().Add(-time.Hour)}
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0))

	f.work(t, f.owner, f.book)
	assert.Equal(t, string(domain.ReadSpanNoAnalysis), f.placement(t, "/body/DocFragment[2]/body/p[1]/text()[1].0").Reason)
	assert.Empty(t, f.unplaced(t), "no analysis is not a current-run reason Book detail counts")

	h.SeedBookAnalysis(t, f.owner, f.book)
	f.work(t, f.owner, f.book)

	assert.Empty(t, f.unplaced(t))
	assert.Empty(t, f.placement(t, "/body/DocFragment[2]/body/p[1]/text()[1].0").Reason)
}

func TestLinkingADocumentPlacesItsStoredReadSpans(t *testing.T) {
	h, ok := newPostgresHarness(t).(*postgresHarness)
	require.True(t, ok)
	h.store.SetReadSpanPlacementEnqueuer(analysis.EnqueueReadSpanPlacementsTx)
	f := &readSpanFixture{h: h, owner: h.owner, device: h.SeedDevice(t, h.owner, "Palma"), at: time.Now().UTC().Add(-time.Hour)}
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0))
	require.NoError(t, h.store.RecordKosyncPush(h.ctx, f.owner, f.device, domain.KosyncPush{
		Document: readSpanDigest, Progress: "/body/DocFragment[2]/body/p[1]/text().0", Percentage: 0.1, Device: "Palma", DeviceID: "palma-1",
	}, f.at))
	f.book = h.SeedBook(t, f.owner, storecontract.BookSeed{Text: &storecontract.BookTextSeed{DocumentDigest: readSpanDigest, EPUB: testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe")}})

	require.NoError(t, h.store.LinkUnlinkedDocument(h.ctx, f.owner, readSpanDigest, f.book))

	assert.Positive(t, f.jobs(t), "the link queues the Book's placement")
	f.work(t, f.owner, f.book)
	assert.Empty(t, f.placement(t, "/body/DocFragment[2]/body/p[1]/text()[1].0").Reason)
}

func TestMissingReadSpanPlacementsAreQueuedAtStartup(t *testing.T) {
	f := newReadSpanFixture(t)
	f.h.store.SetReadSpanPlacementEnqueuer(nil)
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0))
	require.Zero(t, f.jobs(t), "no enqueuer, so the batch queued nothing")

	service := analysis.NewService(f.h.store.Pool(), mustAnalysisClient(t, f.h))
	require.NoError(t, service.EnqueueMissingReadSpanPlacements(f.h.ctx))
	require.NoError(t, service.EnqueueMissingReadSpanPlacements(f.h.ctx))

	assert.Equal(t, 1, f.jobs(t), "a Book with a span to place is queued once")
}

func TestAReadSpanBatchThatFailsToQueueIsNotStored(t *testing.T) {
	f := newReadSpanFixture(t)
	f.h.store.SetReadSpanPlacementEnqueuer(func(context.Context, pgx.Tx, string, string) error { return errors.New("queue down") })

	_, err := f.h.store.RecordReadSpans(f.h.ctx, f.owner, f.device, domain.ReadSpanBatch{
		Documents: []domain.ReadSpanDocument{{Digest: readSpanDigest, Title: "Probe", Authors: "Goethe"}},
		Spans:     []domain.ReadSpan{f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0)},
	}, f.at)

	require.Error(t, err)
	var stored int
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT count(*) FROM read_spans WHERE owner_id=$1`, f.owner).Scan(&stored))
	assert.Zero(t, stored, "the batch and its job are one transaction")
}

func TestAReadSpanAcrossUnitsStaysPending(t *testing.T) {
	f := newReadSpanFixture(t)
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[4]/body/p[1]/text()[1].6", 0))

	f.work(t, f.owner, f.book)

	assert.Zero(t, f.placementCount(t), "the next placement ticket records a screen across units")
	assert.Empty(t, f.unplaced(t), "a pending span is not counted as unplaced")
}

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
	return newReadSpanFixtureForEPUB(t, "../epub/testfixtures/koreader-probe", nil)
}

// newReadSpanFixtureForEPUB seeds a Book whose analysed text is the EPUB, with
// the units the seed leaves out of Study.
func newReadSpanFixtureForEPUB(t *testing.T, path string, units []storecontract.UnitSeed) *readSpanFixture {
	t.Helper()
	h, ok := newPostgresHarness(t).(*postgresHarness)
	require.True(t, ok)
	h.store.SetReadSpanPlacementEnqueuer(analysis.EnqueueReadSpanPlacementsTx)
	book := h.SeedBook(t, h.owner, storecontract.BookSeed{Text: &storecontract.BookTextSeed{DocumentDigest: readSpanDigest, EPUB: testutil.ZipDirectory(t, path), Units: units}})
	return &readSpanFixture{h: h, owner: h.owner, device: h.SeedDevice(t, h.owner, "Palma"), book: book, at: time.Now().UTC().Add(-time.Hour)}
}

// newGutenbergReadSpanFixture seeds the four-unit Gutenberg fixture, with the
// units the seed leaves out of Study.
func newGutenbergReadSpanFixture(t *testing.T, unselected ...int) *readSpanFixture {
	t.Helper()
	units := make([]storecontract.UnitSeed, len(unselected))
	for i, spine := range unselected {
		units[i] = storecontract.UnitSeed{SpineIndex: spine, Unselected: true}
	}
	return newReadSpanFixtureForEPUB(t, "../epub/testfixtures/epub3-gutenberg", units)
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
	rows := f.placements(t, startXPointer)
	require.Len(t, rows, 1)
	return rows[0]
}

// placements is every row stored for the span that starts at startXPointer, in
// unit order.
func (f *readSpanFixture) placements(t *testing.T, startXPointer string) []readSpanPlacementRow {
	t.Helper()
	rows, err := f.h.store.Pool().Query(f.h.ctx, `
SELECT coalesce(p.reason,''), coalesce(p.unit_id,''), coalesce(p.span_start,0), coalesce(p.span_end,0),
       coalesce(p.start_precision,''), coalesce(p.end_precision,''), coalesce(p.analysis_run_id::text,'')
  FROM read_span_placements p
  JOIN read_spans s ON s.id = p.read_span_id
 WHERE s.owner_id=$1 AND s.start_xpointer=$2
 ORDER BY p.unit_id`, f.owner, startXPointer)
	require.NoError(t, err)
	defer rows.Close()
	var placements []readSpanPlacementRow
	for rows.Next() {
		var row readSpanPlacementRow
		require.NoError(t, rows.Scan(
			&row.Reason, &row.Unit, &row.Start, &row.End, &row.StartPrecision, &row.EndPrecision, &row.AnalysisRun))
		placements = append(placements, row)
	}
	require.NoError(t, rows.Err())
	return placements
}

// unitID is the analysed unit the spine item holds.
func (f *readSpanFixture) unitID(t *testing.T, spine int) string {
	t.Helper()
	var id string
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT u.unit_id
  FROM current_analysis_identity ca
  JOIN source_material_units u
    ON u.owner_id = ca.owner_id AND u.source_material_id = ca.source_material_id AND u.snapshot_id = ca.snapshot_id
 WHERE ca.owner_id = $1 AND ca.book_id = $2 AND u.spine_index = $3`, f.owner, f.book, spine).Scan(&id))
	return id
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

func TestAReadSpanAcrossTwoUnitsIsPlacedInBoth(t *testing.T) {
	f := newGutenbergReadSpanFixture(t)
	// The header's fourth paragraph starts at 144 of its 185 code points, and
	// the chapter's first paragraph at 0, five characters in.
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[1]/body/p[4]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].5", 0))

	f.work(t, f.owner, f.book)

	rows := f.placements(t, "/body/DocFragment[1]/body/p[4]/text()[1].0")
	require.Len(t, rows, 2, "a screen across two units is a piece in each")
	assert.Equal(t, readSpanPlacementRow{
		Unit: f.unitID(t, 0), Start: 144, End: 185,
		StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
	}, withoutRun(rows[0]))
	assert.Equal(t, readSpanPlacementRow{
		Unit: f.unitID(t, 1), Start: 0, End: 5,
		StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
	}, withoutRun(rows[1]))
	assert.Empty(t, f.unplaced(t), "both pieces are placed")
}

func TestAReadSpanAcrossThreeUnitsPlacesTheWholeUnitBetween(t *testing.T) {
	f := newGutenbergReadSpanFixture(t)
	// From the header's fifth paragraph, seven characters in, to the footer's
	// second paragraph, three characters in: the chapter lies wholly between.
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[1]/body/p[5]/text()[1].7", "/body/DocFragment[3]/body/p[2]/text()[1].3", 0))

	f.work(t, f.owner, f.book)

	rows := f.placements(t, "/body/DocFragment[1]/body/p[5]/text()[1].7")
	require.Len(t, rows, 3, "one piece for each unit the screen crosses")
	assert.Equal(t, readSpanPlacementRow{
		Unit: f.unitID(t, 0), Start: 172, End: 185,
		StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
	}, withoutRun(rows[0]))
	assert.Equal(t, readSpanPlacementRow{
		Unit: f.unitID(t, 1), Start: 0, End: 20,
		StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
	}, withoutRun(rows[1]), "the unit between is placed whole")
	assert.Equal(t, readSpanPlacementRow{
		Unit: f.unitID(t, 2), Start: 0, End: 56,
		StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
	}, withoutRun(rows[2]))
	assert.Empty(t, f.unplaced(t))
}

func TestAReadSpanPieceOutsideTheAnalysedTextIsExplained(t *testing.T) {
	// The chapter, between the header and the footer, is front or back matter
	// the analysis leaves out.
	f := newGutenbergReadSpanFixture(t, 1)
	f.store(t,
		f.span(readSpanDigest, "/body/DocFragment[1]/body/p[4]/text()[1].0", "/body/DocFragment[3]/body/p[2]/text()[1].3", 0),
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[3]/body/p[1]/text()[1].3", 1),
		f.span(readSpanDigest, "/body/DocFragment[1]/body/p[5]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].5", 2),
	)

	f.work(t, f.owner, f.book)

	outside := f.unitID(t, 1)
	between := f.placements(t, "/body/DocFragment[1]/body/p[4]/text()[1].0")
	require.Len(t, between, 3, "the unit between is left out and its neighbours stay")
	assert.Equal(t, readSpanPlacementRow{
		Unit: f.unitID(t, 0), Start: 144, End: 185,
		StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
	}, withoutRun(between[0]))
	assert.Equal(t, string(domain.ReadSpanOutsideAnalysedText), between[1].Reason)
	assert.Equal(t, outside, between[1].Unit, "the reason names the unit the analysis leaves out")
	assert.NotEmpty(t, between[1].AnalysisRun, "outside the analysed text is a reason of the current run")
	assert.Equal(t, readSpanPlacementRow{
		Unit: f.unitID(t, 2), Start: 0, End: 56,
		StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
	}, withoutRun(between[2]))

	fromOutside := f.placements(t, "/body/DocFragment[2]/body/p[1]/text()[1].0")
	require.Len(t, fromOutside, 2, "a start in a unit left out gives no head piece")
	assert.Equal(t, string(domain.ReadSpanOutsideAnalysedText), fromOutside[0].Reason)
	assert.Equal(t, outside, fromOutside[0].Unit)
	assert.Equal(t, readSpanPlacementRow{
		Unit: f.unitID(t, 2), Start: 0, End: 3,
		StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
	}, withoutRun(fromOutside[1]))

	toOutside := f.placements(t, "/body/DocFragment[1]/body/p[5]/text()[1].0")
	require.Len(t, toOutside, 2, "an end in a unit left out gives no tail piece")
	assert.Equal(t, readSpanPlacementRow{
		Unit: f.unitID(t, 0), Start: 165, End: 185,
		StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
	}, withoutRun(toOutside[0]))
	assert.Equal(t, string(domain.ReadSpanOutsideAnalysedText), toOutside[1].Reason)
	assert.Equal(t, outside, toOutside[1].Unit)

	assert.Equal(t, []domain.ReadSpanUnplacedCount{
		{Reason: domain.ReadSpanOutsideAnalysedText, Count: 3},
	}, f.unplaced(t))
}

func TestAReadSpanWhoseUnitsAreInReverseReadingOrderIsOutOfOrder(t *testing.T) {
	f := newReadSpanFixture(t)
	// The probe's fourth spine item (DocFragment[4]) comes after its first.
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[4]/body/p[1]/text()[1].0", "/body/DocFragment[1]/body/p[1]/text()[1].4", 0))

	f.work(t, f.owner, f.book)

	outOfOrder := f.placement(t, "/body/DocFragment[4]/body/p[1]/text()[1].0")
	assert.Equal(t, string(domain.ReadSpanEndsOutOfOrder), outOfOrder.Reason)
	assert.Equal(t, f.unitID(t, 3), outOfOrder.Unit, "the reason names the unit the start is in")
}

// withoutRun clears the analysis run a placed row stores, which is the test's
// own run and not part of what it asserts.
func withoutRun(row readSpanPlacementRow) readSpanPlacementRow {
	row.AnalysisRun = ""
	return row
}

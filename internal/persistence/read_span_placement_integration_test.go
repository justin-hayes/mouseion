//go:build integration

package persistence_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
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

// oneUnitPackage is a package document with one spine item, the title page, so
// a test measures the Book's whole share over one unit.
const oneUnitPackage = `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="book-id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="book-id">urn:mouseion:title-page</dc:identifier>
    <dc:title>Title Page</dc:title>
    <dc:language>de</dc:language>
  </metadata>
  <manifest><item id="titel" href="Text/titel.xhtml" media-type="application/xhtml+xml"/></manifest>
  <spine><itemref idref="titel"/></spine>
</package>`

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
	return newReadSpanFixtureFromEPUB(t, testutil.ZipDirectory(t, path), units)
}

// newReadSpanFixtureFromEPUB seeds a Book whose analysed text is the EPUB bytes
// given, with the units the seed leaves out of Study.
func newReadSpanFixtureFromEPUB(t *testing.T, data []byte, units []storecontract.UnitSeed) *readSpanFixture {
	t.Helper()
	h, ok := newPostgresHarness(t).(*postgresHarness)
	require.True(t, ok)
	h.store.SetReadSpanPlacementEnqueuer(analysis.EnqueueReadSpanPlacementsTx)
	book := h.SeedBook(t, h.owner, storecontract.BookSeed{Text: &storecontract.BookTextSeed{DocumentDigest: readSpanDigest, EPUB: data, Units: units}})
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

// pending is how many Read spans the pending view lists for the Book.
func (f *readSpanFixture) pending(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT count(*) FROM read_spans_to_place WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book).Scan(&n))
	return n
}

// placementTriggerClock stamps the Study planner trigger a placement queues; the
// tests do not inspect it, so a fixed time is enough.
func placementTriggerClock() time.Time { return time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC) }

func (f *readSpanFixture) work(t *testing.T, owner, book string) {
	t.Helper()
	job := &river.Job[analysis.ReadSpanPlacementArgs]{Args: analysis.ReadSpanPlacementArgs{OwnerID: owner, BookID: book}}
	require.NoError(t, analysis.NewReadSpanPlacementWorker(f.h.store, libraryfile.NewStore(objectstoretest.NewFake(time.Now)), placementTriggerClock).Work(f.h.ctx, job))
}

// workRetryTooCoarse runs the job the one-time refusal catch-up queues.
func (f *readSpanFixture) workRetryTooCoarse(t *testing.T, owner, book string) {
	t.Helper()
	job := &river.Job[analysis.ReadSpanPlacementArgs]{Args: analysis.ReadSpanPlacementArgs{OwnerID: owner, BookID: book, RetryTooCoarse: true}}
	require.NoError(t, analysis.NewReadSpanPlacementWorker(f.h.store, libraryfile.NewStore(objectstoretest.NewFake(time.Now)), placementTriggerClock).Work(f.h.ctx, job))
}

// runRefusalCatchUp runs the one-time refusal catch-up worker, as River does.
func (f *readSpanFixture) runRefusalCatchUp(t *testing.T) {
	t.Helper()
	job := &river.Job[analysis.RefusedReadSpanPlacementCatchUpArgs]{}
	require.NoError(t, (&analysis.RefusedReadSpanPlacementCatchUpWorker{Store: f.h.store}).Work(f.h.ctx, job))
}

// refusalCatchUpJobs is how many one-time refusal catch-up job rows River
// holds, in any state.
func (f *readSpanFixture) refusalCatchUpJobs(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx,
		`SELECT count(*) FROM river_job WHERE kind=$1`, (analysis.RefusedReadSpanPlacementCatchUpArgs{}).Kind()).Scan(&n))
	return n
}

// settleRefusalCatchUp moves the one-time refusal catch-up to a settled state,
// as a completed run leaves it.
func (f *readSpanFixture) settleRefusalCatchUp(t *testing.T) {
	t.Helper()
	_, err := f.h.store.Pool().Exec(f.h.ctx,
		`UPDATE river_job SET state='completed', finalized_at=now() WHERE kind=$1`, (analysis.RefusedReadSpanPlacementCatchUpArgs{}).Kind())
	require.NoError(t, err)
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

// placementID is the stored row id of the span that starts at startXPointer, so
// a test can tell whether a job rewrote it.
func (f *readSpanFixture) placementID(t *testing.T, startXPointer string) string {
	t.Helper()
	var id string
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT p.id::text
  FROM read_span_placements p
  JOIN read_spans s ON s.id = p.read_span_id
 WHERE s.owner_id = $1 AND s.start_xpointer = $2`, f.owner, startXPointer).Scan(&id))
	return id
}

// unitStartOffset is where the unit the spine item holds starts in the Book's
// full text.
func (f *readSpanFixture) unitStartOffset(t *testing.T, spine int) int64 {
	t.Helper()
	var start int64
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT u.start_offset
  FROM current_analysis_identity ca
  JOIN source_material_units u
    ON u.owner_id = ca.owner_id AND u.source_material_id = ca.source_material_id AND u.snapshot_id = ca.snapshot_id
 WHERE ca.owner_id = $1 AND ca.book_id = $2 AND u.spine_index = $3`, f.owner, f.book, spine).Scan(&start))
	return start
}

// unitText is the analysed text of the unit the spine item holds.
func (f *readSpanFixture) unitText(t *testing.T, spine int) string {
	t.Helper()
	var text string
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT u.text
  FROM current_analysis_identity ca
  JOIN source_material_units u
    ON u.owner_id = ca.owner_id AND u.source_material_id = ca.source_material_id AND u.snapshot_id = ca.snapshot_id
 WHERE ca.owner_id = $1 AND ca.book_id = $2 AND u.spine_index = $3`, f.owner, f.book, spine).Scan(&text))
	return text
}

func (f *readSpanFixture) unplaced(t *testing.T) []domain.ReadSpanUnplacedCount {
	t.Helper()
	spans, err := f.h.store.BookReadSpans(f.h.ctx, f.owner, f.book)
	require.NoError(t, err)
	return spans.Unplaced
}

func TestStoringReadSpansQueuesThePlacementAndTheJobPlacesEachPrecision(t *testing.T) {
	t.Parallel()
	f := newReadSpanFixture(t)
	f.store(t,
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0),
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[3]/autoBoxing/text()[1].0", "/body/DocFragment[2]/body/p[3]/autoBoxing/text()[1].4", 1),
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[3]", "/body/DocFragment[2]/body/p[3]/text()[1].4", 2),
	)
	require.Positive(t, f.jobs(t), "storing the batch queues the Book's placement")

	f.work(t, f.owner, f.book)

	t.Run("places a text match exactly", func(t *testing.T) {
		exact := f.placement(t, "/body/DocFragment[2]/body/p[1]/text()[1].0")
		require.Empty(t, exact.Reason)
		require.EqualValues(t, 13, exact.Start)
		require.EqualValues(t, 17, exact.End)
		require.Equal(t, string(domain.PositionPrecisionExact), exact.StartPrecision)
		require.Equal(t, string(domain.PositionPrecisionExact), exact.EndPrecision)
	})
	t.Run("places an auto-boxed match unwrapped", func(t *testing.T) {
		unwrapped := f.placement(t, "/body/DocFragment[2]/body/p[3]/autoBoxing/text()[1].0")
		require.Empty(t, unwrapped.Reason)
		require.EqualValues(t, 731, unwrapped.Start)
		require.EqualValues(t, 735, unwrapped.End)
		require.Equal(t, string(domain.PositionPrecisionUnwrapped), unwrapped.StartPrecision)
		require.Equal(t, string(domain.PositionPrecisionUnwrapped), unwrapped.EndPrecision)
	})
	t.Run("places an element's start to its element", func(t *testing.T) {
		element := f.placement(t, "/body/DocFragment[2]/body/p[3]")
		require.Empty(t, element.Reason)
		require.EqualValues(t, 731, element.Start)
		require.EqualValues(t, 735, element.End)
		require.Equal(t, string(domain.PositionPrecisionElement), element.StartPrecision)
		require.Equal(t, string(domain.PositionPrecisionExact), element.EndPrecision)
	})
	t.Run("counts no span as unplaced", func(t *testing.T) {
		require.Empty(t, f.unplaced(t), "every span is placed")
	})
}

// A placed Read span changes Read text, so its placement queues Study planning
// in the same transaction (spec #3349, ADR 0159 §6).
func TestPlacingReadSpansQueuesStudyPlanning(t *testing.T) {
	t.Parallel()
	f := newReadSpanFixture(t)
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0))

	f.work(t, f.owner, f.book)

	assert.Equal(t, 1, planJobsFor(t, f.h, "de"), "a placed Read span queues one coalesced plan")
}

func TestReadSpanTooCoarseAndEndsOutOfOrderAreExplained(t *testing.T) {
	t.Parallel()
	f := newReadSpanFixture(t)
	f.store(t,
		f.span(readSpanDigest, "/body/DocFragment[2]/svg/text().0", "/body/DocFragment[2]/body/p[3]/text()[1].4", 0),
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[3]/text()[1].4", "/body/DocFragment[2]/body/p[3]/text()[1].0", 1),
	)

	f.work(t, f.owner, f.book)

	t.Run("explains an end placed only to its unit", func(t *testing.T) {
		require.Equal(t, string(domain.ReadSpanTooCoarse), f.placement(t, "/body/DocFragment[2]/svg/text().0").Reason)
	})
	t.Run("explains a start at or after its end", func(t *testing.T) {
		require.Equal(t, string(domain.ReadSpanEndsOutOfOrder), f.placement(t, "/body/DocFragment[2]/body/p[3]/text()[1].4").Reason)
	})
	t.Run("counts both reasons", func(t *testing.T) {
		require.Equal(t, []domain.ReadSpanUnplacedCount{
			{Reason: domain.ReadSpanEndsOutOfOrder, Count: 1},
			{Reason: domain.ReadSpanTooCoarse, Count: 1},
		}, f.unplaced(t))
	})
}

// TestAReadSpanEndingOnTrailingEmptyParagraphsIsPlacedToTheUnitEnd reproduces
// #3840's reported chapter: 159 text paragraphs followed by three empty padding
// ones, and a span from the 136th character of paragraph 149 to padding
// paragraph 161. The end has no text after it, so it is the end of the unit's
// text and the span is placed instead of refused as too coarse.
func TestAReadSpanEndingOnTrailingEmptyParagraphsIsPlacedToTheUnitEnd(t *testing.T) {
	t.Parallel()
	var chapter strings.Builder
	chapter.WriteString(`<html xmlns="http://www.w3.org/1999/xhtml"><body>`)
	paragraphs := make([]string, 0, 159)
	for number := 1; number <= 159; number++ {
		paragraph := strings.TrimSpace(fmt.Sprintf("Paragraph %03d %s", number, strings.Repeat("wort ", 40)))
		paragraphs = append(paragraphs, paragraph)
		chapter.WriteString("<p>" + paragraph + "</p>")
	}
	chapter.WriteString(`<p class="calibre2"/><p class="calibre2"/><p class="calibre2"/></body></html>`)
	data := testutil.MutateEPUB(t, testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe"), func(files map[string][]byte) {
		files["OPS/Text/titel.xhtml"] = []byte(chapter.String())
	})
	f := newReadSpanFixtureFromEPUB(t, data, nil)
	start := "/body/DocFragment[1]/body/p[149]/text().135"
	f.store(t, f.span(readSpanDigest, start, "/body/DocFragment[1]/body/p[161].0", 0))

	f.work(t, f.owner, f.book)

	unitText := f.unitText(t, 0)
	unitRunes := []rune(unitText)
	byteIndex := strings.Index(unitText, paragraphs[148])
	require.GreaterOrEqual(t, byteIndex, 0)
	wantStart := len([]rune(unitText[:byteIndex])) + 135
	row := f.placement(t, start)
	require.Empty(t, row.Reason, "the span is placed, not refused as too coarse")
	require.EqualValues(t, wantStart, row.Start)
	require.EqualValues(t, len(unitRunes), row.End, "the span covers to the end of the chapter")
	require.Equal(t, string(domain.PositionPrecisionExact), row.StartPrecision)
	require.Equal(t, string(domain.PositionPrecisionElement), row.EndPrecision)
	require.Empty(t, f.unplaced(t))
	f.narrowSentence(t, f.unitID(t, 0), int64(wantStart), int64(len(unitRunes)))

	t.Run("What you've read includes the chapter's last page", func(t *testing.T) {
		share, err := f.h.store.BookReadingShare(f.h.ctx, f.owner, f.book)
		require.NoError(t, err)
		unit := f.unitID(t, 0)
		found := false
		for _, measured := range share.Units {
			if measured.UnitID != unit {
				continue
			}
			found = true
			require.Positive(t, measured.Share, "the chapter's read tail counts")
			require.False(t, measured.LastRead.IsZero())
		}
		require.True(t, found)

		readText, err := f.h.store.StudyReadText(f.h.ctx, f.owner, storecontract.Language)
		require.NoError(t, err)
		var ranges []domain.StudyReadRange
		for _, book := range readText {
			if book.BookID == f.book {
				ranges = book.Ranges
			}
		}
		start := f.unitStartOffset(t, 0)
		require.Contains(t, ranges, domain.StudyReadRange{
			Start: start + int64(wantStart), End: start + int64(len(unitRunes)),
		}, "the chapter's last page is Read text")
	})
}

// TestAReadSpanFromATextlessStartElementIsPlaced covers #3840's scope change: a
// title page whose span starts and ends on images, elements with no text. The
// start resolves to where the text after it begins, and the end to the end of
// the unit, so the span is placed and the unit is fully read.
func TestAReadSpanFromATextlessStartElementIsPlaced(t *testing.T) {
	t.Parallel()
	const titlePage = `<html xmlns="http://www.w3.org/1999/xhtml"><body>` +
		`<img src="cover.png"/><p>Titel</p><p>Widmung</p><p><img src="plate.png"/></p></body></html>`
	data := testutil.MutateEPUB(t, testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe"), func(files map[string][]byte) {
		files["OPS/Text/titel.xhtml"] = []byte(titlePage)
		files["OPS/package.opf"] = []byte(oneUnitPackage)
	})
	f := newReadSpanFixtureFromEPUB(t, data, nil)
	start := "/body/DocFragment[1]/body/img.0"
	f.store(t, f.span(readSpanDigest, start, "/body/DocFragment[1]/body/p[3]/img.0", 0))

	f.work(t, f.owner, f.book)

	unitText := f.unitText(t, 0)
	row := f.placement(t, start)
	require.Empty(t, row.Reason, "an element with no text no longer refuses the span")
	require.EqualValues(t, 0, row.Start)
	require.EqualValues(t, len([]rune(unitText)), row.End)
	require.Equal(t, string(domain.PositionPrecisionElement), row.StartPrecision)
	require.Equal(t, string(domain.PositionPrecisionElement), row.EndPrecision)

	t.Run("What you've read reaches the whole unit", func(t *testing.T) {
		share, err := f.h.store.BookReadingShare(f.h.ctx, f.owner, f.book)
		require.NoError(t, err)
		require.Equal(t, 100, share.Total, "the Book's share reaches 100% over its one unit")
		unit := f.unitID(t, 0)
		found := false
		for _, measured := range share.Units {
			if measured.UnitID == unit {
				found = true
				require.Equal(t, 100, measured.Share)
			}
		}
		require.True(t, found)
	})
	t.Run("Read text includes the unit's last page", func(t *testing.T) {
		readText, err := f.h.store.StudyReadText(f.h.ctx, f.owner, storecontract.Language)
		require.NoError(t, err)
		var ranges []domain.StudyReadRange
		for _, book := range readText {
			if book.BookID == f.book {
				ranges = book.Ranges
			}
		}
		start := f.unitStartOffset(t, 0)
		readRange := domain.StudyReadRange{Start: start, End: start + int64(len([]rune(unitText)))}
		wholeBook := domain.StudyReadRange{Start: 0, End: domain.StudyReadToEnd}
		require.True(t, containsReadRange(ranges, readRange) || containsReadRange(ranges, wholeBook),
			"the unit's last page is Read text: %v", ranges)
	})
}

// containsReadRange reports whether the Read text names exactly the range
// asked for.
func containsReadRange(ranges []domain.StudyReadRange, want domain.StudyReadRange) bool {
	return slices.Contains(ranges, want)
}

// narrowSentence makes the unit's seeded sentence cover [start, end), as a real
// analysis's sentences would, so Read text can be checked for a span that
// begins mid-chapter.
func (f *readSpanFixture) narrowSentence(t *testing.T, unit string, start, end int64) {
	t.Helper()
	_, err := f.h.store.Pool().Exec(f.h.ctx, `
UPDATE corpus_sentences
   SET start_offset = $3, end_offset = $4
 WHERE owner_id = $1 AND unit_id = $2
   AND analysis_run_id = (SELECT analysis_run_id FROM current_analysis_identity WHERE owner_id = $1 AND book_id = $5)`,
		f.owner, unit, start, end, f.book)
	require.NoError(t, err)
}

// placeTooCoarse records a too_coarse refusal against the Book's current
// analysis, as the placement job stored before the empty-element rule (#3840).
func (f *readSpanFixture) placeTooCoarse(t *testing.T, startXPointer string, spine int) {
	t.Helper()
	var span, run, corpus, unit string
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT s.id::text, ca.analysis_run_id::text, ca.corpus_id::text, u.unit_id
  FROM read_spans s
  JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
  JOIN current_analysis_identity ca ON ca.owner_id = k.owner_id AND ca.book_id = k.book_id
  JOIN source_material_units u
    ON u.owner_id = ca.owner_id AND u.source_material_id = ca.source_material_id
   AND u.snapshot_id = ca.snapshot_id AND u.spine_index = $4
 WHERE s.owner_id = $1 AND k.book_id = $2 AND s.start_xpointer = $3`,
		f.owner, f.book, startXPointer, spine).Scan(&span, &run, &corpus, &unit))
	_, err := f.h.store.Pool().Exec(f.h.ctx, `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, reason)
VALUES ($1, $2, $3, $4, $5)`, span, run, corpus, unit, domain.ReadSpanTooCoarse)
	require.NoError(t, err)
}

// A span refused as too_coarse before the empty-element rule is placed again by
// the one-time refusal catch-up, while an ordinary placement job leaves it
// alone; a refusal that still holds is recorded again and the settled catch-up
// is not inserted again (#3840).
func TestAReadSpanRefusedAsTooCoarseIsPlacedAgainOnce(t *testing.T) {
	t.Parallel()
	const titlePage = `<html xmlns="http://www.w3.org/1999/xhtml"><body>` +
		`<img src="cover.png"/><p>Titel</p><p>Widmung</p><p><img src="plate.png"/></p></body></html>`
	data := testutil.MutateEPUB(t, testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe"), func(files map[string][]byte) {
		files["OPS/Text/titel.xhtml"] = []byte(titlePage)
	})
	f := newReadSpanFixtureFromEPUB(t, data, nil)
	f.h.store.SetReadSpanPlacementEnqueuer(nil)
	start := "/body/DocFragment[1]/body/img.0"
	f.store(t, f.span(readSpanDigest, start, "/body/DocFragment[1]/body/p[3]/img.0", 0))
	f.placeTooCoarse(t, start, 0)
	require.Zero(t, f.pending(t), "a refusal against the current run is not pending")

	f.work(t, f.owner, f.book)
	require.Equal(t, string(domain.ReadSpanTooCoarse), f.placement(t, start).Reason, "an ordinary job does not retry it")

	service := analysis.NewService(f.h.store.Pool(), mustAnalysisClient(t, f.h))
	require.NoError(t, service.EnqueueRefusedReadSpanPlacements(f.h.ctx))
	require.Equal(t, 1, f.refusalCatchUpJobs(t), "the startup queues the one-time catch-up")
	require.NoError(t, service.EnqueueRefusedReadSpanPlacements(f.h.ctx))
	require.Equal(t, 1, f.refusalCatchUpJobs(t), "a live catch-up is not queued again")

	f.runRefusalCatchUp(t)
	require.Positive(t, f.jobs(t), "the catch-up queues the Book's refusal retry")
	f.workRetryTooCoarse(t, f.owner, f.book)

	row := f.placement(t, start)
	require.Empty(t, row.Reason, "the new rule places it")
	require.EqualValues(t, len([]rune(f.unitText(t, 0))), row.End)
	require.Empty(t, f.unplaced(t))

	t.Run("a refusal that still holds is recorded again, and a settled catch-up is not reinserted", func(t *testing.T) {
		t.Parallel()
		still := newReadSpanFixture(t)
		still.h.store.SetReadSpanPlacementEnqueuer(nil)
		stillStart := "/body/DocFragment[2]/svg/text().0"
		still.store(t, still.span(readSpanDigest, stillStart, "/body/DocFragment[2]/body/p[3]/text()[1].4", 0))
		still.placeTooCoarse(t, stillStart, 1)

		service := analysis.NewService(still.h.store.Pool(), mustAnalysisClient(t, still.h))
		require.NoError(t, service.EnqueueRefusedReadSpanPlacements(still.h.ctx))
		still.runRefusalCatchUp(t)
		still.workRetryTooCoarse(t, still.owner, still.book)
		require.Equal(t, string(domain.ReadSpanTooCoarse), still.placement(t, stillStart).Reason)

		before := still.placementID(t, stillStart)
		still.work(t, still.owner, still.book)
		require.Equal(t, before, still.placementID(t, stillStart), "an ordinary job does not retry the refusal")

		still.settleRefusalCatchUp(t)
		require.NoError(t, service.EnqueueRefusedReadSpanPlacements(still.h.ctx))
		require.Equal(t, 1, still.refusalCatchUpJobs(t), "a settled catch-up is not inserted again while its row exists")
	})
}

func TestReadSpanForAnotherFileIsExplainedAndTheAcceptedFileIsPlaced(t *testing.T) {
	t.Parallel()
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

	t.Run("explains a span in a file the revision does not accept", func(t *testing.T) {
		another := f.placement(t, "/body/DocFragment[2]/body/p[2]/text()[1].0")
		require.Equal(t, string(domain.ReadSpanAnotherFile), another.Reason)
		require.Empty(t, another.Unit)
		require.NotEmpty(t, another.AnalysisRun, "another file is a reason of the current run")
	})
	t.Run("places a span of the accepted file", func(t *testing.T) {
		require.Empty(t, f.placement(t, "/body/DocFragment[2]/body/p[1]/text()[1].0").Reason)
	})
}

func TestAReadSpanBeforeTheAnalysisIsPlacedOnceTheBookHasOne(t *testing.T) {
	t.Parallel()
	h, ok := newPostgresHarness(t).(*postgresHarness)
	require.True(t, ok)
	h.store.SetReadSpanPlacementEnqueuer(analysis.EnqueueReadSpanPlacementsTx)
	book := h.SeedBook(t, h.owner, storecontract.BookSeed{Unanalysed: true, Text: &storecontract.BookTextSeed{DocumentDigest: readSpanDigest, EPUB: testutil.ZipDirectory(t, "../epub/testfixtures/koreader-probe")}})
	f := &readSpanFixture{h: h, owner: h.owner, device: h.SeedDevice(t, h.owner, "Palma"), book: book, at: time.Now().UTC().Add(-time.Hour)}
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0))

	const start = "/body/DocFragment[2]/body/p[1]/text()[1].0"
	f.work(t, f.owner, f.book)

	t.Run("records the span as waiting for an analysis", func(t *testing.T) {
		require.Equal(t, string(domain.ReadSpanNoAnalysis), f.placement(t, start).Reason)
	})
	t.Run("Book detail shows the span as no analysis yet", func(t *testing.T) {
		require.Equal(t, []domain.ReadSpanUnplacedCount{
			{Reason: domain.ReadSpanNoAnalysis, Count: 1},
		}, f.unplaced(t))
	})
	var before string
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT p.id::text FROM read_span_placements p JOIN read_spans s ON s.id = p.read_span_id
 WHERE s.owner_id=$1 AND s.start_xpointer=$2`, f.owner, start).Scan(&before))
	f.work(t, f.owner, f.book)
	t.Run("running the job again rewrites nothing", func(t *testing.T) {
		var after string
		require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT p.id::text FROM read_span_placements p JOIN read_spans s ON s.id = p.read_span_id
 WHERE s.owner_id=$1 AND s.start_xpointer=$2`, f.owner, start).Scan(&after))
		require.Equal(t, before, after, "the no_analysis row is not pending while there is no analysis")
	})

	h.SeedBookAnalysis(t, f.owner, f.book)
	f.work(t, f.owner, f.book)

	t.Run("places the span once the Book has an analysis", func(t *testing.T) {
		require.Empty(t, f.placement(t, start).Reason)
		require.Empty(t, f.unplaced(t))
	})
}

func TestLinkingADocumentPlacesItsStoredReadSpans(t *testing.T) {
	t.Parallel()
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

	t.Run("the link queues the Book's placement", func(t *testing.T) {
		require.Positive(t, f.jobs(t))
	})
	f.work(t, f.owner, f.book)
	t.Run("the stored span is placed", func(t *testing.T) {
		require.Empty(t, f.placement(t, "/body/DocFragment[2]/body/p[1]/text()[1].0").Reason)
	})
}

func TestMissingReadSpanPlacementsAreQueuedAtStartup(t *testing.T) {
	t.Parallel()
	f := newReadSpanFixture(t)
	f.h.store.SetReadSpanPlacementEnqueuer(nil)
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0))
	require.Zero(t, f.jobs(t), "no enqueuer, so the batch queued nothing")

	service := analysis.NewService(f.h.store.Pool(), mustAnalysisClient(t, f.h))
	require.NoError(t, service.EnqueueMissingReadSpanPlacements(f.h.ctx))
	require.NoError(t, service.EnqueueMissingReadSpanPlacements(f.h.ctx))

	require.Equal(t, 1, f.jobs(t), "a Book with a span to place is queued once")
}

func TestAReadSpanBatchThatFailsToQueueIsNotStored(t *testing.T) {
	t.Parallel()
	f := newReadSpanFixture(t)
	f.h.store.SetReadSpanPlacementEnqueuer(func(context.Context, pgx.Tx, string, string) error { return errors.New("queue down") })

	_, err := f.h.store.RecordReadSpans(f.h.ctx, f.owner, f.device, domain.ReadSpanBatch{
		Documents: []domain.ReadSpanDocument{{Digest: readSpanDigest, Title: "Probe", Authors: "Goethe"}},
		Spans:     []domain.ReadSpan{f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0)},
	}, f.at)

	require.Error(t, err)
	var stored int
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT count(*) FROM read_spans WHERE owner_id=$1`, f.owner).Scan(&stored))
	require.Zero(t, stored, "the batch and its job are one transaction")
}

func TestReadSpansOfADismissedDigestAreDropped(t *testing.T) {
	t.Parallel()
	f := newReadSpanFixture(t)
	_, err := f.h.store.Pool().Exec(f.h.ctx, `DELETE FROM read_spans WHERE owner_id=$1`, f.owner)
	require.NoError(t, err)
	require.NoError(t, f.h.store.RecordKosyncPush(f.h.ctx, f.owner, f.device, domain.KosyncPush{
		Document: readSpanDigest, Progress: "/body/DocFragment[2]/body/p[1]/text().0", Percentage: 0.1, Device: "Palma", DeviceID: "palma-1",
	}, f.at))
	_, err = f.h.store.Pool().Exec(f.h.ctx, `UPDATE kosync_documents SET dismissed_at = now() WHERE owner_id=$1 AND document_digest=$2`, f.owner, readSpanDigest)
	require.NoError(t, err)

	receipt, err := f.h.store.RecordReadSpans(f.h.ctx, f.owner, f.device, domain.ReadSpanBatch{
		Documents: []domain.ReadSpanDocument{{Digest: readSpanDigest, Title: "Probe", Authors: "Goethe"}},
		Spans:     []domain.ReadSpan{f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0)},
	}, f.at)
	require.NoError(t, err)

	t.Run("counts the dropped span as accepted", func(t *testing.T) {
		require.Equal(t, domain.ReadSpanReceipt{Accepted: 1}, receipt, "a dismissed digest is not resent")
	})
	t.Run("stores no Read span", func(t *testing.T) {
		var stored int
		require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT count(*) FROM read_spans WHERE owner_id=$1`, f.owner).Scan(&stored))
		require.Zero(t, stored)
	})
}

func TestAReadSpanAcrossTwoUnitsIsPlacedInBoth(t *testing.T) {
	t.Parallel()
	f := newGutenbergReadSpanFixture(t)
	// The header's fourth paragraph starts at 144 of its 185 code points, and
	// the chapter's first paragraph at 0, five characters in.
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[1]/body/p[4]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].5", 0))

	f.work(t, f.owner, f.book)

	rows := f.placements(t, "/body/DocFragment[1]/body/p[4]/text()[1].0")
	require.Len(t, rows, 2, "a screen across two units is a piece in each")
	t.Run("places the rest of the start's unit", func(t *testing.T) {
		require.Equal(t, readSpanPlacementRow{
			Unit: f.unitID(t, 0), Start: 144, End: 185,
			StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
		}, withoutRun(rows[0]))
	})
	t.Run("places the start of the end's unit", func(t *testing.T) {
		require.Equal(t, readSpanPlacementRow{
			Unit: f.unitID(t, 1), Start: 0, End: 5,
			StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
		}, withoutRun(rows[1]))
	})
	t.Run("counts no span as unplaced", func(t *testing.T) {
		require.Empty(t, f.unplaced(t))
	})
}

func TestAReadSpanAcrossThreeUnitsPlacesTheWholeUnitBetween(t *testing.T) {
	t.Parallel()
	f := newGutenbergReadSpanFixture(t)
	// From the header's fifth paragraph, seven characters in, to the footer's
	// second paragraph, three characters in: the chapter lies wholly between.
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[1]/body/p[5]/text()[1].7", "/body/DocFragment[3]/body/p[2]/text()[1].3", 0))

	f.work(t, f.owner, f.book)

	rows := f.placements(t, "/body/DocFragment[1]/body/p[5]/text()[1].7")
	require.Len(t, rows, 3, "one piece for each unit the screen crosses")
	t.Run("places the rest of the start's unit", func(t *testing.T) {
		require.Equal(t, readSpanPlacementRow{
			Unit: f.unitID(t, 0), Start: 172, End: 185,
			StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
		}, withoutRun(rows[0]))
	})
	t.Run("places the unit between whole", func(t *testing.T) {
		require.Equal(t, readSpanPlacementRow{
			Unit: f.unitID(t, 1), Start: 0, End: 20,
			StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
		}, withoutRun(rows[1]))
	})
	t.Run("places the start of the end's unit", func(t *testing.T) {
		require.Equal(t, readSpanPlacementRow{
			Unit: f.unitID(t, 2), Start: 0, End: 56,
			StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
		}, withoutRun(rows[2]))
	})
	t.Run("counts no span as unplaced", func(t *testing.T) {
		require.Empty(t, f.unplaced(t))
	})
}

func TestAReadSpanFromASpineItemWithNoUnitKeepsTheAnalysedPiece(t *testing.T) {
	t.Parallel()
	f := newReadSpanFixture(t)
	// The probe's third spine item is non-linear and has no unit, so a screen
	// from it into the fourth keeps its fourth-item piece and records the rest
	// as outside the analysed text. A screen wholly in the unit-less item is
	// outside too, and neither is left pending.
	fromUnitless := "/body/DocFragment[3]/body/p[1]/text()[1].0"
	f.store(t,
		f.span(readSpanDigest, fromUnitless, "/body/DocFragment[4]/body/p[1]/text()[1].4", 0),
		f.span(readSpanDigest, "/body/DocFragment[3]/body/p[3]/text()[1].0", "/body/DocFragment[3]/body/p[3]/text()[1].4", 1),
	)

	f.work(t, f.owner, f.book)

	t.Run("keeps the piece in the analysed unit and records the unit-less end", func(t *testing.T) {
		rows := f.placements(t, fromUnitless)
		require.Len(t, rows, 2)
		var placed, outside readSpanPlacementRow
		for _, row := range rows {
			if row.Reason == "" {
				placed = row
			} else {
				outside = row
			}
		}
		require.Equal(t, f.unitID(t, 3), placed.Unit, "the chapter after the unit-less item is still placed")
		require.Equal(t, string(domain.ReadSpanOutsideAnalysedText), outside.Reason)
		require.Empty(t, outside.Unit, "the unit-less spine item has no unit to name")
		require.NotEmpty(t, outside.AnalysisRun, "outside is a reason of the current run")
	})
	t.Run("records a span wholly in the unit-less item as outside", func(t *testing.T) {
		wholly := f.placement(t, "/body/DocFragment[3]/body/p[3]/text()[1].0")
		require.Equal(t, string(domain.ReadSpanOutsideAnalysedText), wholly.Reason)
		require.Empty(t, wholly.Unit)
	})
	t.Run("leaves no span pending", func(t *testing.T) {
		require.Zero(t, f.pending(t))
	})
	t.Run("counts only the span with no placed piece", func(t *testing.T) {
		require.Equal(t, []domain.ReadSpanUnplacedCount{
			{Reason: domain.ReadSpanOutsideAnalysedText, Count: 1},
		}, f.unplaced(t))
	})
}

func TestAReadSpanPieceOutsideTheAnalysedTextIsExplained(t *testing.T) {
	t.Parallel()
	// The chapter, between the header and the footer, is front or back matter
	// the analysis leaves out.
	f := newGutenbergReadSpanFixture(t, 1)
	f.store(t,
		f.span(readSpanDigest, "/body/DocFragment[1]/body/p[4]/text()[1].0", "/body/DocFragment[3]/body/p[2]/text()[1].3", 0),
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[3]/body/p[1]/text()[1].3", 1),
		f.span(readSpanDigest, "/body/DocFragment[1]/body/p[5]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].5", 2),
		f.span(readSpanDigest, "/body/DocFragment[2]/body/p[3]/text()[1].0", "/body/DocFragment[2]/body/p[3]/text()[1].4", 3),
	)

	f.work(t, f.owner, f.book)

	outside := f.unitID(t, 1)
	t.Run("a unit between keeps its neighbours and names the unit left out", func(t *testing.T) {
		between := f.placements(t, "/body/DocFragment[1]/body/p[4]/text()[1].0")
		require.Len(t, between, 3)
		require.Equal(t, readSpanPlacementRow{
			Unit: f.unitID(t, 0), Start: 144, End: 185,
			StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
		}, withoutRun(between[0]))
		require.Equal(t, string(domain.ReadSpanOutsideAnalysedText), between[1].Reason)
		require.Equal(t, outside, between[1].Unit)
		require.NotEmpty(t, between[1].AnalysisRun)
		require.Equal(t, readSpanPlacementRow{
			Unit: f.unitID(t, 2), Start: 0, End: 56,
			StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
		}, withoutRun(between[2]))
	})

	t.Run("a start in a unit left out gives no head piece", func(t *testing.T) {
		fromOutside := f.placements(t, "/body/DocFragment[2]/body/p[1]/text()[1].0")
		require.Len(t, fromOutside, 2)
		require.Equal(t, string(domain.ReadSpanOutsideAnalysedText), fromOutside[0].Reason)
		require.Equal(t, outside, fromOutside[0].Unit)
		require.Equal(t, readSpanPlacementRow{
			Unit: f.unitID(t, 2), Start: 0, End: 3,
			StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
		}, withoutRun(fromOutside[1]))
	})

	t.Run("an end in a unit left out gives no tail piece", func(t *testing.T) {
		toOutside := f.placements(t, "/body/DocFragment[1]/body/p[5]/text()[1].0")
		require.Len(t, toOutside, 2)
		require.Equal(t, readSpanPlacementRow{
			Unit: f.unitID(t, 0), Start: 165, End: 185,
			StartPrecision: string(domain.PositionPrecisionExact), EndPrecision: string(domain.PositionPrecisionExact),
		}, withoutRun(toOutside[0]))
		require.Equal(t, string(domain.ReadSpanOutsideAnalysedText), toOutside[1].Reason)
		require.Equal(t, outside, toOutside[1].Unit)
	})

	t.Run("a span wholly in the unselected unit is unplaced", func(t *testing.T) {
		wholly := f.placement(t, "/body/DocFragment[2]/body/p[3]/text()[1].0")
		require.Equal(t, string(domain.ReadSpanOutsideAnalysedText), wholly.Reason)
		require.Equal(t, outside, wholly.Unit)
	})
	t.Run("only the span with no placed piece is counted", func(t *testing.T) {
		require.Equal(t, []domain.ReadSpanUnplacedCount{
			{Reason: domain.ReadSpanOutsideAnalysedText, Count: 1},
		}, f.unplaced(t), "the three partly placed spans are not unplaced")
	})
}

func TestAReadSpanWhoseUnitsAreInReverseReadingOrderIsOutOfOrder(t *testing.T) {
	t.Parallel()
	f := newReadSpanFixture(t)
	// The probe's fourth spine item (DocFragment[4]) comes after its first.
	f.store(t, f.span(readSpanDigest, "/body/DocFragment[4]/body/p[1]/text()[1].0", "/body/DocFragment[1]/body/p[1]/text()[1].4", 0))

	f.work(t, f.owner, f.book)

	outOfOrder := f.placement(t, "/body/DocFragment[4]/body/p[1]/text()[1].0")
	t.Run("explains the reversed ends", func(t *testing.T) {
		require.Equal(t, string(domain.ReadSpanEndsOutOfOrder), outOfOrder.Reason)
	})
	t.Run("names the unit the start is in", func(t *testing.T) {
		require.Equal(t, f.unitID(t, 3), outOfOrder.Unit)
	})
}

// withoutRun clears the analysis run a placed row stores, which is the test's
// own run and not part of what it asserts.
func withoutRun(row readSpanPlacementRow) readSpanPlacementRow {
	row.AnalysisRun = ""
	return row
}

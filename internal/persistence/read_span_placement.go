package persistence

import (
	"context"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ReadSpanPlacer locates one end of a Read span in a unit's text: the code-point
// offset and the precision it was matched at, or unit precision when nothing of
// the xpointer is in the document. The production one wraps
// epub.LocatePosition; the persistence package cannot import epub, whose tests
// import it.
type ReadSpanPlacer func(data []byte, spineIndex uint64, xpointer string, contract int, unitText string) (offset int, precision domain.PositionPrecision, err error)

// ResolveBookReadSpans places every pending Read span of the Book in its current
// completed analysis. Each end is placed independently with the locator that
// anchors progress sync xpointers. A span whose ends are in the same unit and
// are both placed to a character becomes one placement. One whose ends are in
// different units becomes a piece for every unit it crosses in reading order:
// from its start to the end of the start's unit, the whole text of each unit
// between, and from the start of the end's unit to the end. A piece in a unit the
// analysis does not select is left out and the span recorded as outside the
// analysed text, naming the first such unit, since the table allows one reason
// row per span. An end placed only to its unit is recorded as too coarse, with no
// pieces, and a start at or after its end as ends out of order. A span whose
// digest the analysis's content revision does not accept is recorded as another
// file (ADR 0149), and a Book with no analysis records no analysis. A span naming
// a spine item the analysis has no unit for, or one whose pieces would all be
// empty, stays pending. Placing twice changes nothing, and when the Book's
// analysis changes while it runs it stores nothing, since the new analysis queues
// its own run.
func ResolveBookReadSpans(ctx context.Context, pool *pgxpool.Pool, owner, bookID string, place ReadSpanPlacer) error {
	return withTx(ctx, pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		// Publication and unlink lock the Book for update: holding it shared
		// until commit keeps the analysis and the links as read below.
		if err := q.LockBookShared(ctx, sqlcgen.LockBookSharedParams{Owner: owner, ID: bookID}); err != nil {
			return fmt.Errorf("lock Book %s to place its Read spans: %w", bookID, err)
		}
		current, hasAnalysis, err := currentAnalysisForLookups(ctx, q, owner, bookID)
		if err != nil {
			return err
		}
		spans, err := q.ListBookReadSpansToPlace(ctx, sqlcgen.ListBookReadSpansToPlaceParams{Owner: owner, Book: bookID})
		if err != nil || len(spans) == 0 {
			return err
		}
		results, err := readSpanPlacementResults(ctx, q, owner, bookID, current, hasAnalysis, spans, place)
		if err != nil {
			return err
		}
		return storeReadSpanPlacementsIfCurrent(ctx, q, owner, bookID, current.AnalysisRunID, hasAnalysis, results)
	})
}

// readSpanPlacementResults is the rows to store for each pending span, or only
// no analysis when the Book has no current one.
func readSpanPlacementResults(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, hasAnalysis bool, spans []sqlcgen.ListBookReadSpansToPlaceRow, place ReadSpanPlacer) ([]readSpanPlacement, error) {
	if !hasAnalysis {
		return readSpansWithoutAnalysis(owner, spans), nil
	}
	placing, err := newReadSpanPlacing(ctx, q, owner, bookID, current, place)
	if err != nil {
		return nil, err
	}
	return placing.placeAll(spans)
}

// readSpanPlacement is the rows to store for one Read span: one per placed piece,
// or the one reason row that explains it.
type readSpanPlacement struct {
	spanID string
	puts   []sqlcgen.PutReadSpanPlacementParams
}

// readSpansWithoutAnalysis records every pending span as waiting for the Book's
// analysis.
func readSpansWithoutAnalysis(owner string, spans []sqlcgen.ListBookReadSpansToPlaceRow) []readSpanPlacement {
	results := make([]readSpanPlacement, len(spans))
	for i, span := range spans {
		results[i] = readSpanPlacement{spanID: span.ID, puts: []sqlcgen.PutReadSpanPlacementParams{{
			Owner: owner, Span: span.ID, Reason: pgtype.Text{Valid: true, String: string(domain.ReadSpanNoAnalysis)},
		}}}
	}
	return results
}

// readSpanPlacing is what placing a Book's Read spans reads: the current
// analysis, the revision's bytes and extraction contract, the digests it
// accepts, and the snapshot's units in reading order.
type readSpanPlacing struct {
	owner   string
	current sqlcgen.GetBookCurrentAnalysisForLookupsRow
	source  sqlcgen.GetBookPositionAnchorSourceRow
	digests map[string]bool
	// units is the snapshot's units in reading order, so a span's pieces follow
	// the text, and bySpine is each unit's place in it.
	units   []readSpanUnit
	bySpine map[int64]int
	place   ReadSpanPlacer
}

func newReadSpanPlacing(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, place ReadSpanPlacer) (*readSpanPlacing, error) {
	source, err := q.GetBookPositionAnchorSource(ctx, sqlcgen.GetBookPositionAnchorSourceParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("read the revision of analysis %s: %w", current.AnalysisRunID, err)
	}
	digests, err := q.ListBookRevisionDocumentDigests(ctx, sqlcgen.ListBookRevisionDocumentDigestsParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("list the Document digests of analysis %s: %w", current.AnalysisRunID, err)
	}
	rows, err := q.ListSnapshotUnitsForHighlights(ctx, sqlcgen.ListSnapshotUnitsForHighlightsParams{Owner: owner, Source: current.SourceMaterialID, Snapshot: current.SnapshotID})
	if err != nil {
		return nil, fmt.Errorf("list the units of analysis %s: %w", current.AnalysisRunID, err)
	}
	placing := &readSpanPlacing{
		owner: owner, current: current, source: source,
		digests: make(map[string]bool, len(digests)),
		units:   rows,
		bySpine: make(map[int64]int, len(rows)),
		place:   place,
	}
	for _, digest := range digests {
		placing.digests[digest] = true
	}
	for i, unit := range rows {
		if _, seen := placing.bySpine[unit.SpineIndex]; !seen {
			placing.bySpine[unit.SpineIndex] = i
		}
	}
	return placing, nil
}

// placeAll is the rows of the spans that could be tried. A span naming a spine
// item the analysis has no unit for, or one whose pieces would all be empty, is
// left pending: there is no unit to record it against.
func (p *readSpanPlacing) placeAll(spans []sqlcgen.ListBookReadSpansToPlaceRow) ([]readSpanPlacement, error) {
	results := make([]readSpanPlacement, 0, len(spans))
	for _, span := range spans {
		result, recorded, err := p.placeSpan(span)
		if err != nil {
			return nil, err
		}
		if recorded {
			results = append(results, result)
		}
	}
	return results, nil
}

// placeSpan is the rows of one span, and false when it is left pending.
func (p *readSpanPlacing) placeSpan(span sqlcgen.ListBookReadSpansToPlaceRow) (readSpanPlacement, bool, error) {
	result := readSpanPlacement{spanID: span.ID}
	// another_file is a reason of the current run: the revision is fixed until
	// the analysis is replaced.
	if !p.digests[span.DocumentDigest] {
		result.puts = []sqlcgen.PutReadSpanPlacementParams{p.unplacedParams(span.ID, "", domain.ReadSpanAnotherFile)}
		return result, true, nil
	}
	startSpine, err := domain.ParseDocFragment(span.StartXpointer)
	if err != nil {
		return result, false, fmt.Errorf("place Read span %s: %w", span.ID, err)
	}
	endSpine, err := domain.ParseDocFragment(span.EndXpointer)
	if err != nil {
		return result, false, fmt.Errorf("place Read span %s: %w", span.ID, err)
	}
	startIndex, startInText := p.bySpine[int64(startSpine)] //nolint:gosec // a spine index has at most nine digits
	endIndex, endInText := p.bySpine[int64(endSpine)]       //nolint:gosec // a spine index has at most nine digits
	if !startInText || !endInText {
		// A spine item the analysis has no unit for is text it leaves out, but
		// there is no unit to record the reason against.
		return result, false, nil
	}
	if startIndex > endIndex {
		result.puts = []sqlcgen.PutReadSpanPlacementParams{p.unplacedParams(span.ID, p.units[startIndex].UnitID, domain.ReadSpanEndsOutOfOrder)}
		return result, true, nil
	}
	plan, err := p.spanPieces(span, startIndex, endIndex)
	if err != nil {
		return result, false, err
	}
	if plan.refused != nil {
		result.puts = []sqlcgen.PutReadSpanPlacementParams{p.unplacedParams(span.ID, plan.refused.Unit, plan.refused.Reason)}
		return result, true, nil
	}
	if len(plan.pieces) == 0 && plan.outside == nil {
		return result, false, nil // no analysed text shown to place
	}
	for _, piece := range plan.pieces {
		result.puts = append(result.puts, p.placedParams(span.ID, piece))
	}
	if plan.outside != nil {
		result.puts = append(result.puts, p.unplacedParams(span.ID, plan.outside.Unit, plan.outside.Reason))
	}
	return result, true, nil
}

// readSpanPiece is one placed piece of a Read span: a unit and the half-open
// span of its stored text, with how exactly each end was placed. A piece edge at
// a unit's own start or end is exact, since the offset is the edge itself.
type readSpanPiece struct {
	unitID         string
	start, end     int
	startPrecision domain.PositionPrecision
	endPrecision   domain.PositionPrecision
}

// readSpanRefusal is a unit-named reason the Book's current analysis could not
// place a span, or one of its pieces, in.
type readSpanRefusal struct {
	Unit   string
	Reason domain.ReadSpanUnplacedReason
}

// readSpanPieces is where a span's text falls: a piece for each unit of the
// analysis it crosses, the first piece outside the analysed text, and a refusal
// that replaces every piece.
type readSpanPieces struct {
	pieces  []readSpanPiece
	outside *readSpanRefusal
	refused *readSpanRefusal
}

// readSpanUnit is one unit of the snapshot a Read span is placed in.
type readSpanUnit = sqlcgen.ListSnapshotUnitsForHighlightsRow

// readSpanEnd is one end of a span placed in its unit: the code-point offset it
// was matched at, or the reason the unit gives it no offset.
type readSpanEnd struct {
	offset    int
	precision domain.PositionPrecision
	refused   *readSpanRefusal
}

// spanPieces is the pieces of a span whose ends are the units at startIndex and
// endIndex, in reading order. A piece in a unit the analysis does not select is
// left out, and the span names the first such unit with the outside reason. An
// end placed only to its unit refuses the span with too coarse, and a start at or
// after its end with ends out of order; neither keeps any piece.
func (p *readSpanPlacing) spanPieces(span sqlcgen.ListBookReadSpansToPlaceRow, startIndex, endIndex int) (readSpanPieces, error) {
	start, err := p.placeEnd(span.ID, "start", p.units[startIndex], span.StartXpointer)
	if err != nil {
		return readSpanPieces{}, err
	}
	end, err := p.placeEnd(span.ID, "end", p.units[endIndex], span.EndXpointer)
	if err != nil {
		return readSpanPieces{}, err
	}
	if refused := coarseRefusal(start, end); refused != nil {
		return readSpanPieces{refused: refused}, nil
	}
	if startIndex == endIndex {
		return oneUnitPieces(p.units[startIndex], start, end), nil
	}
	return p.crossUnitPieces(startIndex, endIndex, start, end), nil
}

// coarseRefusal is the too coarse reason of the first end placed only to its
// unit, or nil.
func coarseRefusal(ends ...readSpanEnd) *readSpanRefusal {
	for _, end := range ends {
		if end.refused != nil && end.refused.Reason == domain.ReadSpanTooCoarse {
			return end.refused
		}
	}
	return nil
}

// oneUnitPieces is the single piece of a span whose ends are in one unit, or the
// outside or ends out of order reason it gets instead.
func oneUnitPieces(unit readSpanUnit, start, end readSpanEnd) readSpanPieces {
	if start.refused != nil {
		return readSpanPieces{outside: start.refused}
	}
	if start.offset >= end.offset {
		return readSpanPieces{refused: &readSpanRefusal{Unit: unit.UnitID, Reason: domain.ReadSpanEndsOutOfOrder}}
	}
	return readSpanPieces{pieces: []readSpanPiece{{
		unitID: unit.UnitID, start: start.offset, end: end.offset,
		startPrecision: start.precision, endPrecision: end.precision,
	}}}
}

// crossUnitPieces is the pieces of a span that crosses from the unit at
// startIndex to the unit at endIndex, in reading order.
func (p *readSpanPlacing) crossUnitPieces(startIndex, endIndex int, start, end readSpanEnd) readSpanPieces {
	plan := readSpanPieces{}
	addHeadPiece(&plan, p.units[startIndex], start)
	for between := startIndex + 1; between < endIndex; between++ {
		addWholePiece(&plan, p.units[between])
	}
	addTailPiece(&plan, p.units[endIndex], end)
	return plan
}

// addHeadPiece adds the piece from a span's start to the end of its unit, or
// names the unit as outside the analysed text.
func addHeadPiece(plan *readSpanPieces, unit readSpanUnit, start readSpanEnd) {
	if start.refused != nil {
		plan.outside = start.refused
		return
	}
	size := runeCount(unit.Text)
	if start.offset >= size {
		return
	}
	plan.pieces = append(plan.pieces, readSpanPiece{
		unitID: unit.UnitID, start: start.offset, end: size,
		startPrecision: start.precision, endPrecision: domain.PositionPrecisionExact,
	})
}

// addWholePiece adds a unit between a span's ends whole, or names it as outside
// the analysed text.
func addWholePiece(plan *readSpanPieces, unit readSpanUnit) {
	size := runeCount(unit.Text)
	if size == 0 {
		return
	}
	if !unit.Selected {
		if plan.outside == nil {
			plan.outside = &readSpanRefusal{Unit: unit.UnitID, Reason: domain.ReadSpanOutsideAnalysedText}
		}
		return
	}
	plan.pieces = append(plan.pieces, readSpanPiece{
		unitID: unit.UnitID, start: 0, end: size,
		startPrecision: domain.PositionPrecisionExact, endPrecision: domain.PositionPrecisionExact,
	})
}

// addTailPiece adds the piece from the start of a span's end unit to its end, or
// names the unit as outside the analysed text.
func addTailPiece(plan *readSpanPieces, unit readSpanUnit, end readSpanEnd) {
	if end.refused != nil {
		if plan.outside == nil {
			plan.outside = end.refused
		}
		return
	}
	if end.offset <= 0 {
		return
	}
	plan.pieces = append(plan.pieces, readSpanPiece{
		unitID: unit.UnitID, start: 0, end: end.offset,
		startPrecision: domain.PositionPrecisionExact, endPrecision: end.precision,
	})
}

// placeEnd places one end of a span in its unit. A unit the analysis does not
// select is outside the analysed text, and an xpointer with nothing of its path
// in the document is only its unit.
func (p *readSpanPlacing) placeEnd(spanID, end string, unit readSpanUnit, xpointer string) (readSpanEnd, error) {
	if !unit.Selected {
		return readSpanEnd{refused: &readSpanRefusal{Unit: unit.UnitID, Reason: domain.ReadSpanOutsideAnalysedText}}, nil
	}
	spine := uint64(unit.SpineIndex) //nolint:gosec // a spine index is checked non-negative and has at most nine digits
	offset, precision, err := p.place(p.source.Content, spine, xpointer, p.source.SchemaVersion, unit.Text)
	if err != nil {
		return readSpanEnd{}, fmt.Errorf("locate the %s of Read span %s: %w", end, spanID, err)
	}
	if precision == domain.PositionPrecisionUnit {
		return readSpanEnd{refused: &readSpanRefusal{Unit: unit.UnitID, Reason: domain.ReadSpanTooCoarse}}, nil
	}
	return readSpanEnd{offset: offset, precision: precision}, nil
}

// placedParams is the row of one placed piece.
func (p *readSpanPlacing) placedParams(spanID string, piece readSpanPiece) sqlcgen.PutReadSpanPlacementParams {
	return sqlcgen.PutReadSpanPlacementParams{
		Owner: p.owner, Span: spanID, AnalysisRun: nullableUUIDArg(p.current.AnalysisRunID),
		Corpus: nullableUUIDArg(p.current.CorpusID), Unit: pgtype.Text{Valid: true, String: piece.unitID},
		SpanStart:      pgtype.Int8{Valid: true, Int64: int64(piece.start)},
		SpanEnd:        pgtype.Int8{Valid: true, Int64: int64(piece.end)},
		StartPrecision: pgtype.Text{Valid: true, String: string(piece.startPrecision)},
		EndPrecision:   pgtype.Text{Valid: true, String: string(piece.endPrecision)},
	}
}

// unplacedParams is a span's reason row. Only another file carries no corpus and
// unit; every other reason names the unit it was tried against.
func (p *readSpanPlacing) unplacedParams(spanID, unit string, reason domain.ReadSpanUnplacedReason) sqlcgen.PutReadSpanPlacementParams {
	put := sqlcgen.PutReadSpanPlacementParams{
		Owner: p.owner, Span: spanID, AnalysisRun: nullableUUIDArg(p.current.AnalysisRunID),
		Reason: pgtype.Text{Valid: true, String: string(reason)},
	}
	if unit != "" {
		put.Corpus = nullableUUIDArg(p.current.CorpusID)
		put.Unit = pgtype.Text{Valid: true, String: unit}
	}
	return put
}

// runeCount is the number of code points in a unit's stored text: offsets are
// code points, so it is the exclusive end of the unit's whole span.
func runeCount(text string) int { return utf8.RuneCountInString(text) }

// storeReadSpanPlacementsIfCurrent replaces each span's placements, unless the
// Book's analysis changed since they were made: the new analysis queues its own
// run.
func storeReadSpanPlacementsIfCurrent(ctx context.Context, q *sqlcgen.Queries, owner, bookID, analysisRun string, hasAnalysis bool, results []readSpanPlacement) error {
	again, againHas, err := currentAnalysisForLookups(ctx, q, owner, bookID)
	if err != nil {
		return err
	}
	if againHas != hasAnalysis || (hasAnalysis && again.AnalysisRunID != analysisRun) {
		return nil
	}
	for _, result := range results {
		if err := q.ClearReadSpanPlacements(ctx, sqlcgen.ClearReadSpanPlacementsParams{Owner: owner, Span: result.spanID}); err != nil {
			return fmt.Errorf("clear the placements of Read span %s: %w", result.spanID, err)
		}
		for _, put := range result.puts {
			if err := q.PutReadSpanPlacement(ctx, put); err != nil {
				return fmt.Errorf("store a placement of Read span %s: %w", result.spanID, err)
			}
		}
	}
	return nil
}

// BookReadSpans is the owner's Book's unplaced Read spans in its current
// analysis, by reason. Spans still waiting for placement are not counted.
func (s *PostgresStore) BookReadSpans(ctx context.Context, owner, bookID string) (domain.BookReadSpans, error) {
	rows, err := s.queries().BookReadSpans(ctx, sqlcgen.BookReadSpansParams{Owner: owner, Book: bookID})
	if err != nil {
		return domain.BookReadSpans{}, err
	}
	spans := domain.BookReadSpans{Unplaced: make([]domain.ReadSpanUnplacedCount, 0, len(rows))}
	for _, row := range rows {
		if !row.Reason.Valid {
			continue
		}
		spans.Unplaced = append(spans.Unplaced, domain.ReadSpanUnplacedCount{
			Reason: domain.ReadSpanUnplacedReason(row.Reason.String), Count: int(row.Count),
		})
	}
	return spans, nil
}

// ReadSpanPlacementTarget is a Book with Read spans still to place. Revision
// says how many, when the newest arrived and the analysis they wait for, so a
// span that arrives later is a different target from one already queued.
type ReadSpanPlacementTarget struct {
	OwnerID, BookID string
	Revision        string
}

func readSpanPlacementRevision(pending int64, latest time.Time, analysisRun string) string {
	return fmt.Sprintf("%d@%d@%s", pending, latest.UnixNano(), analysisRun)
}

// BookReadSpanPlacementTargetTx is the Book's placement target in the caller's
// transaction, and whether it has Read spans to place against its current
// analysis.
func BookReadSpanPlacementTargetTx(ctx context.Context, tx pgx.Tx, owner, bookID string) (ReadSpanPlacementTarget, bool, error) {
	row, err := sqlcgen.New(tx).CountBookReadSpansToPlace(ctx, sqlcgen.CountBookReadSpansToPlaceParams{Owner: owner, Book: bookID})
	if err != nil {
		return ReadSpanPlacementTarget{}, false, fmt.Errorf("count the Read spans of Book %s to place: %w", bookID, err)
	}
	if row.Pending == 0 {
		return ReadSpanPlacementTarget{}, false, nil
	}
	return ReadSpanPlacementTarget{OwnerID: owner, BookID: bookID, Revision: readSpanPlacementRevision(row.Pending, row.Latest, row.AnalysisRun)}, true, nil
}

// ListBooksWithReadSpansToPlace lists every Book with a linked Read span that
// has no placement against the Book's current analysis.
func ListBooksWithReadSpansToPlace(ctx context.Context, pool *pgxpool.Pool) ([]ReadSpanPlacementTarget, error) {
	rows, err := sqlcgen.New(pool).ListBooksWithReadSpansToPlace(ctx)
	if err != nil {
		return nil, fmt.Errorf("find Books with Read spans to place: %w", err)
	}
	targets := make([]ReadSpanPlacementTarget, len(rows))
	for i, row := range rows {
		targets[i] = ReadSpanPlacementTarget{OwnerID: row.OwnerID, BookID: row.BookID, Revision: readSpanPlacementRevision(row.Pending, row.Latest, row.AnalysisRun)}
	}
	return targets, nil
}

// ReadSpanPlacementEnqueuer queues the placement of one Book's Read spans in the
// caller's transaction. analysis.EnqueueReadSpanPlacementsTx is the production
// one.
type ReadSpanPlacementEnqueuer func(ctx context.Context, tx pgx.Tx, owner, bookID string) error

// SetReadSpanPlacementEnqueuer makes a stored Read span batch or a Document link
// queue the Book's placement in its own transaction, so a crash never leaves the
// spans stored with no job.
func (s *PostgresStore) SetReadSpanPlacementEnqueuer(enqueue ReadSpanPlacementEnqueuer) {
	s.enqueueReadSpanPlacements = enqueue
}

// queueDigestReadSpanPlacements queues, in the caller's transaction, the
// placement of each Book the digests are linked to. A digest linked to no Book
// queues nothing: its spans wait for the link, whose own write queues them.
func (s *PostgresStore) queueDigestReadSpanPlacements(ctx context.Context, tx pgx.Tx, owner string, digests ...string) error {
	if s.enqueueReadSpanPlacements == nil {
		return nil
	}
	return queueDigestBooks(ctx, tx, owner, digests, s.enqueueReadSpanPlacements)
}

// queuePluginDocumentReadSpans queues, in the caller's transaction, the
// placement of the Book each registered document is linked to. Registering a
// document links it automatically when one Book carries it, and spans stored
// earlier then become that Book's.
func (s *PostgresStore) queuePluginDocumentReadSpans(ctx context.Context, tx pgx.Tx, owner string, documents []domain.PluginDocument) error {
	if s.enqueueReadSpanPlacements == nil {
		return nil
	}
	digests := make([]string, 0, len(documents))
	for _, document := range documents {
		digests = append(digests, document.Digest)
	}
	return s.queueDigestReadSpanPlacements(ctx, tx, owner, digests...)
}

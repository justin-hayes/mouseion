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
	"github.com/justin-hayes/mouseion/internal/objectstore"
)

// ReadSpanPlacer locates one end of a Read span in a unit's text under the
// snapshot's extraction contract and matched Markup convention: the code-point
// offset and the precision it was matched at, or unit precision when nothing of
// the xpointer is in the document. The production one wraps
// epub.LocatePosition; the persistence package cannot import epub, whose tests
// import it.
type ReadSpanPlacer func(data []byte, spineIndex uint64, xpointer string, contract int, matched domain.MatchedConvention, unitText string) (offset int, precision domain.PositionPrecision, err error)

// ClassicalReadSpanPlacer locates one end of a Read span in the slice of the
// unit text one generated classical Library file's spine file holds: the file's
// bytes, the spine index, the xpointer and the slice's text, which it matches
// after NFC and whitespace collapsing. The offset is in the slice, so the caller
// shifts it into the unit. The production one is
// epub.LocateClassicalPosition.
type ClassicalReadSpanPlacer func(data []byte, spineIndex uint64, xpointer, sliceText string) (offset int, precision domain.PositionPrecision, err error)

// ReadSpanPlacementLocators are how placement reads a span's file: the EPUB
// locator for a pushed or EPUB-prepared Book, the classical locator for a
// generated one, and the Library file store a generated file's bytes come
// from. A locator or reader left nil places nothing, so a caller without a
// Library file store leaves a classical Book's spans unplaced.
type ReadSpanPlacementLocators struct {
	Place           ReadSpanPlacer
	PlaceClassical  ClassicalReadSpanPlacer
	ReadLibraryFile LibraryFileReader
}

// ResolveBookReadSpansWithPlanning places every pending Read span of the Book in
// its current completed analysis, then queues Study planning for its language.
// Each end is placed independently with the locator that
// anchors progress sync xpointers. A span whose ends are in the same unit and
// are both placed to a character becomes one placement. One whose ends are in
// different units becomes a piece for every unit it crosses in reading order:
// from its start to the end of the start's unit, the whole text of each unit
// between, and from the start of the end's unit to the end. A piece in a unit the
// analysis does not select is left out and the span recorded as outside the
// analysed text, naming the first such unit, since the table allows one reason
// row per span. An end in a spine item the analysis has no unit for is outside
// the analysed text too, and the end that is in a unit still keeps its piece. An
// end placed only to its unit is recorded as too coarse, with no pieces, and a
// start at or after its end as ends out of order. catchUp also re-places every
// span of the Book's current generated classical Library file, including ones
// already placed, so the ship-time catch-up redoes what the whole-unit rule
// stored; an ordinary job leaves them alone. retryTooCoarse also re-places every
// span refused as too_coarse in the current analysis, so the one-time catch-up
// after the empty-element rule gets one attempt at what it refused before
// (#3840); an ordinary job leaves them alone. A span whose digest the
// analysis's content revision does not accept is recorded as another file (ADR
// 0149), and a Book with no analysis records no analysis. A span from the Book's
// current generated classical Library file is placed inside the slice of the
// Book's one Reading unit each of its spine files holds, its ends shifted to
// unit offsets; a span from a superseded generated file, or one of whose ends
// the classical locator cannot align, is kept and recorded as a classical file.
// Every linked span records a placement or a reason once the job has run;
// placing twice changes nothing, and when the Book's analysis changes while it
// runs it stores nothing,
// since the new analysis queues its own run. Read text comes only from placed
// spans, so a placed span that changes it must plan again; planning is queued in
// the same transaction after the placements when enqueue is not nil, and a crash
// cannot leave them stored with no plan (spec #3349, ADR 0159 §6).
func resolveBookReadSpansWithPlanning(ctx context.Context, pool *pgxpool.Pool, objects objectstore.Store, owner, bookID string, catchUp, retryTooCoarse bool, locators ReadSpanPlacementLocators, enqueue StudyPlanningEnqueuer) error {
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
		spans, err := q.ListBookReadSpansToPlace(ctx, sqlcgen.ListBookReadSpansToPlaceParams{Owner: owner, Book: bookID, CatchUp: catchUp, RetryTooCoarse: retryTooCoarse})
		if err != nil || len(spans) == 0 {
			return err
		}
		results, err := readSpanPlacementResults(ctx, q, objects, owner, bookID, current, hasAnalysis, spans, locators)
		if err != nil {
			return err
		}
		if err := storeReadSpanPlacementsIfCurrent(ctx, q, owner, bookID, current.AnalysisRunID, hasAnalysis, results); err != nil {
			return err
		}
		return queueBookStudyPlanningTx(ctx, tx, owner, bookID, enqueue)
	})
}

// readSpanPlacementResults is the rows to store for each pending span, or only
// no analysis when the Book has no current one.
func readSpanPlacementResults(ctx context.Context, q *sqlcgen.Queries, objects objectstore.Store, owner, bookID string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, hasAnalysis bool, spans []sqlcgen.ListBookReadSpansToPlaceRow, locators ReadSpanPlacementLocators) ([]readSpanPlacement, error) {
	if !hasAnalysis {
		return readSpansWithoutAnalysis(owner, spans), nil
	}
	placing, err := newReadSpanPlacing(ctx, q, objects, owner, bookID, current, locators)
	if err != nil {
		return nil, err
	}
	return placing.placeAll(ctx, spans)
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
// accepts, the snapshot's units in reading order, and the current generated
// classical Library file's spine mapping.
type readSpanPlacing struct {
	owner   string
	current sqlcgen.GetBookCurrentAnalysisForLookupsRow
	source  sqlcgen.GetBookPositionAnchorSourceRow
	// content is the revision's bytes, fetched once from the bucket.
	content   []byte
	digests   map[string]bool
	generated map[string]bool // Document digests of generated classical Library files
	spine     spineMapping    // the current generated file's spine slices
	// units is the snapshot's units in reading order, so a span's pieces follow
	// the text, and bySpine is each unit's place in it.
	units    []readSpanUnit
	bySpine  map[int64]int
	locators ReadSpanPlacementLocators
	// runes is each unit's text as runes, converted once so a Book's many
	// spans do not rebuild it each time.
	runes map[string][]rune
	// generatedFile is the current generated file's bytes, read at most once.
	generatedFile generatedFileCache
}

func newReadSpanPlacing(ctx context.Context, q *sqlcgen.Queries, objects objectstore.Store, owner, bookID string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, locators ReadSpanPlacementLocators) (*readSpanPlacing, error) {
	source, err := q.GetBookPositionAnchorSource(ctx, sqlcgen.GetBookPositionAnchorSourceParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("read the revision of analysis %s: %w", current.AnalysisRunID, err)
	}
	content, err := loadSourceContent(ctx, objects, source.ContentObjectKey)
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
	generated, err := generatedLibraryFileDocumentDigests(ctx, q, owner, bookID)
	if err != nil {
		return nil, err
	}
	spine, err := currentGeneratedSpineMapping(ctx, q, owner, bookID)
	if err != nil {
		return nil, err
	}
	placing := &readSpanPlacing{
		owner: owner, current: current, source: source, content: content,
		digests:       make(map[string]bool, len(digests)),
		generated:     generated,
		spine:         spine,
		units:         rows,
		bySpine:       make(map[int64]int, len(rows)),
		locators:      locators,
		generatedFile: generatedFileCache{sha256: spine.sha256, reader: locators.ReadLibraryFile},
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

// placeAll is the rows of every span that could be tried.
func (p *readSpanPlacing) placeAll(ctx context.Context, spans []sqlcgen.ListBookReadSpansToPlaceRow) ([]readSpanPlacement, error) {
	results := make([]readSpanPlacement, 0, len(spans))
	for _, span := range spans {
		result, err := p.placeSpan(ctx, span)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

// placeSpan is the rows of one span.
func (p *readSpanPlacing) placeSpan(ctx context.Context, span sqlcgen.ListBookReadSpansToPlaceRow) (readSpanPlacement, error) {
	// A classical Book's generated Library file spreads one Reading unit over
	// many spine files, so its xpointers are placed inside each spine file's
	// slice of the unit. A superseded file's digest maps nothing and is kept.
	if p.spine.current(span.DocumentDigest) {
		return p.placeClassicalSpan(ctx, span)
	}
	if p.generated[span.DocumentDigest] {
		return readSpanPlacement{spanID: span.ID, puts: []sqlcgen.PutReadSpanPlacementParams{p.unplacedParams(span.ID, "", domain.ReadSpanClassicalFile)}}, nil
	}
	// another_file is a reason of the current run: the revision is fixed until
	// the analysis is replaced.
	if !p.digests[span.DocumentDigest] {
		return readSpanPlacement{spanID: span.ID, puts: []sqlcgen.PutReadSpanPlacementParams{p.unplacedParams(span.ID, "", domain.ReadSpanAnotherFile)}}, nil
	}
	startSpine, err := domain.ParseDocFragment(span.StartXpointer)
	if err != nil {
		return readSpanPlacement{}, fmt.Errorf("place Read span %s: %w", span.ID, err)
	}
	endSpine, err := domain.ParseDocFragment(span.EndXpointer)
	if err != nil {
		return readSpanPlacement{}, fmt.Errorf("place Read span %s: %w", span.ID, err)
	}
	startIndex, startInText := p.bySpine[int64(startSpine)] //nolint:gosec // a spine index has at most nine digits
	endIndex, endInText := p.bySpine[int64(endSpine)]       //nolint:gosec // a spine index has at most nine digits
	if !startInText || !endInText {
		plan, err := p.missingEndPieces(span, startSpine, endSpine, startIndex, endIndex, startInText, endInText)
		if err != nil {
			return readSpanPlacement{}, err
		}
		return p.planResult(span.ID, plan), nil
	}
	if startIndex > endIndex {
		return readSpanPlacement{spanID: span.ID, puts: []sqlcgen.PutReadSpanPlacementParams{p.unplacedParams(span.ID, p.units[startIndex].UnitID, domain.ReadSpanEndsOutOfOrder)}}, nil
	}
	plan, err := p.spanPieces(span, startIndex, endIndex)
	if err != nil {
		return readSpanPlacement{}, err
	}
	if plan.refused != nil {
		return readSpanPlacement{spanID: span.ID, puts: []sqlcgen.PutReadSpanPlacementParams{p.unplacedParams(span.ID, plan.refused.Unit, plan.refused.Reason)}}, nil
	}
	if len(plan.pieces) == 0 && plan.outside == nil {
		// The span covers no characters: there is no text to place, but it is
		// no longer pending either.
		plan.outside = &readSpanRefusal{Reason: domain.ReadSpanOutsideAnalysedText}
	}
	return p.planResult(span.ID, plan), nil
}

// placeClassicalSpan places both ends of a Read span from the Book's current
// generated classical Library file. Each end is located in the slice of the
// Book's one Reading unit its spine file holds and shifted to a unit offset, so
// a span that starts and ends in different spine files becomes one piece in
// reading order. A Book whose analysis is not one selected unit, a spine file
// that holds no unit text, a stored range outside the unit text, a missing
// locator or file and an end the locator cannot align all leave the span
// unplaced as a classical file, as a superseded file's span is.
func (p *readSpanPlacing) placeClassicalSpan(ctx context.Context, span sqlcgen.ListBookReadSpansToPlaceRow) (readSpanPlacement, error) {
	unplaced := readSpanPlacement{spanID: span.ID, puts: []sqlcgen.PutReadSpanPlacementParams{p.unplacedParams(span.ID, "", domain.ReadSpanClassicalFile)}}
	if len(p.units) != 1 || !p.units[0].Selected {
		return unplaced, nil
	}
	unit := p.units[0]
	startSpine, err := domain.ParseDocFragment(span.StartXpointer)
	if err != nil {
		return unplaced, nil //nolint:nilerr // an xpointer that names no spine file leaves the span unplaced
	}
	endSpine, err := domain.ParseDocFragment(span.EndXpointer)
	if err != nil {
		return unplaced, nil //nolint:nilerr // an xpointer that names no spine file leaves the span unplaced
	}
	startRange, startMapped := p.spine.slice(span.DocumentDigest, int(startSpine)) //nolint:gosec // a spine index has at most nine digits
	endRange, endMapped := p.spine.slice(span.DocumentDigest, int(endSpine))       //nolint:gosec // a spine index has at most nine digits
	text := p.unitRunes(unit)
	startSlice, startOK := unitTextSlice(text, startRange)
	endSlice, endOK := unitTextSlice(text, endRange)
	if !startMapped || !endMapped || !startOK || !endOK {
		return unplaced, nil
	}
	if p.locators.PlaceClassical == nil || p.locators.ReadLibraryFile == nil {
		return unplaced, nil
	}
	data, err := p.generatedFile.bytes(ctx)
	if err != nil {
		return readSpanPlacement{}, err
	}
	if len(data) == 0 {
		return unplaced, nil
	}
	start, err := p.placeClassicalEnd(span.ID, "start", data, startSpine, span.StartXpointer, string(startSlice))
	if err != nil {
		return readSpanPlacement{}, err
	}
	end, err := p.placeClassicalEnd(span.ID, "end", data, endSpine, span.EndXpointer, string(endSlice))
	if err != nil {
		return readSpanPlacement{}, err
	}
	if start.refused != nil || end.refused != nil {
		return unplaced, nil
	}
	unitStart := int(startRange.StartOffset) + start.offset
	unitEnd := int(endRange.StartOffset) + end.offset
	if unitStart >= unitEnd {
		return unplaced, nil
	}
	return readSpanPlacement{spanID: span.ID, puts: []sqlcgen.PutReadSpanPlacementParams{p.placedParams(span.ID, readSpanPiece{
		unitID: unit.UnitID, start: unitStart, end: unitEnd,
		startPrecision: start.precision, endPrecision: end.precision,
	})}}, nil
}

// placeClassicalEnd places one end of a span in the slice its spine file holds.
// An xpointer the classical locator can align only to the slice as a whole is a
// refusal: the span cannot be placed to a character.
func (p *readSpanPlacing) placeClassicalEnd(spanID, end string, data []byte, spine uint64, xpointer, sliceText string) (readSpanEnd, error) {
	offset, precision, err := p.locators.PlaceClassical(data, spine, xpointer, sliceText)
	if err != nil {
		return readSpanEnd{}, fmt.Errorf("locate the %s of Read span %s: %w", end, spanID, err)
	}
	if precision == domain.PositionPrecisionUnit {
		return readSpanEnd{refused: &readSpanRefusal{Reason: domain.ReadSpanClassicalFile}}, nil
	}
	return readSpanEnd{offset: offset, precision: precision}, nil
}

// unitRunes is a unit's text as runes, converted once so a Book's many spans do
// not rebuild it each time.
func (p *readSpanPlacing) unitRunes(unit readSpanUnit) []rune {
	if runes, read := p.runes[unit.UnitID]; read {
		return runes
	}
	runes := []rune(unit.Text)
	if p.runes == nil {
		p.runes = map[string][]rune{}
	}
	p.runes[unit.UnitID] = runes
	return runes
}

// unitTextSlice is the runes a stored range holds, and false when the range lies
// outside the unit text or holds none: a broken file is never guessed at.
func unitTextSlice(text []rune, textRange domain.LibraryFileTextRange) ([]rune, bool) {
	if textRange.StartOffset < 0 || textRange.EndOffset > int64(len(text)) || textRange.EndOffset <= textRange.StartOffset {
		return nil, false
	}
	return text[textRange.StartOffset:textRange.EndOffset], true
}

// missingEndPieces is the pieces of a span with at least one end in a spine item
// the analysis has no unit for. That end is outside the analysed text, and the
// end that is in a unit keeps its piece. Both ends outside is one outside
// reason and no piece.
func (p *readSpanPlacing) missingEndPieces(span sqlcgen.ListBookReadSpansToPlaceRow, startSpine, endSpine uint64, startIndex, endIndex int, startInText, endInText bool) (readSpanPieces, error) {
	plan := readSpanPieces{}
	switch {
	case !startInText && !endInText:
		plan.outside = &readSpanRefusal{Reason: domain.ReadSpanOutsideAnalysedText}
	case !startInText:
		if startSpine > endSpine {
			plan.refused = &readSpanRefusal{Unit: p.units[endIndex].UnitID, Reason: domain.ReadSpanEndsOutOfOrder}
			break
		}
		end, err := p.placeEnd(span.ID, "end", p.units[endIndex], span.EndXpointer)
		if err != nil {
			return readSpanPieces{}, err
		}
		addTailPiece(&plan, p.units[endIndex], end)
		if plan.outside == nil {
			plan.outside = &readSpanRefusal{Reason: domain.ReadSpanOutsideAnalysedText}
		}
	default:
		if startSpine > endSpine {
			plan.refused = &readSpanRefusal{Unit: p.units[startIndex].UnitID, Reason: domain.ReadSpanEndsOutOfOrder}
			break
		}
		start, err := p.placeEnd(span.ID, "start", p.units[startIndex], span.StartXpointer)
		if err != nil {
			return readSpanPieces{}, err
		}
		addHeadPiece(&plan, p.units[startIndex], start)
		if plan.outside == nil {
			plan.outside = &readSpanRefusal{Reason: domain.ReadSpanOutsideAnalysedText}
		}
	}
	return plan, nil
}

// planResult is the rows of a span's pieces and its one reason, when it has one.
func (p *readSpanPlacing) planResult(spanID string, plan readSpanPieces) readSpanPlacement {
	result := readSpanPlacement{spanID: spanID}
	for _, piece := range plan.pieces {
		result.puts = append(result.puts, p.placedParams(spanID, piece))
	}
	if plan.outside != nil {
		result.puts = append(result.puts, p.unplacedParams(spanID, plan.outside.Unit, plan.outside.Reason))
	}
	return result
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
	offset, precision, err := p.locators.Place(p.content, spine, xpointer, p.source.SchemaVersion, positionAnchorSourceConvention(p.source), unit.Text)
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

// unplacedParams is a span's reason row. Another file carries no corpus, and a
// reason tried against a spine item with no unit carries none either; every
// other reason names its corpus and, when it has one, the unit it was tried
// against.
func (p *readSpanPlacing) unplacedParams(spanID, unit string, reason domain.ReadSpanUnplacedReason) sqlcgen.PutReadSpanPlacementParams {
	put := sqlcgen.PutReadSpanPlacementParams{
		Owner: p.owner, Span: spanID, AnalysisRun: nullableUUIDArg(p.current.AnalysisRunID),
		Reason: pgtype.Text{Valid: true, String: string(reason)},
	}
	if reason == domain.ReadSpanAnotherFile || reason == domain.ReadSpanClassicalFile {
		return put
	}
	put.Corpus = nullableUUIDArg(p.current.CorpusID)
	if unit != "" {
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

// BookReadSpans is the owner's Book's Read spans with no placed piece in its
// current analysis, by reason, and its spans waiting for an analysis when it has
// none. A span with at least one placed piece is not counted; a span wholly
// outside the analysed text is.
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

// BookOlderCopyDevices lists the owner's Devices whose latest report linked to
// the Book came after its current pushed Library file became current under a
// Document digest the Book's current content revision does not accept, newest
// report first, with how many of each Device's Read spans from that digest are
// unplaced as another file in the Book's current analysis (spec #4295).
func (s *PostgresStore) BookOlderCopyDevices(ctx context.Context, owner, bookID string) ([]domain.OlderCopyDevice, error) {
	rows, err := s.queries().BookOlderCopyDevices(ctx, sqlcgen.BookOlderCopyDevicesParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, err
	}
	devices := make([]domain.OlderCopyDevice, 0, len(rows))
	for _, row := range rows {
		devices = append(devices, domain.OlderCopyDevice{
			DeviceID: row.DeviceID, DeviceName: row.DeviceName,
			LastReportAt: row.LastReportAt, UnplacedReadSpans: int(row.UnplacedReadSpans),
		})
	}
	return devices, nil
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

// ListBooksWithRefusedReadSpans lists every Book with a Read span refused as
// too_coarse in its current analysis, for the one-time catch-up after the
// empty-element rule (#3840).
func ListBooksWithRefusedReadSpans(ctx context.Context, pool *pgxpool.Pool) ([]ReadSpanPlacementTarget, error) {
	rows, err := sqlcgen.New(pool).ListBooksWithRefusedReadSpans(ctx)
	if err != nil {
		return nil, fmt.Errorf("find Books with refused Read spans: %w", err)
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

// ResolveBookReadSpansWithPlanning places the Book's Read spans on the store's
// pool, so analysis reaches it through the store instead of holding a pool
// (ADR 0185 §3).
func (s *PostgresStore) ResolveBookReadSpansWithPlanning(ctx context.Context, owner, bookID string, catchUp, retryTooCoarse bool, locators ReadSpanPlacementLocators, enqueue StudyPlanningEnqueuer) error {
	return resolveBookReadSpansWithPlanning(ctx, s.pool, s.objects, owner, bookID, catchUp, retryTooCoarse, locators, enqueue)
}

// ListBooksWithReadSpansToPlace lists the Books with Read spans to place on the
// store's pool, so analysis reaches it through the store (ADR 0185 §3).
func (s *PostgresStore) ListBooksWithReadSpansToPlace(ctx context.Context) ([]ReadSpanPlacementTarget, error) {
	return ListBooksWithReadSpansToPlace(ctx, s.pool)
}

// ListBooksWithRefusedReadSpans lists the Books with a Read span refused as
// too_coarse in the current analysis, on the store's pool.
func (s *PostgresStore) ListBooksWithRefusedReadSpans(ctx context.Context) ([]ReadSpanPlacementTarget, error) {
	return ListBooksWithRefusedReadSpans(ctx, s.pool)
}

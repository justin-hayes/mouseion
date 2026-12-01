package persistence

import (
	"context"
	"fmt"
	"time"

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
// are both placed to a character becomes one placement; an end placed only to
// its unit is recorded as too coarse, and a start at or after its end as ends
// out of order. A span whose digest the analysis's content revision does not
// accept is recorded as another file (ADR 0149), and a Book with no analysis
// records no analysis. A span whose ends are in different units, or in a unit
// the analysis leaves out, stays pending for the next placement ticket. Placing
// twice changes nothing, and when the Book's analysis changes while it runs it
// stores nothing, since the new analysis queues its own run.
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

// readSpanPlacementResults is the row to store for each pending span, or only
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

// readSpanPlacement is one row to store for a Read span.
type readSpanPlacement struct {
	spanID string
	put    sqlcgen.PutReadSpanPlacementParams
}

// readSpansWithoutAnalysis records every pending span as waiting for the Book's
// analysis.
func readSpansWithoutAnalysis(owner string, spans []sqlcgen.ListBookReadSpansToPlaceRow) []readSpanPlacement {
	results := make([]readSpanPlacement, len(spans))
	for i, span := range spans {
		results[i] = readSpanPlacement{spanID: span.ID, put: sqlcgen.PutReadSpanPlacementParams{
			Owner: owner, Span: span.ID, Reason: pgtype.Text{Valid: true, String: string(domain.ReadSpanNoAnalysis)},
		}}
	}
	return results
}

// readSpanPlacing is what placing a Book's Read spans reads: the current
// analysis, the revision's bytes and extraction contract, the digests it
// accepts, and the snapshot's units by spine position.
type readSpanPlacing struct {
	owner   string
	current sqlcgen.GetBookCurrentAnalysisForLookupsRow
	source  sqlcgen.GetBookPositionAnchorSourceRow
	digests map[string]bool
	bySpine map[int64]sqlcgen.ListSnapshotUnitsForHighlightsRow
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
		bySpine: map[int64]sqlcgen.ListSnapshotUnitsForHighlightsRow{},
		place:   place,
	}
	for _, digest := range digests {
		placing.digests[digest] = true
	}
	for _, unit := range rows {
		if _, seen := placing.bySpine[unit.SpineIndex]; !seen {
			placing.bySpine[unit.SpineIndex] = unit
		}
	}
	return placing, nil
}

// placeAll is the rows of the spans that could be tried. A span whose ends are
// in different units, or in a unit the analysis leaves out, is left pending: the
// next placement ticket records it.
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

// placeSpan is the row of one span, and false when it is left pending.
func (p *readSpanPlacing) placeSpan(span sqlcgen.ListBookReadSpansToPlaceRow) (readSpanPlacement, bool, error) {
	result := readSpanPlacement{spanID: span.ID, put: sqlcgen.PutReadSpanPlacementParams{
		Owner: p.owner, Span: span.ID, AnalysisRun: nullableUUIDArg(p.current.AnalysisRunID),
	}}
	// another_file is a reason of the current run: the revision is fixed until
	// the analysis is replaced.
	if !p.digests[span.DocumentDigest] {
		result.put.Reason = pgtype.Text{Valid: true, String: string(domain.ReadSpanAnotherFile)}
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
	if startSpine != endSpine {
		return result, false, nil // a screen across units: the next placement ticket
	}
	unit, ok := p.bySpine[int64(startSpine)] //nolint:gosec // a spine index has at most nine digits
	if !ok || !unit.Selected {
		return result, false, nil // unanalysed text: the next placement ticket
	}
	startOffset, startPrecision, err := p.place(p.source.Content, startSpine, span.StartXpointer, p.source.SchemaVersion, unit.Text)
	if err != nil {
		return result, false, fmt.Errorf("locate the start of Read span %s: %w", span.ID, err)
	}
	endOffset, endPrecision, err := p.place(p.source.Content, endSpine, span.EndXpointer, p.source.SchemaVersion, unit.Text)
	if err != nil {
		return result, false, fmt.Errorf("locate the end of Read span %s: %w", span.ID, err)
	}
	result.put.Corpus = nullableUUIDArg(p.current.CorpusID)
	result.put.Unit = pgtype.Text{Valid: true, String: unit.UnitID}
	if startPrecision == domain.PositionPrecisionUnit || endPrecision == domain.PositionPrecisionUnit {
		result.put.Reason = pgtype.Text{Valid: true, String: string(domain.ReadSpanTooCoarse)}
		return result, true, nil
	}
	if startOffset >= endOffset {
		result.put.Reason = pgtype.Text{Valid: true, String: string(domain.ReadSpanEndsOutOfOrder)}
		return result, true, nil
	}
	result.put.SpanStart = pgtype.Int8{Valid: true, Int64: int64(startOffset)}
	result.put.SpanEnd = pgtype.Int8{Valid: true, Int64: int64(endOffset)}
	result.put.StartPrecision = pgtype.Text{Valid: true, String: string(startPrecision)}
	result.put.EndPrecision = pgtype.Text{Valid: true, String: string(endPrecision)}
	return result, true, nil
}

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
		if err := q.PutReadSpanPlacement(ctx, result.put); err != nil {
			return fmt.Errorf("store a placement of Read span %s: %w", result.spanID, err)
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

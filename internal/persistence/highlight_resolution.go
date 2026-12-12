package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ResolveBookHighlights ties the Book's Highlights to the sentences they cover
// against the Book's current completed analysis: the ones that have no
// resolution yet, and, for a classical Book, every Highlight of its current
// generated Library file. A Highlight resolves when its text is found exactly
// once in the unit its xpointers name, and an analysed sentence overlaps the
// match; otherwise it is unresolved with a reason. A Highlight from such a
// file's digest is matched inside the slice of the Book's Reading unit its
// spine file holds, because the file spreads that unit over many spine files. A
// Highlight from a superseded classical Library file is matched across the
// whole unit instead. It looks at no other Book and not at the Corpus.
// Re-resolving an unchanged Highlight stores the same result, so running it
// again changes nothing visible. It holds the Book's row shared, so the analysis
// cannot be published, nor a Document unlinked, while it runs: a publication
// waits and queues its own run.
func (s *PostgresStore) ResolveBookHighlights(ctx context.Context, owner, bookID string) error {
	return ResolveBookHighlights(ctx, s.pool, owner, bookID)
}

// ResolveBookHighlights is PostgresStore.ResolveBookHighlights over a pool, for
// the River worker that holds only the pool.
func ResolveBookHighlights(ctx context.Context, pool *pgxpool.Pool, owner, bookID string) error {
	return withTx(ctx, pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		// Publication and unlink lock the Book for update: holding it shared
		// until commit keeps the analysis and the links as read below.
		if err := q.LockBookShared(ctx, sqlcgen.LockBookSharedParams{Owner: owner, ID: bookID}); err != nil {
			return fmt.Errorf("lock Book %s to resolve its Highlights: %w", bookID, err)
		}
		current, hasAnalysis, err := currentAnalysisForLookups(ctx, q, owner, bookID)
		if err != nil {
			return err
		}
		highlights, err := q.ListBookHighlightsToResolve(ctx, sqlcgen.ListBookHighlightsToResolveParams{Owner: owner, Book: bookID})
		if err != nil || len(highlights) == 0 {
			return err
		}
		results, err := highlightResults(ctx, q, owner, bookID, current, hasAnalysis, highlights)
		if err != nil {
			return err
		}
		for _, result := range results {
			if err := storeHighlightResult(ctx, q, owner, result); err != nil {
				return err
			}
		}
		return nil
	})
}

// highlightResults is the resolution of each Highlight against the Book's
// current analysis, or without one.
func highlightResults(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, hasAnalysis bool, highlights []sqlcgen.ListBookHighlightsToResolveRow) ([]highlightResult, error) {
	if hasAnalysis {
		return resolveHighlightsAgainstAnalysis(ctx, q, owner, bookID, current, highlights)
	}
	return unresolvedHighlightsWithoutAnalysis(ctx, q, owner, bookID, highlights)
}

// highlightResult is one Highlight's resolution as it is stored: the row, and
// the sentences a resolved Highlight covers.
type highlightResult struct {
	put       sqlcgen.PutHighlightResolutionParams
	sentences []int64
}

// storeHighlightResult replaces the Highlight's resolution and covered sentences.
func storeHighlightResult(ctx context.Context, q *sqlcgen.Queries, owner string, result highlightResult) error {
	if err := q.ClearHighlightResolution(ctx, sqlcgen.ClearHighlightResolutionParams{Owner: owner, Highlight: result.put.Highlight}); err != nil {
		return fmt.Errorf("clear a Highlight resolution: %w", err)
	}
	if err := q.PutHighlightResolution(ctx, result.put); err != nil {
		return fmt.Errorf("store a Highlight resolution: %w", err)
	}
	if len(result.sentences) == 0 {
		return nil
	}
	if err := q.PutHighlightSentences(ctx, sqlcgen.PutHighlightSentencesParams{
		Owner: owner, Highlight: result.put.Highlight, AnalysisRun: result.put.AnalysisRun.String(), Corpus: result.put.Corpus.String(),
		Unit: result.put.Unit.String, Ordinals: result.sentences,
	}); err != nil {
		return fmt.Errorf("store the sentences a Highlight covers: %w", err)
	}
	return nil
}

// unresolvedHighlightsWithoutAnalysis is the resolution of every Highlight of a
// Book with no current completed analysis: no text when the Book was never
// acquired, otherwise no analysis.
func unresolvedHighlightsWithoutAnalysis(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, highlights []sqlcgen.ListBookHighlightsToResolveRow) ([]highlightResult, error) {
	hasText, err := q.BookHasSourceText(ctx, sqlcgen.BookHasSourceTextParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("check the text of Book %s: %w", bookID, err)
	}
	reason := domain.HighlightNoAnalysis
	if !hasText {
		reason = domain.HighlightNoText
	}
	results := make([]highlightResult, len(highlights))
	for i, h := range highlights {
		results[i] = unresolvedHighlight(owner, h.ID, "", reason)
	}
	return results, nil
}

// highlightResolver finds Highlights in the units of one analysis, reading each
// unit's sentences once.
type highlightResolver struct {
	q         *sqlcgen.Queries
	owner     string
	current   sqlcgen.GetBookCurrentAnalysisForLookupsRow
	units     []sqlcgen.ListSnapshotUnitsForHighlightsRow
	bySpine   map[int64]sqlcgen.ListSnapshotUnitsForHighlightsRow
	generated map[string]bool                           // Document digests of generated Library files
	spine     spineMapping                              // the current generated file's spine slices
	runes     map[string][]rune                         // the unit's text as runes, by unit
	sentences map[string][]domain.HighlightSentenceSpan // by unit
}

// resolveHighlightsAgainstAnalysis finds each Highlight in the unit of the
// analysis its xpointers name; for the current generated classical Library file
// it finds it in the slice of that unit its spine file holds, and for any other
// generated classical file across the Book's whole unit.
func resolveHighlightsAgainstAnalysis(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, highlights []sqlcgen.ListBookHighlightsToResolveRow) ([]highlightResult, error) {
	units, err := q.ListSnapshotUnitsForHighlights(ctx, sqlcgen.ListSnapshotUnitsForHighlightsParams{Owner: owner, Source: current.SourceMaterialID, Snapshot: current.SnapshotID})
	if err != nil {
		return nil, fmt.Errorf("load the units of analysis %s: %w", current.AnalysisRunID, err)
	}
	generated, err := generatedLibraryFileDocumentDigests(ctx, q, owner, bookID)
	if err != nil {
		return nil, err
	}
	spine, err := currentGeneratedSpineMapping(ctx, q, owner, bookID)
	if err != nil {
		return nil, err
	}
	r := &highlightResolver{
		q: q, owner: owner, current: current, units: units,
		bySpine:   map[int64]sqlcgen.ListSnapshotUnitsForHighlightsRow{},
		generated: generated,
		spine:     spine,
		runes:     map[string][]rune{},
		sentences: map[string][]domain.HighlightSentenceSpan{},
	}
	for _, u := range units {
		if _, seen := r.bySpine[u.SpineIndex]; !seen {
			r.bySpine[u.SpineIndex] = u
		}
	}
	results := make([]highlightResult, len(highlights))
	for i, h := range highlights {
		if results[i], err = r.resolve(ctx, h); err != nil {
			return nil, err
		}
	}
	return results, nil
}

// resolve is the resolution of one Highlight: the checks that need no text
// first (an edit on the device, the xpointers), then the unit's, then the match
// and the sentences it overlaps. A Highlight from the Book's current generated
// classical Library file is matched inside its spine file's slice of the unit; a
// Highlight from any other generated file — a superseded file, or a file from
// another content revision — skips the xpointer check and matches across the
// Book's whole unit.
func (r *highlightResolver) resolve(ctx context.Context, h sqlcgen.ListBookHighlightsToResolveRow) (highlightResult, error) {
	if h.TextEdited {
		return r.unresolved(h, domain.HighlightTextEdited), nil
	}
	if r.spine.current(h.DocumentDigest) {
		return r.resolveInSpineSlice(ctx, h)
	}
	if r.generated[h.DocumentDigest] {
		return r.resolveAcrossWholeUnit(ctx, h)
	}
	spine, reason := domain.HighlightSpineIndex(h.Pos0, h.Pos1)
	if reason != "" {
		return r.unresolved(h, reason), nil
	}
	unit, ok := r.bySpine[int64(spine)] //nolint:gosec // a spine index has at most nine digits
	if !ok || !unit.Selected {
		return r.unresolved(h, domain.HighlightOutsideAnalysedText), nil
	}
	return r.resolveInUnit(ctx, h, unit)
}

// resolveInSpineSlice matches a Highlight from the Book's current generated
// Library file inside the slice of the unit text its spine file holds, then
// shifts the span back to unit offsets. A spine file that holds no unit text —
// the title page, the imprint, the colophon, or an index no file has — has no
// slice, so the text is not found rather than guessed from elsewhere in the
// Work.
func (r *highlightResolver) resolveInSpineSlice(ctx context.Context, h sqlcgen.ListBookHighlightsToResolveRow) (highlightResult, error) {
	spine, reason := domain.HighlightSpineIndex(h.Pos0, h.Pos1)
	if reason != "" {
		return r.unresolved(h, reason), nil
	}
	if len(r.units) != 1 || !r.units[0].Selected {
		return r.unresolved(h, domain.HighlightOutsideAnalysedText), nil
	}
	textRange, ok := r.spine.slice(h.DocumentDigest, int(spine)) //nolint:gosec // a spine index has at most nine digits
	if !ok {
		return r.unresolved(h, domain.HighlightNotFound), nil
	}
	unit := r.units[0]
	slice, ok := unitTextSlice(r.unitRunes(unit), textRange)
	if !ok {
		// A stored range outside the unit text is a broken file, never a guess.
		return r.unresolved(h, domain.HighlightNotFound), nil
	}
	return r.resolveMatch(ctx, h, unit, string(slice), textRange.StartOffset)
}

// unitRunes is the unit's text as runes, converted once so re-resolving a
// Book's Highlights does not rebuild it each time.
func (r *highlightResolver) unitRunes(unit sqlcgen.ListSnapshotUnitsForHighlightsRow) []rune {
	if runes, read := r.runes[unit.UnitID]; read {
		return runes
	}
	runes := []rune(unit.Text)
	r.runes[unit.UnitID] = runes
	return runes
}

// resolveAcrossWholeUnit matches a Highlight from a generated classical Library
// file other than the current one against the Book's one Reading unit, whatever
// spine file its xpointers name: that file spread the unit over many spine
// files, so no spine index selects the unit.
func (r *highlightResolver) resolveAcrossWholeUnit(ctx context.Context, h sqlcgen.ListBookHighlightsToResolveRow) (highlightResult, error) {
	if len(r.units) != 1 || !r.units[0].Selected {
		return r.unresolved(h, domain.HighlightOutsideAnalysedText), nil
	}
	return r.resolveInUnit(ctx, h, r.units[0])
}

// resolveInUnit matches the Highlight in one unit's whole text and maps it to
// the sentences it covers.
func (r *highlightResolver) resolveInUnit(ctx context.Context, h sqlcgen.ListBookHighlightsToResolveRow, unit sqlcgen.ListSnapshotUnitsForHighlightsRow) (highlightResult, error) {
	return r.resolveMatch(ctx, h, unit, unit.Text, 0)
}

// resolveMatch matches the Highlight in text, a slice of the unit's text that
// begins at offset, shifts the span back to unit offsets and maps it to the
// sentences it covers.
func (r *highlightResolver) resolveMatch(ctx context.Context, h sqlcgen.ListBookHighlightsToResolveRow, unit sqlcgen.ListSnapshotUnitsForHighlightsRow, text string, offset int64) (highlightResult, error) {
	span, reason := domain.MatchHighlight(text, h.Text)
	if reason != "" {
		return r.unresolved(h, reason), nil
	}
	span = domain.LookupSpan{Start: span.Start + int(offset), End: span.End + int(offset)}
	spans, err := r.unitSentences(ctx, unit.UnitID)
	if err != nil {
		return highlightResult{}, err
	}
	covered := domain.CoveredSentences(span, spans)
	if len(covered) == 0 {
		return r.unresolved(h, domain.HighlightOutsideAnalysedText), nil // text with no analysed sentence, such as trimmed front matter
	}
	result := resolvedHighlight(r.owner, h.ID, r.current.AnalysisRunID)
	result.put.Corpus = nullableUUIDArg(r.current.CorpusID)
	result.put.Unit = pgtype.Text{Valid: true, String: unit.UnitID}
	result.put.SpanStart = pgtype.Int8{Valid: true, Int64: int64(span.Start)}
	result.put.SpanEnd = pgtype.Int8{Valid: true, Int64: int64(span.End)}
	result.sentences = covered
	return result, nil
}

// unresolved is the Highlight's resolution without a span, for a reason.
func (r *highlightResolver) unresolved(h sqlcgen.ListBookHighlightsToResolveRow, reason domain.HighlightUnresolvedReason) highlightResult {
	return unresolvedHighlight(r.owner, h.ID, r.current.AnalysisRunID, reason)
}

// unitSentences is the analysed sentences of the unit, read once.
func (r *highlightResolver) unitSentences(ctx context.Context, unit string) ([]domain.HighlightSentenceSpan, error) {
	if spans, read := r.sentences[unit]; read {
		return spans, nil
	}
	rows, err := r.q.ListUnitSentenceSpans(ctx, sqlcgen.ListUnitSentenceSpansParams{Owner: r.owner, AnalysisRun: r.current.AnalysisRunID, Corpus: r.current.CorpusID, Unit: unit})
	if err != nil {
		return nil, fmt.Errorf("load the sentences of unit %s: %w", unit, err)
	}
	spans := make([]domain.HighlightSentenceSpan, len(rows))
	for i, row := range rows {
		spans[i] = domain.HighlightSentenceSpan{Ordinal: row.SentenceOrdinal, Start: row.StartOffset, End: row.EndOffset}
	}
	r.sentences[unit] = spans
	return spans, nil
}

// unresolvedHighlight is a resolution without a span, for a reason. analysisRun
// is empty for a Book with no current analysis.
func unresolvedHighlight(owner, highlightID, analysisRun string, reason domain.HighlightUnresolvedReason) highlightResult {
	result := resolvedHighlight(owner, highlightID, analysisRun)
	result.put.Reason = pgtype.Text{Valid: true, String: string(reason)}
	return result
}

// resolvedHighlight is a resolution with no reason, for the caller to fill in the
// corpus, unit, span and sentences.
func resolvedHighlight(owner, highlightID, analysisRun string) highlightResult {
	return highlightResult{put: sqlcgen.PutHighlightResolutionParams{Owner: owner, Highlight: highlightID, AnalysisRun: nullableUUIDArg(analysisRun)}}
}

// HighlightResolutionTarget is a Book with Highlights still to resolve. Revision
// says how many and when the latest arrived, so a Highlight that arrives later is
// a different target from one already queued.
type HighlightResolutionTarget struct {
	OwnerID, BookID string
	Revision        string
}

// highlightResolutionRevision keys a resolution on the analysis it is for too,
// so one queued while a job resolves against the previous analysis is not
// absorbed by that job, which stores nothing once the analysis has changed.
func highlightResolutionRevision(pending int64, latest time.Time, analysisRun string) string {
	return fmt.Sprintf("%d@%d@%s", pending, latest.UnixNano(), analysisRun)
}

// BookHighlightResolutionTargetTx is the Book's resolution target in the
// caller's transaction, and whether it has Highlights to resolve against its
// current analysis. Analysis publication calls it after promoting the new run.
func BookHighlightResolutionTargetTx(ctx context.Context, tx pgx.Tx, owner, bookID string) (HighlightResolutionTarget, bool, error) {
	row, err := sqlcgen.New(tx).CountBookHighlightsToResolve(ctx, sqlcgen.CountBookHighlightsToResolveParams{Owner: owner, Book: bookID})
	if err != nil {
		return HighlightResolutionTarget{}, false, fmt.Errorf("count the Highlights of Book %s to resolve: %w", bookID, err)
	}
	if row.Pending == 0 {
		return HighlightResolutionTarget{}, false, nil
	}
	return HighlightResolutionTarget{OwnerID: owner, BookID: bookID, Revision: highlightResolutionRevision(row.Pending, row.Latest, row.AnalysisRun)}, true, nil
}

// HighlightResolutionEnqueuer queues the resolution of one Book's Highlights in
// the caller's transaction. analysis.EnqueueHighlightResolutionTx is the
// production one.
type HighlightResolutionEnqueuer func(ctx context.Context, tx pgx.Tx, owner, bookID string) error

// SetHighlightResolutionEnqueuer makes every write that stores Highlights or
// links a Document digest queue the Book's resolution in its own transaction, so
// a crash never leaves the Highlights stored with no job.
func (s *PostgresStore) SetHighlightResolutionEnqueuer(enqueue HighlightResolutionEnqueuer) {
	s.enqueueHighlightResolution = enqueue
}

// queueDigestHighlightResolutions queues, in the caller's transaction, the
// resolution of each Book the digests are linked to. A digest linked to no Book
// queues nothing: its Highlights wait for the link, whose own write queues them.
func (s *PostgresStore) queueDigestHighlightResolutions(ctx context.Context, tx pgx.Tx, owner string, digests ...string) error {
	if s.enqueueHighlightResolution == nil {
		return nil
	}
	return queueDigestBooks(ctx, tx, owner, digests, s.enqueueHighlightResolution)
}

// ListBooksWithHighlightsToResolve lists every Book with a linked Highlight
// that has no resolution against the Book's current analysis, and every Book
// with a Highlight of its current generated classical Library file, whose
// Highlights are re-resolved inside their spine file's slice.
func ListBooksWithHighlightsToResolve(ctx context.Context, pool *pgxpool.Pool) ([]HighlightResolutionTarget, error) {
	rows, err := sqlcgen.New(pool).ListBooksWithHighlightsToResolve(ctx)
	if err != nil {
		return nil, fmt.Errorf("find Books with Highlights to resolve: %w", err)
	}
	targets := make([]HighlightResolutionTarget, len(rows))
	for i, row := range rows {
		targets[i] = HighlightResolutionTarget{OwnerID: row.OwnerID, BookID: row.BookID, Revision: highlightResolutionRevision(row.Pending, row.Latest, row.AnalysisRun)}
	}
	return targets, nil
}

// queueDigestBooks calls enqueue once for each Book the digests are linked to.
func queueDigestBooks(ctx context.Context, tx pgx.Tx, owner string, digests []string, enqueue func(ctx context.Context, tx pgx.Tx, owner, bookID string) error) error {
	q := sqlcgen.New(tx)
	queued := map[string]bool{}
	for _, digest := range digests {
		bookID, err := q.GetDocumentLinkBook(ctx, sqlcgen.GetDocumentLinkBookParams{Owner: owner, Document: digest})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("find the Book of a document: %w", err)
		}
		if queued[bookID] {
			continue
		}
		queued[bookID] = true
		if err := enqueue(ctx, tx, owner, bookID); err != nil {
			return err
		}
	}
	return nil
}

// IsSentenceHighlighted reports whether any of the owner's Highlights covers the
// sentence of the unit in the Book's current analysis.
func (s *PostgresStore) IsSentenceHighlighted(ctx context.Context, owner, bookID, unit string, sentenceOrdinal int64) (bool, error) {
	return s.queries().IsSentenceHighlighted(ctx, sqlcgen.IsSentenceHighlightedParams{Owner: owner, Book: bookID, Unit: unit, SentenceOrdinal: sentenceOrdinal})
}

// ListBooksWithHighlightsToResolve lists the Books with Highlights to resolve
// on the store's pool, so analysis reaches it through the store (ADR 0185 §3).
func (s *PostgresStore) ListBooksWithHighlightsToResolve(ctx context.Context) ([]HighlightResolutionTarget, error) {
	return ListBooksWithHighlightsToResolve(ctx, s.pool)
}

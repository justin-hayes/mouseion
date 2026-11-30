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

// ResolveBookHighlights tries to tie each of the Book's Highlights that has no
// resolution against the Book's current completed analysis to the sentences it
// covers. A Highlight resolves when its text is found exactly once in the unit
// its xpointers name, and an analysed sentence overlaps the match; otherwise it
// is unresolved with a reason. It looks at no other Book and not at the Corpus.
// A Highlight that already has a resolution against the current analysis is left
// alone, so running it again changes nothing. When the Book's analysis changes
// while it runs, it stores nothing: the new analysis queues its own run.
func (s *PostgresStore) ResolveBookHighlights(ctx context.Context, owner, bookID string) error {
	return ResolveBookHighlights(ctx, s.pool, owner, bookID)
}

// ResolveBookHighlights is PostgresStore.ResolveBookHighlights over a pool, for
// the River worker that holds only the pool.
func ResolveBookHighlights(ctx context.Context, pool *pgxpool.Pool, owner, bookID string) error {
	return withTx(ctx, pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		current, hasAnalysis, err := currentAnalysisForLookups(ctx, q, owner, bookID)
		if err != nil {
			return err
		}
		highlights, err := q.ListBookHighlightsToResolve(ctx, sqlcgen.ListBookHighlightsToResolveParams{Owner: owner, Book: bookID})
		if err != nil || len(highlights) == 0 {
			return err
		}
		var results []highlightResult
		if hasAnalysis {
			results, err = resolveHighlightsAgainstAnalysis(ctx, q, owner, current, highlights)
		} else {
			results, err = unresolvedHighlightsWithoutAnalysis(ctx, q, owner, bookID, highlights)
		}
		if err != nil {
			return err
		}
		again, _, err := currentAnalysisForLookups(ctx, q, owner, bookID)
		if err != nil || again.AnalysisRunID != current.AnalysisRunID {
			return err // the analysis changed while this ran: its own run follows
		}
		for _, result := range results {
			if err := storeHighlightResult(ctx, q, owner, result); err != nil {
				return err
			}
		}
		return nil
	})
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

// resolveHighlightsAgainstAnalysis finds each Highlight in the unit of the
// analysis its xpointers name.
func resolveHighlightsAgainstAnalysis(ctx context.Context, q *sqlcgen.Queries, owner string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, highlights []sqlcgen.ListBookHighlightsToResolveRow) ([]highlightResult, error) {
	units, err := q.ListSnapshotUnitsForHighlights(ctx, sqlcgen.ListSnapshotUnitsForHighlightsParams{Owner: owner, Source: current.SourceMaterialID, Snapshot: current.SnapshotID})
	if err != nil {
		return nil, fmt.Errorf("load the units of analysis %s: %w", current.AnalysisRunID, err)
	}
	bySpine := map[int64]sqlcgen.ListSnapshotUnitsForHighlightsRow{}
	for _, u := range units {
		if _, seen := bySpine[u.SpineIndex]; !seen {
			bySpine[u.SpineIndex] = u
		}
	}
	sentences := map[string][]domain.HighlightSentenceSpan{} // by unit, read once
	results := make([]highlightResult, len(highlights))
	for i, h := range highlights {
		reason, spine := domain.HighlightUnresolvedReason(""), uint64(0)
		if h.TextEdited {
			reason = domain.HighlightTextEdited
		} else {
			spine, reason = domain.HighlightSpineIndex(h.Pos0, h.Pos1)
		}
		if reason != "" {
			results[i] = unresolvedHighlight(owner, h.ID, current.AnalysisRunID, reason)
			continue
		}
		unit, ok := bySpine[int64(spine)] //nolint:gosec // a spine index is bounded by nine digits
		if !ok || !unit.Selected {
			results[i] = unresolvedHighlight(owner, h.ID, current.AnalysisRunID, domain.HighlightOutsideAnalysedText)
			continue
		}
		span, reason := domain.MatchHighlight(unit.Text, h.Text)
		if reason != "" {
			results[i] = unresolvedHighlight(owner, h.ID, current.AnalysisRunID, reason)
			continue
		}
		if _, read := sentences[unit.UnitID]; !read {
			rows, err := q.ListUnitSentenceSpans(ctx, sqlcgen.ListUnitSentenceSpansParams{Owner: owner, AnalysisRun: current.AnalysisRunID, Corpus: current.CorpusID, Unit: unit.UnitID})
			if err != nil {
				return nil, fmt.Errorf("load the sentences of unit %s: %w", unit.UnitID, err)
			}
			spans := make([]domain.HighlightSentenceSpan, len(rows))
			for j, row := range rows {
				spans[j] = domain.HighlightSentenceSpan{Ordinal: row.SentenceOrdinal, Start: row.StartOffset, End: row.EndOffset}
			}
			sentences[unit.UnitID] = spans
		}
		covered := domain.CoveredSentences(span, sentences[unit.UnitID])
		if len(covered) == 0 {
			results[i] = unresolvedHighlight(owner, h.ID, current.AnalysisRunID, domain.HighlightOutsideAnalysedText) // text with no analysed sentence, such as trimmed front matter
			continue
		}
		result := unresolvedHighlight(owner, h.ID, current.AnalysisRunID, "")
		result.put.Corpus = nullableUUIDArg(current.CorpusID)
		result.put.Unit = pgtype.Text{Valid: true, String: unit.UnitID}
		result.put.SpanStart = pgtype.Int8{Valid: true, Int64: int64(span.Start)}
		result.put.SpanEnd = pgtype.Int8{Valid: true, Int64: int64(span.End)}
		result.sentences = covered
		results[i] = result
	}
	return results, nil
}

// unresolvedHighlight is a resolution without a span: a reason, or none when
// the caller fills in the span. analysisRun is empty for a Book with no current
// analysis.
func unresolvedHighlight(owner, highlightID, analysisRun string, reason domain.HighlightUnresolvedReason) highlightResult {
	put := sqlcgen.PutHighlightResolutionParams{Owner: owner, Highlight: highlightID, AnalysisRun: nullableUUIDArg(analysisRun)}
	if reason != "" {
		put.Reason = pgtype.Text{Valid: true, String: string(reason)}
	}
	return highlightResult{put: put}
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

// ListBooksWithHighlightsToResolve lists every Book with a linked Highlight that
// has no resolution against the Book's current analysis.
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

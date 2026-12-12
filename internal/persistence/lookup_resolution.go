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

// lookupResolutionHit is where a Lookup's context matched: in one unit, at one
// span.
type lookupResolutionHit struct {
	unit string
	span domain.LookupSpan
}

// ResolveBookLookups tries to tie each of the Book's Lookups that has no
// resolution against the Book's current completed analysis to the occurrence the
// learner selected. A Lookup resolves when its context is found exactly once in
// the Book's extracted units, at an analysed word. Otherwise it is unresolved
// with a reason. It looks at no other Book and not at the Corpus. A Lookup that
// already has a resolution against the current analysis is left alone, so
// running it again changes nothing. When the Book's analysis changes while it
// runs, it stores nothing: the new analysis queues its own run.
func (s *PostgresStore) ResolveBookLookups(ctx context.Context, owner, bookID string) error {
	return ResolveBookLookupsWithPlanning(ctx, s.pool, owner, bookID, nil)
}

// ResolveBookLookupsWithPlanning is ResolveBookLookups and, in the same
// transaction after the resolutions are stored, queues Study planning for the
// Book's language when enqueue is not nil. The plan is therefore always inserted
// after the Lookups it must count, and a crash cannot leave the resolutions
// stored with no plan.
func ResolveBookLookupsWithPlanning(ctx context.Context, pool *pgxpool.Pool, owner, bookID string, enqueue StudyPlanningEnqueuer) error {
	return withTx(ctx, pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		current, hasAnalysis, err := currentAnalysisForLookups(ctx, q, owner, bookID)
		if err != nil {
			return err
		}
		lookups, err := q.ListBookLookupsToResolve(ctx, sqlcgen.ListBookLookupsToResolveParams{Owner: owner, Book: bookID})
		if err != nil || len(lookups) == 0 {
			return err
		}
		results, err := lookupResolutions(ctx, q, owner, bookID, current, hasAnalysis, lookups)
		if err != nil {
			return err
		}
		again, _, err := currentAnalysisForLookups(ctx, q, owner, bookID)
		if err != nil || again.AnalysisRunID != current.AnalysisRunID {
			return err // the analysis changed while this ran: its own run follows
		}
		for _, result := range results {
			if err := q.PutLookupResolution(ctx, result); err != nil {
				return fmt.Errorf("store a Lookup resolution: %w", err)
			}
		}
		return queueBookStudyPlanningTx(ctx, tx, owner, bookID, enqueue)
	})
}

// lookupResolutions is the resolution of each Lookup against the Book's current
// analysis, or without one.
func lookupResolutions(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, hasAnalysis bool, lookups []sqlcgen.ListBookLookupsToResolveRow) ([]sqlcgen.PutLookupResolutionParams, error) {
	if hasAnalysis {
		return resolveAgainstAnalysis(ctx, q, owner, current, lookups)
	}
	return unresolvedForBookWithoutAnalysis(ctx, q, owner, bookID, lookups)
}

// currentAnalysisForLookups reads the Book's current completed analysis, and
// whether it has one.
func currentAnalysisForLookups(ctx context.Context, q *sqlcgen.Queries, owner, bookID string) (sqlcgen.GetBookCurrentAnalysisForLookupsRow, bool, error) {
	current, err := q.GetBookCurrentAnalysisForLookups(ctx, sqlcgen.GetBookCurrentAnalysisForLookupsParams{Owner: owner, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.GetBookCurrentAnalysisForLookupsRow{}, false, nil
	}
	if err != nil {
		return sqlcgen.GetBookCurrentAnalysisForLookupsRow{}, false, fmt.Errorf("read the current analysis of Book %s: %w", bookID, err)
	}
	return current, true, nil
}

// LookupResolutionTarget is a Book with Lookups still to resolve. Revision says
// how many and when the latest arrived, so a Lookup that arrives later is a
// different target from one already queued.
type LookupResolutionTarget struct {
	OwnerID, BookID string
	Revision        string
}

// lookupResolutionRevision keys a resolution on the analysis it is for too, so
// one queued while a job resolves against the previous analysis is not absorbed
// by that job, which stores nothing once the analysis has changed.
func lookupResolutionRevision(pending int64, latest time.Time, analysisRun string) string {
	return fmt.Sprintf("%d@%d@%s", pending, latest.UnixNano(), analysisRun)
}

// BookLookupResolutionTargetTx is the Book's resolution target in the caller's
// transaction, and whether it has Lookups to resolve against its current
// analysis. Analysis publication calls it after promoting the new run.
func BookLookupResolutionTargetTx(ctx context.Context, tx pgx.Tx, owner, bookID string) (LookupResolutionTarget, bool, error) {
	row, err := sqlcgen.New(tx).CountBookLookupsToResolve(ctx, sqlcgen.CountBookLookupsToResolveParams{Owner: owner, Book: bookID})
	if err != nil {
		return LookupResolutionTarget{}, false, fmt.Errorf("count the Lookups of Book %s to resolve: %w", bookID, err)
	}
	if row.Pending == 0 {
		return LookupResolutionTarget{}, false, nil
	}
	return LookupResolutionTarget{OwnerID: owner, BookID: bookID, Revision: lookupResolutionRevision(row.Pending, row.Latest, row.AnalysisRun)}, true, nil
}

// LookupResolutionEnqueuer queues the resolution of one Book's Lookups in the
// caller's transaction. analysis.EnqueueLookupResolutionTx is the production one.
type LookupResolutionEnqueuer func(ctx context.Context, tx pgx.Tx, owner, bookID string) error

// SetLookupResolutionEnqueuer makes every write that stores Lookups or links a
// Document digest queue the Book's resolution in its own transaction, so a crash
// never leaves the Lookups stored with no job.
func (s *PostgresStore) SetLookupResolutionEnqueuer(enqueue LookupResolutionEnqueuer) {
	s.enqueueLookupResolution = enqueue
}

// queueDigestLookupResolutions queues, in the caller's transaction, the
// resolution of each Book the digests are linked to. A digest linked to no Book
// queues nothing: its Lookups wait for the link, whose own write queues them.
func (s *PostgresStore) queueDigestLookupResolutions(ctx context.Context, tx pgx.Tx, owner string, digests ...string) error {
	if s.enqueueLookupResolution == nil {
		return nil
	}
	return queueDigestBooks(ctx, tx, owner, digests, s.enqueueLookupResolution)
}

// ListBooksWithLookupsToResolve lists every Book with a linked Lookup that has no
// resolution against the Book's current analysis.
func ListBooksWithLookupsToResolve(ctx context.Context, pool *pgxpool.Pool) ([]LookupResolutionTarget, error) {
	rows, err := sqlcgen.New(pool).ListBooksWithLookupsToResolve(ctx)
	if err != nil {
		return nil, fmt.Errorf("find Books with Lookups to resolve: %w", err)
	}
	targets := make([]LookupResolutionTarget, len(rows))
	for i, row := range rows {
		targets[i] = LookupResolutionTarget{OwnerID: row.OwnerID, BookID: row.BookID, Revision: lookupResolutionRevision(row.Pending, row.Latest, row.AnalysisRun)}
	}
	return targets, nil
}

// unresolvedForBookWithoutAnalysis is the resolution of every Lookup of a Book
// with no current completed analysis: no text when the Book was never
// acquired, otherwise no analysis.
func unresolvedForBookWithoutAnalysis(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, lookups []sqlcgen.ListBookLookupsToResolveRow) ([]sqlcgen.PutLookupResolutionParams, error) {
	hasText, err := q.BookHasSourceText(ctx, sqlcgen.BookHasSourceTextParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("check the text of Book %s: %w", bookID, err)
	}
	reason := domain.LookupNoAnalysis
	if !hasText {
		reason = domain.LookupNoText
	}
	results := make([]sqlcgen.PutLookupResolutionParams, len(lookups))
	for i, l := range lookups {
		results[i] = unresolvedResult(owner, l.ID, "", reason)
	}
	return results, nil
}

// resolveAgainstAnalysis matches every Lookup against each unit of the
// analysis's snapshot, one unit's text at a time.
func resolveAgainstAnalysis(ctx context.Context, q *sqlcgen.Queries, owner string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, lookups []sqlcgen.ListBookLookupsToResolveRow) ([]sqlcgen.PutLookupResolutionParams, error) {
	units, err := q.ListSnapshotUnitTexts(ctx, sqlcgen.ListSnapshotUnitTextsParams{Owner: owner, Source: current.SourceMaterialID, Snapshot: current.SnapshotID})
	if err != nil {
		return nil, fmt.Errorf("load the units of analysis %s: %w", current.AnalysisRunID, err)
	}
	hits := make([][]lookupResolutionHit, len(lookups))
	repeated := make([]bool, len(lookups)) // the context is in a unit more than once
	for _, unit := range units {
		text := domain.NewLookupText(unit.Text)
		for i, l := range lookups {
			if len(hits[i]) > 1 || repeated[i] {
				continue // ambiguous already
			}
			span, found := text.Find(l.ContextBefore, domain.Lookup{Word: l.Word, Selection: l.Selection}.Surface(), l.ContextAfter)
			switch found {
			case domain.LookupOneMatch:
				hits[i] = append(hits[i], lookupResolutionHit{unit: unit.UnitID, span: span})
			case domain.LookupManyMatches:
				repeated[i] = true
			case domain.LookupNoMatch:
			}
		}
	}
	results := make([]sqlcgen.PutLookupResolutionParams, len(lookups))
	for i, l := range lookups {
		result, err := resolveOne(ctx, q, owner, current, l.ID, hits[i], repeated[i])
		if err != nil {
			return nil, err
		}
		results[i] = result
	}
	return results, nil
}

// resolveOne is the resolution of one Lookup given the one place its context
// matched in each unit it matched in once, and whether it matched in a unit more
// than once.
func resolveOne(ctx context.Context, q *sqlcgen.Queries, owner string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, lookupID string, hits []lookupResolutionHit, repeated bool) (sqlcgen.PutLookupResolutionParams, error) {
	switch {
	case len(hits) == 0 && !repeated:
		return unresolvedResult(owner, lookupID, current.AnalysisRunID, domain.LookupNotFound), nil
	case len(hits) > 1 || repeated:
		return unresolvedResult(owner, lookupID, current.AnalysisRunID, domain.LookupAmbiguous), nil
	}
	hit := hits[0]
	occurrence, err := q.FindLookupOccurrence(ctx, sqlcgen.FindLookupOccurrenceParams{
		Owner: owner, AnalysisRun: current.AnalysisRunID, Corpus: current.CorpusID, Unit: hit.unit,
		SpanStart: int64(hit.span.Start), SpanEnd: int64(hit.span.End),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return unresolvedResult(owner, lookupID, current.AnalysisRunID, domain.LookupNotFound), nil // text with no analysed word, such as trimmed front matter
	}
	if err != nil {
		return sqlcgen.PutLookupResolutionParams{}, fmt.Errorf("find the occurrence of a Lookup: %w", err)
	}
	result := unresolvedResult(owner, lookupID, current.AnalysisRunID, "")
	result.Unit = pgtype.Text{Valid: true, String: hit.unit}
	result.SpanStart = pgtype.Int8{Valid: true, Int64: int64(hit.span.Start)}
	result.SpanEnd = pgtype.Int8{Valid: true, Int64: int64(hit.span.End)}
	result.SentenceOrdinal = pgtype.Int8{Valid: true, Int64: occurrence.SentenceOrdinal}
	result.TokenOrdinal = pgtype.Int8{Valid: true, Int64: occurrence.TokenOrdinal}
	return result, nil
}

// unresolvedResult is a resolution without an occurrence: a reason, or none
// when the caller fills in the occurrence. analysisRun is empty for a Book with
// no current analysis.
func unresolvedResult(owner, lookupID, analysisRun string, reason domain.LookupUnresolvedReason) sqlcgen.PutLookupResolutionParams {
	result := sqlcgen.PutLookupResolutionParams{Owner: owner, Lookup: lookupID, AnalysisRun: nullableUUIDArg(analysisRun)}
	if reason != "" {
		result.Reason = pgtype.Text{Valid: true, String: string(reason)}
	}
	return result
}

// lookupResolution reads a listed Lookup's resolution, applying the learner's
// confirmed decision on its occurrence to the vocabulary identity.
func lookupResolution(structure domain.SnapshotStructure, row sqlcgen.ListBookLookupsRow) domain.LookupResolution {
	if !row.Tried {
		return domain.LookupResolution{}
	}
	if !row.Resolved {
		return domain.LookupResolution{Tried: true, Reason: domain.LookupUnresolvedReason(row.Reason)}
	}
	if !row.HasOccurrence {
		// The analysis rows the resolution names are gone: read as not tried, so the
		// resolve job tries again.
		return domain.LookupResolution{}
	}
	return domain.LookupResolution{Tried: true, Resolved: true, Sentence: lookupSentence(row), Identity: lookupIdentity(structure, lookupOccurrence{
		Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
		Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos), Dependency: row.Dependency,
		LexicalDiscriminator: row.LexicalDiscriminator, Headword: row.Headword, CorrectedLemma: row.CorrectedLemma, Excluded: row.Excluded, InPersonEntity: row.InPersonEntity,
	})}
}

// lookupSentence splits the occurrence's sentence around the surface. The span is
// the selected text's, clipped to the sentence; one that falls outside it (the
// selection ran into another sentence) falls back to the occurrence's word.
func lookupSentence(row sqlcgen.ListBookLookupsRow) domain.LookupSentence {
	runes := []rune(row.SentenceText)
	start, end := row.SpanStart-row.SentenceStart, min(row.SpanEnd-row.SentenceStart, int64(len(runes)))
	if start < 0 || start >= end {
		start, end = row.TokenStart-row.SentenceStart, min(row.TokenEnd-row.SentenceStart, int64(len(runes)))
	}
	if start < 0 || start >= end {
		return domain.LookupSentence{Before: row.SentenceText}
	}
	return domain.LookupSentence{Before: string(runes[:start]), Surface: string(runes[start:end]), After: string(runes[end:])}
}

// ResolveBookLookupsWithPlanning runs the Book's Lookup resolution on the
// store's pool, so analysis reaches it through the store instead of holding a
// pool (ADR 0185 §3).
func (s *PostgresStore) ResolveBookLookupsWithPlanning(ctx context.Context, owner, bookID string, enqueue StudyPlanningEnqueuer) error {
	return ResolveBookLookupsWithPlanning(ctx, s.pool, owner, bookID, enqueue)
}

// ListBooksWithLookupsToResolve lists the Books with Lookups to resolve on the
// store's pool, so analysis reaches it through the store (ADR 0185 §3).
func (s *PostgresStore) ListBooksWithLookupsToResolve(ctx context.Context) ([]LookupResolutionTarget, error) {
	return ListBooksWithLookupsToResolve(ctx, s.pool)
}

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
	"github.com/justin-hayes/mouseion/internal/selection"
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
	return ResolveBookLookups(ctx, s.pool, owner, bookID)
}

// ResolveBookLookups is PostgresStore.ResolveBookLookups over a pool, for the
// River worker that holds only the pool.
func ResolveBookLookups(ctx context.Context, pool *pgxpool.Pool, owner, bookID string) error {
	return withTx(ctx, pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		current, hasAnalysis, err := currentAnalysisForLookups(ctx, q, owner, bookID)
		if err != nil {
			return err
		}
		lookups, err := q.ListBookLookupsToResolve(ctx, sqlcgen.ListBookLookupsToResolveParams{Owner: owner, Book: bookID, AnalysisRun: nullableUUIDArg(current.AnalysisRunID)})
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
		return nil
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

// ListBooksWithLookupsToResolveOfDigests lists the Books the owner's Document
// digests are linked to that have a linked Lookup with no resolution against the
// Book's current analysis.
func ListBooksWithLookupsToResolveOfDigests(ctx context.Context, pool *pgxpool.Pool, owner string, digests []string) ([]LookupResolutionTarget, error) {
	rows, err := sqlcgen.New(pool).ListBooksWithLookupsToResolveOfDigests(ctx, sqlcgen.ListBooksWithLookupsToResolveOfDigestsParams{Owner: owner, Digests: digests})
	if err != nil {
		return nil, fmt.Errorf("find the Books of Lookup documents: %w", err)
	}
	targets := make([]LookupResolutionTarget, len(rows))
	for i, row := range rows {
		targets[i] = LookupResolutionTarget{OwnerID: owner, BookID: row.BookID, Revision: lookupResolutionRevision(row.Pending, row.Latest, row.AnalysisRun)}
	}
	return targets, nil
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
	for _, unit := range units {
		text := domain.NewLookupText(unit.Text)
		for i, l := range lookups {
			if len(hits[i]) > 1 {
				continue // ambiguous already
			}
			for _, span := range text.Matches(l.ContextBefore, domain.Lookup{Word: l.Word, Selection: l.Selection}.Surface(), l.ContextAfter) {
				hits[i] = append(hits[i], lookupResolutionHit{unit: unit.UnitID, span: span})
			}
		}
	}
	results := make([]sqlcgen.PutLookupResolutionParams, len(lookups))
	for i, l := range lookups {
		result, err := resolveOne(ctx, q, owner, current, l.ID, hits[i])
		if err != nil {
			return nil, err
		}
		results[i] = result
	}
	return results, nil
}

// resolveOne is the resolution of one Lookup given the places its context
// matched in the Book's units.
func resolveOne(ctx context.Context, q *sqlcgen.Queries, owner string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, lookupID string, hits []lookupResolutionHit) (sqlcgen.PutLookupResolutionParams, error) {
	switch {
	case len(hits) == 0:
		return unresolvedResult(owner, lookupID, current.AnalysisRunID, domain.LookupNotFound), nil
	case len(hits) > 1:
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
func lookupResolution(row sqlcgen.ListBookLookupsRow) domain.LookupResolution {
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
	resolution := domain.LookupResolution{Tried: true, Resolved: true, Sentence: lookupSentence(row)}
	var decision *selection.OccurrenceDecision
	switch {
	case row.Excluded:
		decision = &selection.OccurrenceDecision{Excluded: true}
	case row.CorrectedLemma != "":
		decision = &selection.OccurrenceDecision{Lemma: row.CorrectedLemma}
	}
	identity, counts := selection.Effective(selection.DefaultConfig(""), row.Language,
		selection.OccurrenceFact{Lemma: row.CanonicalLemma, UPOS: row.Upos, Dependency: row.Dependency, LexicalDiscriminator: row.LexicalDiscriminator}, decision)
	if counts {
		resolution.Identity = &domain.LookupIdentity{
			Language: identity.Language, CanonicalLemma: identity.CanonicalLemma, UPOS: identity.UPOS, LexicalDiscriminator: identity.LexicalDiscriminator,
		}
	}
	return resolution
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

package persistence

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// BookEncounters is how many times the learner met each effective vocabulary
// identity while reading the Book, keyed by that identity in the study
// language. It counts the words that start inside a placed piece of one of the
// Book's linked Read spans in its current analysis, applies the Book's Lemma
// corrections and Occurrence exclusions as the word list does, and runs the
// Encounter rules over the spans. It reads once for the whole Book, and the
// result is Book-scoped and display only: it never changes Study. Headword is
// not part of an identity, so the keys leave it empty.
func (s *PostgresStore) BookEncounters(ctx context.Context, owner, language, bookID string) (map[domain.LookupIdentity]int64, error) {
	return bookEncounterCounts(ctx, s.pool, owner, language, bookID)
}

// IdentityEncounters is what the learner's reading gave each of the asked-for
// effective vocabulary identities across all Books: every Encounter, the number
// of Books, the first and last time, and the last time each occurrence was met.
// It reads the placed pieces of the Books' linked Read spans in their current
// analyses and the occurrences in them once, applies Lemma corrections and
// Occurrence exclusions as the word list does, and runs the Encounter rules over
// the spans. The result is keyed like the input identities; Headword is not part
// of an identity, so it is ignored when the two are compared. Identities with no
// Encounter are absent. It never changes Study.
func (s *PostgresStore) IdentityEncounters(ctx context.Context, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	return identityEncounterStats(ctx, s.pool, owner, identities)
}

// markEncounteredWords sets EncounterCount on the page's rows: how many times
// the learner met each row's effective vocabulary identity while reading the
// Book. It reads once for the whole page, never per word, and leaves the page
// alone while its counts are not ready, so a withheld word list shows no marks.
func markEncounteredWords(ctx context.Context, db sqlcgen.DBTX, owner, language, bookID string, page *domain.VocabularyBrowsePage) error {
	if bookID == "" || len(page.Rows) == 0 || page.BrowseCountsUpdating || page.BrowseCountsUnavailable {
		return nil
	}
	counts, err := bookEncounterCounts(ctx, db, owner, language, bookID)
	if err != nil {
		return err
	}
	for i := range page.Rows {
		row := &page.Rows[i]
		row.EncounterCount = counts[domain.LookupIdentity{
			Language: language, CanonicalLemma: row.CanonicalLemma, UPOS: row.UPOS, LexicalDiscriminator: row.LexicalDiscriminator,
		}]
	}
	return nil
}

// bookEncounterCounts loads the Book's placed pieces and the occurrences in
// them once and derives the Encounters they give.
func bookEncounterCounts(ctx context.Context, db sqlcgen.DBTX, owner, language, bookID string) (map[domain.LookupIdentity]int64, error) {
	q := sqlcgen.New(db)
	pieces, err := q.ListBookReadSpanPieces(ctx, sqlcgen.ListBookReadSpanPiecesParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("read the placed Read spans of Book %s: %w", bookID, err)
	}
	if len(pieces) == 0 {
		return map[domain.LookupIdentity]int64{}, nil
	}
	rows, err := q.ListBookReadSpanEncounterOccurrences(ctx, sqlcgen.ListBookReadSpanEncounterOccurrencesParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("read the occurrences inside the Read spans of Book %s: %w", bookID, err)
	}
	structure, err := bookLookupStructure(ctx, db, owner, bookID)
	if err != nil {
		return nil, err
	}
	occurrences := make([]domain.EncounterOccurrence, 0, len(rows))
	for _, row := range rows {
		occurrences = appendIdentityEncounterOccurrence(occurrences, bookID, row.UnitID, row.TokenStart, row.TokenEnd, lookupOccurrence{
			Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
			Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: row.Upos, Dependency: row.Dependency,
			LexicalDiscriminator: row.LexicalDiscriminator, Headword: row.Headword, CorrectedLemma: row.CorrectedLemma,
			Excluded: row.Excluded, InPersonEntity: row.InPersonEntity,
		}, structure, func(identity domain.LookupIdentity) bool { return identity.Language == language })
	}
	counts := make(map[domain.LookupIdentity]int64)
	for _, encounter := range domain.DeriveEncounters(encounterSpans(pieces), occurrences) {
		identity := encounter.Identity
		identity.Headword = ""
		counts[identity]++
	}
	return counts, nil
}

// identityEncounterStats loads every Book's placed pieces and the asked-for
// occurrences in them once and derives each Book's Encounters separately, since
// the "newly shows" rule works per Document digest.
func identityEncounterStats(ctx context.Context, db sqlcgen.DBTX, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	requested, lemmas, languages := requestedEncounterIdentities(identities)
	if len(requested) == 0 {
		return map[domain.LookupIdentity]domain.EncounterStats{}, nil
	}
	q := sqlcgen.New(db)
	rows, err := q.ListReadSpanEncounterOccurrencesForLemmas(ctx, sqlcgen.ListReadSpanEncounterOccurrencesForLemmasParams{
		Owner: owner, Languages: languages, Lemmas: lemmas,
	})
	if err != nil {
		return nil, fmt.Errorf("read the occurrences inside the Read spans of the learner's Books: %w", err)
	}
	if len(rows) == 0 {
		return map[domain.LookupIdentity]domain.EncounterStats{}, nil
	}
	rowsByBook := make(map[string][]sqlcgen.ListReadSpanEncounterOccurrencesForLemmasRow)
	bookIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if _, seen := rowsByBook[row.BookID]; !seen {
			bookIDs = append(bookIDs, row.BookID)
		}
		rowsByBook[row.BookID] = append(rowsByBook[row.BookID], row)
	}
	pieces, err := q.ListReadSpanEncounterPiecesForBooks(ctx, sqlcgen.ListReadSpanEncounterPiecesForBooksParams{Owner: owner, Books: bookIDs})
	if err != nil {
		return nil, fmt.Errorf("read the placed Read spans of the learner's Books: %w", err)
	}
	spans := encounterSpansByBook(pieces)
	stats := make(map[domain.LookupIdentity]domain.EncounterStats)
	books := make(map[domain.LookupIdentity]map[string]struct{})
	for _, bookID := range bookIDs {
		structure, err := bookLookupStructure(ctx, db, owner, bookID)
		if err != nil {
			return nil, err
		}
		occurrences := identityEncounterOccurrences(rowsByBook[bookID], structure, requested)
		recordIdentityEncounters(stats, books, bookID, requested, spans[bookID], occurrences)
	}
	for identity, stat := range stats {
		stat.BookCount = len(books[identity])
		stats[identity] = stat
	}
	return stats, nil
}

// identityEncounterOccurrences applies the Book's decisions and the asked-for
// identities to the occurrences the Book's Read spans cover.
func identityEncounterOccurrences(rows []sqlcgen.ListReadSpanEncounterOccurrencesForLemmasRow, structure domain.SnapshotStructure, requested map[domain.LookupIdentity]domain.LookupIdentity) []domain.EncounterOccurrence {
	occurrences := make([]domain.EncounterOccurrence, 0, len(rows))
	for _, row := range rows {
		occurrences = appendIdentityEncounterOccurrence(occurrences, row.BookID, row.UnitID, row.TokenStart, row.TokenEnd, lookupOccurrence{
			Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
			Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: row.Upos, Dependency: row.Dependency,
			LexicalDiscriminator: row.LexicalDiscriminator, Headword: row.Headword, CorrectedLemma: row.CorrectedLemma,
			Excluded: row.Excluded, InPersonEntity: row.InPersonEntity,
		}, structure, func(identity domain.LookupIdentity) bool {
			_, ok := requested[identity]
			return ok
		})
	}
	return occurrences
}

// recordIdentityEncounters adds one Book's Encounters to the asked-for
// identities' running stats.
func recordIdentityEncounters(stats map[domain.LookupIdentity]domain.EncounterStats, books map[domain.LookupIdentity]map[string]struct{}, bookID string, requested map[domain.LookupIdentity]domain.LookupIdentity, spans []domain.EncounterSpan, occurrences []domain.EncounterOccurrence) {
	for _, encounter := range domain.DeriveEncounters(spans, occurrences) {
		identity := encounter.Identity
		identity.Headword = ""
		original, ok := requested[identity]
		if !ok {
			continue
		}
		stat := stats[original]
		if stat.OccurrenceLast == nil {
			stat.OccurrenceLast = make(map[domain.EncounterOccurrenceKey]time.Time)
		}
		stat.Count++
		if stat.First.IsZero() || encounter.Span.Start.Before(stat.First) {
			stat.First = encounter.Span.Start
		}
		if encounter.Span.Start.After(stat.Last) {
			stat.Last = encounter.Span.Start
		}
		occurrence := encounter.Occurrence.Key
		if last, exists := stat.OccurrenceLast[occurrence]; !exists || encounter.Span.Start.After(last) {
			stat.OccurrenceLast[occurrence] = encounter.Span.Start
		}
		stats[original] = stat
		if books[original] == nil {
			books[original] = map[string]struct{}{}
		}
		books[original][bookID] = struct{}{}
	}
}

// requestedEncounterIdentities normalizes the asked-for identities, returning
// each normalized identity's original key and the distinct lemmas and languages
// the occurrence query prefilters on. Headword is not part of an identity, so it
// is left out of the normalized key.
func requestedEncounterIdentities(identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.LookupIdentity, []string, []string) {
	requested := make(map[domain.LookupIdentity]domain.LookupIdentity, len(identities))
	lemmas := make([]string, 0, len(identities))
	languages := make([]string, 0, len(identities))
	for _, identity := range identities {
		original := identity
		identity.Language = strings.TrimSpace(identity.Language)
		identity.CanonicalLemma = strings.TrimSpace(identity.CanonicalLemma)
		identity.UPOS = strings.TrimSpace(identity.UPOS)
		identity.LexicalDiscriminator = strings.TrimSpace(identity.LexicalDiscriminator)
		identity.Headword = ""
		if identity.CanonicalLemma == "" || identity.Language == "" {
			continue
		}
		requested[identity] = original
		if !slices.Contains(lemmas, identity.CanonicalLemma) {
			lemmas = append(lemmas, identity.CanonicalLemma)
		}
		if !slices.Contains(languages, identity.Language) {
			languages = append(languages, identity.Language)
		}
	}
	return requested, lemmas, languages
}

// appendIdentityEncounterOccurrence adds the row's occurrence when its effective
// identity counts and keep accepts it. The occurrence's key uses the Book and
// the token's half-open unit span, matching what the Concordance renders.
func appendIdentityEncounterOccurrence(occurrences []domain.EncounterOccurrence, bookID, unitID string, start, end int64, occurrence lookupOccurrence, structure domain.SnapshotStructure, keep func(domain.LookupIdentity) bool) []domain.EncounterOccurrence {
	identity := lookupIdentity(structure, occurrence)
	if identity == nil {
		return occurrences
	}
	key := *identity
	key.Headword = ""
	if !keep(key) {
		return occurrences
	}
	return append(occurrences, domain.EncounterOccurrence{
		Unit: unitID, Start: start, Identity: identity,
		Key: domain.EncounterOccurrenceKey{BookID: bookID, UnitID: unitID, Start: start, End: end},
	})
}

// encounterSpans groups the placed pieces by Read span, in start order as the
// derivation requires. The query orders a span's rows together.
func encounterSpans(rows []sqlcgen.ListBookReadSpanPiecesRow) []domain.EncounterSpan {
	spans := make([]domain.EncounterSpan, 0, len(rows))
	last := ""
	for _, row := range rows {
		if len(spans) == 0 || row.SpanID != last {
			spans = append(spans, domain.EncounterSpan{
				Digest: row.DocumentDigest, DeviceID: row.DeviceID, Start: row.StartedAt, Duration: int(row.DurationSeconds),
			})
			last = row.SpanID
		}
		span := &spans[len(spans)-1]
		span.Pieces = append(span.Pieces, domain.EncounterPiece{Unit: row.UnitID, Start: row.SpanStart, End: row.SpanEnd})
	}
	return spans
}

// encounterSpansByBook groups the placed pieces by Book, then by Read span, in
// start order as the derivation requires. The query orders a Book's spans, and
// a span's rows, together.
func encounterSpansByBook(rows []sqlcgen.ListReadSpanEncounterPiecesForBooksRow) map[string][]domain.EncounterSpan {
	spans := make(map[string][]domain.EncounterSpan)
	last := make(map[string]string)
	for _, row := range rows {
		book := spans[row.BookID]
		if len(book) == 0 || last[row.BookID] != row.SpanID {
			book = append(book, domain.EncounterSpan{
				Digest: row.DocumentDigest, DeviceID: row.DeviceID, Start: row.StartedAt, Duration: int(row.DurationSeconds),
			})
			spans[row.BookID] = book
			last[row.BookID] = row.SpanID
		}
		span := &spans[row.BookID][len(spans[row.BookID])-1]
		span.Pieces = append(span.Pieces, domain.EncounterPiece{Unit: row.UnitID, Start: row.SpanStart, End: row.SpanEnd})
	}
	return spans
}

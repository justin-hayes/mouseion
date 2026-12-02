package persistence

import (
	"context"
	"fmt"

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
	occurrences, err := q.ListBookReadSpanEncounterOccurrences(ctx, sqlcgen.ListBookReadSpanEncounterOccurrencesParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("read the occurrences inside the Read spans of Book %s: %w", bookID, err)
	}
	structure, err := bookLookupStructure(ctx, db, owner, bookID)
	if err != nil {
		return nil, err
	}
	counts := make(map[domain.LookupIdentity]int64)
	for _, encounter := range domain.DeriveEncounters(encounterSpans(pieces), encounterOccurrences(occurrences, structure, language)) {
		identity := encounter.Identity
		identity.Headword = ""
		counts[identity]++
	}
	return counts, nil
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

// encounterOccurrences applies the Book's decisions and the study language to
// the occurrences the spans cover. An identity in another language is not
// vocabulary evidence in this study language, so it gives no Encounter.
func encounterOccurrences(rows []sqlcgen.ListBookReadSpanEncounterOccurrencesRow, structure domain.SnapshotStructure, language string) []domain.EncounterOccurrence {
	occurrences := make([]domain.EncounterOccurrence, 0, len(rows))
	for _, row := range rows {
		identity := lookupIdentity(structure, lookupOccurrence{
			Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
			Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: row.Upos, Dependency: row.Dependency,
			LexicalDiscriminator: row.LexicalDiscriminator, Headword: row.Headword, CorrectedLemma: row.CorrectedLemma,
			Excluded: row.Excluded, InPersonEntity: row.InPersonEntity,
		})
		if identity == nil || identity.Language != language {
			continue
		}
		occurrences = append(occurrences, domain.EncounterOccurrence{Unit: row.UnitID, Start: row.TokenStart, Identity: identity})
	}
	return occurrences
}

package persistence

import (
	"context"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// forEachResolvedLookup runs visit for every word one of the owner's Lookups
// in the language resolved to, against its Book's current analysis, that has an
// effective vocabulary identity in that language. Repeats of one occurrence are
// read once, at their newest Lookup's time: a dictionary retry counts once. A
// Lookup of a Multiword token counts once towards each of its words that has an
// identity, so visit may run several times for one row. It reads the rows once
// and each Book's structure once, applying the Book's Lemma corrections and
// Occurrence exclusions as the word list does. An unresolved Lookup, a stale
// resolution and a word with no identity or in another language is skipped.
func forEachResolvedLookup(ctx context.Context, db sqlcgen.DBTX, owner, language string, visit func(sqlcgen.ListResolvedLookupOccurrencesRow, domain.LookupIdentity) error) error {
	return forEachResolvedLookupInBooks(ctx, db, owner, language, nil, visit)
}

// forEachResolvedLookupInBooks is forEachResolvedLookup over the asked-for
// Books; an empty books visits every Book.
func forEachResolvedLookupInBooks(ctx context.Context, db sqlcgen.DBTX, owner, language string, books []string, visit func(sqlcgen.ListResolvedLookupOccurrencesRow, domain.LookupIdentity) error) error {
	q := sqlcgen.New(db)
	rows, err := q.ListResolvedLookupOccurrences(ctx, sqlcgen.ListResolvedLookupOccurrencesParams{
		Owner: owner, Language: language, Books: books,
	})
	if err != nil {
		return fmt.Errorf("read the learner's resolved Lookups: %w", err)
	}
	structures := make(map[string]domain.SnapshotStructure)
	for _, row := range rows {
		structure, loaded := structures[row.BookID]
		if !loaded {
			structure, err = bookLookupStructure(ctx, db, owner, row.BookID)
			if err != nil {
				return err
			}
			structures[row.BookID] = structure
		}
		words, err := resolvedLookupWords(ctx, q, structure, owner, language, row)
		if err != nil {
			return err
		}
		for _, word := range words {
			// Each word of a Multiword token is visited with its own surface.
			wordRow := row
			wordRow.Surface = word.surface
			if err := visit(wordRow, word.identity); err != nil {
				return err
			}
		}
	}
	return nil
}

// resolvedLookupWord is one word a resolved occurrence counts towards: its
// effective vocabulary identity and the surface the word was written with.
type resolvedLookupWord struct {
	identity domain.LookupIdentity
	surface  string
}

// resolvedLookupWords is the words, with distinct effective vocabulary
// identities in the language, a resolved occurrence counts towards: its one
// word, or each word of its Multiword token that has one, so a token with no
// identity on its first word still counts towards the others. Words that share
// an identity count it once.
func resolvedLookupWords(ctx context.Context, q *sqlcgen.Queries, structure domain.SnapshotStructure, owner, language string, row sqlcgen.ListResolvedLookupOccurrencesRow) ([]resolvedLookupWord, error) {
	if row.MultiwordFirstWord < 0 {
		identity := lookupIdentity(structure, lookupOccurrence{
			Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
			Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos), Dependency: row.Dependency,
			LexicalDiscriminator: row.LexicalDiscriminator, Headword: row.Headword, CorrectedLemma: row.CorrectedLemma,
			Excluded: row.Excluded, InPersonEntity: row.InPersonEntity,
		})
		if identity == nil || identity.Language != language {
			return nil, nil
		}
		return []resolvedLookupWord{{identity: *identity, surface: row.Surface}}, nil
	}
	words, err := q.ListLookupMultiwordWords(ctx, sqlcgen.ListLookupMultiwordWordsParams{
		Owner: owner, Book: row.BookID, AnalysisRun: row.AnalysisRunID, Corpus: row.CorpusID, Unit: row.UnitID,
		SentenceOrdinal: row.SentenceOrdinal, FirstWord: row.MultiwordFirstWord, LastWord: row.MultiwordLastWord,
	})
	if err != nil {
		return nil, fmt.Errorf("read the words of the Multiword token of a Lookup: %w", err)
	}
	var counted []resolvedLookupWord
	seen := make(map[domain.LookupIdentity]bool, len(words))
	for _, word := range words {
		identity := lookupIdentity(structure, lookupOccurrence{
			Unit: row.UnitID, TokenStart: word.TokenStart, TokenEnd: word.TokenEnd,
			Language: word.Language, CanonicalLemma: word.CanonicalLemma, UPOS: domain.UPOS(word.Upos), Dependency: word.Dependency,
			LexicalDiscriminator: word.LexicalDiscriminator, Headword: word.Headword, CorrectedLemma: word.CorrectedLemma,
			Excluded: word.Excluded, InPersonEntity: word.InPersonEntity,
		})
		if identity == nil || identity.Language != language {
			continue
		}
		key := *identity
		key.Headword = ""
		if seen[key] {
			continue
		}
		seen[key] = true
		counted = append(counted, resolvedLookupWord{identity: *identity, surface: word.Surface})
	}
	return counted, nil
}

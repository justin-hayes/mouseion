package persistence

import (
	"context"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// forEachResolvedLookup runs visit for every occurrence one of the owner's
// Lookups in the language resolved, against its Book's current analysis, to an
// effective vocabulary identity in that language. Repeats of one occurrence are
// visited once, at their newest Lookup's time: a dictionary retry counts once.
// It reads the rows once and each Book's structure once, applying the Book's
// Lemma corrections and Occurrence exclusions as the word list does. An
// unresolved Lookup, a stale resolution and one that resolves to no identity or
// another language is skipped.
func forEachResolvedLookup(ctx context.Context, db sqlcgen.DBTX, owner, language string, visit func(sqlcgen.ListResolvedLookupOccurrencesRow, domain.LookupIdentity) error) error {
	rows, err := sqlcgen.New(db).ListResolvedLookupOccurrences(ctx, sqlcgen.ListResolvedLookupOccurrencesParams{
		Owner: owner, Language: language,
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
		identity := lookupIdentity(structure, lookupOccurrence{
			Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
			Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: row.Upos, Dependency: row.Dependency,
			LexicalDiscriminator: row.LexicalDiscriminator, Headword: row.Headword, CorrectedLemma: row.CorrectedLemma,
			Excluded: row.Excluded, InPersonEntity: row.InPersonEntity,
		})
		if identity == nil || identity.Language != language {
			continue
		}
		if err := visit(row, *identity); err != nil {
			return err
		}
	}
	return nil
}

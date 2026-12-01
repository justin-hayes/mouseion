package persistence

import (
	"context"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// lookedUpIdentity keys a count the way a word-list row is keyed.
type lookedUpIdentity struct{ upos, lemma, discriminator string }

// markLookedUpWords sets LookedUpCount on the page's rows: how many of the
// owner's Lookups resolved, against the Book's current analysis, to each row's
// effective vocabulary identity. Confirmed corrections move a Lookup to the
// corrected identity and an excluded occurrence, or one with no identity, counts
// for nothing. It reads once for the whole page, never per word, and leaves the
// page alone while its counts are not ready, so a word list that is withheld
// shows no marks.
func markLookedUpWords(ctx context.Context, db sqlcgen.DBTX, owner, language, bookID string, page *domain.VocabularyBrowsePage) error {
	if bookID == "" || len(page.Rows) == 0 || page.BrowseCountsUpdating || page.BrowseCountsUnavailable {
		return nil
	}
	rows, err := sqlcgen.New(db).ListBookResolvedLookupOccurrences(ctx, sqlcgen.ListBookResolvedLookupOccurrencesParams{Owner: owner, Book: bookID})
	if err != nil {
		return fmt.Errorf("read the Lookups of Book %s by word: %w", bookID, err)
	}
	structure, err := bookLookupStructure(ctx, db, owner, bookID)
	if err != nil {
		return err
	}
	counts := make(map[lookedUpIdentity]int64, len(rows))
	for _, row := range rows {
		identity := lookupIdentity(structure, lookupOccurrence{
			Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
			Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: row.Upos, Dependency: row.Dependency,
			LexicalDiscriminator: row.LexicalDiscriminator, Headword: row.Headword, CorrectedLemma: row.CorrectedLemma, Excluded: row.Excluded, InPersonEntity: row.InPersonEntity,
		})
		if identity != nil && identity.Language == language {
			counts[lookedUpIdentity{identity.UPOS, identity.CanonicalLemma, identity.LexicalDiscriminator}]++
		}
	}
	for i := range page.Rows {
		row := &page.Rows[i]
		row.LookedUpCount = counts[lookedUpIdentity{row.UPOS, row.CanonicalLemma, row.LexicalDiscriminator}]
	}
	return nil
}

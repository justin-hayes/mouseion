package persistence

import (
	"context"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// lookedUpIdentity keys a count the way a word-list row is keyed.
type lookedUpIdentity struct{ upos, lemma, discriminator string }

// identityLookupCounts totals the owner's Lookups in one study language that
// resolved, against their Books' current analyses, to each asked-for effective
// vocabulary identity, across every Book. It reads once, applies each Book's
// Lemma corrections and Occurrence exclusions as the word list does, and keys
// the result like identityEncounterStats; Headword is not part of an identity,
// so it is ignored. Identities with no resolved Lookup are absent.
func identityLookupCounts(ctx context.Context, db sqlcgen.DBTX, owner, language string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]int64, error) {
	requested, _, _ := requestedEncounterIdentities(identities)
	if len(requested) == 0 {
		return map[domain.LookupIdentity]int64{}, nil
	}
	rows, err := sqlcgen.New(db).ListResolvedLookupOccurrences(ctx, sqlcgen.ListResolvedLookupOccurrencesParams{
		Owner: owner, Language: language,
	})
	if err != nil {
		return nil, fmt.Errorf("read the learner's resolved Lookups: %w", err)
	}
	structures := make(map[string]domain.SnapshotStructure)
	counts := make(map[domain.LookupIdentity]int64)
	for _, row := range rows {
		structure, loaded := structures[row.BookID]
		if !loaded {
			structure, err = bookLookupStructure(ctx, db, owner, row.BookID)
			if err != nil {
				return nil, err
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
		key := *identity
		key.Headword = ""
		original, ok := requested[key]
		if !ok {
			continue
		}
		counts[original]++
	}
	return counts, nil
}

// languageLookupCounts totals the owner's Lookups in one study language by
// effective vocabulary identity, across every Book and with no time window:
// the language-wide count that places repeatedly looked-up words in tier 4
// (spec #3261). It reads once, applies each Book's Lemma corrections and
// Occurrence exclusions as the word list does, and keys the result like a Study
// item. An unresolved or stale Lookup and a Lookup that resolves to no identity
// or another identity counts for nothing. Identities with no resolved Lookup are
// absent.
func languageLookupCounts(ctx context.Context, db sqlcgen.DBTX, owner, language string) (map[domain.StudyItem]int, error) {
	rows, err := sqlcgen.New(db).ListResolvedLookupOccurrences(ctx, sqlcgen.ListResolvedLookupOccurrencesParams{
		Owner: owner, Language: language,
	})
	if err != nil {
		return nil, fmt.Errorf("read the learner's resolved Lookups: %w", err)
	}
	structures := make(map[string]domain.SnapshotStructure)
	counts := make(map[domain.StudyItem]int)
	for _, row := range rows {
		structure, loaded := structures[row.BookID]
		if !loaded {
			structure, err = bookLookupStructure(ctx, db, owner, row.BookID)
			if err != nil {
				return nil, err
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
		counts[domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)]++
	}
	return counts, nil
}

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
	rows, err := sqlcgen.New(db).ListResolvedLookupOccurrences(ctx, sqlcgen.ListResolvedLookupOccurrencesParams{
		Owner: owner, Language: language, Books: []string{bookID},
	})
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

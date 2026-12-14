package persistence

import (
	"context"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// lookedUpIdentity keys a count the way a word-list row is keyed.
type lookedUpIdentity struct {
	upos                 domain.UPOS
	lemma, discriminator string
}

// identityLookupCounts totals the owner's Lookups in one study language that
// resolved, against their Books' current analyses, to each asked-for effective
// vocabulary identity, across every Book. It reads once (plus one read of the words of each Multiword occurrence), applies each Book's
// Lemma corrections and Occurrence exclusions as the word list does, and keys
// the result like identityEncounterStats; Headword is not part of an identity,
// so it is ignored. Identities with no resolved Lookup are absent.
func identityLookupCounts(ctx context.Context, db sqlcgen.DBTX, owner, language string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]int64, error) {
	requested, _, _ := requestedEncounterIdentities(identities)
	if len(requested) == 0 {
		return map[domain.LookupIdentity]int64{}, nil
	}
	counts := make(map[domain.LookupIdentity]int64)
	err := forEachResolvedLookup(ctx, db, owner, language, func(_ sqlcgen.ListResolvedLookupOccurrencesRow, identity domain.LookupIdentity) error {
		// Headword is not part of an identity, so it is ignored.
		key := identity
		key.Headword = ""
		if original, ok := requested[key]; ok {
			counts[original]++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return counts, nil
}

// languageLookupCounts totals the owner's Lookups in one study language by
// effective vocabulary identity, across every Book and with no time window:
// the language-wide count that places repeatedly looked-up words in tier 4
// (spec #3261). It reads once (plus one read of the words of each Multiword occurrence), applies each Book's Lemma corrections and
// Occurrence exclusions as the word list does, and keys the result like a Study
// item. An unresolved or stale Lookup and a Lookup that resolves to no identity
// or another identity counts for nothing. Identities with no resolved Lookup are
// absent.
func languageLookupCounts(ctx context.Context, db sqlcgen.DBTX, owner, language string) (map[domain.StudyItem]int, error) {
	counts := make(map[domain.StudyItem]int)
	err := forEachResolvedLookup(ctx, db, owner, language, func(_ sqlcgen.ListResolvedLookupOccurrencesRow, identity domain.LookupIdentity) error {
		counts[domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)]++
		return nil
	})
	if err != nil {
		return nil, err
	}
	return counts, nil
}

// IdentityLookupCounts totals the owner's resolved Lookups for the asked-for
// word identities in one study language, across every Book and with no time
// window, keyed as Study items. An unresolved or stale Lookup, or one that
// resolves to another identity, counts nothing; an identity with no resolved
// Lookup is absent. Primer selection reads it to keep priming to words the
// learner has never looked up (ADR 0178 §3).
func (s *PostgresStore) IdentityLookupCounts(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]int64, error) {
	language = canonicalization.NormalizeLanguage(language)
	asked := make([]domain.LookupIdentity, 0, len(identities))
	for _, identity := range identities {
		asked = append(asked, domain.LookupIdentity{
			Language: identity.Language, CanonicalLemma: identity.CanonicalLemma,
			UPOS: identity.UPOS, LexicalDiscriminator: identity.LexicalDiscriminator,
		})
	}
	counted, err := identityLookupCounts(ctx, s.dbtx(), owner, language, asked)
	if err != nil {
		return nil, err
	}
	counts := make(map[domain.StudyItem]int64, len(counted))
	for identity, count := range counted {
		counts[domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)] = count
	}
	return counts, nil
}

// markLookedUpWords sets LookedUpCount on the page's rows: how many occurrences
// of the Book's current analysis the owner's Lookups resolved to with each row's
// effective vocabulary identity. Repeats of one occurrence count once, and a
// Multiword occurrence counts towards each of its words that has one. Confirmed
// corrections move a Lookup to the corrected identity and an excluded
// occurrence, or one with no identity, counts for nothing. It reads once (plus one read per Multiword occurrence) for the
// whole page, never per word (a Multiword occurrence reads its words once more), and leaves the page alone while its counts are not
// ready, so a word list that is withheld shows no marks.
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
	q := sqlcgen.New(db)
	counts := make(map[lookedUpIdentity]int64, len(rows))
	for _, row := range rows {
		words, err := resolvedLookupWords(ctx, q, structure, owner, language, row)
		if err != nil {
			return err
		}
		for _, word := range words {
			identity := word.identity
			counts[lookedUpIdentity{identity.UPOS, identity.CanonicalLemma, identity.LexicalDiscriminator}]++
		}
	}
	for i := range page.Rows {
		row := &page.Rows[i]
		row.LookedUpCount = counts[lookedUpIdentity{row.UPOS, row.CanonicalLemma, row.LexicalDiscriminator}]
	}
	return nil
}

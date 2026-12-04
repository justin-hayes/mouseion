package persistence

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyEvidence is the Study evidence page's language-wide read: every
// Encounter and resolved Lookup of the learner's words in the study language,
// with when each happened and the written form the learner met, and each word's
// review history and the forms Study showed. It is computed on read from the
// current analyses and the append-only Study history; nothing is stored (#3272,
// spec #3261).
func (s *PostgresStore) StudyEvidence(ctx context.Context, owner, language string) (domain.StudyEvidenceFacts, error) {
	language = canonicalization.NormalizeLanguage(language)
	facts := domain.StudyEvidenceFacts{Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{}}
	for _, read := range []func(context.Context, *domain.StudyEvidenceFacts, string, string) error{
		s.addStudyEvidenceEncounters,
		s.addStudyEvidenceLookups,
		s.addStudyEvidenceReviews,
		s.addStudyEvidenceAlreadyKnown,
		s.addStudyEvidenceFluencyForms,
	} {
		if err := read(ctx, &facts, owner, language); err != nil {
			return domain.StudyEvidenceFacts{}, err
		}
	}
	return facts, nil
}

// addStudyEvidenceEncounters derives every Encounter of the language from the
// placed pieces of the Books' Read spans and the occurrences in them. It runs
// the same Encounter rules as the Book and cross-Book readers, one Book at a
// time because "newly shows" works per Document digest.
func (s *PostgresStore) addStudyEvidenceEncounters(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	q := sqlcgen.New(s.pool)
	rows, err := q.ListReadSpanEncounterOccurrences(ctx, sqlcgen.ListReadSpanEncounterOccurrencesParams{
		Owner: owner, Languages: []string{language}, AnyTerm: true,
	})
	if err != nil {
		return fmt.Errorf("read the occurrences inside the learner's Read spans: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	rowsByBook, bookIDs := groupEncounterRows(rows)
	pieces, err := q.ListReadSpanEncounterPiecesForBooks(ctx, sqlcgen.ListReadSpanEncounterPiecesForBooksParams{Owner: owner, Books: bookIDs})
	if err != nil {
		return fmt.Errorf("read the placed Read spans of the learner's Books: %w", err)
	}
	spans := encounterSpansByBook(pieces)
	for _, bookID := range bookIDs {
		occurrences, err := encounterOccurrencesForBook(ctx, s.pool, owner, bookID, rowsByBook[bookID], func(identity domain.LookupIdentity) (domain.LookupIdentity, bool) {
			return identity, true
		})
		if err != nil {
			return err
		}
		for _, encounter := range domain.DeriveEncounters(spans[bookID], occurrences) {
			identity := encounter.Identity
			facts.Events = append(facts.Events, domain.StudyEvidenceEvent{
				Identity: domain.WordItem(identity.Language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator),
				Kind:     domain.StudyEvidenceEncounter,
				At:       encounter.Span.Start,
				Surface:  encounter.Occurrence.Surface,
			})
		}
	}
	return nil
}

// addStudyEvidenceLookups adds every Lookup that resolved against its Book's
// current analysis, with the occurrence's written surface and the Lookup's own
// time.
func (s *PostgresStore) addStudyEvidenceLookups(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	rows, err := sqlcgen.New(s.pool).ListResolvedLookupOccurrences(ctx, sqlcgen.ListResolvedLookupOccurrencesParams{Owner: owner, Language: language})
	if err != nil {
		return fmt.Errorf("read the learner's resolved Lookups: %w", err)
	}
	structures := make(map[string]domain.SnapshotStructure)
	for _, row := range rows {
		structure, loaded := structures[row.BookID]
		if !loaded {
			structure, err = bookLookupStructure(ctx, s.pool, owner, row.BookID)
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
		facts.Events = append(facts.Events, domain.StudyEvidenceEvent{
			Identity: domain.WordItem(identity.Language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator),
			Kind:     domain.StudyEvidenceLookup,
			At:       row.LookedUpAt,
			Surface:  row.Surface,
		})
	}
	return nil
}

// addStudyEvidenceReviews adds each word's graded reviews, with the scheduling
// state each left and the target surface of the material that showed it.
// Superseded material is read too: the review log points at what was displayed.
func (s *PostgresStore) addStudyEvidenceReviews(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	rows, err := sqlcgen.New(s.pool).ListStudyEvidenceReviews(ctx, sqlcgen.ListStudyEvidenceReviewsParams{Owner: owner, Language: language})
	if err != nil {
		return fmt.Errorf("read the reviews of the learner's words: %w", err)
	}
	for _, row := range rows {
		item := studyEvidenceItem(row.ItemKind, row.Language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator)
		if item.ItemKind != domain.StudyItemWord {
			continue
		}
		var after domain.StudyMemory
		if err := json.Unmarshal(row.StateAfter, &after); err != nil {
			return fmt.Errorf("decode review state: %w", err)
		}
		history := facts.Histories[item]
		history.Reviews = append(history.Reviews, domain.StudyEvidenceReview{At: row.ReviewedAt, After: after})
		history.Forms = appendStudyEvidenceForm(history.Forms, row.TargetWord, row.ReviewedAt)
		facts.Histories[item] = history
	}
	return nil
}

// addStudyEvidenceAlreadyKnown adds each word's Already-known answers and the
// material they displayed.
func (s *PostgresStore) addStudyEvidenceAlreadyKnown(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	rows, err := sqlcgen.New(s.pool).ListStudyEvidenceAlreadyKnown(ctx, sqlcgen.ListStudyEvidenceAlreadyKnownParams{Owner: owner, Language: language})
	if err != nil {
		return fmt.Errorf("read the learner's Already-known answers: %w", err)
	}
	for _, row := range rows {
		item := studyEvidenceItem(row.ItemKind, row.Language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator)
		if item.ItemKind != domain.StudyItemWord {
			continue
		}
		history := facts.Histories[item]
		history.AlreadyKnown = append(history.AlreadyKnown, domain.StudyEvidenceAlreadyKnown{At: row.AnsweredAt})
		history.Forms = appendStudyEvidenceForm(history.Forms, row.TargetWord, row.AnsweredAt)
		facts.Histories[item] = history
	}
	return nil
}

// addStudyEvidenceFluencyForms adds the form of every responded Fluency context,
// with the time the learner answered it.
func (s *PostgresStore) addStudyEvidenceFluencyForms(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	rows, err := sqlcgen.New(s.pool).ListStudyEvidenceFluencyForms(ctx, sqlcgen.ListStudyEvidenceFluencyFormsParams{Owner: owner, Language: language})
	if err != nil {
		return fmt.Errorf("read the responded Fluency forms: %w", err)
	}
	for _, row := range rows {
		item := studyEvidenceItem(row.ItemKind, row.Language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator)
		if item.ItemKind != domain.StudyItemWord {
			continue
		}
		history := facts.Histories[item]
		history.Forms = appendStudyEvidenceForm(history.Forms, row.Surface, row.RespondedAt)
		facts.Histories[item] = history
	}
	return nil
}

// studyEvidenceItem is a stored Study item's identity.
func studyEvidenceItem(kind, language, canonicalLemma, upos, lexicalDiscriminator string) domain.StudyItem {
	return domain.StudyItem{
		ItemKind: studyItemKind(kind), Language: language, CanonicalLemma: canonicalLemma,
		UPOS: upos, LexicalDiscriminator: lexicalDiscriminator,
	}
}

// appendStudyEvidenceForm records a non-empty form Study showed.
func appendStudyEvidenceForm(forms []domain.StudyEvidenceForm, surface string, shownAt time.Time) []domain.StudyEvidenceForm {
	if surface == "" {
		return forms
	}
	return append(forms, domain.StudyEvidenceForm{Surface: surface, ShownAt: shownAt})
}

package persistence

import (
	"context"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/selection"
)

// ListStudyScreeningCandidates reads the words a Screening page may offer
// (ADR 0179 §3): the effective vocabulary identities with at least one
// occurrence in the language's Read text, with their Personal analyzed-Book
// occurrences and the surface forms the Study frequency floor sums. It reads
// no ordering; the domain orders the words.
//
// Read text is the rule domain.StudyReadTextOf returns from the same store
// inputs Study material uses, so Screening and material cannot disagree about
// what the learner has read (ADR 0159). An identity that occurs only outside
// Read text is absent.
func (s *PostgresStore) ListStudyScreeningCandidates(ctx context.Context, owner, language string) ([]domain.StudyScreeningCandidate, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return nil, nil
	}
	readText, err := s.studyReadText(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	books, starts, ends := screeningReadRanges(readText)
	if len(books) == 0 {
		return nil, nil
	}
	rows, err := sqlcgen.New(s.pool).ListStudyScreeningIdentities(ctx, sqlcgen.ListStudyScreeningIdentitiesParams{
		Owner: owner, Language: language, Books: books, Starts: starts, Ends: ends,
	})
	if err != nil {
		return nil, fmt.Errorf("list Screening identities in Read text: %w", err)
	}
	cfg := selection.DefaultConfig("")
	identities := make([]domain.StudyItem, 0, len(rows))
	seen := make(map[domain.StudyItem]bool, len(rows))
	for _, row := range rows {
		if !selection.OccurrenceEligible(cfg, language, row.CanonicalLemma, row.Upos, row.Dependency) {
			continue // not vocabulary evidence: a separable particle or a function word
		}
		identity := domain.WordItem(language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator)
		if seen[identity] {
			continue
		}
		seen[identity] = true
		identities = append(identities, identity)
	}
	if len(identities) == 0 {
		return nil, nil
	}
	candidates, err := s.ListStudyCandidatesAmong(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	wanted := make([]domain.StudyItem, 0, len(candidates))
	for _, candidate := range candidates {
		wanted = append(wanted, candidate.StudyItem)
	}
	forms, err := s.ListStudyFrequencyForms(ctx, owner, language, wanted)
	if err != nil {
		return nil, err
	}
	screening := make([]domain.StudyScreeningCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		screening = append(screening, domain.StudyScreeningCandidate{
			StudyItem: candidate.StudyItem, Occurrences: candidate.Occurrences,
			Forms: forms[candidate.StudyItem], InReadText: true,
		})
	}
	return screening, nil
}

// screeningReadRanges flattens each Book's Read text into parallel range arrays
// for the SQL read. A Book with no range contributes nothing.
func screeningReadRanges(readText []domain.StudyBookReadText) (books []string, starts, ends []int64) {
	for _, book := range readText {
		for _, read := range book.Ranges {
			books = append(books, book.BookID)
			starts = append(starts, read.Start)
			ends = append(ends, read.End)
		}
	}
	return books, starts, ends
}

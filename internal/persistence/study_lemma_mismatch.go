package persistence

import (
	"context"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// RecordStudyLemmaMismatch records that the provider answered lemma_mismatch
// for the word on the occurrence (issue #2723), so material preparation never
// sends that sentence for the word again while its Analysis run is current.
// Recording the same occurrence again changes nothing.
func (s *PostgresStore) RecordStudyLemmaMismatch(ctx context.Context, owner string, identity domain.StudyItem, occurrence domain.StudyOccurrenceRef) error {
	identity = normalizedStudyIdentity(identity)
	if err := s.queries().RecordStudyLemmaMismatch(ctx, sqlcgen.RecordStudyLemmaMismatchParams{
		Owner: owner, Language: identity.Language, CanonicalLemma: identity.CanonicalLemma, Upos: string(identity.UPOS),
		LexicalDiscriminator: identity.LexicalDiscriminator,
		BookID:               occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
		SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
	}); err != nil {
		return fmt.Errorf("record study lemma mismatch: %w", err)
	}
	return nil
}

// ListStudyLemmaMismatches returns the occurrences the provider answered
// lemma_mismatch for the word in its Books' current analyses. A rejection is
// not carried across an Analysis update: a new run is new evidence, so a
// rejection in a replaced run is not listed.
func (s *PostgresStore) ListStudyLemmaMismatches(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	identity = normalizedStudyIdentity(identity)
	rows, err := s.queries().ListStudyLemmaMismatches(ctx, sqlcgen.ListStudyLemmaMismatchesParams{
		Owner: owner, Language: identity.Language, CanonicalLemma: identity.CanonicalLemma, Upos: string(identity.UPOS),
		LexicalDiscriminator: identity.LexicalDiscriminator,
	})
	if err != nil {
		return nil, fmt.Errorf("list study lemma mismatches: %w", err)
	}
	refs := make([]domain.StudyOccurrenceRef, 0, len(rows))
	for _, row := range rows {
		refs = append(refs, domain.StudyOccurrenceRef{
			BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID,
			SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
		})
	}
	return refs, nil
}

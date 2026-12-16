package persistence

import (
	"context"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyPrimerAlreadyKnownAmong is the raw Already-known answer among the given
// words: the first input of the Pre-screened-word definition (ADR 0190 §5, §10).
// It reads every asked word in one query, batched over the candidates. It stays
// until #4147 retires its last pre-screen callers.
func (s *PostgresStore) studyPrimerAlreadyKnownAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	alreadyKnown := make(map[domain.StudyItem]bool, len(identities))
	lemmas := make([]string, 0, len(identities))
	uposes := make([]string, 0, len(identities))
	discriminators := make([]string, 0, len(identities))
	for _, identity := range identities {
		if identity.IsIdiom() {
			continue
		}
		lemmas = append(lemmas, identity.CanonicalLemma)
		uposes = append(uposes, string(identity.UPOS))
		discriminators = append(discriminators, identity.LexicalDiscriminator)
	}
	if len(lemmas) == 0 {
		return alreadyKnown, nil
	}
	language = canonicalization.NormalizeLanguage(language)
	rows, err := s.queries().ListStudyPrimerAlreadyKnownIdentities(ctx, sqlcgen.ListStudyPrimerAlreadyKnownIdentitiesParams{
		Owner: owner, Language: language, Lemmas: lemmas, Uposes: uposes, Discriminators: discriminators,
	})
	if err != nil {
		return nil, fmt.Errorf("list study primer already-known identities: %w", err)
	}
	for _, row := range rows {
		alreadyKnown[domain.WordItem(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator)] = true
	}
	return alreadyKnown, nil
}

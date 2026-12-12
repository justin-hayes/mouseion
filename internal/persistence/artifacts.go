package persistence

import (
	"context"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

func (s *PostgresStore) PutArtifact(ctx context.Context, a domain.NormalizedArtifact, lemmas []domain.SharedLemma) error {
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := q.PutNormalizedCorpusArtifact(ctx, sqlcgen.PutNormalizedCorpusArtifactParams{
			ContentHash: a.ContentHash, Language: a.Language, SchemaVersion: a.SchemaVersion,
			NormalizationProfile: a.NormalizationProfile, NormalizationVersion: a.NormalizationVersion,
			AnalyzerName: a.AnalyzerName, AnalyzerVersion: a.AnalyzerVersion,
		}); err != nil {
			return err
		}
		for _, l := range lemmas {
			if err := q.PutSharedLemma(ctx, sqlcgen.PutSharedLemmaParams{
				ContentHash: a.ContentHash, Language: a.Language, CanonicalLemma: l.CanonicalLemma,
				Upos: string(l.UPOS), Morphology: l.Morphology, Frequency: l.Frequency,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *PostgresStore) GetArtifact(ctx context.Context, hash string) (a domain.NormalizedArtifact, ls []domain.SharedLemma, err error) {
	artifact, err := s.queries().GetNormalizedCorpusArtifact(ctx, hash)
	if err != nil {
		return a, nil, missing(err)
	}
	a = domain.NormalizedArtifact{
		ContentHash: artifact.ContentHash, Language: artifact.Language, SchemaVersion: artifact.SchemaVersion,
		NormalizationProfile: artifact.NormalizationProfile, NormalizationVersion: artifact.NormalizationVersion,
		AnalyzerName: artifact.AnalyzerName, AnalyzerVersion: artifact.AnalyzerVersion,
		CreatedAt: artifact.CreatedAt,
	}
	rows, err := s.queries().ListSharedLemmas(ctx, hash)
	if err != nil {
		return a, nil, err
	}
	for _, row := range rows {
		ls = append(ls, domain.SharedLemma{
			ContentHash: row.ContentHash, Language: row.Language, CanonicalLemma: row.CanonicalLemma,
			UPOS: domain.UPOS(row.Upos), Morphology: row.Morphology, Frequency: row.Frequency,
		})
	}
	return a, ls, nil
}

package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

func (s *PostgresStore) PutCorpus(ctx context.Context, owner, sourceID, hash string) (v domain.Corpus, err error) {
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		// This advisory lock serializes per-owner/source corpus replacement; it
		// is a domain fence rather than a data query and remains raw SQL.
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 191))`, owner+":"+sourceID); err != nil {
			return err
		}
		latest, err := q.LatestCorpusForSource(ctx, sqlcgen.LatestCorpusForSourceParams{OwnerID: owner, SourceMaterialID: sourceID})
		if errors.Is(err, pgx.ErrNoRows) {
			created, insertErr := q.PutCorpus(ctx, sqlcgen.PutCorpusParams{OwnerID: owner, SourceMaterialID: sourceID, ArtifactHash: hash})
			if insertErr != nil {
				return insertErr
			}
			v = domain.Corpus{ID: created.ID, OwnerID: created.OwnerID, SourceMaterialID: created.SourceMaterialID, ArtifactHash: created.ArtifactHash, Status: created.Status, CreatedAt: created.CreatedAt}
			return nil
		}
		if err != nil {
			return err
		}
		if err := q.UpdateCorpusArtifactHash(ctx, sqlcgen.UpdateCorpusArtifactHashParams{OwnerID: owner, ID: latest.ID, ArtifactHash: hash}); err != nil {
			return err
		}
		v = domain.Corpus{ID: latest.ID, OwnerID: latest.OwnerID, SourceMaterialID: latest.SourceMaterialID, ArtifactHash: hash, Status: latest.Status, CreatedAt: latest.CreatedAt}
		return nil
	})
	return v, err
}

func (s *PostgresStore) GetCorpus(ctx context.Context, owner, id string) (v domain.Corpus, err error) {
	row, err := s.queries().GetCorpus(ctx, sqlcgen.GetCorpusParams{OwnerID: owner, ID: id})
	if err != nil {
		return v, missing(err)
	}
	return corpusFromRow(row), nil
}

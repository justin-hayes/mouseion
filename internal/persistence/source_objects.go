package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/objectstore"
)

// sourceContentObjectKey is the bucket key of source bytes: the SHA-256 of the
// bytes below the sources/ prefix (ADR 0199 §4). An object is never overwritten
// with different bytes; putting the same key again writes identical bytes or
// is a no-op.
func sourceContentObjectKey(content []byte) string {
	return contentObjectKey(objectstore.PrefixSources, content)
}

// putSourceContent writes source bytes to the bucket before the transaction
// that references them commits (ADR 0199 §5). It returns the key the row
// records. A failure before the write keeps any row from referencing the
// missing object; a rolled-back transaction can leave only an orphan object,
// which the sweep removes.
func (s *PostgresStore) putSourceContent(ctx context.Context, content []byte) (string, error) {
	key := sourceContentObjectKey(content)
	if err := putObject(ctx, s.objects, key, content); err != nil {
		return "", fmt.Errorf("store source content: %w", err)
	}
	return key, nil
}

// sourceContent resolves a source row's content from its object reference, or
// from the bytea column for rows the startup backfill has not reached yet
// (legacy rows and tests that seed the old way). A reference whose object is
// missing is an error, never empty bytes. A row with neither is an error too.
func (s *PostgresStore) sourceContent(ctx context.Context, key string, stored []byte) ([]byte, error) {
	return loadSourceContent(ctx, s.objects, key, stored)
}

// loadSourceContent is sourceContent over an explicit store, for the anchoring
// path that does not hold a PostgresStore. Unlike a cover, an existing empty
// object is valid legacy source content; only a missing object is an error.
func loadSourceContent(ctx context.Context, objects objectstore.Store, key string, stored []byte) ([]byte, error) {
	if key != "" {
		if objects == nil {
			return nil, errObjectStoreUnavailable("object " + key)
		}
		content, err := objects.Get(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("persistence: read object %s: %w", key, err)
		}
		return content, nil
	}
	if stored == nil {
		return nil, errors.New("persistence: source content is missing")
	}
	return stored, nil
}

// backfillSourceMaterials copies and references the source materials that
// still have no object key, counting completed rows before a failure.
func (s *PostgresStore) backfillSourceMaterials(ctx context.Context) (int, error) {
	rows, err := s.queries().ListSourceMaterialsMissingContentObjectKey(ctx)
	if err != nil {
		return 0, fmt.Errorf("list source materials to backfill: %w", err)
	}
	copied := 0
	for _, row := range rows {
		updated, err := s.backfillSourceMaterialRow(ctx, row.ID, row.OwnerID, row.Content)
		if err != nil {
			return copied, err
		}
		if updated > 0 {
			copied++
		}
	}
	return copied, nil
}

func (s *PostgresStore) backfillSourceMaterialRow(ctx context.Context, id, ownerID string, content []byte) (int64, error) {
	key, err := s.putSourceContent(ctx, content)
	if err != nil {
		return 0, fmt.Errorf("backfill source material %s: %w", id, err)
	}
	var updated int64
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		updated, err = sqlcgen.New(tx).SetSourceMaterialContentObjectKey(ctx, sqlcgen.SetSourceMaterialContentObjectKeyParams{
			OwnerID: ownerID, ID: id, ContentObjectKey: nullableTextArg(key),
		})
		if err != nil {
			return fmt.Errorf("set source material %s object key: %w", id, err)
		}
		return nil
	})
	return updated, err
}

// backfillSourceContentRevisions copies and references the content revisions
// that still have no object key, counting completed rows before a failure.
func (s *PostgresStore) backfillSourceContentRevisions(ctx context.Context) (int, error) {
	rows, err := s.queries().ListSourceContentRevisionsMissingContentObjectKey(ctx)
	if err != nil {
		return 0, fmt.Errorf("list content revisions to backfill: %w", err)
	}
	copied := 0
	for _, row := range rows {
		updated, err := s.backfillSourceContentRevisionRow(ctx, row.RevisionID, row.OwnerID, row.Content)
		if err != nil {
			return copied, err
		}
		if updated > 0 {
			copied++
		}
	}
	return copied, nil
}

func (s *PostgresStore) backfillSourceContentRevisionRow(ctx context.Context, revisionID, ownerID string, content []byte) (int64, error) {
	key, err := s.putSourceContent(ctx, content)
	if err != nil {
		return 0, fmt.Errorf("backfill content revision %s: %w", revisionID, err)
	}
	var updated int64
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		updated, err = sqlcgen.New(tx).SetSourceContentRevisionObjectKey(ctx, sqlcgen.SetSourceContentRevisionObjectKeyParams{
			OwnerID: ownerID, RevisionID: revisionID, ContentObjectKey: nullableTextArg(key),
		})
		if err != nil {
			return fmt.Errorf("set content revision %s object key: %w", revisionID, err)
		}
		return nil
	})
	return updated, err
}

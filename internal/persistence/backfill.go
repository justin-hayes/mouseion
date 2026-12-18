package persistence

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
)

// BackfillReport summarizes the work the startup backfill copied into the
// object store.
type BackfillReport struct {
	// CoversCopied is the number of cover rows whose image was copied into
	// the bucket and whose reference was set this run.
	CoversCopied int
	// SourceMaterialsCopied is the number of source material rows whose
	// content was copied into the bucket and whose reference was set this run.
	SourceMaterialsCopied int
	// ContentRevisionsCopied is the number of content revision rows whose
	// content was copied into the bucket and whose reference was set this run.
	ContentRevisionsCopied int
}

// BackfillObjects copies files still stored inline in PostgreSQL into the
// shared object store and records each object's reference, leaving the old
// inline content untouched (ADR 0199 §9). It runs after migrations and the
// bucket check and before the server serves. Each row is independent: an
// interrupted run resumes at the rows still without a reference, and a second
// run is a no-op.
func (s *PostgresStore) BackfillObjects(ctx context.Context) (BackfillReport, error) {
	var report BackfillReport
	copied, err := s.backfillBookCovers(ctx)
	report.CoversCopied = copied
	if err != nil {
		return report, err
	}
	copied, err = s.backfillSourceMaterials(ctx)
	report.SourceMaterialsCopied = copied
	if err != nil {
		return report, err
	}
	copied, err = s.backfillSourceContentRevisions(ctx)
	report.ContentRevisionsCopied = copied
	if err != nil {
		return report, err
	}
	return report, nil
}

// backfillBookCovers copies every cover row with inline bytes and no object
// reference into covers/<sha256>, then sets its reference in its own
// transaction. The inline bytes are left as they were. A row with neither
// bytes nor a reference cannot be satisfied by the data check; if one is met
// anyway the backfill stops with its identity rather than skipping it.
func (s *PostgresStore) backfillBookCovers(ctx context.Context) (int, error) {
	rows, err := s.queries().ListBookCoversMissingObjectKey(ctx)
	if err != nil {
		return 0, fmt.Errorf("list covers missing an object reference: %w", err)
	}
	copied := 0
	for _, row := range rows {
		if len(row.Bytes) == 0 {
			return copied, fmt.Errorf("persistence: cover %s/%s has neither bytes nor an object reference", row.OwnerID, row.BookID)
		}
		key := coverObjectKey(row.Bytes)
		if err := putObject(ctx, s.objects, key, row.Bytes); err != nil {
			return copied, fmt.Errorf("copy cover %s/%s: %w", row.OwnerID, row.BookID, err)
		}
		var updated int64
		err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			updated, err = sqlcgen.New(tx).SetBookCoverObjectKey(ctx, sqlcgen.SetBookCoverObjectKeyParams{
				BytesObjectKey: textArg(key), Owner: row.OwnerID, Book: row.BookID,
			})
			return err
		})
		if err != nil {
			return copied, fmt.Errorf("set cover %s/%s object reference: %w", row.OwnerID, row.BookID, err)
		}
		// Zero updated rows means another writer set a reference between the
		// list and the update; its reference stays, and the object just put is
		// either the same content or an orphan for the sweep.
		if updated > 0 {
			copied++
		}
	}
	return copied, nil
}

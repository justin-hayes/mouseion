package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// RecordKosyncPush stores a push as the owner's last progress for its Document
// digest, on behalf of the Device that sent it. Last write wins; metadata the
// push left empty keeps its stored value.
func (s *PostgresStore) RecordKosyncPush(ctx context.Context, ownerID, deviceID string, push domain.KosyncPush, at time.Time) error {
	return s.queries().UpsertKosyncDocument(ctx, sqlcgen.UpsertKosyncDocumentParams{
		Owner:      ownerID,
		Document:   push.Document,
		Progress:   push.Progress,
		Percentage: push.Percentage,
		Device:     push.Device,
		DeviceID:   push.DeviceID,
		DeviceRef:  deviceID,
		PushedAt:   at,
		Title:      push.Metadata.Title,
		Authors:    push.Metadata.Authors,
		Filename:   push.Metadata.Filename,
	})
}

// KosyncProgress returns the owner's last push for the Document digest, or
// domain.ErrNotFound when nothing was pushed.
func (s *PostgresStore) KosyncProgress(ctx context.Context, ownerID, document string) (domain.KosyncProgress, error) {
	row, err := s.queries().GetKosyncDocument(ctx, sqlcgen.GetKosyncDocumentParams{Owner: ownerID, Document: document})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.KosyncProgress{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.KosyncProgress{}, err
	}
	return domain.KosyncProgress{
		Document:   row.DocumentDigest,
		Progress:   row.Progress,
		Percentage: row.Percentage,
		Device:     row.Device,
		DeviceID:   row.DeviceID,
		PushedAt:   row.PushedAt,
	}, nil
}

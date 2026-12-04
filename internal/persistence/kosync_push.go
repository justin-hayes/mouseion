package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// RecordKosyncPush stores a push as the owner's last progress for its Document
// digest, on behalf of the Device that sent it. Last write wins; metadata the
// push left empty keeps its stored value. The push then reaches the Book its
// digest is linked to as a report, and an unlinked digest that exactly one of
// the owner's Books carries is linked to it first.
func (s *PostgresStore) RecordKosyncPush(ctx context.Context, ownerID, deviceID string, push domain.KosyncPush, at time.Time) (err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	// Linking applies the digest's stored Book statuses, which writes learner
	// state; take the same first learner-state lock before any Document row.
	if err := lockLemmaReviewLearnerState(ctx, tx, ownerID); err != nil {
		return err
	}
	// The previous push is gone after the upsert, so read it first: only a move
	// re-plans Study.
	moved, err := pushMovesPosition(ctx, q, ownerID, push)
	if err != nil {
		return err
	}
	if err := q.UpsertKosyncDocument(ctx, sqlcgen.UpsertKosyncDocumentParams{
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
	}); err != nil {
		return err
	}
	if err := linkPushedDocument(ctx, q, ownerID, deviceID, push.Document, at); err != nil {
		return err
	}
	if err := s.queueDigestWork(ctx, tx, ownerID, push.Document); err != nil {
		return err
	}
	if moved {
		if err := s.queuePushedBookStudyPlanning(ctx, tx, ownerID, push.Document); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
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

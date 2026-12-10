package persistence

import (
	"context"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

func (s *PostgresStore) PutProcessingHistory(ctx context.Context, v domain.ProcessingHistory) (out domain.ProcessingHistory, err error) {
	row, err := s.queries().PutProcessingHistory(ctx, sqlcgen.PutProcessingHistoryParams{
		OwnerID: v.OwnerID, CorpusID: nullableUUIDArg(v.CorpusID), Operation: v.Operation, Status: v.Status,
		Details: v.Details, CompletedAt: pgTimeArgPtr(v.CompletedAt),
	})
	if err != nil {
		return out, err
	}
	out = domain.ProcessingHistory{
		ID: row.ID, OwnerID: row.OwnerID, CorpusID: row.CorpusID, Operation: row.Operation, Status: row.Status,
		Details: row.Details, StartedAt: row.StartedAt, CompletedAt: pgTimePtr(row.CompletedAt),
	}
	return out, nil
}

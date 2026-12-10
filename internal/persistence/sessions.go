package persistence

import (
	"context"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

func (s *PostgresStore) CreateSession(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error {
	return s.queries().InsertSession(ctx, sqlcgen.InsertSessionParams{UserID: userID, TokenHash: tokenHash, ExpiresAt: expiresAt})
}

func (s *PostgresStore) GetSession(ctx context.Context, tokenHash string) (u domain.User, expiresAt time.Time, err error) {
	row, err := s.queries().GetSession(ctx, tokenHash)
	if err != nil {
		return domain.User{}, time.Time{}, missing(err)
	}
	return domain.User{ID: row.UID, Username: row.Username, CreatedAt: row.CreatedAt}, row.ExpiresAt, nil
}

func (s *PostgresStore) DeleteSession(ctx context.Context, tokenHash string) error {
	return s.queries().DeleteSession(ctx, tokenHash)
}

func (s *PostgresStore) DeleteUserSessions(ctx context.Context, userID string) error {
	return s.queries().DeleteUserSessions(ctx, userID)
}

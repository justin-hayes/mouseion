package persistence

import (
	"context"
	"errors"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

func (s *PostgresStore) CreateUser(ctx context.Context, username string) (domain.User, error) {
	row, err := s.queries().CreateUser(ctx, username)
	if err != nil {
		return domain.User{}, err
	}
	return domain.User{ID: row.ID, Username: row.Username, CreatedAt: row.CreatedAt}, nil
}

func (s *PostgresStore) CreateUserWithPassword(ctx context.Context, username, passwordHash string) (domain.User, error) {
	row, err := s.queries().CreateUserWithPassword(ctx, sqlcgen.CreateUserWithPasswordParams{Username: username, PasswordHash: textArg(passwordHash)})
	if err != nil {
		return domain.User{}, err
	}
	return domain.User{ID: row.ID, Username: row.Username, CreatedAt: row.CreatedAt}, nil
}

func (s *PostgresStore) HasUsers(ctx context.Context) (exists bool, err error) {
	return s.queries().HasUsers(ctx)
}

func (s *PostgresStore) CreateFirstUserAndSession(ctx context.Context, username, passwordHash, tokenHash string, expiresAt time.Time) (u domain.User, created bool, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return u, false, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	// This process-wide advisory lock serializes first-user creation; it is a
	// domain fence rather than a data query and therefore remains raw SQL.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(110011)`); err != nil {
		return u, false, err
	}
	exists, err := q.HasUsers(ctx)
	if err != nil || exists {
		return u, false, err
	}
	row, err := q.CreateFirstUserAndSession(ctx, sqlcgen.CreateFirstUserAndSessionParams{Username: username, PasswordHash: textArg(passwordHash)})
	if err != nil {
		return u, false, err
	}
	if err := q.InsertSession(ctx, sqlcgen.InsertSessionParams{UserID: row.ID, TokenHash: tokenHash, ExpiresAt: expiresAt}); err != nil {
		return u, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return u, false, err
	}
	return domain.User{ID: row.ID, Username: row.Username, CreatedAt: row.CreatedAt}, true, nil
}

func (s *PostgresStore) GetUserByUsername(ctx context.Context, username string) (u domain.User, passwordHash string, err error) {
	row, err := s.queries().GetUserByUsername(ctx, username)
	if err != nil {
		return domain.User{}, "", missing(err)
	}
	return domain.User{ID: row.ID, Username: row.Username, CreatedAt: row.CreatedAt}, row.PasswordHash, nil
}

func (s *PostgresStore) GetUserByID(ctx context.Context, id string) (u domain.User, err error) {
	row, err := s.queries().GetUserByID(ctx, id)
	if err != nil {
		return domain.User{}, missing(err)
	}
	return domain.User{ID: row.ID, Username: row.Username, CreatedAt: row.CreatedAt}, nil
}

func (s *PostgresStore) SetUserPassword(ctx context.Context, userID, passwordHash string) error {
	affected, err := s.queries().SetUserPassword(ctx, sqlcgen.SetUserPasswordParams{ID: userID, PasswordHash: textArg(passwordHash)})
	if err == nil && affected == 0 {
		return ErrNotFound
	}
	return err
}

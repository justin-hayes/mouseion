package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// CreateCalibreLibrary stores a Calibre library and maps a taken username to
// auth.ErrCalibreUsernameTaken so the auth service can retry.
func (s *PostgresStore) CreateCalibreLibrary(ctx context.Context, ownerID, name, username, keyHash string) (domain.CalibreLibrary, error) {
	row, err := s.queries().InsertCalibreLibrary(ctx, sqlcgen.InsertCalibreLibraryParams{Owner: ownerID, Name: name, Username: username, KeyHash: keyHash})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "calibre_libraries_username_key" {
			return domain.CalibreLibrary{}, auth.ErrCalibreUsernameTaken
		}
		return domain.CalibreLibrary{}, err
	}
	return toCalibreLibrary(row.ID, row.Name, row.Username, row.CreatedAt, row.LastPushAt, row.RevokedAt), nil
}

// ListCalibreLibraries returns the owner's Calibre libraries, revoked ones
// included, oldest first.
func (s *PostgresStore) ListCalibreLibraries(ctx context.Context, ownerID string) ([]domain.CalibreLibrary, error) {
	rows, err := s.queries().ListCalibreLibraries(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	libraries := make([]domain.CalibreLibrary, 0, len(rows))
	for _, row := range rows {
		libraries = append(libraries, toCalibreLibrary(row.ID, row.Name, row.Username, row.CreatedAt, row.LastPushAt, row.RevokedAt))
	}
	return libraries, nil
}

// CalibreLibraryByUsername returns the Calibre library with its owner and key
// hash, revoked or not, or auth.ErrCalibreLibraryNotFound.
func (s *PostgresStore) CalibreLibraryByUsername(ctx context.Context, username string) (auth.CalibreLibraryRecord, error) {
	row, err := s.queries().GetCalibreLibraryByUsername(ctx, username)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.CalibreLibraryRecord{}, auth.ErrCalibreLibraryNotFound
	}
	if err != nil {
		return auth.CalibreLibraryRecord{}, err
	}
	return auth.CalibreLibraryRecord{
		Library: toCalibreLibrary(row.ID, row.Name, row.Username, row.CreatedAt, row.LastPushAt, row.RevokedAt),
		OwnerID: row.OwnerID,
		KeyHash: row.KeyHash,
	}, nil
}

func toCalibreLibrary(id, name, username string, createdAt time.Time, lastPushAt, revokedAt pgtype.Timestamptz) domain.CalibreLibrary {
	return domain.CalibreLibrary{ID: id, Name: name, Username: username, CreatedAt: createdAt, LastPushAt: pgTimePtr(lastPushAt), RevokedAt: pgTimePtr(revokedAt)}
}

// RevokeCalibreLibrary sets the revocation time of the owner's active Calibre
// library, or returns auth.ErrCalibreLibraryNotFound when no row matches.
func (s *PostgresStore) RevokeCalibreLibrary(ctx context.Context, ownerID, id string, at time.Time) error {
	affected, err := s.queries().RevokeCalibreLibrary(ctx, sqlcgen.RevokeCalibreLibraryParams{RevokedAt: pgtype.Timestamptz{Time: at, Valid: true}, Owner: ownerID, ID: id})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "22P02" { // invalid_text_representation: not a uuid, so no such library
		return auth.ErrCalibreLibraryNotFound
	}
	if err != nil {
		return err
	}
	if affected == 0 {
		return auth.ErrCalibreLibraryNotFound
	}
	return nil
}

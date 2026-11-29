package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jackc/pgx/v5/pgconn"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// CreateDevice stores a Device and maps a taken username to
// auth.ErrDeviceUsernameTaken so the auth service can retry.
func (s *PostgresStore) CreateDevice(ctx context.Context, ownerID, name, username, keyHash string) (domain.Device, error) {
	row, err := s.queries().InsertDevice(ctx, sqlcgen.InsertDeviceParams{Owner: ownerID, Name: name, Username: username, KeyHash: keyHash})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "devices_username_key" {
			return domain.Device{}, auth.ErrDeviceUsernameTaken
		}
		return domain.Device{}, err
	}
	return toDevice(row.ID, row.Name, row.Username, row.CreatedAt, row.LastSeenAt, row.RevokedAt), nil
}

// ListDevices returns the owner's Devices, revoked ones included, oldest first.
func (s *PostgresStore) ListDevices(ctx context.Context, ownerID string) ([]domain.Device, error) {
	rows, err := s.queries().ListDevices(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	devices := make([]domain.Device, 0, len(rows))
	for _, row := range rows {
		devices = append(devices, toDevice(row.ID, row.Name, row.Username, row.CreatedAt, row.LastSeenAt, row.RevokedAt))
	}
	return devices, nil
}

// DeviceByUsername returns the Device with its owner and key hash, revoked or
// not, or auth.ErrDeviceNotFound.
func (s *PostgresStore) DeviceByUsername(ctx context.Context, username string) (auth.DeviceRecord, error) {
	row, err := s.queries().GetDeviceByUsername(ctx, username)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.DeviceRecord{}, auth.ErrDeviceNotFound
	}
	if err != nil {
		return auth.DeviceRecord{}, err
	}
	return auth.DeviceRecord{
		Device:  toDevice(row.ID, row.Name, row.Username, row.CreatedAt, row.LastSeenAt, row.RevokedAt),
		OwnerID: row.OwnerID,
		KeyHash: row.KeyHash,
	}, nil
}

// TouchDevice records last seen unless it was recorded within the last minute.
func (s *PostgresStore) TouchDevice(ctx context.Context, deviceID string, seenAt time.Time) error {
	return s.queries().TouchDeviceLastSeen(ctx, sqlcgen.TouchDeviceLastSeenParams{ID: deviceID, SeenAt: pgtype.Timestamptz{Time: seenAt, Valid: true}})
}

// RevokeDevice sets the revocation time of the owner's active Device, or
// returns auth.ErrDeviceNotFound when no row matches.
func (s *PostgresStore) RevokeDevice(ctx context.Context, ownerID, deviceID string, at time.Time) error {
	affected, err := s.queries().RevokeDevice(ctx, sqlcgen.RevokeDeviceParams{RevokedAt: pgtype.Timestamptz{Time: at, Valid: true}, Owner: ownerID, ID: deviceID})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "22P02" { // invalid_text_representation: not a uuid, so no such Device
		return auth.ErrDeviceNotFound
	}
	if err != nil {
		return err
	}
	if affected == 0 {
		return auth.ErrDeviceNotFound
	}
	return nil
}

// toDevice builds the domain Device from the columns every Device query returns.
func toDevice(id, name, username string, createdAt time.Time, lastSeenAt, revokedAt pgtype.Timestamptz) domain.Device {
	return domain.Device{ID: id, Name: name, Username: username, CreatedAt: createdAt, LastSeenAt: pgTimePtr(lastSeenAt), RevokedAt: pgTimePtr(revokedAt)}
}

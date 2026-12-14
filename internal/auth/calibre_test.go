package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/domain"
)

type memoryCalibreStore struct {
	libraries []CalibreLibraryRecord
	taken     int
	err       error
}

func (s *memoryCalibreStore) CreateCalibreLibrary(_ context.Context, ownerID, name, username, keyHash string) (domain.CalibreLibrary, error) {
	if s.err != nil {
		return domain.CalibreLibrary{}, s.err
	}
	if s.taken > 0 {
		s.taken--
		return domain.CalibreLibrary{}, ErrCalibreUsernameTaken
	}
	library := domain.CalibreLibrary{ID: username, Name: name, Username: username, CreatedAt: time.Now()}
	s.libraries = append(s.libraries, CalibreLibraryRecord{Library: library, OwnerID: ownerID, KeyHash: keyHash})
	return library, nil
}

func (s *memoryCalibreStore) ListCalibreLibraries(_ context.Context, ownerID string) ([]domain.CalibreLibrary, error) {
	var out []domain.CalibreLibrary
	for _, r := range s.libraries {
		if r.OwnerID == ownerID {
			out = append(out, r.Library)
		}
	}
	return out, nil
}

func (s *memoryCalibreStore) RevokeCalibreLibrary(_ context.Context, ownerID, id string, at time.Time) error {
	for i := range s.libraries {
		r := &s.libraries[i]
		if r.Library.ID == id && r.OwnerID == ownerID && r.Library.RevokedAt == nil {
			r.Library.RevokedAt = &at
			return nil
		}
	}
	return ErrCalibreLibraryNotFound
}

func (s *memoryCalibreStore) CalibreLibraryByUsername(_ context.Context, username string) (CalibreLibraryRecord, error) {
	if s.err != nil {
		return CalibreLibraryRecord{}, s.err
	}
	for _, r := range s.libraries {
		if r.Library.Username == username {
			return r, nil
		}
	}
	return CalibreLibraryRecord{}, ErrCalibreLibraryNotFound
}

func TestIssueCalibreLibraryShapeAndStorage(t *testing.T) {
	store := &memoryCalibreStore{}
	cred, err := NewCalibreService(store, time.Now).IssueCalibreLibrary(context.Background(), "owner", "  Latin Shelf  ")
	require.NoError(t, err)
	assert.Equal(t, "Latin Shelf", cred.Library.Name)
	assert.True(t, strings.HasPrefix(cred.Library.Username, "latin-shelf-"), cred.Library.Username)
	assert.Regexp(t, deviceUsernameShape, cred.Library.Username)
	assert.Regexp(t, devicePasswordShape, cred.Password)
	assert.Regexp(t, `^[0-9a-f]{64}$`, store.libraries[0].KeyHash)
	assert.NotContains(t, store.libraries[0].KeyHash, cred.Password)
}

func TestCalibreKeyHashIsLowercaseSHA256Hex(t *testing.T) {
	assert.Equal(t, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", calibreKeyHash("abc"))
}

func TestIssueCalibreLibraryFallsBackToLibraryForAnEmptySlug(t *testing.T) {
	cred, err := NewCalibreService(&memoryCalibreStore{}, time.Now).IssueCalibreLibrary(context.Background(), "owner", "書庫")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(cred.Library.Username, "library-"), cred.Library.Username)
}

func TestIssueCalibreLibraryValidatesTheName(t *testing.T) {
	svc := NewCalibreService(&memoryCalibreStore{}, time.Now)
	for _, name := range []string{"", "   ", strings.Repeat("x", 61)} {
		_, err := svc.IssueCalibreLibrary(context.Background(), "owner", name)
		require.ErrorIs(t, err, ErrInvalidCalibreLibraryName, name)
	}
	_, err := svc.IssueCalibreLibrary(context.Background(), "owner", strings.Repeat("x", 60))
	require.NoError(t, err)
}

func TestIssueCalibreLibraryRetriesATakenUsernameThenGivesUp(t *testing.T) {
	cred, err := NewCalibreService(&memoryCalibreStore{taken: 3}, time.Now).IssueCalibreLibrary(context.Background(), "owner", "Shelf")
	require.NoError(t, err)
	assert.NotEmpty(t, cred.Password)
	_, err = NewCalibreService(&memoryCalibreStore{taken: 100}, time.Now).IssueCalibreLibrary(context.Background(), "owner", "Shelf")
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrCalibreUsernameTaken)
	boom := errors.New("db down")
	_, err = NewCalibreService(&memoryCalibreStore{err: boom}, time.Now).IssueCalibreLibrary(context.Background(), "owner", "Shelf")
	require.ErrorIs(t, err, boom)
}

func TestAuthenticateCalibreLibrary(t *testing.T) {
	store := &memoryCalibreStore{}
	svc := NewCalibreService(store, time.Now)
	ctx := context.Background()
	cred, err := svc.IssueCalibreLibrary(ctx, "owner", "Shelf")
	require.NoError(t, err)
	key := cred.Password

	identity, err := svc.AuthenticateCalibreLibrary(ctx, cred.Library.Username, key)
	require.NoError(t, err)
	assert.Equal(t, "owner", identity.OwnerID)
	assert.Equal(t, cred.Library.ID, identity.Library.ID)

	for name, tc := range map[string]struct{ username, key string }{
		"wrong key":          {cred.Library.Username, "wrong"},
		"the Device MD5 key": {cred.Library.Username, DeviceKey(cred.Password)},
		"unknown user":       {"nobody-abcd", key},
		"empty":              {"", ""},
	} {
		_, err := svc.AuthenticateCalibreLibrary(ctx, tc.username, tc.key)
		require.ErrorIs(t, err, ErrInvalidCalibreCredential, name)
	}

	revoked := time.Now()
	store.libraries[0].Library.RevokedAt = &revoked
	_, err = svc.AuthenticateCalibreLibrary(ctx, cred.Library.Username, key)
	require.ErrorIs(t, err, ErrInvalidCalibreCredential)
}

func TestAuthenticateCalibreLibraryReportsAStoreFailureAsAnError(t *testing.T) {
	boom := errors.New("db down")
	_, err := NewCalibreService(&memoryCalibreStore{err: boom}, time.Now).AuthenticateCalibreLibrary(context.Background(), "u", "k")
	require.ErrorIs(t, err, boom)
	require.NotErrorIs(t, err, ErrInvalidCalibreCredential)
}

func TestACalibreCredentialIsNotADeviceCredential(t *testing.T) {
	devices := &memoryDeviceStore{}
	calibre := &memoryCalibreStore{}
	ctx := context.Background()
	library, err := NewCalibreService(calibre, time.Now).IssueCalibreLibrary(ctx, "owner", "Shelf")
	require.NoError(t, err)
	device, err := NewDeviceService(devices, time.Now).IssueDevice(ctx, "owner", "Palma")
	require.NoError(t, err)

	for _, key := range []string{library.Password, DeviceKey(library.Password)} {
		_, err = NewDeviceService(devices, time.Now).AuthenticateDevice(ctx, library.Library.Username, key)
		require.ErrorIs(t, err, ErrInvalidDeviceCredential)
	}
	for _, key := range []string{device.Password, DeviceKey(device.Password)} {
		_, err = NewCalibreService(calibre, time.Now).AuthenticateCalibreLibrary(ctx, device.Device.Username, key)
		require.ErrorIs(t, err, ErrInvalidCalibreCredential)
	}
}

func TestRevokeCalibreLibraryRefusesTheCredentialAtOnceAndIsOwnerScoped(t *testing.T) {
	ctx := context.Background()
	store := &memoryCalibreStore{}
	now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	svc := NewCalibreService(store, func() time.Time { return now })
	cred, err := svc.IssueCalibreLibrary(ctx, "owner-1", "Latin Shelf")
	require.NoError(t, err)
	key := cred.Password

	require.ErrorIs(t, svc.RevokeCalibreLibrary(ctx, "someone-else", cred.Library.ID), ErrCalibreLibraryNotFound)
	require.ErrorIs(t, svc.RevokeCalibreLibrary(ctx, "owner-1", "unknown"), ErrCalibreLibraryNotFound)
	_, err = svc.AuthenticateCalibreLibrary(ctx, cred.Library.Username, key)
	require.NoError(t, err)

	require.NoError(t, svc.RevokeCalibreLibrary(ctx, "owner-1", cred.Library.ID))
	require.NotNil(t, store.libraries[0].Library.RevokedAt)
	assert.True(t, store.libraries[0].Library.RevokedAt.Equal(now))
	_, err = svc.AuthenticateCalibreLibrary(ctx, cred.Library.Username, key)
	require.ErrorIs(t, err, ErrInvalidCalibreCredential)
	require.ErrorIs(t, svc.RevokeCalibreLibrary(ctx, "owner-1", cred.Library.ID), ErrCalibreLibraryNotFound)
	listed, err := svc.ListCalibreLibraries(ctx, "owner-1")
	require.NoError(t, err)
	assert.Len(t, listed, 1, "a revoked library stays listed")
}

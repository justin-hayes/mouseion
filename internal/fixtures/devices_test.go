package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFixtureDevicesIssueListAndRevokePerOwner(t *testing.T) {
	ctx := t.Context()
	devices := auth.NewDeviceService(NewDeviceStore(), time.Now)

	issued, err := devices.IssueDevice(ctx, OwnerID, "Palma")
	require.NoError(t, err)
	_, err = devices.IssueDevice(ctx, "other-owner", "Kobo")
	require.NoError(t, err)

	listed, err := devices.ListDevices(ctx, OwnerID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, issued.Device.Username, listed[0].Username)
	assert.Nil(t, listed[0].RevokedAt)

	require.ErrorIs(t, devices.RevokeDevice(ctx, "other-owner", issued.Device.ID), auth.ErrDeviceNotFound)
	require.NoError(t, devices.RevokeDevice(ctx, OwnerID, issued.Device.ID))
	require.ErrorIs(t, devices.RevokeDevice(ctx, OwnerID, issued.Device.ID), auth.ErrDeviceNotFound)

	listed, err = devices.ListDevices(ctx, OwnerID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.NotNil(t, listed[0].RevokedAt, "a revoked Device stays listed")
}

func TestFixtureDevicesRefuseATakenUsername(t *testing.T) {
	store := NewDeviceStore()
	_, err := store.CreateDevice(t.Context(), OwnerID, "Palma", "palma-abcd", "hash")
	require.NoError(t, err)
	_, err = store.CreateDevice(t.Context(), OwnerID, "Palma", "palma-abcd", "hash")
	require.ErrorIs(t, err, auth.ErrDeviceUsernameTaken)
}

func TestFixtureDevicesServeNoDeviceProtocol(t *testing.T) {
	ctx := t.Context()
	devices := auth.NewDeviceService(NewDeviceStore(), time.Now)
	issued, err := devices.IssueDevice(ctx, OwnerID, "Palma")
	require.NoError(t, err)

	_, err = devices.AuthenticateDevice(ctx, issued.Device.Username, auth.DeviceKey(issued.Password))
	require.ErrorIs(t, err, auth.ErrInvalidDeviceCredential)
}

func TestFixtureDevicesSeedLastSeenForOneDevice(t *testing.T) {
	store := NewDeviceStore()
	first, err := store.CreateDevice(t.Context(), OwnerID, "Palma", "palma-abcd", "hash")
	require.NoError(t, err)
	second, err := store.CreateDevice(t.Context(), OwnerID, "Kobo", "kobo-abcd", "hash")
	require.NoError(t, err)
	seen := time.Date(2026, time.January, 15, 18, 30, 0, 0, time.UTC)

	store.SeedLastSeen(first.ID, seen)
	store.SeedLastSeen("unknown", seen)

	listed, err := store.ListDevices(t.Context(), OwnerID)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	require.NotNil(t, listed[0].LastSeenAt)
	assert.Equal(t, seen, *listed[0].LastSeenAt)
	assert.Equal(t, first.ID, listed[0].ID)
	assert.Equal(t, second.ID, listed[1].ID)
	assert.Nil(t, listed[1].LastSeenAt)
}

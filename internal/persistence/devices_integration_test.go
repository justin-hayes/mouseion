//go:build integration

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDevicesStoreEnforcesUniqueUsernameOwnerScopeAndCascade(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	hash := testutil.PasswordHash("password-123")
	alice, err := store.CreateUserWithPassword(ctx, "alice", hash)
	require.NoError(t, err)
	bob, err := store.CreateUserWithPassword(ctx, "bob", hash)
	require.NoError(t, err)

	device, err := store.CreateDevice(ctx, alice.ID, "Palma", "palma-k3f9", "keyhash")
	require.NoError(t, err)
	assert.Equal(t, "Palma", device.Name)
	assert.Nil(t, device.LastSeenAt)
	assert.Nil(t, device.RevokedAt)

	_, err = store.CreateDevice(ctx, bob.ID, "Other", "palma-k3f9", "keyhash")
	require.ErrorIs(t, err, auth.ErrDeviceUsernameTaken)

	aliceDevices, err := store.ListDevices(ctx, alice.ID)
	require.NoError(t, err)
	require.Len(t, aliceDevices, 1)
	assert.Equal(t, device.ID, aliceDevices[0].ID)
	bobDevices, err := store.ListDevices(ctx, bob.ID)
	require.NoError(t, err)
	assert.Empty(t, bobDevices)

	_, err = store.Pool().Exec(ctx, `DELETE FROM users WHERE id = $1`, alice.ID)
	require.NoError(t, err)
	var count int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM devices`).Scan(&count))
	assert.Zero(t, count, "deleting the account removes its Devices")
}

func TestDeviceByUsernameAndLastSeenThrottle(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	hash := testutil.PasswordHash("password-123")
	alice, err := store.CreateUserWithPassword(ctx, "alice", hash)
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, alice.ID, "Palma", "palma-k3f9", "keyhash")
	require.NoError(t, err)

	_, err = store.DeviceByUsername(ctx, "nobody-abcd")
	require.ErrorIs(t, err, auth.ErrDeviceNotFound)
	record, err := store.DeviceByUsername(ctx, "palma-k3f9")
	require.NoError(t, err)
	assert.Equal(t, alice.ID, record.OwnerID)
	assert.Equal(t, "keyhash", record.KeyHash)
	assert.Nil(t, record.Device.LastSeenAt)

	first := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for _, step := range []struct {
		at   time.Time
		want time.Time
	}{
		{first, first},
		{first.Add(30 * time.Second), first},
		{first.Add(time.Minute), first.Add(time.Minute)},
	} {
		require.NoError(t, store.TouchDevice(ctx, device.ID, step.at))
		record, err = store.DeviceByUsername(ctx, "palma-k3f9")
		require.NoError(t, err)
		require.NotNil(t, record.Device.LastSeenAt)
		assert.True(t, record.Device.LastSeenAt.Equal(step.want), "at %v last seen = %v, want %v", step.at, record.Device.LastSeenAt, step.want)
	}
}

func TestDevicesStoreReportsDatabaseFailuresAsErrors(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	_, err = store.CreateDevice(ctx, "00000000-0000-0000-0000-000000000000", "Palma", "palma-k3f9", "keyhash")
	require.Error(t, err, "a Device for an unknown owner is refused")
	require.NotErrorIs(t, err, auth.ErrDeviceUsernameTaken)

	_, err = store.ListDevices(ctx, "not-a-uuid")
	require.Error(t, err)

	canceled, stop := context.WithCancel(ctx)
	stop()
	_, err = store.DeviceByUsername(canceled, "palma-k3f9")
	require.Error(t, err)
	require.NotErrorIs(t, err, auth.ErrDeviceNotFound, "an outage is not an unknown Device")
	err = store.RevokeDevice(canceled, "00000000-0000-0000-0000-000000000000", "00000000-0000-0000-0000-000000000000", time.Now())
	require.Error(t, err)
	require.NotErrorIs(t, err, auth.ErrDeviceNotFound, "an outage is not an unknown Device")
}

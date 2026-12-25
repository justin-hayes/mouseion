//go:build integration

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestReadyzFailsWhenDatabaseStopsAcceptingConnections takes the database away
// while the server is running: readiness fails because its ping cannot
// connect, while liveness still answers and the server keeps serving.
func TestReadyzFailsWhenDatabaseStopsAcceptingConnections(t *testing.T) {
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	useGarageS3Env(t, testutil.Garage(t, ctx))
	t.Setenv("MOUSEION_DATABASE_URL", databaseURL)
	t.Setenv("MOUSEION_NLP_ADDR", "127.0.0.1:1")
	addr := freeAddr(t)
	t.Setenv("MOUSEION_HTTP_ADDR", addr)

	done := make(chan error, 1)
	go func() { done <- run() }()
	health := "http://" + addr + "/healthz"
	ready := "http://" + addr + "/readyz"
	waitForReady(t, done, health)
	waitForReady(t, done, ready)

	var databaseName string
	require.NoError(t, pool.QueryRow(ctx, `SELECT current_database()`).Scan(&databaseName))
	quoted := pgx.Identifier{databaseName}.Sanitize()
	adminURL, err := url.Parse(databaseURL)
	require.NoError(t, err)
	adminURL.Path = "/postgres"
	admin, err := pgx.Connect(ctx, adminURL.String())
	require.NoError(t, err)
	testutil.Cleanup(t, "re-enable database connections", func() error {
		_, execErr := admin.Exec(ctx, fmt.Sprintf("ALTER DATABASE %s ALLOW_CONNECTIONS true", quoted))
		return errors.Join(execErr, admin.Close(context.Background()))
	})
	_, err = admin.Exec(ctx, fmt.Sprintf("ALTER DATABASE %s ALLOW_CONNECTIONS false", quoted))
	require.NoError(t, err)
	_, err = admin.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()`, databaseName)
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		status, probeErr := probe(ready)
		return probeErr == nil && status == http.StatusServiceUnavailable
	}, 5*time.Second, 50*time.Millisecond, "readiness should fail when the database is unavailable")
	status, err := probe(health)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)

	_, err = admin.Exec(ctx, fmt.Sprintf("ALTER DATABASE %s ALLOW_CONNECTIONS true", quoted))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		status, probeErr := probe(ready)
		return probeErr == nil && status == http.StatusOK
	}, 5*time.Second, 50*time.Millisecond, "readiness should recover once the database accepts connections")
	stopWithSigterm(t, done)
}

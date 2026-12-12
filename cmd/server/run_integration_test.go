//go:build integration

package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestRunStartsServesAndStops takes the binary's entry seam through startup,
// serving and a signal shutdown, so the deferred River stop and the HTTP drain
// on the way out are exercised as a start runs them. The process receives the
// SIGTERM itself, which run's signal context catches.
func TestRunStartsServesAndStops(t *testing.T) {
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	t.Setenv("MOUSEION_DATABASE_URL", databaseURL)
	t.Setenv("MOUSEION_LIBRARY_FILE_DIR", t.TempDir())
	t.Setenv("MOUSEION_NLP_ADDR", "127.0.0.1:1")
	addr := freeAddr(t)
	t.Setenv("MOUSEION_HTTP_ADDR", addr)

	done := make(chan error, 1)
	go func() { done <- run() }()

	health := "http://" + addr + "/healthz"
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	serving := false
	for !serving {
		select {
		case err := <-done:
			t.Fatalf("run returned before it served: %v", err)
		case <-ticker.C:
			response, err := http.Get(health) //nolint:noctx,gosec // the test's own loopback listener, and the request has its own timeout
			if err != nil {
				continue
			}
			serving = response.StatusCode == http.StatusOK
			_ = response.Body.Close() //nolint:errcheck // the response body is not read
		case <-deadline.C:
			t.Fatal("the server did not start serving")
		}
	}

	require.NoError(t, syscall.Kill(os.Getpid(), syscall.SIGTERM))

	select {
	case err := <-done:
		require.NoError(t, err, "a signal shutdown is not a failed run")
	case <-time.After(15 * time.Second):
		t.Fatal("run did not return after the shutdown signal")
	}
}

// freeAddr reserves a loopback address and releases it, so run binds a port
// nothing else holds.
func freeAddr(t *testing.T) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := listener.Addr().String()
	require.NoError(t, listener.Close())
	return addr
}

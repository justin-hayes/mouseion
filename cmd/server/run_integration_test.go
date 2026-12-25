//go:build integration

package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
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
	t.Setenv("MOUSEION_NLP_ADDR", "127.0.0.1:1")
	t.Setenv("MOUSEION_DATABASE_MAX_CONNS", "16")
	useGarageS3Env(t, testutil.Garage(t, ctx))
	addr := freeAddr(t)
	t.Setenv("MOUSEION_HTTP_ADDR", addr)

	done := make(chan error, 1)
	go func() { done <- run() }()

	waitForReady(t, done, "http://"+addr+"/healthz")
	stopWithSigterm(t, done)
}

func TestRunFailsWhenObjectStoreBucketCheckFails(t *testing.T) {
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	garage := testutil.Garage(t, ctx)
	for name, overrides := range map[string]map[string]string{
		"unreachable endpoint": {
			"MOUSEION_S3_ENDPOINT": "http://127.0.0.1:1",
		},
		"wrong key": {
			"MOUSEION_S3_ACCESS_KEY_ID":     "GKffffffffffffffffffffffff",
			"MOUSEION_S3_SECRET_ACCESS_KEY": strings.Repeat("0", 64),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MOUSEION_DATABASE_URL", databaseURL)
			t.Setenv("MOUSEION_NLP_ADDR", "127.0.0.1:1")
			t.Setenv("MOUSEION_HTTP_ADDR", freeAddr(t))
			useGarageS3Env(t, garage)
			for key, value := range overrides {
				t.Setenv(key, value)
			}

			err := run()

			require.ErrorContains(t, err, "MOUSEION_S3_ENDPOINT")
			require.ErrorContains(t, err, "MOUSEION_S3_BUCKET")
			require.ErrorContains(t, err, "MOUSEION_S3_ACCESS_KEY_ID")
		})
	}
}

// TestReadinessDoesNotDependOnObjectStore takes the object store away after
// startup and checks /healthz still answers: readiness never probes the store,
// so a store outage does not restart-loop the app.
func TestReadinessDoesNotDependOnObjectStore(t *testing.T) {
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Setenv("MOUSEION_DATABASE_URL", databaseURL)
	t.Setenv("MOUSEION_NLP_ADDR", "127.0.0.1:1")
	t.Setenv("MOUSEION_S3_ENDPOINT", stub.URL)
	t.Setenv("MOUSEION_S3_BUCKET", "mouseion")
	t.Setenv("MOUSEION_S3_REGION", "garage")
	t.Setenv("MOUSEION_S3_ACCESS_KEY_ID", "GK0123456789abcdef01234567")
	t.Setenv("MOUSEION_S3_SECRET_ACCESS_KEY", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	addr := freeAddr(t)
	t.Setenv("MOUSEION_HTTP_ADDR", addr)

	done := make(chan error, 1)
	go func() { done <- run() }()
	health := "http://" + addr + "/healthz"
	ready := "http://" + addr + "/readyz"
	waitForReady(t, done, health)
	waitForReady(t, done, ready)

	stub.Close()
	t.Run("readiness still answers after the object store goes away", func(t *testing.T) {
		status, err := probe(ready)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, status)
	})
	t.Run("liveness still answers after the object store goes away", func(t *testing.T) {
		status, err := probe(health)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, status)
	})

	stopWithSigterm(t, done)
}

func useGarageS3Env(t *testing.T, garage testutil.GarageConfig) {
	t.Helper()
	t.Setenv("MOUSEION_S3_ENDPOINT", garage.Endpoint)
	t.Setenv("MOUSEION_S3_BUCKET", garage.Bucket)
	t.Setenv("MOUSEION_S3_REGION", garage.Region)
	t.Setenv("MOUSEION_S3_ACCESS_KEY_ID", garage.AccessKeyID)
	t.Setenv("MOUSEION_S3_SECRET_ACCESS_KEY", garage.SecretAccessKey)
}

func waitForReady(t *testing.T, done <-chan error, health string) {
	t.Helper()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case err := <-done:
			t.Fatalf("run returned before it served: %v", err)
		case <-ticker.C:
			response, err := http.Get(health) //nolint:noctx,gosec // the test's own loopback listener, and the request has its own timeout
			if err != nil {
				continue
			}
			ok := response.StatusCode == http.StatusOK
			_ = response.Body.Close() //nolint:errcheck // the response body is not read
			if ok {
				return
			}
		case <-deadline.C:
			t.Fatal("the server did not start serving")
		}
	}
}

func stopWithSigterm(t *testing.T, done <-chan error) {
	t.Helper()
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

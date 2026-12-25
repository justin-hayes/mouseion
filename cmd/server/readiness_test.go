package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func requestReadyz(t *testing.T, ready *readinessState) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil)
	ready.handleReadyz(recorder, request)
	return recorder
}

func TestReadyzReportsStartingBeforeStartupFinishes(t *testing.T) {
	t.Parallel()
	pingCalled := false
	ready := newReadiness(func(context.Context) error {
		pingCalled = true
		return nil
	})

	recorder := requestReadyz(t, ready)

	t.Run("it is not ready", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
		require.Equal(t, "starting\n", recorder.Body.String())
		require.Equal(t, "text/plain; charset=utf-8", recorder.Header().Get("Content-Type"))
	})
	t.Run("it does not ping the database", func(t *testing.T) {
		t.Parallel()
		require.False(t, pingCalled)
	})
}

func TestReadyzSucceedsWhenReadyAndDatabaseAnswers(t *testing.T) {
	t.Parallel()
	pingCalls := 0
	ready := newReadiness(func(context.Context) error {
		pingCalls++
		return nil
	})
	ready.markReady()

	recorder := requestReadyz(t, ready)

	t.Run("it returns ok", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, http.StatusOK, recorder.Code)
		require.Equal(t, "ok\n", recorder.Body.String())
		require.Equal(t, "text/plain; charset=utf-8", recorder.Header().Get("Content-Type"))
	})
	t.Run("it pings the database once", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, 1, pingCalls)
	})
}

func TestReadyzReportsDatabaseUnavailableWithoutDetails(t *testing.T) {
	t.Parallel()
	const (
		host     = "db.secret-host.example"
		user     = "secretuser"
		password = "supersecretpassword"
	)
	pingErr := errors.New("dial tcp " + host + ":5432 user=" + user + " password=" + password)
	ready := newReadiness(func(context.Context) error { return pingErr })
	ready.markReady()

	recorder := requestReadyz(t, ready)

	t.Run("it returns a plain reason", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
		require.Equal(t, "database unavailable\n", recorder.Body.String())
		require.Equal(t, "text/plain; charset=utf-8", recorder.Header().Get("Content-Type"))
	})
	t.Run("the body contains no connection details", func(t *testing.T) {
		t.Parallel()
		body := recorder.Body.String()
		require.NotContains(t, body, host)
		require.NotContains(t, body, user)
		require.NotContains(t, body, password)
		require.NotContains(t, body, pingErr.Error())
	})
}

func TestReadyzTimesOutASlowPing(t *testing.T) {
	t.Parallel()
	remaining := make(chan time.Duration, 1)
	ready := newReadiness(func(ctx context.Context) error {
		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		remaining <- time.Until(deadline)
		<-ctx.Done()
		return ctx.Err()
	})
	ready.markReady()

	started := time.Now()
	recorder := requestReadyz(t, ready)
	elapsed := time.Since(started)

	t.Run("it returns 503 within two seconds", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
		require.Equal(t, "database unavailable\n", recorder.Body.String())
		require.Less(t, elapsed, 2*time.Second)
	})
	t.Run("the ping receives a one second deadline", func(t *testing.T) {
		t.Parallel()
		got := <-remaining
		require.Greater(t, got, 500*time.Millisecond)
		require.LessOrEqual(t, got, readinessPingTimeout+100*time.Millisecond)
	})
}

func TestReadyzTreatsPingReturningNilAfterDeadlineAsUnavailable(t *testing.T) {
	t.Parallel()
	ready := newReadiness(func(context.Context) error {
		time.Sleep(readinessPingTimeout + 100*time.Millisecond)
		return nil
	})
	ready.markReady()

	started := time.Now()
	recorder := requestReadyz(t, ready)
	elapsed := time.Since(started)

	t.Run("it returns database unavailable", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
		require.Equal(t, "database unavailable\n", recorder.Body.String())
		require.Equal(t, "text/plain; charset=utf-8", recorder.Header().Get("Content-Type"))
	})
	t.Run("it finishes within the deadline allowance", func(t *testing.T) {
		t.Parallel()
		require.Less(t, elapsed, 2*time.Second)
	})
}

func TestReadyzReportsShuttingDown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		ready bool
	}{
		{name: "after startup", ready: true},
		{name: "before startup", ready: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pingCalled := false
			ready := newReadiness(func(context.Context) error {
				pingCalled = true
				return nil
			})
			if tc.ready {
				ready.markReady()
			}
			ready.beginShutdown()

			recorder := requestReadyz(t, ready)

			require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
			require.Equal(t, "shutting down\n", recorder.Body.String())
			require.False(t, pingCalled)
		})
	}
}

func TestReadyzReportsShuttingDownIfShutdownBeginsDuringPing(t *testing.T) {
	t.Parallel()
	pingStarted := make(chan struct{})
	releasePing := make(chan struct{})
	ready := newReadiness(func(context.Context) error {
		close(pingStarted)
		<-releasePing
		return nil
	})
	ready.markReady()

	recorder := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil)
		ready.handleReadyz(recorder, request)
	}()
	<-pingStarted
	ready.beginShutdown()
	close(releasePing)
	<-done

	require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	require.Equal(t, "shutting down\n", recorder.Body.String())
}

func TestReadyzReportsShuttingDownIfPingFailsAfterShutdownBegins(t *testing.T) {
	t.Parallel()
	pingStarted := make(chan struct{})
	releasePing := make(chan struct{})
	ready := newReadiness(func(context.Context) error {
		close(pingStarted)
		<-releasePing
		return errors.New("ping failed")
	})
	ready.markReady()

	recorder := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil)
		ready.handleReadyz(recorder, request)
	}()
	<-pingStarted
	ready.beginShutdown()
	close(releasePing)
	<-done

	require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	require.Equal(t, "shutting down\n", recorder.Body.String())
}

func TestServeUntilShutdownMarksShuttingDownBeforeDrain(t *testing.T) {
	t.Parallel()
	ready := newReadiness(func(context.Context) error { return nil })
	ready.markReady()
	var releaseOnce sync.Once
	release := make(chan struct{})
	releaseHandler := func() { releaseOnce.Do(func() { close(release) }) }
	entered := make(chan struct{})
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := newHTTPServer(listener.Addr().String(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		releaseHandler()
	})
	done := make(chan error, 1)
	go func() { done <- serveUntilShutdown(ctx, srv, listener, 5*time.Second, ready) }()
	probeResult := make(chan error, 1)
	go func() {
		_, err := probe("http://" + listener.Addr().String())
		probeResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the request never reached the handler")
	}

	cancel()
	require.Eventually(t, ready.isShuttingDown, 5*time.Second, time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("shutdown finished while a handler was draining: %v", err)
	default:
	}
	recorder := requestReadyz(t, ready)
	require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	require.Equal(t, "shutting down\n", recorder.Body.String())

	releaseHandler()
	require.NoError(t, <-probeResult)
	require.NoError(t, <-done)
}

func TestReadinessStateTracksFlags(t *testing.T) {
	t.Parallel()
	ready := newReadiness(func(context.Context) error { return nil })
	require.False(t, ready.isReady())
	require.False(t, ready.isShuttingDown())

	ready.markReady()
	require.True(t, ready.isReady())
	require.False(t, ready.isShuttingDown())

	ready.beginShutdown()
	require.True(t, ready.isShuttingDown())
}
